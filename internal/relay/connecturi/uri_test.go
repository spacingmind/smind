package connecturi

import (
	"errors"
	"strings"
	"testing"
)

func TestParseOfficialOmitsPortAndMethod(t *testing.T) {
	secret := strings.Repeat("ab", 32)
	link, err := Parse("relay://relay.spacingmind.com/phone?secret=" + secret)
	if err != nil {
		t.Fatal(err)
	}
	if link.Address != "relay.spacingmind.com:443" || link.HostID != "phone" || link.SecretHex != secret || link.Method != MethodGRPC || link.Fingerprint != "" {
		t.Fatalf("%+v", link)
	}
}

func TestParseSocketKeepsPort(t *testing.T) {
	secret := strings.Repeat("ab", 32)
	link, err := Parse("relay://127.0.0.1:7401/homelab?secret=" + secret + "&method=socket")
	if err != nil {
		t.Fatal(err)
	}
	if link.Address != "127.0.0.1:7401" || link.Method != MethodSocket {
		t.Fatalf("%+v", link)
	}
	if strings.Contains(link.Address, ":7402") || strings.Contains(link.Address, ":444") {
		t.Fatalf("derived port %s", link.Address)
	}
}

func TestParseRejectsUnknownMethodAndMissingSecret(t *testing.T) {
	secret := strings.Repeat("ab", 32)
	if _, err := Parse("relay://127.0.0.1:7400/homelab?secret=" + secret + "&method=nope"); !errors.Is(err, ErrBadMethod) {
		t.Fatalf("unknown method: %v", err)
	}
	if _, err := Parse("relay://127.0.0.1:7400/homelab?method=socket"); !errors.Is(err, ErrNoSecret) {
		t.Fatalf("missing secret: %v", err)
	}
	if _, err := Parse("relay://relay.spacingmind.com/phone"); !errors.Is(err, ErrNoSecret) {
		t.Fatalf("missing secret: %v", err)
	}
	if _, err := Parse("https://relay.spacingmind.com/phone?secret=" + secret); !errors.Is(err, ErrBadLink) {
		t.Fatalf("https: %v", err)
	}
}

func TestDialUntrustedDoesNotCallFingerprint(t *testing.T) {
	secret := strings.Repeat("ab", 32)
	p := &stubProbe{verifyErr: errNotVerified}
	_, err := Dial("relay://127.0.0.1:7400/homelab?secret="+secret, "", p, errNotVerified)
	if !errors.Is(err, ErrUntrusted) || p.fpN != 0 {
		t.Fatalf("err %v fingerprint calls %d", err, p.fpN)
	}
}

type stubProbe struct {
	verifyErr error
	fpN       int
}

func (p *stubProbe) Verify(string) error { return p.verifyErr }
func (p *stubProbe) Fingerprint(string) (string, error) {
	p.fpN++
	return strings.Repeat("cd", 32), nil
}

var errNotVerified = errors.New("certificate not verified")
