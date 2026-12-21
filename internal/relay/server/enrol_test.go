package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/peer"
	"google.golang.org/grpc/status"

	"github.com/spacingmind/smind/internal/relay/admission"
	relaypb "github.com/spacingmind/smind/internal/relay/relaypb"
	"github.com/spacingmind/smind/internal/testutil"
)

func ctxWithPeer(ip string, mdPairs ...string) context.Context {
	ctx := peer.NewContext(context.Background(), &peer.Peer{
		Addr: &net.TCPAddr{IP: net.ParseIP(ip), Port: 54321},
	})
	if len(mdPairs) > 0 {
		ctx = metadata.NewIncomingContext(ctx, metadata.Pairs(mdPairs...))
	}
	return ctx
}

func admitHostDirect(t *testing.T, srv *Server, ctx context.Context, hostID string, secret []byte) ([]byte, error) {
	t.Helper()
	nonce := make([]byte, admission.NonceSize)
	_, _ = rand.Read(nonce)
	chal, err := srv.AdmitChallenge(ctx, &relaypb.AdmitChallengeRequest{
		ProtocolVersion: admission.ProtocolVersion,
		WorkspaceId:     hostID,
		ClientNonce:     nonce,
		DaemonKeyId:     "daemon-unit",
	})
	if err != nil {
		return nil, err
	}
	req := &relaypb.AdmitRequest{
		ProtocolVersion: admission.ProtocolVersion,
		WorkspaceId:     hostID,
		ClientNonce:     nonce,
		DaemonKeyId:     "daemon-unit",
		ServerNonce:     chal.GetServerNonce(),
	}
	req.Hmac = admission.ComputeProof(secret, req)
	resp, err := srv.Admit(ctx, req)
	if err != nil {
		return nil, err
	}
	return resp.GetAdmissionId(), nil
}

func TestOpenEnrolmentOffByDefault(t *testing.T) {
	v := admission.NewVerifier()
	srv := New(v, 0)
	resp, err := srv.Enrol(ctxWithPeer("203.0.113.1"), &relaypb.EnrolRequest{ProtocolVersion: 1})
	if status.Code(err) != codes.PermissionDenied {
		t.Fatalf("Enrol when disabled = (%v, %v), want PermissionDenied", resp, err)
	}
	if srv.HostCount() != 0 {
		t.Fatalf("HostCount = %d, want 0", srv.HostCount())
	}
}

func TestEnrolReturnsServerGeneratedIDAndSecretOnce(t *testing.T) {
	dir := t.TempDir()
	hosts, err := newLiveHostStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	v := admission.NewVerifier()
	srv := New(v, 0, WithOpenEnrolment(true), withHostStore(hosts))

	ctx := ctxWithPeer("203.0.113.2")
	resp, err := srv.Enrol(ctx, &relaypb.EnrolRequest{ProtocolVersion: 1})
	if err != nil {
		t.Fatalf("Enrol: %v", err)
	}
	hostID := resp.GetHostId()
	secret := resp.GetSecret()

	// Format: "h_" + 26 lowercase base32 chars.
	if !regexp.MustCompile(`^h_[a-z2-7]{26}$`).MatchString(hostID) {
		t.Fatalf("host_id = %q, want ^h_[a-z2-7]{26}$", hostID)
	}
	if len(secret) != 32 {
		t.Fatalf("secret length = %d, want 32", len(secret))
	}

	// Only StoredKey = SHA-256(secret) is persisted; raw secret never on disk.
	rawJSON, err := os.ReadFile(filepath.Join(dir, "workspaces.json"))
	if err != nil {
		t.Fatalf("read workspaces.json: %v", err)
	}
	if bytes.Contains(rawJSON, secret) ||
		strings.Contains(strings.ToLower(string(rawJSON)), hex.EncodeToString(secret)) ||
		strings.Contains(string(rawJSON), base64.StdEncoding.EncodeToString(secret)) {
		t.Fatal("raw secret leaked into persisted workspaces.json")
	}
	wantStoredKeyB64 := base64.StdEncoding.EncodeToString(admission.HashSecret(secret))
	if !strings.Contains(string(rawJSON), wantStoredKeyB64) {
		t.Fatalf("workspaces.json missing StoredKey hash for %s", hostID)
	}

	// Newly enrolled host can immediately complete SCRAM-style admission.
	if _, err := admitHostDirect(t, srv, ctx, hostID, secret); err != nil {
		t.Fatalf("admit newly enrolled host: %v", err)
	}
}

