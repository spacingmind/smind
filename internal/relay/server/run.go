package server

import (
	"context"
	"crypto/tls"
	"fmt"
	"log"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/keepalive"

	"github.com/spacingmind/smind/internal/config"
	listenerfiles "github.com/spacingmind/smind/internal/listeners"
	"github.com/spacingmind/smind/internal/relay/admission"
)

// Config controls a standalone relay process.
type Config struct {
	// ListenersDir, when set, is where this relay records the addresses it listens
	// on (internal/listeners), so a page the agent browser loads can be refused
	// access to them. Empty: nothing is recorded (tests and harnesses leave it
	// empty so they never write into a developer's real smind home).
	ListenersDir string
	// Listen address, e.g. ":7400" ("" means DefaultListenAddr). Ignored when
	// MuxListenAddr or MuxListener is set.
	ListenAddr string
	// GRPCWebListenAddr is the address the same RPCs are additionally
	// served on via grpc-web framing (see grpcweb.go), a separate port
	// from ListenAddr's native gRPC. Unlike ListenAddr, "" does NOT mean
	// DefaultGRPCWebListenAddr -- it means "bind an ephemeral port",
	// exactly like leaving GRPCWebListener nil, so every existing test
	// that only sets ListenAddr/Listener (never mentioning grpc-web at
	// all) keeps working with zero risk of two concurrently-running test
	// processes colliding on one hardcoded port. cmd/smind's `smind
	// relay` CLI is the one caller that explicitly passes
	// DefaultGRPCWebListenAddr, so real deployments still get a stable,
	// documented port. Ignored when MuxListenAddr or MuxListener is set.
	GRPCWebListenAddr string
	// MuxListenAddr enables single-port mux mode (P14): serves native gRPC,
	// grpc-web (HTTP + WebSocket), and /healthz on one TLS/h2 (or h2c when
	// MuxH2C is true) listener.
	MuxListenAddr string
	// MuxH2C switches MuxListenAddr from TLS 1.3 to plaintext HTTP/1.1 + h2c
	// for deployments behind a TLS-terminating reverse proxy.
	MuxH2C bool

	// AllowedOrigins are extra browser origins (already validated by
	// ParseAllowedOrigins) accepted on the grpc-web listener besides
	// DefaultWebOrigin; NoDefaultWebOrigin drops the default (spec D2).
	AllowedOrigins     []string
	NoDefaultWebOrigin bool
	// DataDir holds the persisted TLS certificate, relay host enrollments
	// (workspaces.json), and ban list (bans.json) (config.Dir()/relay by
	// default from the CLI).
	DataDir string
	// TLSCertFile and TLSKeyFile, both or neither, make the relay serve that
	// certificate (a CA-issued one, ADR-0031 P12c) instead of its generated
	// self-signed one. Clients then verify it against the system roots and
	// have no fingerprint to pin. The files are re-read when they change
	// (a renewal).
	TLSCertFile string
	TLSKeyFile  string
	// BufferCap is the per-side reconnect buffer size in frames (0 = default).
	BufferCap int
	// MaxDevicesPerHost caps the devices one relay host may have attached at
	// once (0 = DefaultMaxDevicesPerHost).
	MaxDevicesPerHost int
	// MaxStreamDuration caps how long one OpenControl or OpenData stream stays
	// open before closing cleanly for client reconnect (0 = DefaultMaxStreamDuration, 60m).
	MaxStreamDuration time.Duration

	// OpenEnrolment turns on the additive Enrol RPC (P15). Off by default.
	OpenEnrolment bool
	// TrustedProxyCIDRs lists proxy IP/CIDRs whose forwarded client-IP headers
	// are honoured. Headers from any other peer are ignored.
	TrustedProxyCIDRs []string
	// MaxHosts caps total enrolled hosts (0 = DefaultMaxHosts).
	MaxHosts int
	// EnrolPerIPHour, EnrolPerIPDay, and MaxConcurrentPerIP configure per-IP
	// abuse limits (0 = defaults: 5/h, 20/day, 8 concurrent).
	EnrolPerIPHour     int
	EnrolPerIPDay      int
	MaxConcurrentPerIP int
	// UnusedHostTTL and IdleHostTTL configure inactive-host GC (0 = defaults: 24h / 90d).
	UnusedHostTTL time.Duration
	IdleHostTTL   time.Duration

	// Listener, when non-nil, is served instead of binding ListenAddr —
	// lets tests hand Run a kernel-assigned ephemeral listener with no
	// bind race. Run takes ownership (closes it on stop).
	Listener net.Listener
	// GRPCWebListener, when non-nil, is served instead of binding
	// GRPCWebListenAddr -- the grpc-web counterpart of Listener, for the
	// same reason.
	GRPCWebListener net.Listener
	// MuxListener, when non-nil, enables single-port mux mode on that
	// pre-bound listener (the mux counterpart of Listener).
	MuxListener net.Listener
	// OnServer, when non-nil, is called once with the Server before it starts
	// serving. It is for test introspection (Server.DaemonAttached); the
	// relay itself never needs it.
	OnServer func(*Server)
}

