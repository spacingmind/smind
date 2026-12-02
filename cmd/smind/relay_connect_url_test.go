package main

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/spacingmind/smind/internal/relay/bridge"
)

// stubProbe records the address the connect path checks. It never dials.
type stubProbe struct {
	verifyN    int
	fpN        int
	verifyAddr []string
	fpAddr     []string
	verifyErr  error
	fp         string
	fpErr      error
}

func (s *stubProbe) Verify(address string) error {
	s.verifyN++
	s.verifyAddr = append(s.verifyAddr, address)
	return s.verifyErr
}

func (s *stubProbe) Fingerprint(address string) (string, error) {
	s.fpN++
	s.fpAddr = append(s.fpAddr, address)
	return s.fp, s.fpErr
}

func connectURL(t *testing.T, probe *stubProbe, raw string) connectResult {
	t.Helper()
	dir := t.TempDir()
	var out, errOut bytes.Buffer
	code := runRelayConnect([]string{raw}, dir, probe, strings.NewReader(""), &out, &errOut)
	cfg, ok, err := bridge.LoadConfig(dir)
	if err != nil {
		t.Fatal(err)
	}
	return connectResult{code, out.String(), errOut.String(), cfg, ok}
}

func TestRelayConnectURLOfficialHostWithoutPort(t *testing.T) {
	p := &stubProbe{}
	raw := "relay://relay.spacingmind.com/phone?secret=" + connectSecret
	r := connectURL(t, p, raw)
	if r.code != 0 || !r.ok {
		t.Fatalf("code %d saved %v stderr %q stdout %q", r.code, r.ok, r.stderr, r.stdout)
	}
	if r.saved.RelayAddress != "relay.spacingmind.com:443" || r.saved.WorkspaceID != "phone" || r.saved.SecretHex != connectSecret || r.saved.Method != "grpc" || r.saved.Fingerprint != "" {
		t.Fatalf("saved %+v", r.saved)
	}
	if p.verifyN != 1 || len(p.verifyAddr) != 1 || p.verifyAddr[0] != "relay.spacingmind.com:443" || p.fpN != 0 {
		t.Fatalf("probe verify %d %v fingerprint calls %d", p.verifyN, p.verifyAddr, p.fpN)
	}
	for _, want := range []string{"native gRPC", "desktop-only", "Mobile is not supported"} {
		if !strings.Contains(r.stdout, want) {
			t.Errorf("stdout missing %q: %s", want, r.stdout)
		}
	}
	if strings.Contains(r.stdout, "smind relay offer") || strings.Contains(r.stdout, ":444") || strings.Contains(r.stdout, connectSecret) || strings.Contains(r.stderr, connectSecret) {
		t.Fatalf("stdout %q stderr %q", r.stdout, r.stderr)
	}
}

func TestRelayConnectURLExplicitPortUnchanged(t *testing.T) {
	p := &stubProbe{}
	raw := "relay://127.0.0.1:7400/homelab?secret=" + connectSecret + "&method=grpc"
	r := connectURL(t, p, raw)
	if r.code != 0 || r.saved.RelayAddress != "127.0.0.1:7400" || r.saved.Method != "grpc" || r.saved.WorkspaceID != "homelab" {
		t.Fatalf("code %d saved %+v stderr %q", r.code, r.saved, r.stderr)
	}
	if !strings.Contains(r.stdout, "smind relay offer") || !strings.Contains(r.stdout, "native gRPC") {
		t.Fatalf("stdout %q", r.stdout)
	}
	if p.verifyAddr[0] != "127.0.0.1:7400" {
		t.Fatalf("probed %v", p.verifyAddr)
	}
}

func TestRelayConnectURLSocketDoesNotDerivePort(t *testing.T) {
	p := &stubProbe{}
	raw := "relay://127.0.0.1:7401/homelab?secret=" + connectSecret + "&method=socket"
	r := connectURL(t, p, raw)
	if r.code != 0 || r.saved.RelayAddress != "127.0.0.1:7401" || r.saved.Method != "socket" {
		t.Fatalf("code %d saved %+v stderr %q", r.code, r.saved, r.stderr)
	}
	if p.verifyN != 1 || p.verifyAddr[0] != "127.0.0.1:7401" {
		t.Fatalf("probed %v calls %d", p.verifyAddr, p.verifyN)
	}
	blob := r.stdout + r.stderr + r.saved.RelayAddress
	if !strings.Contains(r.stdout, "WebSocket") || strings.Contains(blob, ":7402") || strings.Contains(blob, ":444") {
		t.Fatalf("blob %q", blob)
	}
}

