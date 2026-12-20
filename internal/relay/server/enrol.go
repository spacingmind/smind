package server

// enrol.go — P15 open enrolment (`Enrol` RPC), trusted-proxy client IP
// extraction, per-IP rate and concurrency limits, host ID generation, and
// per-host throughput / monthly soft-cap accounting.

import (
	"context"
	"crypto/rand"
	"encoding/base32"
	"errors"
	"fmt"
	"math"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/peer"
	"google.golang.org/grpc/status"

	"github.com/spacingmind/smind/internal/relay/admission"
	relaypb "github.com/spacingmind/smind/internal/relay/relaypb"
)

// Default P14/P15 limits and TTLs.
const (
	// DefaultMaxStreamDuration caps how long one OpenControl or OpenData
	// stream stays open before the relay closes it cleanly so clients
	// reconnect (matching managed proxy / Cloud Run 60-minute limits).
	DefaultMaxStreamDuration = 60 * time.Minute

	// DefaultEnrolPerIPHour and DefaultEnrolPerIPDay cap enrolments per
	// resolved client IP.
	DefaultEnrolPerIPHour = 5
	DefaultEnrolPerIPDay  = 20

	// DefaultMaxConcurrentAttemptsPerIP caps simultaneous in-flight
	// Enrol/AdmitChallenge/Admit attempts from one client IP.
	DefaultMaxConcurrentAttemptsPerIP = 8

	// DefaultMaxHosts caps total enrolled hosts held by the relay.
	DefaultMaxHosts = 10000

	// DefaultUnusedHostTTL garbage-collects self-enrolled hosts that never
	// completed an admission within 24 hours.
	DefaultUnusedHostTTL = 24 * time.Hour

	// DefaultIdleHostTTL garbage-collects hosts with no admission activity
	// for 90 days and no currently attached stream.
	DefaultIdleHostTTL = 90 * 24 * time.Hour
)

var (
	errOpenEnrolmentDisabled = status.Error(codes.PermissionDenied, "relay: open enrolment is disabled")
	errBannedIP              = status.Error(codes.PermissionDenied, "relay: access denied")
	errMaxStreamDuration     = status.Error(codes.DeadlineExceeded, "relay: max stream duration reached")
)

var hostIDEncoding = base32.StdEncoding.WithPadding(base32.NoPadding)

// generateHostID returns a server-generated relay host id: "h_" followed by
// 26 lowercase base32 characters (128 bits of cryptographic entropy).
func generateHostID() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", fmt.Errorf("relay: generate host id: %w", err)
	}
	return "h_" + strings.ToLower(hostIDEncoding.EncodeToString(raw[:])), nil
}

// ParseTrustedProxyCIDRs parses a list of IP addresses or CIDR prefixes whose
// forwarded client-IP headers (CF-Connecting-IP, X-Forwarded-For, X-Real-IP)
// may be trusted. An invalid entry fails startup rather than being silently
// ignored.
func ParseTrustedProxyCIDRs(raw []string) ([]netip.Prefix, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	out := make([]netip.Prefix, 0, len(raw))
	for _, entry := range raw {
		p, err := parseIPOrPrefix(entry)
		if err != nil {
			return nil, fmt.Errorf("trusted proxy CIDR %q: %w", entry, err)
		}
		out = append(out, p)
	}
	return out, nil
}

func addrInPrefixes(addr netip.Addr, prefixes []netip.Prefix) bool {
	if !addr.IsValid() {
		return false
	}
	addr = addr.Unmap()
	for _, p := range prefixes {
		if p.Contains(addr) {
			return true
		}
	}
	return false
}

func parseRemoteAddr(raw string) (netip.Addr, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return netip.Addr{}, false
	}
	host := raw
	if h, _, err := net.SplitHostPort(raw); err == nil {
		host = h
	}
	host = strings.TrimPrefix(strings.TrimSuffix(host, "]"), "[")
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return netip.Addr{}, false
	}
	return addr.Unmap(), true
}

