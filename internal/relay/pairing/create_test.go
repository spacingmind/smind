package pairing

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"testing"
)

func TestValidateWebURL(t *testing.T) {
	for _, raw := range []string{DefaultWebURL, "https://self.example/path", "http://localhost:5173/", "http://127.0.0.1/", "http://[::1]/"} {
		if err := ValidateWebURL(raw); err != nil {
			t.Errorf("valid URL refused: %v", err)
		}
	}
	for _, raw := range []string{"", "http://example.com", "http://127.0.0.2/", "https://user:secret@example.com", "https://example.com?", "https://example.com?q=secret", "https://example.com#", "https://example.com#secret", "://secret"} {
		if err := ValidateWebURL(raw); err == nil {
			t.Error("unsafe URL accepted")
		}
	}
}

func TestCreateURL_DesktopOfferOnPublicHostCarriesNativeAddress(t *testing.T) {
	for _, address := range []string{"relay.spacingmind.com:443", "custom.example:443", "relay.example:7400", "[::1]:443"} {
		t.Run(address, func(t *testing.T) {
			c := Connection{DaemonID: "daemon", PublicKey: bytes.Repeat([]byte{1}, 32), RelayAddress: address, SecretHex: strings.Repeat("ab", 32), Fingerprint: strings.Repeat("cd", 32), WorkspaceID: "host"}
			raw, err := CreateURL(c, "", true)
			if err != nil {
				t.Fatal(err)
			}
			got, err := ParseURL(raw)
			if err != nil {
				t.Fatal(err)
			}
			if got.NativeAddress != address || got.Method != "grpc" || got.RelayFingerprint != c.Fingerprint || got.WorkspaceID != c.WorkspaceID {
				t.Fatal("desktop transport or trust changed")
			}
			u, _ := url.Parse(raw)
			data, _ := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(u.Fragment, "offer="))
			var wire map[string]any
			if err := json.Unmarshal(data, &wire); err != nil {
				t.Fatal(err)
			}
			if wire["v"] != float64(1) || wire["native"] != address || wire["method"] != "grpc" {
				t.Fatal("wrong wire transport")
			}
		})
	}
}

func TestCreateURL_MobileOfferOnPublicHostRefused(t *testing.T) {
	c := Connection{DaemonID: "daemon", PublicKey: bytes.Repeat([]byte{1}, 32), RelayAddress: "relay.spacingmind.com:443", SecretHex: strings.Repeat("ab", 32)}
	for _, base := range []string{"", DefaultWebURL} {
		if raw, err := CreateURL(c, base); !errors.Is(err, ErrPublicRelayMobile) || raw != "" {
			t.Fatal("public mobile/browser offer must refuse")
		}
	}
	c.RelayAddress = "relay.example:7400"
	raw, err := CreateURL(c, DefaultWebURL)
	if err != nil {
		t.Fatal(err)
	}
	got, err := ParseURL(raw)
	if err != nil || got.Relay != "https://relay.example:7401" || got.NativeAddress != "" || got.Method != "" {
		t.Fatal("legacy mobile offer changed")
	}
}

func TestCreateURL_DesktopRejectsSocketConnection(t *testing.T) {
	c := Connection{DaemonID: "daemon", PublicKey: bytes.Repeat([]byte{1}, 32), RelayAddress: "relay.example:7401", RelayMethod: "socket", SecretHex: strings.Repeat("ab", 32)}
	raw, err := CreateURL(c, "", true)
	if err == nil || raw != "" {
		t.Fatal("socket address advertised as native gRPC")
	}
}

func TestOfferRejectsInvalidNativeTransport(t *testing.T) {
	for _, tc := range []struct{ address, method string }{
		{"relay.example:443", "socket"}, {"relay.example:443", ""}, {"", "grpc"},
		{"https://relay.example:443", "grpc"}, {"relay.example", "grpc"},
		{"relay.example:0", "grpc"}, {"relay.example:65536", "grpc"},
		{"user:SECRET@relay.example:443", "grpc"}, {"relay.example:443/path", "grpc"},
		{"relay.example:443?SECRET", "grpc"},
	} {
		o := Offer{DaemonID: "daemon", PublicKey: bytes.Repeat([]byte{1}, 32), Relay: "https://relay.example:7401", NativeAddress: tc.address, Method: tc.method}
		_, err := o.EncodePayload()
		if err == nil || strings.Contains(err.Error(), "SECRET") {
			t.Fatal("invalid native transport accepted or echoed")
		}
	}
}

func TestCreateURL_MobileOfferOnSocketConnectionKeepsPort(t *testing.T) {
	c := Connection{DaemonID: "daemon", PublicKey: bytes.Repeat([]byte{1}, 32), RelayAddress: "127.0.0.1:7401", RelayMethod: "socket", SecretHex: strings.Repeat("ab", 32), WorkspaceID: "homelab"}
	for _, base := range []string{"", DefaultWebURL} {
		raw, err := CreateURL(c, base)
		if err != nil {
			t.Fatal(err)
		}
		got, err := ParseURL(raw)
		if err != nil {
			t.Fatal(err)
		}
		if got.Relay != "https://127.0.0.1:7401" || got.NativeAddress != "" || got.Method != "" {
			t.Fatalf("socket offer relay = %q, want the saved WebSocket address unchanged", got.Relay)
		}
	}
}

func TestCreateURL_MobileOfferOnPublicSocketConnectionRefused(t *testing.T) {
	c := Connection{DaemonID: "daemon", PublicKey: bytes.Repeat([]byte{1}, 32), RelayAddress: "relay.spacingmind.com:443", RelayMethod: "socket", SecretHex: strings.Repeat("ab", 32)}
	for _, base := range []string{"", DefaultWebURL} {
		if raw, err := CreateURL(c, base); !errors.Is(err, ErrPublicRelayMobile) || raw != "" {
			t.Fatal("public mobile/browser offer must refuse on a socket connection too")
		}
	}
}
