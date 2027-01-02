package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/hex"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/relay/bridge"
	"github.com/spacingmind/smind/internal/relay/relaytest"
	"github.com/spacingmind/smind/internal/relay/server"
	"github.com/spacingmind/smind/internal/securefile"
	"github.com/spacingmind/smind/internal/testutil"
)

// fakeBcryptHash is a syntactically valid bcrypt hash for daemon config tests.
const fakeBcryptHash = "$2a$12$abcdefghijklmnopqrstuuABCDEFGHIJKLMNOPQRSTUVWXYZ012345"

func writeDaemonPasswordConfig(t *testing.T, dir string) {
	t.Helper()
	cfgYAML := "server:\n  passwordHash: \"" + fakeBcryptHash + "\"\n"
	if err := os.WriteFile(filepath.Join(dir, "config.yaml"), []byte(cfgYAML), 0o600); err != nil {
		t.Fatalf("write config.yaml: %v", err)
	}
}

type fakeEnroller struct {
	called  int
	lastAdr string
	lastFP  string
	hostID  string
	secret  []byte
	err     error
}

func (f *fakeEnroller) Enrol(_ context.Context, address, fingerprint string) (string, []byte, error) {
	f.called++
	f.lastAdr = address
	f.lastFP = fingerprint
	return f.hostID, f.secret, f.err
}

type enrolStubProbe struct {
	verifyErr error
	fp        string
	fpErr     error
}

func (p enrolStubProbe) Verify(string) error                { return p.verifyErr }
func (p enrolStubProbe) Fingerprint(string) (string, error) { return p.fp, p.fpErr }

func TestRelayConnectNoArgsRefusesWithoutPassword(t *testing.T) {
	t.Setenv("SMIND_PASSWORD", "")
	t.Setenv(relayAddressEnv, "relay.example.com")
	dir := t.TempDir()
	enroller := &fakeEnroller{hostID: "h_aaaaaaaaaaaaaaaaaaaaaaaaaa", secret: bytes.Repeat([]byte{0x42}, 32)}
	var out, errOut bytes.Buffer
	code := runRelayConnectWith([]string{"--yes"}, dir, enrolStubProbe{}, enroller, strings.NewReader(""), &out, &errOut)
	if code != 1 {
		t.Fatalf("code = %d, want 1; stdout=%q stderr=%q", code, out.String(), errOut.String())
	}
	if !strings.Contains(errOut.String(), "smind set-password") {
		t.Fatalf("stderr = %q, want suggestion to run smind set-password", errOut.String())
	}
	if enroller.called != 0 {
		t.Fatalf("enroller was called %d times despite missing password", enroller.called)
	}
	if _, ok, err := bridge.LoadConfig(dir); err != nil || ok {
		t.Fatalf("LoadConfig = (ok=%v, err=%v); nothing should be saved", ok, err)
	}
}