func TestEnrolSecretNeverLoggedOrCached(t *testing.T) {
	testutil.Integration(t)

	var (
		mu   sync.Mutex
		logs bytes.Buffer
	)
	var captured *Server
	addr, tlsCfg, stop := startMuxTestRelay(t, t.TempDir(), Config{
		OpenEnrolment: true,
		OnServer: func(s *Server) {
			captured = s
			s.logf = func(format string, args ...any) {
				mu.Lock()
				defer mu.Unlock()
				fmt.Fprintf(&logs, format+"\n", args...)
			}
		},
	})
	defer stop()
	_ = captured

	conn, err := grpc.NewClient("passthrough:///"+addr, grpc.WithTransportCredentials(credentials.NewTLS(tlsCfg)))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	rc := relaypb.NewRelayClient(conn)

	var headers metadata.MD
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	resp, err := rc.Enrol(ctx, &relaypb.EnrolRequest{ProtocolVersion: 1}, grpc.Header(&headers))
	if err != nil {
		t.Fatalf("Enrol: %v", err)
	}
	cc := headers.Get("cache-control")
	if len(cc) == 0 || cc[0] != "no-store" {
		t.Fatalf("Enrol response cache-control header = %v, want [no-store]", cc)
	}

	mu.Lock()
	logText := logs.String()
	mu.Unlock()
	secret := resp.GetSecret()
	for _, needle := range []string{
		string(secret),
		hex.EncodeToString(secret),
		base64.StdEncoding.EncodeToString(secret),
		base64.RawURLEncoding.EncodeToString(secret),
	} {
		if strings.Contains(strings.ToLower(logText), strings.ToLower(needle)) {
			t.Fatalf("raw secret appeared in logs: %q", logText)
		}
	}
}

func TestEnrolPerIPHourlyLimit(t *testing.T) {
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	v := admission.NewVerifier()
	srv := New(v, 0, WithOpenEnrolment(true), WithClock(func() time.Time { return now }))

	ctx := ctxWithPeer("203.0.113.10")
	for i := 0; i < DefaultEnrolPerIPHour; i++ {
		if _, err := srv.Enrol(ctx, &relaypb.EnrolRequest{}); err != nil {
			t.Fatalf("enrol #%d failed: %v", i+1, err)
		}
		now = now.Add(time.Minute)
	}

	// 6th within the hour must fail with ResourceExhausted + retry hint.
	_, err := srv.Enrol(ctx, &relaypb.EnrolRequest{})
	if status.Code(err) != codes.ResourceExhausted || !strings.Contains(err.Error(), "retry after") {
		t.Fatalf("6th enrol = %v, want ResourceExhausted with retry hint", err)
	}

	// Different IP is unaffected.
	if _, err := srv.Enrol(ctxWithPeer("203.0.113.99"), &relaypb.EnrolRequest{}); err != nil {
		t.Fatalf("other IP enrol failed: %v", err)
	}

	// Advance past 1 hour from the first enrolment -> allowed again.
	now = now.Add(time.Hour)
	if _, err := srv.Enrol(ctx, &relaypb.EnrolRequest{}); err != nil {
		t.Fatalf("enrol after hourly window reset failed: %v", err)
	}
}

func TestEnrolPerIPDailyLimit(t *testing.T) {
	now := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	v := admission.NewVerifier()
	srv := New(v, 0, WithOpenEnrolment(true), WithClock(func() time.Time { return now }))

	ctx := ctxWithPeer("203.0.113.11")
	// 4 hours * 5/hour = 20 enrolments (the daily cap).
	for hour := 0; hour < 4; hour++ {
		for i := 0; i < DefaultEnrolPerIPHour; i++ {
			if _, err := srv.Enrol(ctx, &relaypb.EnrolRequest{}); err != nil {
				t.Fatalf("hour %d enrol %d failed: %v", hour, i, err)
			}
		}
		now = now.Add(time.Hour + time.Second)
	}

	// 21st within 24h must fail even though the hourly window is fresh.
	_, err := srv.Enrol(ctx, &relaypb.EnrolRequest{})
	if status.Code(err) != codes.ResourceExhausted || !strings.Contains(err.Error(), "retry after") {
		t.Fatalf("21st enrol = %v, want ResourceExhausted with retry hint", err)
	}

	// Advance past 24h from the first batch -> allowed again.
	now = now.Add(21 * time.Hour)
	if _, err := srv.Enrol(ctx, &relaypb.EnrolRequest{}); err != nil {
		t.Fatalf("enrol after daily window reset failed: %v", err)
	}
}