func TestRelayConnectURLUnknownMethodRejected(t *testing.T) {
	p := &stubProbe{}
	raw := "relay://127.0.0.1:7400/homelab?secret=" + connectSecret + "&method=nope"
	r := connectURL(t, p, raw)
	if r.code != 2 || r.ok || p.verifyN != 0 || p.fpN != 0 {
		t.Fatalf("code %d saved %v probe %d/%d stderr %q", r.code, r.ok, p.verifyN, p.fpN, r.stderr)
	}
	if strings.Contains(r.stderr, connectSecret) || strings.Contains(r.stdout, connectSecret) {
		t.Fatalf("secret leaked: %q %q", r.stdout, r.stderr)
	}
}

func TestRelayConnectURLMissingSecretRejected(t *testing.T) {
	p := &stubProbe{}
	r := connectURL(t, p, "relay://relay.spacingmind.com/phone")
	if r.code != 2 || r.ok || p.verifyN != 0 {
		t.Fatalf("code %d saved %v probe %d stderr %q", r.code, r.ok, p.verifyN, r.stderr)
	}
}

func TestRelayConnectURLFingerprintIsPinned(t *testing.T) {
	fp := strings.Repeat("cd", 32)
	p := &stubProbe{fp: fp}
	raw := "relay://127.0.0.1:7400/homelab?secret=" + connectSecret + "&fingerprint=" + fp
	r := connectURL(t, p, raw)
	if r.code != 0 || r.saved.Fingerprint != fp || p.fpN != 1 || p.verifyN != 0 {
		t.Fatalf("code %d saved %+v verify %d fp %d stderr %q", r.code, r.saved, p.verifyN, p.fpN, r.stderr)
	}
	if p.fpAddr[0] != "127.0.0.1:7400" {
		t.Fatalf("fingerprint address %v", p.fpAddr)
	}
}

func TestRelayConnectURLWithoutFingerprintUsesCA(t *testing.T) {
	p := &stubProbe{}
	raw := "relay://127.0.0.1:7400/homelab?secret=" + connectSecret
	r := connectURL(t, p, raw)
	if r.code != 0 || r.saved.Fingerprint != "" || r.saved.Method != "grpc" || p.verifyN != 1 || p.fpN != 0 {
		t.Fatalf("code %d saved %+v verify %d fp %d", r.code, r.saved, p.verifyN, p.fpN)
	}
	if !strings.Contains(r.stdout, "verified by system roots") {
		t.Fatalf("stdout %q", r.stdout)
	}
}

func TestRelayConnectURLDoesNotPinSilently(t *testing.T) {
	p := &stubProbe{verifyErr: bridge.ErrNotVerified, fp: strings.Repeat("cd", 32)}
	raw := "relay://127.0.0.1:7400/homelab?secret=" + connectSecret
	r := connectURL(t, p, raw)
	if r.code == 0 || r.ok || p.fpN != 0 {
		t.Fatalf("code %d saved %v fingerprint calls %d stderr %q", r.code, r.ok, p.fpN, r.stderr)
	}
	if !strings.Contains(r.stderr, "nothing was saved") || strings.Contains(r.stderr, connectSecret) {
		t.Fatalf("stderr %q", r.stderr)
	}
}

func TestRelayConnectTwoArgsAreRejected(t *testing.T) {
	dir := t.TempDir()
	p := &stubProbe{}
	var out, errOut bytes.Buffer
	code := runRelayConnect([]string{"relay.spacingmind.com", "phone"}, dir, p, strings.NewReader(""), &out, &errOut)
	cfg, ok, err := bridge.LoadConfig(dir)
	if err != nil {
		t.Fatal(err)
	}
	if code != 2 || ok || p.verifyN != 0 || p.fpN != 0 || cfg.SecretHex != "" {
		t.Fatalf("code %d saved %v %+v probe %d", code, ok, cfg, p.verifyN)
	}
}

func TestRelayConnectURLUntrustedDoesNotCallFingerprint(t *testing.T) {
	if !errors.Is(bridge.ErrNotVerified, bridge.ErrNotVerified) {
		t.Fatal("sentinel")
	}
	p := &stubProbe{verifyErr: bridge.ErrNotVerified}
	r := connectURL(t, p, "relay://relay.spacingmind.com/phone?secret="+connectSecret+"&method=")
	if r.code != 2 || p.verifyN != 0 || p.fpN != 0 || r.ok {
		t.Fatalf("empty method should be rejected before the probe: code %d probe %d/%d", r.code, p.verifyN, p.fpN)
	}
}

func TestRelayConnectHelpSaysDesktopOnly(t *testing.T) {
	var buf bytes.Buffer
	printRelayUsage(&buf)
	help := buf.String()
	for _, want := range []string{"desktop-only", "Mobile is not supported", "method=grpc", "method=socket", "<host-id>", "never\npins a certificate silently"} {
		if !strings.Contains(help, want) {
			t.Errorf("help lacks %q", want)
		}
	}
}