func TestRelayConnectNoArgsShowsConsentThenEnrols(t *testing.T) {
	testutil.Integration(t)
	t.Setenv("SMIND_PASSWORD", "")

	// Start a real TLS mux relay with a test CA certificate and OpenEnrolment enabled.
	ca, err := relaytest.NewCA()
	if err != nil {
		t.Fatal(err)
	}
	_, certPEM, keyPEM, err := ca.Issue(relaytest.LeafOptions{
		IPs: []net.IP{net.ParseIP("127.0.0.1")},
	})
	if err != nil {
		t.Fatal(err)
	}
	relayDir := t.TempDir()
	certFile := filepath.Join(relayDir, "ca-leaf.pem")
	keyFile := filepath.Join(relayDir, "ca-leaf.key")
	if err := os.WriteFile(certFile, certPEM, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyFile, keyPEM, 0o600); err != nil {
		t.Fatal(err)
	}
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := lis.Addr().String()

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- server.Run(ctx, server.Config{
			DataDir:       relayDir,
			MuxListener:   lis,
			TLSCertFile:   certFile,
			TLSKeyFile:    keyFile,
			OpenEnrolment: true,
		})
	}()
	defer func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("relay Run: %v", err)
			}
		case <-time.After(10 * time.Second):
			t.Error("relay did not stop")
		}
	}()

	probe := bridge.TLSProbe{Roots: ca.Pool}
	// Wait for the TLS mux listener to accept connections.
	deadline := time.Now().Add(5 * time.Second)
	for probe.Verify(addr) != nil {
		if time.Now().After(deadline) {
			t.Fatalf("relay at %s did not become reachable", addr)
		}
		time.Sleep(10 * time.Millisecond)
	}

	// 1. Declining the consent prompt aborts cleanly without enrolling or saving.
	for name, stdin := range map[string]string{"decline": "n\n", "closed stdin": "", "empty": "\n"} {
		dir := t.TempDir()
		writeDaemonPasswordConfig(t, dir)
		var out, errOut bytes.Buffer
		code := runRelayConnect([]string{"--relay", addr}, dir, probe, strings.NewReader(stdin), &out, &errOut)
		if code != 1 {
			t.Fatalf("%s: code = %d, want 1; stdout=%q stderr=%q", name, code, out.String(), errOut.String())
		}
		if !strings.Contains(out.String(), "end-to-end encrypted") || !strings.Contains(out.String(), "Continue and enrol") {
			t.Fatalf("%s: stdout missing consent prompt: %q", name, out.String())
		}
		if _, ok, _ := bridge.LoadConfig(dir); ok {
			t.Fatalf("%s: config saved despite decline", name)
		}
	}

	// 2. Accepting the consent prompt ("y\n") enrols and saves credentials at 0600.
	dirAccept := t.TempDir()
	writeDaemonPasswordConfig(t, dirAccept)
	var out, errOut bytes.Buffer
	code := runRelayConnect([]string{"--relay", addr}, dirAccept, probe, strings.NewReader("y\n"), &out, &errOut)
	if code != 0 {
		t.Fatalf("accept connect failed: code=%d stdout=%q stderr=%q", code, out.String(), errOut.String())
	}
	cfg, ok, err := bridge.LoadConfig(dirAccept)
	if err != nil || !ok {
		t.Fatalf("LoadConfig = (%+v, %v, %v)", cfg, ok, err)
	}
	if !strings.HasPrefix(cfg.WorkspaceID, "h_") || len(cfg.SecretHex) != 64 {
		t.Fatalf("saved config has unexpected host/secret: %+v", cfg)
	}
	if cfg.Fingerprint != "" {
		t.Fatalf("CA-verified enrolment stored non-empty fingerprint %q", cfg.Fingerprint)
	}
	if cfg.RelayAddress != addr {
		t.Fatalf("saved RelayAddress = %q, want %q", cfg.RelayAddress, addr)
	}
	// Raw secret must never be printed to stdout or stderr.
	if strings.Contains(strings.ToLower(out.String()), cfg.SecretHex) || strings.Contains(strings.ToLower(errOut.String()), cfg.SecretHex) {
		t.Fatal("raw secret leaked to CLI output")
	}

	// 3. --yes proceeds non-interactively and writes credentials at mode 0600.
	dirYes := t.TempDir()
	writeDaemonPasswordConfig(t, dirYes)
	t.Setenv(relayAddressEnv, addr)
	out.Reset()
	errOut.Reset()
	// Zero positional arguments and no --relay flag: uses configured SMIND_RELAY_ADDRESS!
	code = runRelayConnect([]string{"--yes"}, dirYes, probe, strings.NewReader(""), &out, &errOut)
	if code != 0 {
		t.Fatalf("--yes zero-arg connect failed: code=%d stdout=%q stderr=%q", code, out.String(), errOut.String())
	}
	if strings.Contains(out.String(), "Continue and enrol") {
		t.Fatalf("--yes should not prompt for confirmation: %q", out.String())
	}
	cfgYes, ok, err := bridge.LoadConfig(dirYes)
	if err != nil || !ok || !strings.HasPrefix(cfgYes.WorkspaceID, "h_") || cfgYes.Fingerprint != "" {
		t.Fatalf("--yes saved config = (%+v, %v, %v)", cfgYes, ok, err)
	}
	priv, err := securefile.IsPrivate(bridge.ConfigPath(dirYes))
	if err != nil || !priv {
		t.Fatalf("credential file is not private (0600): priv=%v err=%v", priv, err)
	}
	if runtime.GOOS != "windows" {
		st, err := os.Stat(bridge.ConfigPath(dirYes))
		if err != nil {
			t.Fatal(err)
		}
		if st.Mode().Perm() != 0o600 {
			t.Fatalf("relay-connect.json mode = %#o, want 0600", st.Mode().Perm())
		}
	}
}