func TestConcurrentAttemptsPerIPCapped(t *testing.T) {
	entered := make(chan struct{}, DefaultMaxConcurrentAttemptsPerIP)
	release := make(chan struct{})
	var hold atomic.Bool
	hold.Store(true)

	v := admission.NewVerifier()
	srv := New(v, 0,
		WithOpenEnrolment(true),
		WithEnrolLimits(100, 100, DefaultMaxConcurrentAttemptsPerIP),
		WithOnEnrolAttempt(func(ctx context.Context) {
			if hold.Load() {
				entered <- struct{}{}
				<-release
			}
		}),
	)

	sameIP := ctxWithPeer("203.0.113.20")
	var wg sync.WaitGroup
	errs := make([]error, DefaultMaxConcurrentAttemptsPerIP)
	for i := 0; i < DefaultMaxConcurrentAttemptsPerIP; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			_, errs[idx] = srv.Enrol(sameIP, &relaypb.EnrolRequest{})
		}(i)
	}
	for i := 0; i < DefaultMaxConcurrentAttemptsPerIP; i++ {
		<-entered
	}

	// 9th concurrent attempt from the same IP fails immediately with ResourceExhausted.
	_, err := srv.Enrol(sameIP, &relaypb.EnrolRequest{})
	if status.Code(err) != codes.ResourceExhausted || !strings.Contains(err.Error(), "retry after") {
		t.Fatalf("9th concurrent enrol = %v, want ResourceExhausted with retry hint", err)
	}

	// Another IP is NOT blocked by 203.0.113.20's concurrent attempts.
	hold.Store(false)
	if _, err := srv.Enrol(ctxWithPeer("203.0.113.21"), &relaypb.EnrolRequest{}); err != nil {
		t.Fatalf("other IP enrol while first IP saturated: %v", err)
	}

	close(release)
	wg.Wait()
	for i, e := range errs {
		if e != nil {
			t.Fatalf("in-flight enrol #%d failed: %v", i, e)
		}
	}

	// Once in-flight attempts finish, the first IP can enrol again.
	if _, err := srv.Enrol(sameIP, &relaypb.EnrolRequest{}); err != nil {
		t.Fatalf("enrol after release failed: %v", err)
	}
}

func TestEnrolGlobalCap(t *testing.T) {
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	v := admission.NewVerifier()
	srv := New(v, 0,
		WithOpenEnrolment(true),
		WithMaxHosts(3),
		WithClock(func() time.Time { return now }),
	)

	for i := 1; i <= 3; i++ {
		if _, err := srv.Enrol(ctxWithPeer(fmt.Sprintf("203.0.113.%d", i)), &relaypb.EnrolRequest{}); err != nil {
			t.Fatalf("enrol #%d failed: %v", i, err)
		}
	}
	if _, err := srv.Enrol(ctxWithPeer("203.0.113.4"), &relaypb.EnrolRequest{}); status.Code(err) != codes.ResourceExhausted {
		t.Fatalf("4th host over cap = %v, want ResourceExhausted", err)
	}

	// After 24h, unused hosts are GC'd automatically so a new enrolment succeeds.
	now = now.Add(DefaultUnusedHostTTL + time.Second)
	if _, err := srv.Enrol(ctxWithPeer("203.0.113.5"), &relaypb.EnrolRequest{}); err != nil {
		t.Fatalf("enrol after stale host GC failed: %v", err)
	}
	if srv.HostCount() != 1 {
		t.Fatalf("HostCount after GC + 1 enrol = %d, want 1", srv.HostCount())
	}
}

