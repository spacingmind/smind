package tailnet

import (
	"errors"
	"net"
	"testing"
)

func scan(name string, ips ...string) func() ([]Interface, error) {
	return func() ([]Interface, error) {
		i := Interface{Name: name}
		for _, s := range ips {
			i.Addrs = append(i.Addrs, &net.IPAddr{IP: net.ParseIP(s)})
		}
		return []Interface{i}, nil
	}
}
func absent(string) (string, error) { return "", errors.New("missing") }
func TestTailnetDetect_InterfaceNameAndRanges(t *testing.T) {
	n := Detect(scan("TailScale0", "100.64.1.2", "100.127.255.255", "100.128.0.1", "192.168.1.1", "fd7a:115c:a1e0::1", "::1"), absent)
	if len(n.IPv4) != 2 || len(n.IPv6) != 1 {
		t.Fatalf("%+v", n)
	}
}
func TestTailnetDetect_ULAPrefix(t *testing.T) {
	n := Detect(scan("utun7", "fd7a:115c:a1e0::1", "100.64.1.2"), absent)
	if len(n.IPv4) != 1 || len(n.IPv6) != 1 {
		t.Fatalf("%+v", n)
	}
}
func TestTailnetDetect_IgnoresOtherInterfaces(t *testing.T) {
	n := Detect(scan("eth0", "100.64.1.2", "fd7a:115c:a1e1::1"), absent)
	if len(n.IPv4)+len(n.IPv6) != 0 {
		t.Fatalf("%+v", n)
	}
}
func TestTailnetDetect_CLIAnswerIgnored(t *testing.T) {
	n := Detect(scan("tailscale0", "100.64.1.2"), func(string) (string, error) { return "100.64.99.99", nil })
	if len(n.IPv4) != 1 || n.IPv4[0].String() != "100.64.1.2" {
		t.Fatalf("%+v", n)
	}
}
func TestTailnetDetect_InstalledLabel(t *testing.T) {
	for _, installed := range []bool{false, true} {
		probe := absent
		if installed {
			probe = func(string) (string, error) { return "/fake/tailscale", nil }
		}
		n := Detect(scan("tailscale0", "100.64.1.2"), probe)
		if n.Installed != installed || len(n.IPv4) != 1 {
			t.Fatalf("%+v", n)
		}
	}
}