func TestRelayConnectNoArgsNeedsARelayAddress(t *testing.T) {
	t.Setenv("SMIND_PASSWORD", "")
	t.Setenv(relayAddressEnv, "")
	dir := t.TempDir()
	writeDaemonPasswordConfig(t, dir)

	enroller := &fakeEnroller{hostID: "h_abcdefghijklmnopqrstuvwxyz", secret: bytes.Repeat([]byte{0xab}, 32)}
	var out, errOut bytes.Buffer
	code := runRelayConnectWith([]string{"--yes"}, dir, enrolStubProbe{verifyErr: nil}, enroller, strings.NewReader(""), &out, &errOut)
	if code != 2 || enroller.called != 0 || !strings.Contains(errOut.String(), "--relay") || !strings.Contains(errOut.String(), relayAddressEnv) {
		t.Fatalf("code = %d, calls = %d, stderr=%q", code, enroller.called, errOut.String())
	}
	if _, ok, err := bridge.LoadConfig(dir); ok || err != nil {
		t.Fatalf("config saved = %v, err = %v", ok, err)
	}
}

func TestRelayConnectNoArgsStoresEmptyFingerprintAndMode0600(t *testing.T) {
	t.Setenv("SMIND_PASSWORD", "")
	t.Setenv(relayAddressEnv, "relay.example.com")
	dir := t.TempDir()
	writeDaemonPasswordConfig(t, dir)

	secret := bytes.Repeat([]byte{0xab}, 32)
	enroller := &fakeEnroller{
		hostID: "h_abcdefghijklmnopqrstuvwxyz",
		secret: secret,
	}
	var out, errOut bytes.Buffer
	code := runRelayConnectWith([]string{"--yes"}, dir, enrolStubProbe{verifyErr: nil}, enroller, strings.NewReader(""), &out, &errOut)
	if code != 0 {
		t.Fatalf("code = %d, stdout=%q stderr=%q", code, out.String(), errOut.String())
	}
	if enroller.called != 1 || enroller.lastAdr != "relay.example.com:443" || enroller.lastFP != "" {
		t.Fatalf("enroller call = %+v, want relay.example.com:443 with empty fp", enroller)
	}
	cfg, ok, err := bridge.LoadConfig(dir)
	if err != nil || !ok {
		t.Fatalf("LoadConfig = (%+v, %v, %v)", cfg, ok, err)
	}
	if cfg.Fingerprint != "" || cfg.WorkspaceID != "h_abcdefghijklmnopqrstuvwxyz" || cfg.SecretHex != hex.EncodeToString(secret) {
		t.Fatalf("saved config = %+v", cfg)
	}
	if runtime.GOOS != "windows" {
		st, err := os.Stat(bridge.ConfigPath(dir))
		if err != nil {
			t.Fatal(err)
		}
		if st.Mode().Perm() != 0o600 {
			t.Fatalf("mode = %#o, want 0600", st.Mode().Perm())
		}
	}
}