func TestUnusedHostGCAfter24h(t *testing.T) {
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	dir := t.TempDir()
	hosts, err := newLiveHostStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	v := admission.NewVerifier()
	srv := New(v, 0,
		WithOpenEnrolment(true),
		WithClock(func() time.Time { return now }),
		withHostStore(hosts),
	)

	ctx := ctxWithPeer("203.0.113.30")
	resp, err := srv.Enrol(ctx, &relaypb.EnrolRequest{})
	if err != nil {
		t.Fatal(err)
	}

	// At 23h59m: still alive.
	now = now.Add(23*time.Hour + 59*time.Minute)
	srv.Sweep()
	if srv.HostCount() != 1 {
		t.Fatalf("HostCount before 24h = %d, want 1", srv.HostCount())
	}

	// Past 24h without admission: collected from store and unregistered from verifier.
	now = now.Add(2 * time.Minute)
	srv.Sweep()
	if srv.HostCount() != 0 {
		t.Fatalf("HostCount after 24h unused = %d, want 0", srv.HostCount())
	}
	if _, err := admitHostDirect(t, srv, ctx, resp.GetHostId(), resp.GetSecret()); !errors.Is(err, admission.ErrRejected) {
		t.Fatalf("admit after GC = %v, want ErrRejected", err)
	}
	ids, err := ListHosts(dir)
	if err != nil || len(ids) != 0 {
		t.Fatalf("persisted hosts after GC = %v, %v; want empty", ids, err)
	}
}