// resolveClientIP extracts the client IP for rate limiting and ban checks.
// Proxy headers (CF-Connecting-IP, X-Forwarded-For, X-Real-IP) are honoured
// ONLY when the immediate TCP peer IP falls inside trustedProxies; otherwise
// all forwarded headers are ignored completely to prevent spoofing.
func resolveClientIP(ctx context.Context, trustedProxies []netip.Prefix) (netip.Addr, bool) {
	var (
		peerAddr      netip.Addr
		peerOK        bool
		cfConnecting  string
		xForwardedFor []string
		xRealIP       string
	)

	if hinfo, ok := httpPeerFromContext(ctx); ok {
		peerAddr, peerOK = parseRemoteAddr(hinfo.remoteAddr)
		cfConnecting = hinfo.cfConnecting
		xForwardedFor = hinfo.xForwardedFor
		xRealIP = hinfo.xRealIP
	}
	if !peerOK {
		if p, ok := peer.FromContext(ctx); ok && p != nil && p.Addr != nil {
			peerAddr, peerOK = parseRemoteAddr(p.Addr.String())
		}
	}
	if !peerOK {
		return netip.Addr{}, false
	}
	if len(trustedProxies) == 0 || !addrInPrefixes(peerAddr, trustedProxies) {
		return peerAddr, true
	}

	// Peer is an explicitly trusted proxy: check forwarded headers from HTTP
	// snapshot first, then incoming gRPC metadata (for native gRPC through an
	// L7 proxy).
	if md, ok := metadata.FromIncomingContext(ctx); ok {
		if cfConnecting == "" {
			if vals := md.Get("cf-connecting-ip"); len(vals) > 0 {
				cfConnecting = vals[0]
			}
		}
		if len(xForwardedFor) == 0 {
			xForwardedFor = md.Get("x-forwarded-for")
		}
		if xRealIP == "" {
			if vals := md.Get("x-real-ip"); len(vals) > 0 {
				xRealIP = vals[0]
			}
		}
	}

	if ip, ok := parseRemoteAddr(cfConnecting); ok {
		return ip, true
	}
	if ip, ok := extractXFFClientIP(xForwardedFor, trustedProxies); ok {
		return ip, true
	}
	if ip, ok := parseRemoteAddr(xRealIP); ok {
		return ip, true
	}
	return peerAddr, true
}

// extractXFFClientIP parses X-Forwarded-For values right-to-left, skipping
// addresses inside trustedProxies so a client cannot spoof an earlier hop.
func extractXFFClientIP(headers []string, trustedProxies []netip.Prefix) (netip.Addr, bool) {
	var parts []string
	for _, h := range headers {
		for _, item := range strings.Split(h, ",") {
			if trimmed := strings.TrimSpace(item); trimmed != "" {
				parts = append(parts, trimmed)
			}
		}
	}
	var fallback netip.Addr
	for i := len(parts) - 1; i >= 0; i-- {
		ip, ok := parseRemoteAddr(parts[i])
		if !ok {
			continue
		}
		fallback = ip
		if !addrInPrefixes(ip, trustedProxies) {
			return ip, true
		}
	}
	if fallback.IsValid() {
		return fallback, true
	}
	return netip.Addr{}, false
}

// ipAbuseLimiter enforces per-IP concurrent attempts and enrolment sliding
// windows (hourly and daily).
type ipAbuseLimiter struct {
	mu              sync.Mutex
	maxConcurrent   int
	enrolPerHour    int
	enrolPerDay     int
	inFlight        map[netip.Addr]int
	enrolTimestamps map[netip.Addr][]time.Time
}

func newIPAbuseLimiter(maxConcurrent, perHour, perDay int) *ipAbuseLimiter {
	if maxConcurrent <= 0 {
		maxConcurrent = DefaultMaxConcurrentAttemptsPerIP
	}
	if perHour <= 0 {
		perHour = DefaultEnrolPerIPHour
	}
	if perDay <= 0 {
		perDay = DefaultEnrolPerIPDay
	}
	return &ipAbuseLimiter{
		maxConcurrent:   maxConcurrent,
		enrolPerHour:    perHour,
		enrolPerDay:     perDay,
		inFlight:        make(map[netip.Addr]int),
		enrolTimestamps: make(map[netip.Addr][]time.Time),
	}
}