func TestRelayConnectYesNeverSilentlyPinsSelfSigned(t *testing.T) {
	t.Setenv("SMIND_PASSWORD", "")
	dir := t.TempDir()
	writeDaemonPasswordConfig(t, dir)

	enroller := &fakeEnroller{hostID: "h_aaaaaaaaaaaaaaaaaaaaaaaaaa", secret: bytes.Repeat([]byte{0x11}, 32)}
	var out, errOut bytes.Buffer
	code := runRelayConnectWith(
		[]string{"--relay", "127.0.0.1:7443", "--yes"},
		dir,
		enrolStubProbe{verifyErr: bridge.ErrNotVerified, fp: strings.Repeat("aa", 32)},
		enroller,
		strings.NewReader(""),
		&out,
		&errOut,
	)
	if code != 1 {
		t.Fatalf("code = %d, want 1 (refuse silent pin under --yes)", code)
	}
	if enroller.called != 0 {
		t.Fatalf("enroller called %d times for untrusted cert under --yes", enroller.called)
	}
	if _, ok, _ := bridge.LoadConfig(dir); ok {
		t.Fatal("config saved for untrusted cert under --yes")
	}
}

func TestRelayConnectExplicitAddressUnchanged(t *testing.T) {
	testutil.Integration(t)
	t.Setenv("SMIND_PASSWORD", "")

	ca, err := relaytest.NewCA()
	if err != nil {
		t.Fatal(err)
	}
	cert, _, _, err := ca.Issue(relaytest.LeafOptions{IPs: []net.IP{net.ParseIP("127.0.0.1")}})
	if err != nil {
		t.Fatal(err)
	}
	addr := relaytest.ServeTLS(t, tls.Certificate(cert))

	// Explicit 3-arg form still works with no daemon password and no consent prompt.
	dir := t.TempDir()
	var out, errOut bytes.Buffer
	code := runRelayConnect([]string{addr, "selfhost", connectSecret}, dir, bridge.TLSProbe{Roots: ca.Pool}, strings.NewReader(""), &out, &errOut)
	if code != 0 {
		t.Fatalf("explicit 3-arg connect failed: code=%d stderr=%q", code, errOut.String())
	}
	cfg, ok, _ := bridge.LoadConfig(dir)
	if !ok || cfg.WorkspaceID != "selfhost" || cfg.RelayAddress != addr {
		t.Fatalf("saved config = (%+v, %v)", cfg, ok)
	}
}

