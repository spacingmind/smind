// Package tailnet detects local Tailscale addresses without running a command.
package tailnet

import (
	"net"
	"os/exec"
	"strings"
)

var (
	_, v4, _ = net.ParseCIDR("100.64.0.0/10")
	_, v6, _ = net.ParseCIDR("fd7a:115c:a1e0::/48")
)

// Net is the interface scan result. Installed is only a best-effort PATH label.
type Net struct {
	IPv4, IPv6 []net.IP
	Installed  bool
}

// Interface includes addresses so scans can be injected without OS interfaces.
type Interface struct {
	Name  string
	Addrs []net.Addr
}

func addressIP(a net.Addr) net.IP {
	switch a := a.(type) {
	case *net.IPNet:
		return a.IP
	case *net.IPAddr:
		return a.IP
	}
	ip, _, _ := net.ParseCIDR(a.String())
	return ip
}

// Contains reports membership in the sanctioned tailnet address ranges.
func Contains(ip net.IP) bool { return v4.Contains(ip) || v6.Contains(ip) }

// IsTailnetInterface recognizes the interface name or Tailscale's ULA prefix.
func IsTailnetInterface(name string, addrs []net.Addr) bool {
	if strings.HasPrefix(strings.ToLower(name), "tailscale") {
		return true
	}
	for _, a := range addrs {
		if v6.Contains(addressIP(a)) {
			return true
		}
	}
	return false
}

func interfaces() ([]Interface, error) {
	all, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	out := make([]Interface, 0, len(all))
	for _, i := range all {
		addrs, err := i.Addrs()
		if err == nil {
			out = append(out, Interface{Name: i.Name, Addrs: addrs})
		}
	}
	return out, nil
}

// Detect defaults nil seams to the OS interface scan and exec.LookPath. The
// path probe is never executed and its returned string is never an address.
func Detect(scan func() ([]Interface, error), cliPath func(string) (string, error)) Net {
	if scan == nil {
		scan = interfaces
	}
	if cliPath == nil {
		cliPath = exec.LookPath
	}
	_, err := cliPath("tailscale")
	result := Net{Installed: err == nil}
	all, _ := scan()
	for _, i := range all {
		if !IsTailnetInterface(i.Name, i.Addrs) {
			continue
		}
		for _, a := range i.Addrs {
			ip := addressIP(a)
			if v4.Contains(ip) {
				result.IPv4 = append(result.IPv4, append(net.IP(nil), ip.To4()...))
			}
			if v6.Contains(ip) {
				result.IPv6 = append(result.IPv6, append(net.IP(nil), ip...))
			}
		}
	}
	return result
}
