package main

import (
	"strings"
	"testing"

	"github.com/spacingmind/smind/internal/relay/bridge"
)

func TestRelayOfferOfficialHostDoesNotEmit444(t *testing.T) {
	dir := t.TempDir()
	if err := bridge.SaveConfig(dir, bridge.Config{
		RelayAddress: "relay.spacingmind.com:443",
		WorkspaceID:  "phone",
		SecretHex:    connectSecret,
		Fingerprint:  strings.Repeat("cd", 32),
	}); err != nil {
		t.Fatal(err)
	}
	code, stdout, stderr := offer(t, dir, false)
	if code != 1 || stdout != "" {
		t.Fatalf("code %d stdout %q stderr %q", code, stdout, stderr)
	}
	if !strings.Contains(stderr, "mobile pairing is not available on the public host yet") || !strings.Contains(stderr, "desktop-only") || !strings.Contains(stderr, "Mobile is not supported") {
		t.Fatalf("stderr %q", stderr)
	}
	if strings.Contains(stdout, ":444") || strings.Contains(stderr, ":444") || strings.Contains(stderr, "Pairing window") {
		t.Fatalf("emitted a mobile address or window: stdout %q stderr %q", stdout, stderr)
	}
}

func TestRelayOfferPort443DoesNotEmit444(t *testing.T) {
	dir := t.TempDir()
	if err := bridge.SaveConfig(dir, bridge.Config{
		RelayAddress: "relay.example.test:443",
		WorkspaceID:  "homelab",
		SecretHex:    connectSecret,
		Fingerprint:  strings.Repeat("cd", 32),
	}); err != nil {
		t.Fatal(err)
	}
	code, stdout, stderr := offer(t, dir, false)
	if code != 1 || stdout != "" {
		t.Fatalf("code %d stdout %q stderr %q", code, stdout, stderr)
	}
	if !strings.Contains(stderr, "refusing to invent a mobile address for a relay on port 443") {
		t.Fatalf("stderr %q", stderr)
	}
	if strings.Contains(stderr, ":444") || strings.Contains(stdout, ":444") {
		t.Fatalf("invented :444: stdout %q stderr %q", stdout, stderr)
	}
}