func TestIdleHostGCAfter90d(t *testing.T) {
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	v := admission.NewVerifier(admission.WithClock(func() time.Time { return now }))
	srv := New(v, 0,
		WithOpenEnrolment(true),
		WithClock(func() time.Time { return now }),
	)

	ctx := ctxWithPeer("203.0.113.31")
	resp, err := srv.Enrol(ctx, &relaypb.EnrolRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := admitHostDirect(t, srv, ctx, resp.GetHostId(), resp.GetSecret()); err != nil {
		t.Fatalf("initial admit: %v", err)
	}

	// Past 24h: kept because it was admitted.
	now = now.Add(48 * time.Hour)
	srv.Sweep()
	if srv.HostCount() != 1 {
		t.Fatalf("admitted host wrongly collected at 48h")
	}

	// At 89 days: still kept.
	now = now.Add(87 * 24 * time.Hour)
	srv.Sweep()
	if srv.HostCount() != 1 {
		t.Fatalf("admitted host wrongly collected at 89d")
	}

	// Past 90 days idle: collected.
	now = now.Add(2 * 24 * time.Hour)
	srv.Sweep()
	if srv.HostCount() != 0 {
		t.Fatalf("HostCount after 90d idle = %d, want 0", srv.HostCount())
	}
	if _, err := admitHostDirect(t, srv, ctx, resp.GetHostId(), resp.GetSecret()); !errors.Is(err, admission.ErrRejected) {
		t.Fatalf("admit after 90d GC = %v, want ErrRejected", err)
	}
}

func TestBannedHostLooksLikeUnknownHost(t *testing.T) {
	v := admission.NewVerifier()
	srv := New(v, 0, WithOpenEnrolment(true))
	ctx := ctxWithPeer("203.0.113.40")

	resp, err := srv.Enrol(ctx, &relaypb.EnrolRequest{})
	if err != nil {
		t.Fatal(err)
	}
	hostID := resp.GetHostId()
	secret := resp.GetSecret()

	// Works before ban.
	if _, err := admitHostDirect(t, srv, ctx, hostID, secret); err != nil {
		t.Fatalf("admit before ban: %v", err)
	}

	// Ban the host.
	if err := srv.BanHost(hostID); err != nil {
		t.Fatal(err)
	}

	// AdmitChallenge for banned host still returns a nonce (same as unknown host).
	nonce := make([]byte, admission.NonceSize)
	_, _ = rand.Read(nonce)
	chalBanned, errBannedChal := srv.AdmitChallenge(ctx, &relaypb.AdmitChallengeRequest{
		ProtocolVersion: admission.ProtocolVersion, WorkspaceId: hostID,
		ClientNonce: nonce, DaemonKeyId: "k",
	})
	chalUnknown, errUnknownChal := srv.AdmitChallenge(ctx, &relaypb.AdmitChallengeRequest{
		ProtocolVersion: admission.ProtocolVersion, WorkspaceId: "h_aaaaaaaaaaaaaaaaaaaaaaaaaa",
		ClientNonce: nonce, DaemonKeyId: "k",
	})
	if errBannedChal != nil || errUnknownChal != nil || len(chalBanned.GetServerNonce()) != admission.NonceSize || len(chalUnknown.GetServerNonce()) != admission.NonceSize {
		t.Fatalf("challenge mismatch: banned=(%v,%v) unknown=(%v,%v)", chalBanned, errBannedChal, chalUnknown, errUnknownChal)
	}

	// Admit returns the exact same error for banned host and unknown host.
	_, errBanned := admitHostDirect(t, srv, ctx, hostID, secret)
	_, errUnknown := admitHostDirect(t, srv, ctx, "h_aaaaaaaaaaaaaaaaaaaaaaaaaa", secret)
	if !errors.Is(errBanned, admission.ErrRejected) || errBanned.Error() != errUnknown.Error() {
		t.Fatalf("banned err=%v vs unknown err=%v; must be indistinguishable ErrRejected", errBanned, errUnknown)
	}
}

func TestBanListBlocksBannedIPAndCIDR(t *testing.T) {
	dir := t.TempDir()
	if err := BanIP(dir, "203.0.113.50"); err != nil {
		t.Fatal(err)
	}
	if err := BanIP(dir, "198.51.100.0/24"); err != nil {
		t.Fatal(err)
	}
	if err := BanHost(dir, "h_banned"); err != nil {
		t.Fatal(err)
	}

	bl, err := newBanList(dir)
	if err != nil {
		t.Fatal(err)
	}
	v := admission.NewVerifier()
	srv := New(v, 0, WithOpenEnrolment(true), withBanList(bl))

	// Banned single IP and CIDR are refused on Enrol and AdmitChallenge.
	for _, ip := range []string{"203.0.113.50", "198.51.100.42"} {
		ctx := ctxWithPeer(ip)
		if _, err := srv.Enrol(ctx, &relaypb.EnrolRequest{}); status.Code(err) != codes.PermissionDenied {
			t.Errorf("Enrol from banned IP %s = %v, want PermissionDenied", ip, err)
		}
		if _, err := srv.AdmitChallenge(ctx, &relaypb.AdmitChallengeRequest{
			ProtocolVersion: admission.ProtocolVersion, WorkspaceId: "h_ok",
			ClientNonce: make([]byte, admission.NonceSize), DaemonKeyId: "k",
		}); !errors.Is(err, admission.ErrRejected) {
			t.Errorf("AdmitChallenge from banned IP %s = %v, want ErrRejected", ip, err)
		}
	}

	// Non-banned IP still succeeds.
	if _, err := srv.Enrol(ctxWithPeer("203.0.113.51"), &relaypb.EnrolRequest{}); err != nil {
		t.Fatalf("non-banned IP Enrol failed: %v", err)
	}

	// Unbanning restores access.
	if err := srv.UnbanIP("203.0.113.50"); err != nil {
		t.Fatal(err)
	}
	if _, err := srv.Enrol(ctxWithPeer("203.0.113.50"), &relaypb.EnrolRequest{}); err != nil {
		t.Fatalf("unbanned IP Enrol failed: %v", err)
	}
}

func TestIPFromTrustedHeaderOnly(t *testing.T) {
	trusted, err := ParseTrustedProxyCIDRs([]string{"10.1.0.0/16", "127.0.0.1"})
	if err != nil {
		t.Fatal(err)
	}
	v := admission.NewVerifier()
	srv := New(v, 0,
		WithOpenEnrolment(true),
		WithTrustedProxies(trusted),
		WithEnrolLimits(2, 20, 8),
	)

	// Case 1: Untrusted peer (192.0.2.5) spoofing X-Forwarded-For / CF-Connecting-IP.
	// Spoofed headers MUST be ignored so the attacker cannot bypass the 2/h limit
	// by rotating X-Forwarded-For on every call.
	for i := 1; i <= 2; i++ {
		ctx := ctxWithPeer("192.0.2.5",
			"x-forwarded-for", fmt.Sprintf("203.0.113.%d", i),
			"cf-connecting-ip", fmt.Sprintf("198.51.100.%d", i),
		)
		if _, err := srv.Enrol(ctx, &relaypb.EnrolRequest{}); err != nil {
			t.Fatalf("untrusted peer enrol #%d failed: %v", i, err)
		}
	}
	// 3rd call from 192.0.2.5 with yet another spoofed XFF MUST still hit the limit!
	spoofed3 := ctxWithPeer("192.0.2.5", "x-forwarded-for", "203.0.113.99", "cf-connecting-ip", "198.51.100.99")
	if _, err := srv.Enrol(spoofed3, &relaypb.EnrolRequest{}); status.Code(err) != codes.ResourceExhausted {
		t.Fatalf("untrusted peer bypassed rate limit via spoofed XFF: err = %v", err)
	}

	// Case 2: Trusted proxy peer (10.1.2.3) forwarding distinct real client IPs.
	// Client A (203.0.113.70) hits its own 2/h limit; Client B (203.0.113.71) is
	// unaffected; spoofed leftmost hop in XFF is ignored in favour of rightmost untrusted hop.
	for i := 0; i < 2; i++ {
		ctxA := ctxWithPeer("10.1.2.3", "x-forwarded-for", fmt.Sprintf("198.51.100.%d, 203.0.113.70, 10.1.9.9", i+1))
		if _, err := srv.Enrol(ctxA, &relaypb.EnrolRequest{}); err != nil {
			t.Fatalf("trusted proxy client A enrol #%d failed: %v", i+1, err)
		}
	}
	ctxA3 := ctxWithPeer("10.1.2.3", "x-forwarded-for", "198.51.100.99, 203.0.113.70")
	if _, err := srv.Enrol(ctxA3, &relaypb.EnrolRequest{}); status.Code(err) != codes.ResourceExhausted {
		t.Fatalf("trusted proxy client A 3rd enrol = %v, want ResourceExhausted", err)
	}
	ctxB := ctxWithPeer("10.1.2.3", "x-forwarded-for", "203.0.113.71")
	if _, err := srv.Enrol(ctxB, &relaypb.EnrolRequest{}); err != nil {
		t.Fatalf("trusted proxy client B enrol failed: %v", err)
	}

	// Case 3: Trusted proxy + banned real client IP in CF-Connecting-IP.
	if err := srv.BanIP("203.0.113.88"); err != nil {
		t.Fatal(err)
	}
	ctxBannedViaProxy := ctxWithPeer("10.1.2.3", "cf-connecting-ip", "203.0.113.88")
	if _, err := srv.Enrol(ctxBannedViaProxy, &relaypb.EnrolRequest{}); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("banned IP behind trusted proxy = %v, want PermissionDenied", err)
	}

	// Verify resolveClientIP directly for empty trusted list (default).
	ip, ok := resolveClientIP(ctxWithPeer("10.1.2.3", "x-forwarded-for", "203.0.113.1"), nil)
	if !ok || ip != netip.MustParseAddr("10.1.2.3") {
		t.Fatalf("resolveClientIP with no trusted proxies = (%v, %v), want 10.1.2.3", ip, ok)
	}
}

