package main

import (
	"bytes"
	"context"
	"image/png"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/config"
	"github.com/spacingmind/smind/internal/relay/bridge"
	"github.com/spacingmind/smind/internal/relay/pairing"
)

// offerDir returns a SMIND_HOME-style dir holding a relay connection whose
// host id is hostIDLen bytes long (the offer's size is driven by it).
func offerDir(t *testing.T, hostIDLen int) string {
	t.Helper()
	dir := t.TempDir()
	err := bridge.SaveConfig(dir, bridge.Config{
		RelayAddress: "relay.example.test:7400",
		WorkspaceID:  strings.Repeat("h", hostIDLen),
		SecretHex:    strings.Repeat("ab", 32),
		Fingerprint:  strings.Repeat("cd", 32),
	})
	if err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}
	return dir
}

func offer(t *testing.T, dir string, tty bool, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errOut bytes.Buffer
	code = runRelayOffer(args, dir, &out, &errOut, tty)
	return code, out.String(), errOut.String()
}

// urlOnly asserts stdout is exactly one pairing URL line and returns it.
func urlOnly(t *testing.T, stdout string) string {
	t.Helper()
	if strings.Count(stdout, "\n") != 1 || !strings.HasSuffix(stdout, "\n") {
		t.Fatalf("stdout = %q, want exactly one line", stdout)
	}
	url := strings.TrimSuffix(stdout, "\n")
	if _, err := pairing.ParseURL(url); err != nil {
		t.Fatalf("stdout %q is not a pairing URL: %v", url, err)
	}
	return url
}

func TestRelayOfferURLOnlyOnStdout(t *testing.T) {
	dir := offerDir(t, 12)
	code, stdout, stderr := offer(t, dir, false)
	if code != 0 || strings.Count(stderr, "\n") != 1 || !strings.HasPrefix(stderr, "Pairing window open for 10m0s") {
		t.Fatalf("non-TTY offer = %d, stderr %q; want 0 and only the pairing-window line", code, stderr)
	}
	url := urlOnly(t, stdout)

	// A TTY and --qr add the QR on stderr, never on stdout.
	for name, args := range map[string][]string{"tty": nil, "qr flag": {"--qr"}} {
		code, out2, errOut := offer(t, dir, name == "tty", args...)
		if code != 0 || out2 != stdout {
			t.Fatalf("%s: stdout = %q (code %d), want the same single URL line", name, out2, code)
		}
		want, err := pairing.EncodeQRFit(url)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(errOut, want.Text()) {
			t.Errorf("%s: stderr lacks the QR for the offer URL:\n%s", name, errOut)
		}
		if !strings.Contains(errOut, "mobile device or the desktop app") {
			t.Errorf("%s: stderr lacks the device wording:\n%s", name, errOut)
		}
	}
}

func TestRelayOfferQRFallsBackToLevelL(t *testing.T) {
	// Grow the host id until the offer URL reaches the 432-byte realistic
	// size (ADR-0031): too big for level M (412 bytes), fine at level L.
	var dir, url string
	for n := 8; n < 200; n++ {
		dir = offerDir(t, n)
		_, stdout, _ := offer(t, dir, false)
		if url = strings.TrimSpace(stdout); len(url) >= 432 {
			break
		}
	}
	if len(url) < 432 || len(url) > 440 {
		t.Fatalf("test setup: offer URL is %d bytes, want ~432", len(url))
	}
	if _, err := pairing.EncodeQR(url, pairing.ECMedium); err == nil {
		t.Fatal("test setup: offer fits at level M, so it would not exercise the fallback")
	}
	code, stdout, stderr := offer(t, dir, false, "--qr")
	if code != 0 || strings.TrimSpace(stdout) != url {
		t.Fatalf("offer = %d, stdout %q", code, stdout)
	}
	want, err := pairing.EncodeQRFit(url)
	if err != nil || want.Level() != pairing.ECLow {
		t.Fatalf("EncodeQRFit level = %v, err %v; want L", want.Level(), err)
	}
	if !strings.Contains(stderr, want.Text()) {
		t.Fatalf("stderr lacks the level-L QR:\n%s", stderr)
	}
}