func TestRelayServeMuxAndEnrolmentFlags(t *testing.T) {
	var errOut bytes.Buffer

	// Defaults: open enrolment OFF, mux OFF, 60m stream cap, 5/h, 20/day, 8 concurrent.
	cfg, code := parseRelayServeFlags(nil, &errOut)
	if code != 0 {
		t.Fatalf("default flags failed: %d %q", code, errOut.String())
	}
	if cfg.OpenEnrolment {
		t.Fatal("--open-enrolment must be OFF by default")
	}
	if cfg.MuxListenAddr != "" || cfg.MuxH2C {
		t.Fatalf("mux must be OFF by default: %+v", cfg)
	}
	if cfg.MaxStreamDuration != server.DefaultMaxStreamDuration {
		t.Fatalf("MaxStreamDuration = %v, want %v", cfg.MaxStreamDuration, server.DefaultMaxStreamDuration)
	}
	if cfg.EnrolPerIPHour != 5 || cfg.EnrolPerIPDay != 20 || cfg.MaxConcurrentPerIP != 8 {
		t.Fatalf("enrol limits = (%d, %d, %d), want (5, 20, 8)", cfg.EnrolPerIPHour, cfg.EnrolPerIPDay, cfg.MaxConcurrentPerIP)
	}

	// Explicit mux + open enrolment + trusted proxy CIDRs (flag + env).
	t.Setenv(relayTrustedProxyCIDRsEnv, "172.16.0.0/12")
	cfg, code = parseRelayServeFlags([]string{
		"--listen-mux", "127.0.0.1:7443",
		"--mux-h2c",
		"--open-enrolment",
		"--trusted-proxy-cidr", "10.1.0.0/16",
		"--max-hosts", "500",
		"--max-stream-duration", "45m",
	}, &errOut)
	if code != 0 {
		t.Fatalf("mux flags failed: %d %q", code, errOut.String())
	}
	if cfg.MuxListenAddr != "127.0.0.1:7443" || !cfg.MuxH2C || !cfg.OpenEnrolment || cfg.MaxHosts != 500 || cfg.MaxStreamDuration != 45*time.Minute {
		t.Fatalf("parsed cfg = %+v", cfg)
	}
	if len(cfg.TrustedProxyCIDRs) != 2 || cfg.TrustedProxyCIDRs[0] != "10.1.0.0/16" || cfg.TrustedProxyCIDRs[1] != "172.16.0.0/12" {
		t.Fatalf("TrustedProxyCIDRs = %v", cfg.TrustedProxyCIDRs)
	}

	// --mux-h2c without --listen-mux is rejected.
	errOut.Reset()
	if _, code := parseRelayServeFlags([]string{"--mux-h2c"}, &errOut); code != 2 {
		t.Fatalf("--mux-h2c without --listen-mux: code = %d, want 2", code)
	}

	// Invalid --trusted-proxy-cidr is rejected.
	errOut.Reset()
	t.Setenv(relayTrustedProxyCIDRsEnv, "")
	if _, code := parseRelayServeFlags([]string{"--trusted-proxy-cidr", "not-a-cidr"}, &errOut); code != 2 {
		t.Fatalf("bad --trusted-proxy-cidr: code = %d, want 2", code)
	}
}

func TestRelayBanCLI(t *testing.T) {
	dir := t.TempDir()
	var out, errOut bytes.Buffer

	if code := runRelayBan([]string{"ls"}, dir, &out, &errOut); code != 0 || !strings.Contains(out.String(), "no bans") {
		t.Fatalf("ban ls empty = %d %q %q", code, out.String(), errOut.String())
	}
	out.Reset()
	if code := runRelayBan([]string{"add", "203.0.113.50"}, dir, &out, &errOut); code != 0 {
		t.Fatalf("ban add ip = %d %q", code, errOut.String())
	}
	if code := runRelayBan([]string{"add", "198.51.100.0/24"}, dir, &out, &errOut); code != 0 {
		t.Fatalf("ban add cidr = %d %q", code, errOut.String())
	}
	if code := runRelayBan([]string{"add", "h_badhost"}, dir, &out, &errOut); code != 0 {
		t.Fatalf("ban add host = %d %q", code, errOut.String())
	}

	out.Reset()
	if code := runRelayBan([]string{"ls"}, dir, &out, &errOut); code != 0 {
		t.Fatalf("ban ls = %d %q", code, errOut.String())
	}
	got := out.String()
	for _, want := range []string{"198.51.100.0/24", "203.0.113.50/32", "h_badhost"} {
		if !strings.Contains(got, want) {
			t.Errorf("ban ls missing %q:\n%s", want, got)
		}
	}

	out.Reset()
	if code := runRelayBan([]string{"rm", "203.0.113.50"}, dir, &out, &errOut); code != 0 {
		t.Fatalf("ban rm ip = %d %q", code, errOut.String())
	}
	if code := runRelayBan([]string{"rm", "h_badhost"}, dir, &out, &errOut); code != 0 {
		t.Fatalf("ban rm host = %d %q", code, errOut.String())
	}
	ips, hosts, err := server.ListBans(dir)
	if err != nil || len(ips) != 1 || ips[0] != "198.51.100.0/24" || len(hosts) != 0 {
		t.Fatalf("ListBans after rm = (%v, %v, %v)", ips, hosts, err)
	}
}