func TestIPFromTrustedHeaderOverMux(t *testing.T) {
	testutil.Integration(t)

	// 1. Without TrustedProxyCIDRs: spoofed X-Forwarded-For over mux TLS is ignored.
	addrUntrusted, tlsUntrusted, stopUntrusted := startMuxTestRelay(t, t.TempDir(), Config{
		OpenEnrolment:  true,
		EnrolPerIPHour: 1,
		EnrolPerIPDay:  10,
	})
	defer stopUntrusted()

	conn1, err := grpc.NewClient("passthrough:///"+addrUntrusted, grpc.WithTransportCredentials(credentials.NewTLS(tlsUntrusted)))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn1.Close() }()
	rc1 := relaypb.NewRelayClient(conn1)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if _, err := rc1.Enrol(metadata.AppendToOutgoingContext(ctx, "x-forwarded-for", "203.0.113.1"), &relaypb.EnrolRequest{}); err != nil {
		t.Fatalf("first enrol: %v", err)
	}
	// Changing X-Forwarded-For must NOT bypass the 1/h limit when 127.0.0.1 is untrusted.
	if _, err := rc1.Enrol(metadata.AppendToOutgoingContext(ctx, "x-forwarded-for", "203.0.113.2"), &relaypb.EnrolRequest{}); status.Code(err) != codes.ResourceExhausted {
		t.Fatalf("second enrol with spoofed XFF = %v, want ResourceExhausted", err)
	}

	// 2. With TrustedProxyCIDRs containing 127.0.0.1: distinct XFF client IPs get separate buckets.
	addrTrusted, tlsTrusted, stopTrusted := startMuxTestRelay(t, t.TempDir(), Config{
		OpenEnrolment:     true,
		EnrolPerIPHour:    1,
		EnrolPerIPDay:     10,
		TrustedProxyCIDRs: []string{"127.0.0.1/32"},
	})
	defer stopTrusted()

	conn2, err := grpc.NewClient("passthrough:///"+addrTrusted, grpc.WithTransportCredentials(credentials.NewTLS(tlsTrusted)))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn2.Close() }()
	rc2 := relaypb.NewRelayClient(conn2)

	if _, err := rc2.Enrol(metadata.AppendToOutgoingContext(ctx, "x-forwarded-for", "203.0.113.1"), &relaypb.EnrolRequest{}); err != nil {
		t.Fatalf("trusted proxy client 1 enrol: %v", err)
	}
	if _, err := rc2.Enrol(metadata.AppendToOutgoingContext(ctx, "x-forwarded-for", "203.0.113.2"), &relaypb.EnrolRequest{}); err != nil {
		t.Fatalf("trusted proxy client 2 enrol: %v", err)
	}
	if _, err := rc2.Enrol(metadata.AppendToOutgoingContext(ctx, "x-forwarded-for", "203.0.113.1"), &relaypb.EnrolRequest{}); status.Code(err) != codes.ResourceExhausted {
		t.Fatalf("trusted proxy client 1 second enrol = %v, want ResourceExhausted", err)
	}
}