func (l *ipAbuseLimiter) acquireAttempt(ip netip.Addr) (func(), bool) {
	if !ip.IsValid() {
		return func() {}, true
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.inFlight[ip] >= l.maxConcurrent {
		return nil, false
	}
	l.inFlight[ip]++
	var once sync.Once
	return func() {
		once.Do(func() {
			l.mu.Lock()
			defer l.mu.Unlock()
			if l.inFlight[ip]--; l.inFlight[ip] <= 0 {
				delete(l.inFlight, ip)
			}
		})
	}, true
}

// checkEnrol reports whether ip may enrol at now; if denied it returns the
// retry-after duration until a slot opens.
func (l *ipAbuseLimiter) checkEnrol(ip netip.Addr, now time.Time) (retryAfter time.Duration, ok bool) {
	if !ip.IsValid() {
		return 0, true
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	ts := l.pruneLocked(ip, now)
	if len(ts) >= l.enrolPerDay {
		oldest := ts[len(ts)-l.enrolPerDay]
		wait := oldest.Add(24 * time.Hour).Sub(now)
		if wait < time.Second {
			wait = time.Second
		}
		return wait, false
	}
	hourCutoff := now.Add(-time.Hour)
	hourCount := 0
	var oldestInHour time.Time
	for _, t := range ts {
		if t.After(hourCutoff) {
			if hourCount == 0 {
				oldestInHour = t
			}
			hourCount++
		}
	}
	if hourCount >= l.enrolPerHour {
		wait := oldestInHour.Add(time.Hour).Sub(now)
		if wait < time.Second {
			wait = time.Second
		}
		return wait, false
	}
	return 0, true
}

func (l *ipAbuseLimiter) recordEnrol(ip netip.Addr, now time.Time) {
	if !ip.IsValid() {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	ts := l.pruneLocked(ip, now)
	l.enrolTimestamps[ip] = append(ts, now)
}

func (l *ipAbuseLimiter) sweep(now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for ip := range l.enrolTimestamps {
		l.pruneLocked(ip, now)
	}
}

func (l *ipAbuseLimiter) pruneLocked(ip netip.Addr, now time.Time) []time.Time {
	cutoff := now.Add(-24 * time.Hour)
	ts := l.enrolTimestamps[ip]
	keep := ts[:0]
	for _, t := range ts {
		if t.After(cutoff) {
			keep = append(keep, t)
		}
	}
	if len(keep) == 0 {
		delete(l.enrolTimestamps, ip)
		return nil
	}
	l.enrolTimestamps[ip] = keep
	return keep
}

// hostTrafficTracker tracks optional per-host throughput throttling (token
// bucket) and monthly byte soft caps.
type hostTrafficTracker struct {
	mu           sync.Mutex
	rateBytesSec float64
	burstBytes   float64
	monthlySoft  int64
	hosts        map[string]*hostTrafficState
	onSoftCap    func(hostID string, monthBytes int64)
}

type hostTrafficState struct {
	tokens        float64
	lastRefill    time.Time
	monthKey      string
	monthBytes    int64
	softCapLogged bool
}

func newHostTrafficTracker(rateBytesSec, burstBytes, monthlySoft int64, onSoftCap func(string, int64)) *hostTrafficTracker {
	if rateBytesSec <= 0 && monthlySoft <= 0 {
		return nil
	}
	if rateBytesSec > 0 && burstBytes <= 0 {
		burstBytes = rateBytesSec
	}
	return &hostTrafficTracker{
		rateBytesSec: float64(rateBytesSec),
		burstBytes:   float64(burstBytes),
		monthlySoft:  monthlySoft,
		hosts:        make(map[string]*hostTrafficState),
		onSoftCap:    onSoftCap,
	}
}

// consume accounts for n bytes on hostID at now. It returns the delay needed
// to satisfy the per-host throughput cap (0 when within burst) and whether
// the monthly soft cap has been crossed.
func (t *hostTrafficTracker) consume(hostID string, n int, now time.Time) (wait time.Duration, softCapExceeded bool) {
	if t == nil || n <= 0 {
		return 0, false
	}
	t.mu.Lock()
	st := t.hosts[hostID]
	if st == nil {
		st = &hostTrafficState{
			tokens:     t.burstBytes,
			lastRefill: now,
			monthKey:   now.UTC().Format("2006-01"),
		}
		t.hosts[hostID] = st
	}
	if t.rateBytesSec > 0 {
		if elapsed := now.Sub(st.lastRefill).Seconds(); elapsed > 0 {
			st.tokens = math.Min(t.burstBytes, st.tokens+elapsed*t.rateBytesSec)
			st.lastRefill = now
		}
		st.tokens -= float64(n)
		if st.tokens < 0 {
			waitSec := (-st.tokens) / t.rateBytesSec
			wait = time.Duration(waitSec * float64(time.Second))
			if wait < time.Millisecond {
				wait = time.Millisecond
			}
		}
	}
	var triggerSoftCap bool
	var monthBytes int64
	if t.monthlySoft > 0 {
		mk := now.UTC().Format("2006-01")
		if st.monthKey != mk {
			st.monthKey = mk
			st.monthBytes = 0
			st.softCapLogged = false
		}
		st.monthBytes += int64(n)
		monthBytes = st.monthBytes
		if st.monthBytes > t.monthlySoft {
			softCapExceeded = true
			if !st.softCapLogged {
				st.softCapLogged = true
				triggerSoftCap = true
			}
		}
	}
	t.mu.Unlock()
	if triggerSoftCap && t.onSoftCap != nil {
		t.onSoftCap(hostID, monthBytes)
	}
	return wait, softCapExceeded
}

func (t *hostTrafficTracker) monthlyBytes(hostID string, now time.Time) int64 {
	if t == nil {
		return 0
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	st := t.hosts[hostID]
	if st == nil || st.monthKey != now.UTC().Format("2006-01") {
		return 0
	}
	return st.monthBytes
}

func (t *hostTrafficTracker) softCapReached(hostID string, now time.Time) bool {
	if t == nil || t.monthlySoft <= 0 {
		return false
	}
	return t.monthlyBytes(hostID, now) > t.monthlySoft
}

func resourceExhaustedWithRetry(ctx context.Context, msg string, retryAfter time.Duration) error {
	secs := int(math.Ceil(retryAfter.Seconds()))
	if secs < 1 {
		secs = 1
	}
	_ = grpc.SetTrailer(ctx, metadata.Pairs("retry-after", strconv.Itoa(secs)))
	return status.Errorf(codes.ResourceExhausted, "%s (retry after %ds)", msg, secs)
}

// Enrol implements the additive Enrol RPC (P15). When --open-enrolment is
// off (the default), it refuses with PermissionDenied. When enabled, it
// enforces ban checks, per-IP concurrent and rate limits, and the global
// host cap, generates a server-chosen host id ("h_" + 26 base32 chars) and
// 256-bit secret, persists only StoredKey = SHA-256(secret), and returns the
// raw secret exactly once with Cache-Control: no-store.
func (s *Server) Enrol(ctx context.Context, _ *relaypb.EnrolRequest) (*relaypb.EnrolResponse, error) {
	_ = grpc.SetHeader(ctx, metadata.Pairs("cache-control", "no-store"))

	if !s.openEnrolment {
		return nil, errOpenEnrolmentDisabled
	}

	ip, _ := resolveClientIP(ctx, s.trustedProxies)
	if s.bans.isIPBanned(ip) {
		return nil, errBannedIP
	}

	releaseAttempt, ok := s.limiter.acquireAttempt(ip)
	if !ok {
		return nil, resourceExhaustedWithRetry(ctx, "relay: too many concurrent connection attempts", 5*time.Second)
	}
	defer releaseAttempt()

	if s.onEnrolAttempt != nil {
		s.onEnrolAttempt(ctx)
	}

	now := s.now()
	if retryAfter, allowed := s.limiter.checkEnrol(ip, now); !allowed {
		return nil, resourceExhaustedWithRetry(ctx, "relay: enrolment rate limit exceeded", retryAfter)
	}

	// Reclaim stale hosts before checking the global host cap.
	if s.maxHosts > 0 && s.hosts.count() >= s.maxHosts {
		s.sweepHosts(now)
	}

	hostID, err := generateHostID()
	if err != nil {
		return nil, status.Error(codes.Internal, "relay: could not allocate host id")
	}
	ws, secret, err := admission.NewWorkspace(hostID)
	if err != nil {
		return nil, status.Error(codes.Internal, "relay: could not allocate secret")
	}
	if err := s.hosts.add(hostID, ws.SecretHash, now, s.maxHosts); err != nil {
		if errors.Is(err, ErrHostCapReached) {
			return nil, resourceExhaustedWithRetry(ctx, "relay: host capacity reached", time.Hour)
		}
		return nil, status.Error(codes.Internal, "relay: could not persist host")
	}
	s.verifier.Register(ws)
	s.limiter.recordEnrol(ip, now)

	// Log only the host id (never the raw secret).
	if s.logf != nil {
		s.logf("relay: enrolled host %s", hostID)
	}
	return &relaypb.EnrolResponse{
		HostId: hostID,
		Secret: secret,
	}, nil
}
