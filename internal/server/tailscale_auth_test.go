package server

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/spacingmind/smind/internal/config"
)

func tailnetRequest(t *testing.T, m *TailscaleManager) *http.Request {
	t.Helper()
	local, err := net.ResolveTCPAddr("tcp", m.OpenAddress())
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("GET", "http://100.64.1.2/api/token", nil)
	r.RemoteAddr = "100.64.2.3:12345"
	return r.WithContext(context.WithValue(r.Context(), http.LocalAddrContextKey, local))
}
func TestAPITokenServedThroughTailnetListenerWithoutPassword(t *testing.T) {
	s := newTestServer(t, daemonToken)
	m, _ := newTailnetTestManager(t)
	enableTailnet(t, m)
	s.SetTailscaleManager(m)
	r := tailnetRequest(t, m)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, r)
	if rec.Code != 200 || decode(t, rec)["token"] != daemonToken {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	r.URL.Path = "/ws"
	r.URL.RawQuery = "token=" + daemonToken
	if !s.authorizeWS(r) {
		t.Fatal("tailnet token cannot open WebSocket")
	}
	for _, header := range []string{"Forwarded", "X-Forwarded-For", "Via"} {
		r := tailnetRequest(t, m)
		r.Header.Set(header, "proxy")
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, r)
		if rec.Code != 403 {
			t.Fatalf("%s: %d", header, rec.Code)
		}
	}
	r = tailnetRequest(t, m)
	r.Header.Set("Origin", "http://foreign.example")
	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, r)
	if rec.Code != 403 {
		t.Fatal("foreign origin accepted")
	}
	s.ArmPassword(passwordHash(t))
	r = tailnetRequest(t, m)
	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, r)
	if rec.Code != 403 {
		t.Fatal("password bypass")
	}
}
func TestAPITokenRefusedForNonTailnetRemote(t *testing.T) {
	s := newTestServer(t, daemonToken)
	m, _ := newTailnetTestManager(t)
	enableTailnet(t, m)
	s.SetTailscaleManager(m)
	r := tailnetRequest(t, m)
	r.RemoteAddr = "192.168.1.50:12345"
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, r)
	if rec.Code != 403 {
		t.Fatalf("%d", rec.Code)
	}
}
func TestAPITokenRefusedWhenTailscaleDisabled(t *testing.T) {
	s := newTestServer(t, daemonToken)
	m, _ := newTailnetTestManager(t)
	enableTailnet(t, m)
	s.SetTailscaleManager(m)
	r := tailnetRequest(t, m)
	if _, err := m.SetEnabled(false, true); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, r)
	if rec.Code != 403 {
		t.Fatalf("%d", rec.Code)
	}
}
func TestServerArmPasswordEnablesLogin(t *testing.T) {
	s := newTestServer(t, daemonToken)
	s.ArmPassword(passwordHash(t))
	rec := login(s.Handler(), remoteReq("POST", "/api/login", nil), testPassword)
	if rec.Code != 200 || decode(t, rec)["token"] == nil {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, remoteReq("GET", "/healthz", nil))
	if decode(t, rec)["authRequired"] != true {
		t.Fatal("health did not arm")
	}
}
func TestTailscaleEnabledDoesNotRelaxListenRefusal(t *testing.T) {
	sc := config.Default().Server
	sc.Tailscale.Enabled = true
	sc.Listen = "192.168.1.10:4648"
	if _, err := newDirectAuth(sc, daemonToken); err == nil {
		t.Fatal("LAN listen accepted without password")
	}
}

// The LocalAddr clause: a tailnet-range peer that did NOT arrive through the open tailnet listener (main listener,
// loopback or LAN local address) never gets the token.
func TestAPITokenRefusedWhenLocalAddrIsNotTheTailnetListener(t *testing.T) {
	s := newTestServer(t, daemonToken)
	m, _ := newTailnetTestManager(t)
	enableTailnet(t, m)
	s.SetTailscaleManager(m)
	for _, local := range []string{"127.0.0.1:4648", "192.168.1.10:4648", "100.64.9.9:4648"} {
		la, err := net.ResolveTCPAddr("tcp", local)
		if err != nil {
			t.Fatal(err)
		}
		r := tailnetRequest(t, m)
		r = r.WithContext(context.WithValue(r.Context(), http.LocalAddrContextKey, la))
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, r)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("local %s: %d %s", local, rec.Code, rec.Body)
		}
	}
}
