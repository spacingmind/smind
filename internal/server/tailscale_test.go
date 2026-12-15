package server

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/tailnet"
	"github.com/spacingmind/smind/internal/testutil"
)

// Fake detection uses distinct loopback addresses: no real tailnet or fixed
// port is needed, and the manager still has to bind exactly the detected IP.
func newTailnetTestManager(t *testing.T) (*TailscaleManager, *http.Server) {
	t.Helper()
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, "tailnet") }), ReadHeaderTimeout: time.Second}
	m := NewTailscaleManager(TailscaleOptions{Serve: srv.Serve, Host: "127.0.0.2", Port: 0, ListenersDir: t.TempDir(), Detect: func() tailnet.Net { return tailnet.Net{IPv4: []net.IP{net.ParseIP("127.0.0.1")}, Installed: true} }})
	t.Cleanup(func() { m.Close(); _ = srv.Close() })
	return m, srv
}
func enableTailnet(t *testing.T, m *TailscaleManager) string {
	t.Helper()
	if confirmation, err := m.SetEnabled(true, false); err != nil || confirmation {
		t.Fatalf("enable: %v %v", confirmation, err)
	}
	return m.OpenAddress()
}
func waitTailnet(t *testing.T, check func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if check() {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("tailnet did not reach expected state")
}
func TestTailscaleListenerOpensDetectedAddress(t *testing.T) {
	m, _ := newTailnetTestManager(t)
	addr := enableTailnet(t, m)
	m.mu.Lock()
	bound := m.ln.Addr().(*net.TCPAddr)
	m.mu.Unlock()
	if !bound.IP.Equal(net.ParseIP("127.0.0.1")) || bound.Port == 0 {
		t.Fatalf("bound %v", bound)
	}
	client := &http.Client{Timeout: time.Second, Transport: &http.Transport{DisableKeepAlives: true}}
	resp, err := client.Get("http://" + addr)
	if err != nil {
		t.Fatal(err)
	}
	b, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if err != nil || string(b) != "tailnet" {
		t.Fatalf("%s %v", b, err)
	}
	entries, err := os.ReadDir(m.opts.ListenersDir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("registration %v %v", entries, err)
	}
}
func TestTailscaleDisableClosesListener(t *testing.T) {
	m, _ := newTailnetTestManager(t)
	addr := enableTailnet(t, m)
	for range 2 {
		if _, err := m.SetEnabled(false, true); err != nil {
			t.Fatal(err)
		}
	}
	if c, err := net.DialTimeout("tcp", addr, time.Second); err == nil {
		_ = c.Close()
		t.Fatal("listener still open")
	}
	entries, err := os.ReadDir(m.opts.ListenersDir)
	if err != nil || len(entries) != 0 {
		t.Fatalf("registration %v %v", entries, err)
	}
}
func TestTailscaleDisableRequiresConfirmation(t *testing.T) {
	m, _ := newTailnetTestManager(t)
	addr := enableTailnet(t, m)
	c, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	waitTailnet(t, func() bool { return m.Status().Connections == 1 })
	if confirm, err := m.SetEnabled(false, false); err != nil || !confirm {
		t.Fatalf("%v %v", confirm, err)
	}
	if m.OpenAddress() != addr || !m.Status().Enabled {
		t.Fatal("confirmation changed listener")
	}
	if _, err := m.SetEnabled(false, true); err != nil {
		t.Fatal(err)
	}
	_ = c.SetReadDeadline(time.Now().Add(time.Second))
	if _, err := c.Read(make([]byte, 1)); err == nil {
		t.Fatal("connection survived disable")
	}
	if m.Status().Connections != 0 {
		t.Fatal("connections survived disable")
	}
}
func TestTailscaleWaitingWhenAddressDisappears(t *testing.T) {
	m, _ := newTailnetTestManager(t)
	enableTailnet(t, m)
	m.mu.Lock()
	m.opts.Detect = func() tailnet.Net { return tailnet.Net{Installed: true} }
	m.reconcileLocked()
	m.mu.Unlock()
	if s := m.Status(); s.State != "waiting" || s.Address != nil || !s.Enabled {
		t.Fatalf("%+v", s)
	}
}
func TestTailscaleRebindsOnAddressChange(t *testing.T) {
	testutil.Integration(t)
	var nextNet tailnet.Net
	var wantIP string
	if ln, err := net.Listen("tcp", "[::1]:0"); err == nil {
		_ = ln.Close()
		nextNet = tailnet.Net{IPv6: []net.IP{net.ParseIP("::1")}, Installed: true}
		wantIP = "::1"
	} else if ln, err := net.Listen("tcp", "127.0.0.2:0"); err == nil {
		_ = ln.Close()
		nextNet = tailnet.Net{IPv4: []net.IP{net.ParseIP("127.0.0.2")}, Installed: true}
		wantIP = "127.0.0.2"
	} else {
		t.Skip("host supports neither IPv6 loopback (::1) nor secondary IPv4 loopback (127.0.0.2)")
	}

	m, _ := newTailnetTestManager(t)
	old := enableTailnet(t, m)
	m.mu.Lock()
	m.opts.Detect = func() tailnet.Net { return nextNet }
	m.reconcileLocked()
	m.mu.Unlock()
	s := m.Status()
	if s.State != "on" || s.IP == nil || *s.IP != wantIP || m.OpenAddress() == old {
		t.Fatalf("%+v", s)
	}
	if c, err := net.DialTimeout("tcp", old, time.Second); err == nil {
		_ = c.Close()
		t.Fatal("old listener remains")
	}
}
func TestTailscaleCoveredByMainListenerRefuses(t *testing.T) {
	for _, host := range []string{"", net.IPv4zero.String(), net.IPv6unspecified.String()} {
		m, _ := newTailnetTestManager(t)
		m.opts.Host = host
		for _, enabled := range []bool{false, true} {
			if _, err := m.SetEnabled(enabled, true); !errors.Is(err, ErrTailscaleMain) {
				t.Fatalf("%q: %v", host, err)
			}
		}
		s := m.Status()
		if s.State != "on" || s.Locked == nil || *s.Locked != "main" || m.OpenAddress() != "" {
			t.Fatalf("%+v", s)
		}
	}
}
func TestTailscaleStartupAndShutdown(t *testing.T) {
	m, _ := newTailnetTestManager(t)
	m.opts.Enabled = func() bool { return true }
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	m.Start(ctx)
	if m.Status().State != "on" {
		t.Fatal(m.Status())
	}
	cancel()
	waitTailnet(t, func() bool { return m.OpenAddress() == "" })
	if _, err := m.SetEnabled(true, false); !errors.Is(err, ErrTailscaleStopped) {
		t.Fatal(err)
	}
}

// The manual pre-feature setup: server.listen is already the tailnet IP:port. Nothing to add and nothing to retry.
func TestTailscaleMainListenerOnTailnetIPOpensNothing(t *testing.T) {
	m, _ := newTailnetTestManager(t)
	m.opts.Host = "127.0.0.1" // the fake detector's address
	if _, err := m.SetEnabled(true, false); !errors.Is(err, ErrTailscaleMain) {
		t.Fatalf("want ErrTailscaleMain, got %v", err)
	}
	if m.OpenAddress() != "" {
		t.Fatalf("opened a second listener on the main listener's address: %s", m.OpenAddress())
	}
}