func TestPerHostThroughputThrottled(t *testing.T) {
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	var waited []time.Duration
	v := admission.NewVerifier()
	srv := New(v, 0,
		WithClock(func() time.Time { return now }),
		WithHostTrafficLimits(1000, 1000, 0), // 1000 B/s, 1000 B burst
		WithThrottleSleep(func(_ context.Context, d time.Duration) error {
			waited = append(waited, d)
			return nil
		}),
	)

	r := &route{
		workspaceID: "h_throttle",
		daemonQ:     newByteBoundedFrameQueue(10, 1<<20),
		deviceQ:     newByteBoundedFrameQueue(10, 1<<20),
	}
	// First 1000 bytes fit within burst -> no throttle wait.
	if err := srv.forward(context.Background(), r, sideDaemon, &relaypb.Frame{Payload: make([]byte, 1000)}); err != nil {
		t.Fatal(err)
	}
	if len(waited) != 0 {
		t.Fatalf("burst frame triggered throttle: %v", waited)
	}
	// Next 500 bytes exceed burst -> throttled for ~500ms.
	if err := srv.forward(context.Background(), r, sideDaemon, &relaypb.Frame{Payload: make([]byte, 500)}); err != nil {
		t.Fatal(err)
	}
	if len(waited) != 1 || waited[0] < 400*time.Millisecond {
		t.Fatalf("throttle waited = %v, want ~500ms", waited)
	}
}

func TestPerHostMonthlySoftCap(t *testing.T) {
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	var logCount int
	v := admission.NewVerifier()
	srv := New(v, 0,
		WithClock(func() time.Time { return now }),
		WithHostTrafficLimits(0, 0, 1000), // 1000 B monthly soft cap
		WithLogger(func(format string, args ...any) {
			if strings.Contains(format, "monthly soft cap") {
				logCount++
			}
		}),
	)

	r := &route{
		workspaceID: "h_softcap",
		daemonQ:     newByteBoundedFrameQueue(10, 1<<20),
		deviceQ:     newByteBoundedFrameQueue(10, 1<<20),
	}
	for i := 0; i < 3; i++ {
		if err := srv.forward(context.Background(), r, sideDaemon, &relaypb.Frame{Payload: make([]byte, 500)}); err != nil {
			t.Fatalf("forward #%d failed (soft cap must not hard-block): %v", i, err)
		}
	}
	if got := srv.HostMonthlyBytes("h_softcap"); got != 1500 {
		t.Fatalf("HostMonthlyBytes = %d, want 1500", got)
	}
	if !srv.HostSoftCapReached("h_softcap") {
		t.Fatal("HostSoftCapReached = false, want true")
	}
	if logCount != 1 {
		t.Fatalf("soft-cap warning logged %d times, want once per month", logCount)
	}

	// Next UTC month resets the monthly counter.
	now = time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	if srv.HostMonthlyBytes("h_softcap") != 0 || srv.HostSoftCapReached("h_softcap") {
		t.Fatalf("monthly counter did not reset in new UTC month")
	}
}