// DefaultListenAddr is the relay's default bind address.
const DefaultListenAddr = ":7400"

// DefaultGRPCWebListenAddr is the relay's default grpc-web bind address --
// deliberately a separate port from DefaultListenAddr; see grpcweb.go's
// doc comment for why native gRPC and grpc-web aren't multiplexed onto one
// listener.
const DefaultGRPCWebListenAddr = ":7401"

// RelayDir returns the relay's data directory under the smind home
// (~/.smind/relay, $SMIND_HOME override).
func RelayDir() string {
	return filepath.Join(config.Dir(), "relay")
}

// Run starts a standalone relay: TLS certificate (self-signed or CA-issued),
// admission verifier seeded from the persistent host store, ban list, and
// gRPC/grpc-web listeners (two-port by default, or single-port mux with
// /healthz when MuxListenAddr/MuxListener is set), serving until ctx is
// cancelled or SIGINT/SIGTERM.
func Run(ctx context.Context, cfg Config) error {
	origins, err := ParseAllowedOrigins(cfg.AllowedOrigins)
	if err != nil {
		return err
	}
	policy := newOriginPolicy(origins, cfg.NoDefaultWebOrigin)
	trustedProxies, err := ParseTrustedProxyCIDRs(cfg.TrustedProxyCIDRs)
	if err != nil {
		return fmt.Errorf("relay: %w", err)
	}

	muxMode := cfg.MuxListenAddr != "" || cfg.MuxListener != nil
	if cfg.MuxH2C && !muxMode {
		return fmt.Errorf("relay: --mux-h2c requires --listen-mux")
	}
	if !muxMode {
		if cfg.ListenAddr == "" {
			cfg.ListenAddr = DefaultListenAddr
		}
		if cfg.GRPCWebListenAddr == "" {
			// See the Config field's doc comment: unlike ListenAddr, an empty
			// GRPCWebListenAddr means "ephemeral port", not
			// DefaultGRPCWebListenAddr.
			cfg.GRPCWebListenAddr = "127.0.0.1:0"
		}
	}
	if cfg.DataDir == "" {
		cfg.DataDir = RelayDir()
	}

	hosts, err := newLiveHostStore(cfg.DataDir)
	if err != nil {
		return fmt.Errorf("host store: %w", err)
	}
	defer hosts.flush()

	bans, err := newBanList(cfg.DataDir)
	if err != nil {
		return fmt.Errorf("ban list: %w", err)
	}

	verifier := admission.NewVerifier()
	hosts.seed(verifier)

	if (cfg.TLSCertFile == "") != (cfg.TLSKeyFile == "") {
		return fmt.Errorf("relay: --tls-cert and --tls-key must be given together")
	}
	var (
		getCert func(*tls.ClientHelloInfo) (*tls.Certificate, error)
		tlsNote string
	)
	switch {
	case muxMode && cfg.MuxH2C:
		tlsNote = "h2c plaintext (behind reverse proxy)"
	case cfg.TLSCertFile != "":
		src, err := newCertSource(cfg.TLSCertFile, cfg.TLSKeyFile)
		if err != nil {
			return err
		}
		getCert = src.GetCertificate
		tlsNote = fmt.Sprintf("certificate %s: clients verify it, no fingerprint to pin", cfg.TLSCertFile)
	default:
		cert, err := LoadOrCreateCert(cfg.DataDir)
		if err != nil {
			return err
		}
		getCert = func(*tls.ClientHelloInfo) (*tls.Certificate, error) { return &cert, nil }
		tlsNote = "fingerprint " + CertFingerprint(cert)
	}

	srv := New(verifier, cfg.BufferCap,
		WithMaxDevicesPerHost(cfg.MaxDevicesPerHost),
		WithMaxStreamDuration(cfg.MaxStreamDuration),
		WithOpenEnrolment(cfg.OpenEnrolment),
		WithTrustedProxies(trustedProxies),
		WithMaxHosts(cfg.MaxHosts),
		WithEnrolLimits(cfg.EnrolPerIPHour, cfg.EnrolPerIPDay, cfg.MaxConcurrentPerIP),
		WithHostGC(cfg.UnusedHostTTL, cfg.IdleHostTTL),
		withHostStore(hosts),
		withBanList(bans),
	)

	grpcOpts := []grpc.ServerOption{
		// Clients behind a proxy keep long-lived streams alive with HTTP/2
		// PINGs (ADR-0031 D9, flow 8, alongside the application keepalive
		// frame). The default policy answers a ping more often than every 5
		// minutes with GOAWAY too_many_pings, so allow 20 s.
		grpc.KeepaliveEnforcementPolicy(keepalive.EnforcementPolicy{
			MinTime:             20 * time.Second,
			PermitWithoutStream: true,
		}),
		// The relay pings too, so a peer that vanished without a FIN (a phone
		// leaving Wi-Fi) releases its stream, and its device slot, instead of
		// holding them until TCP gives up.
		grpc.KeepaliveParams(keepalive.ServerParameters{
			Time:    time.Minute,
			Timeout: 20 * time.Second,
		}),
	}
	if !muxMode {
		grpcOpts = append(grpcOpts, grpc.Creds(credentials.NewTLS(&tls.Config{
			GetCertificate: getCert,
			MinVersion:     tls.VersionTLS13,
		})))
	}
	gs := grpc.NewServer(grpcOpts...)
	srv.Register(gs)
	if cfg.OnServer != nil {
		cfg.OnServer(srv)
	}

	// Signals cancel ctx the same way an external context would, so tests
	// (no signals) and production (Ctrl+C) share one shutdown path.
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Release idle routes/bindings and GC stale hosts even when no new traffic
	// triggers the opportunistic sweep (bounded relay memory & disk).
	go srv.RunJanitor(ctx)

	if muxMode {
		muxLis := cfg.MuxListener
		if muxLis == nil {
			muxLis, err = net.Listen("tcp", cfg.MuxListenAddr)
			if err != nil {
				return fmt.Errorf("relay: listen %s: %w", cfg.MuxListenAddr, err)
			}
		}
		if cfg.ListenersDir != "" {
			var removes []func()
			for _, name := range []string{"relay", "grpcweb"} {
				rm, lerr := listenerfiles.Register(cfg.ListenersDir, name, muxLis.Addr().String())
				removes = append(removes, rm)
				if lerr != nil {
					log.Printf("relay: listener file for %s not written: %v", name, lerr)
				}
			}
			defer func() {
				for _, rm := range removes {
					rm()
				}
			}()
		}
		fmt.Fprintf(os.Stderr, "smind relay listening (mux: gRPC + grpc-web + /healthz) on %s (%s)\n", muxLis.Addr(), tlsNote)
		return serveMux(ctx, gs, getCert, muxLis, policy, cfg.MuxH2C)
	}

	lis := cfg.Listener
	if lis == nil {
		lis, err = net.Listen("tcp", cfg.ListenAddr)
		if err != nil {
			return fmt.Errorf("relay: listen %s: %w", cfg.ListenAddr, err)
		}
	}
	webLis := cfg.GRPCWebListener
	if webLis == nil {
		webLis, err = net.Listen("tcp", cfg.GRPCWebListenAddr)
		if err != nil {
			return fmt.Errorf("relay: listen %s: %w", cfg.GRPCWebListenAddr, err)
		}
	}

	// Record both addresses for the agent browser's deny list (any smind
	// process's listener is a place a page must never reach).
	for name, l := range map[string]net.Listener{"relay": lis, "grpcweb": webLis} {
		if cfg.ListenersDir == "" {
			break
		}
		rm, lerr := listenerfiles.Register(cfg.ListenersDir, name, l.Addr().String())
		defer rm() // a working remove even on error: the in-memory entry and the retry end with the relay
		if lerr != nil {
			log.Printf("relay: listener file for %s not written: %v", name, lerr)
		}
	}

	errCh := make(chan error, 1)
	go func() {
		errCh <- gs.Serve(lis)
	}()

	// grpc-web's own shutdown is driven by ctx directly (see serveGRPCWeb),
	// independent of the native-gRPC select below -- a failure here never
	// affects native gRPC, which is exactly the point of using a separate
	// listener instead of multiplexing one port.
	webErrCh := make(chan error, 1)
	go func() { webErrCh <- serveGRPCWeb(ctx, gs, getCert, webLis, policy) }()

	fmt.Fprintf(os.Stderr, "smind relay listening on %s (%s), grpc-web on %s\n", lis.Addr(), tlsNote, webLis.Addr())

	select {
	case <-ctx.Done():
		stopped := make(chan struct{})
		go func() {
			gs.GracefulStop()
			close(stopped)
		}()
		select {
		case <-stopped:
		case <-time.After(5 * time.Second):
			gs.Stop()
		}
		select {
		case err := <-webErrCh:
			if err != nil {
				fmt.Fprintf(os.Stderr, "relay: grpc-web: %v\n", err)
			}
		case <-time.After(6 * time.Second):
			fmt.Fprintln(os.Stderr, "relay: grpc-web did not stop in time")
		}
		return nil
	case err := <-errCh:
		if err != nil {
			return fmt.Errorf("relay: serve: %w", err)
		}
		return nil
	}
}

// EnrollHost creates a relay host in the relay's store, returning the
// raw secret exactly once.
func EnrollHost(dataDir, id string) ([]byte, error) {
	return newHostStore(dataDir).enroll(id)
}

// ListHosts returns enrolled relay host ids.
func ListHosts(dataDir string) ([]string, error) {
	return newHostStore(dataDir).list()
}

// RemoveHost deletes a relay host from the store.
func RemoveHost(dataDir, id string) error {
	return newHostStore(dataDir).remove(id)
}

// RotateHost replaces a relay host's secret, returning the new raw secret
// exactly once.
func RotateHost(dataDir, id string) ([]byte, error) {
	return newHostStore(dataDir).rotate(id)
}