func TestRelayOfferTooLongPrintsNoteAndExitsZero(t *testing.T) {
	dir := offerDir(t, 600)
	png := filepath.Join(t.TempDir(), "offer.png")
	code, stdout, stderr := offer(t, dir, true, "--png", png)
	if code != 0 {
		t.Fatalf("exit = %d, want 0; stderr %q", code, stderr)
	}
	urlOnly(t, stdout)
	if !strings.Contains(stderr, "too long for a QR code") {
		t.Fatalf("stderr lacks the too-long note:\n%s", stderr)
	}
	if _, err := os.Stat(png); !os.IsNotExist(err) {
		t.Fatalf("an unrenderable offer must not write a PNG (stat err = %v)", err)
	}
}

func TestRelayOfferPNGMode0600AndNoOverwrite(t *testing.T) {
	dir := offerDir(t, 12)
	path := filepath.Join(t.TempDir(), "offer.png")

	code, stdout, stderr := offer(t, dir, false, "--png", path)
	if code != 0 {
		t.Fatalf("--png = %d, stderr %q", code, stderr)
	}
	url := urlOnly(t, stdout)
	if strings.Contains(stderr, "\u2580") || strings.Contains(stderr, "\u2584") || strings.Contains(stderr, "\u2588") {
		t.Errorf("--png without a TTY or --qr must not also draw the terminal QR:\n%s", stderr)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("output is not a PNG: %v", err)
	}
	want, _ := pairing.EncodeQRFit(url)
	if side := (want.Size() + 8) * offerPNGModuleSize; img.Bounds().Dx() != side {
		t.Errorf("PNG width = %d, want %d", img.Bounds().Dx(), side)
	}
	if runtime.GOOS != "windows" {
		if info, _ := os.Stat(path); info.Mode().Perm() != 0o600 {
			t.Errorf("PNG mode = %v, want 0600", info.Mode().Perm())
		}
	}

	// Refuses to overwrite; the file is untouched and the exit is non-zero.
	if err := os.WriteFile(path, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	code, _, stderr = offer(t, dir, false, "--png", path)
	if code == 0 || !strings.Contains(stderr, "--force") {
		t.Fatalf("overwrite without --force = %d, stderr %q; want failure naming --force", code, stderr)
	}
	if got, _ := os.ReadFile(path); string(got) != "keep" {
		t.Fatalf("file was modified without --force: %q", got)
	}
	// --force overwrites and tightens a loose existing file.
	if runtime.GOOS != "windows" {
		if err := os.Chmod(path, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if code, _, stderr = offer(t, dir, false, "--png", path, "--force"); code != 0 {
		t.Fatalf("--force = %d, stderr %q", code, stderr)
	}
	if got, _ := os.ReadFile(path); !bytes.Equal(got, data) {
		t.Fatal("--force did not rewrite the PNG")
	}
	if runtime.GOOS != "windows" {
		if info, _ := os.Stat(path); info.Mode().Perm() != 0o600 {
			t.Errorf("PNG mode after --force = %v, want 0600", info.Mode().Perm())
		}
	}
}

func TestRelayOfferWording(t *testing.T) {
	_, _, stderr := offer(t, offerDir(t, 12), true)
	for _, want := range []string{
		"mobile device or the desktop app",
		"Treat this link like a password",
		"smind relay host rotate",
		"end-to-end encrypted; the relay cannot read your code or messages",
	} {
		if !strings.Contains(stderr, want) {
			t.Errorf("offer output lacks %q:\n%s", want, stderr)
		}
	}
	var help bytes.Buffer
	printRelayUsage(&help)
	flat := strings.Join(strings.Fields(help.String()), " ") // help wraps lines
	for _, want := range []string{"mobile device or the desktop app", "Treat the link like a password", "smind relay host rotate", "end-to-end encrypted; the relay cannot read your code or messages"} {
		if !strings.Contains(flat, want) {
			t.Errorf("relay help lacks %q", want)
		}
	}
	if !strings.Contains(relayLinkWarning, "Treat this link like a password") {
		t.Error("connect's closing message must carry the warning")
	}
}

func TestRelayOfferWithoutConnectionFails(t *testing.T) {
	code, stdout, stderr := offer(t, t.TempDir(), false)
	if code != 1 || stdout != "" || !strings.Contains(stderr, "relay connect") {
		t.Fatalf("offer with no connection = %d %q %q", code, stdout, stderr)
	}
}

func TestRelayOfferRejectsBadFlags(t *testing.T) {
	dir := offerDir(t, 12)
	for _, args := range [][]string{{"extra"}, {"--force"}, {"--nope"}} {
		if code, stdout, _ := offer(t, dir, false, args...); code != 2 || stdout != "" {
			t.Errorf("offer %v = %d %q, want exit 2 and no stdout", args, code, stdout)
		}
	}
}

// The daemon key persists in dir, so two offers from one home are identical.
func TestRelayOfferIsStableAcrossRuns(t *testing.T) {
	dir := offerDir(t, 12)
	_, a, _ := offer(t, dir, false)
	_, b, _ := offer(t, dir, false)
	if a != b {
		t.Fatal("two offers from one home differ")
	}
}

func Test_relay_offer_prints_the_web_link(t *testing.T) {
	dir := offerDir(t, 12)
	_, deepLink, _ := offer(t, dir, false)
	path := filepath.Join(t.TempDir(), "web.png")
	code, stdout, stderr := offer(t, dir, false, "--web", "--qr", "--png", path)
	if code != 0 {
		t.Fatalf("--web = %d, stderr %q", code, stderr)
	}
	link := urlOnly(t, stdout)
	if !strings.HasPrefix(link, "https://app.spacingmind.com/#offer=") {
		t.Fatalf("web link = %q", link)
	}
	got, err := pairing.ParseURL(link)
	if err != nil {
		t.Fatal(err)
	}
	want, err := pairing.ParseURL(strings.TrimSuffix(deepLink, "\n"))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("web offer = %#v, want %#v", got, want)
	}
	qr, err := pairing.EncodeQRFit(link)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stderr, qr.Text()) {
		t.Error("stderr lacks the QR for the web link")
	}
	wantPNG, err := qr.PNG(offerPNGModuleSize, 4)
	if err != nil {
		t.Fatal(err)
	}
	gotPNG, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(gotPNG, wantPNG) {
		t.Error("PNG does not encode the web link")
	}
	if strings.Contains(stderr, "To pair a browser") {
		t.Error("web offer should not include the browser hint")
	}
}

func Test_relay_offer_web_url_flag_sets_the_origin_and_implies_web(t *testing.T) {
	code, stdout, stderr := offer(t, offerDir(t, 12), true, "--web-url", "https://pair.example.org/x/", "--web=false")
	if code != 0 {
		t.Fatalf("--web-url = %d, stderr %q", code, stderr)
	}
	if link := urlOnly(t, stdout); !strings.HasPrefix(link, "https://pair.example.org/x/#offer=") {
		t.Fatalf("custom web link = %q", link)
	}
	if strings.Contains(stderr, "To pair a browser") {
		t.Error("--web-url should imply --web and omit the browser hint")
	}
}

func Test_relay_offer_web_url_is_validated(t *testing.T) {
	dir := offerDir(t, 12)
	for _, base := range []string{
		"http://example.com", "https://example.com/?a=b", "https://example.com/#frag", "/relative/path",
		"", "https:///path", "https://example.com/?", "https://example.com/#", "ftp://localhost/",
		"http://localhost.example.com/", "http://127.0.0.2/",
	} {
		t.Run(base, func(t *testing.T) {
			code, stdout, stderr := offer(t, dir, false, "--web-url", base)
			want := "smind relay offer: --web-url must be an https URL (http only for localhost) without a query or fragment\n"
			if code != 2 || stdout != "" || stderr != want {
				t.Fatalf("--web-url %q = %d, %q, %q; want exit 2 and validation message", base, code, stdout, stderr)
			}
		})
	}
	for _, base := range []string{"http://localhost:5173/", "https://[::1]/", "http://127.0.0.1:5173/", "http://[::1]:5173/"} {
		t.Run(base, func(t *testing.T) {
			code, stdout, stderr := offer(t, dir, false, "--web-url", base)
			if code != 0 {
				t.Fatalf("--web-url %q = %d, stderr %q", base, code, stderr)
			}
			if link := urlOnly(t, stdout); !strings.HasPrefix(link, base+"#offer=") {
				t.Fatalf("link = %q, want base %q", link, base)
			}
		})
	}
}

func Test_relay_offer_default_output_is_unchanged(t *testing.T) {
	dir := offerDir(t, 12)
	code, stdout, stderr := offer(t, dir, false)
	if code != 0 {
		t.Fatalf("default offer = %d, stderr %q", code, stderr)
	}
	link := urlOnly(t, stdout)
	parsed, err := pairing.ParseURL(link)
	if err != nil {
		t.Fatal(err)
	}
	want, err := parsed.URL("")
	if err != nil {
		t.Fatal(err)
	}
	if stdout != want+"\n" || !strings.HasPrefix(link, "https://spacingmind.sh/pair#offer=") {
		t.Fatalf("default stdout changed: %q", stdout)
	}
	const note = "To pair a browser instead of a phone, run `smind relay offer --web`.\n"
	if strings.Contains(stderr, note) {
		t.Error("non-terminal offer without --qr should not include the browser hint")
	}
	for _, tty := range []bool{false, true} {
		args := []string(nil)
		if !tty {
			args = []string{"--qr"}
		}
		code, got, stderr := offer(t, dir, tty, args...)
		if code != 0 || got != stdout || !strings.Contains(stderr, note) {
			t.Fatalf("QR offer (tty=%t) = %d, %q, %q", tty, code, got, stderr)
		}
	}
}

func TestRelayOfferCreatorSharesCLI(t *testing.T) {
	dir := offerDir(t, 12)
	code, stdout, _ := offer(t, dir, false, "--web")
	if code != 0 {
		t.Fatal("CLI failed")
	}
	got, err := relayOfferCreator(dir)(pairing.DefaultWebURL, false)
	if err != nil || got != strings.TrimSpace(stdout) {
		t.Fatal("shared constructor differs from CLI")
	}
}

func Test_relay_offer_create_shares_cli_pairing(t *testing.T) {
	dir := offerDir(t, 12)
	t.Setenv("SMIND_HOME", dir)
	cfg := config.Default()
	srv, _ := fleetTestServer(t, cfg)
	hub := newRelayHub(srv, cfg.Relay)
	cl := dialFleetTest(t, srv)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var got struct {
		URL       string    `json:"url"`
		ExpiresAt time.Time `json:"expires_at"`
		Remaining int       `json:"remaining"`
		Warning   string    `json:"warning"`
	}
	before := time.Now()
	if err := cl.Call(ctx, "relay.offer.create", map[string]any{"web": true}, &got); err != nil {
		t.Fatal(err)
	}
	expected, err := relayOfferCreator(dir)(pairing.DefaultWebURL, false)
	if err != nil || got.URL != expected || got.Warning != pairing.LinkWarning || got.Remaining != 1 {
		t.Fatal("daemon offer differs from shared CLI constructor")
	}
	if got.ExpiresAt.Before(before.Add(9*time.Minute)) || got.ExpiresAt.After(time.Now().Add(10*time.Minute)) {
		t.Fatal("approval window must last ten minutes")
	}
	w, ok := hub.PairingWindow()
	if !ok || w.Remaining != 1 {
		t.Fatal("real hub window not opened")
	}
	code, out, _ := offer(t, dir, false, "--web")
	if code != 0 || strings.TrimSpace(out) != got.URL {
		t.Fatal("RPC/CLI identity or URL drift")
	}
}

func TestRelayOfferRejectsWebCredentialsWithoutEcho(t *testing.T) {
	code, _, stderr := offer(t, offerDir(t, 12), false, "--web-url", "https://user:SECRET-PASSWORD@example.com")
	if code != 2 || strings.Contains(stderr, "SECRET-PASSWORD") {
		t.Fatal("credentials accepted or echoed")
	}
}

func TestRelayOfferDesktop(t *testing.T) {
	dir := offerDir(t, 12)
	cfg, _, err := bridge.LoadConfig(dir)
	if err != nil {
		t.Fatal(err)
	}
	cfg.RelayAddress = "relay.spacingmind.com:443"
	if err := bridge.SaveConfig(dir, cfg); err != nil {
		t.Fatal(err)
	}
	code, out, stderr := offer(t, dir, false, "--desktop")
	if code != 0 {
		t.Fatalf("desktop refused: %s", stderr)
	}
	got, err := pairing.ParseURL(urlOnly(t, out))
	if err != nil || got.NativeAddress != cfg.RelayAddress || got.Method != "grpc" {
		t.Fatal("desktop address changed")
	}
	for _, args := range [][]string{nil, {"--web"}} {
		code, out, stderr = offer(t, dir, false, args...)
		if code != 1 || out != "" || !strings.Contains(stderr, "mobile pairing is not available on the public host yet. The public host is desktop-only for now. Mobile is not supported on it.") {
			t.Fatal("public refusal changed")
		}
	}
	for _, args := range [][]string{{"--desktop", "--web"}, {"--desktop", "--web-url", "https://example.com"}} {
		code, out, _ = offer(t, dir, false, args...)
		if code != 2 || out != "" {
			t.Fatal("conflicting offer target accepted")
		}
	}
}
