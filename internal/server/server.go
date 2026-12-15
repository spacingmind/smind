// Package server exposes the smind HTTP API and embedded web UI.
package server

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/spacingmind/smind/internal/accounts"
	"github.com/spacingmind/smind/internal/config"
	"github.com/spacingmind/smind/internal/runs"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner"
	"github.com/spacingmind/smind/internal/terminal"
	"github.com/spacingmind/smind/internal/version"
	"github.com/spacingmind/smind/internal/workspace"
	"github.com/spacingmind/smind/internal/wsapi"
)

// Server serves the smind API and UI.
type Server struct {
	cfg       config.Config
	ws        http.Handler
	api       *wsapi.API
	runs      *runs.Registry
	terminals *terminal.Registry
	token     string
	direct    *directAuth
	managedBy string

	shutdownCh   chan struct{}
	shutdownOnce sync.Once
	drainCh      chan time.Duration
	drainOnce    sync.Once
}

// DefaultDrainTimeout is how long `POST /api/drain` waits for in-flight runs
// when the caller does not specify a timeout (#1207).
const DefaultDrainTimeout = 5 * time.Minute

// Option configures New.
type Option func(*options)

type options struct {
	managedBy string
}

// WithManagedBy records which supervisor started this daemon ("systemd",
// "launchd", "taskscheduler"), published as /healthz `managedBy` so clients (the
// desktop app, `smind update`) know an OS service manager owns the process
// (ADR-0031 decision 6). The empty string, the default, omits the field.
func WithManagedBy(supervisor string) Option {
	return func(opts *options) { opts.managedBy = supervisor }
}

// New builds a Server from config, backed by wm/reg/runner/db for the /ws
// workspace/space/task/run/terminal API (db backs runs.Registry's persistence
// -- see wsapi.New). token gates admin HTTP routes and the /ws upgrade.
func New(cfg config.Config, reg *accounts.Registry, wm *workspace.Manager, runner *taskrunner.Runner, db *store.Store, token string, opts ...Option) (*Server, error) {
	var o options
	for _, opt := range opts {
		opt(&o)
	}
	direct, err := newDirectAuthWithUsers(cfg.Server, cfg.Auth, token)
	if err != nil {
		return nil, err
	}
	api, err := wsapi.NewWithOptions(wm, reg, runner, db, token, wsapi.WithAutoResumeAfterRestart(cfg.Orchestration.AutoResumeAfterRestart))
	if err != nil {
		return nil, fmt.Errorf("server: new: %w", err)
	}
	api.SetManagedBy(o.managedBy)
	api.Runs.SetHistoryBudget(int64(cfg.Runs.HistoryBudgetMB) << 20)
	api.Runs.SetRebuildCacheBudget(int64(cfg.Runs.RebuildCacheMB) << 20)
	api.Runs.SetRetentionDays(cfg.Runs.HistoryRetentionDays)
	// #1141: terminals share the runs' memory caps and their one host check.
	if runner != nil {
		api.Terminals.SetMemoryScopes(runner.MemoryScopes())
	}
	s := &Server{
		cfg:       cfg,
		ws:        api.Handler,
		api:       api,
		runs:      api.Runs,
		terminals: api.Terminals,
		token:     token,
		direct:    direct,
		managedBy: o.managedBy,

		shutdownCh: make(chan struct{}),
		drainCh:    make(chan time.Duration, 1),
	}
	api.SetRolesEnabled(cfg.Auth.Enabled)
	api.SetAuthorizerWithPrincipal(s.authorizeWSPrincipal)
	return s, nil
}

// API returns the underlying wsapi.API, for a caller that needs to bridge a
// non-WebSocket connection (a relay-carried mobile session, see
// internal/relay/bridge) into the exact same RPC dispatch table /ws serves
// -- see wsapi.API.ServeTransport.
func (s *Server) API() *wsapi.API {
	return s.api
}

// ShutdownSignal returns a channel that is closed exactly once, when
// POST /api/shutdown accepts a shutdown request (see handleShutdown).
// cmdServe selects on it next to its signal context, so the API and
// SIGINT/SIGTERM drive one shared shutdown code path (ADR-0029 D2).
func (s *Server) ShutdownSignal() <-chan struct{} {
	return s.shutdownCh
}

// DrainSignal returns a channel that receives the drain timeout (and is then
// closed) when POST /api/drain accepts a drain request (#1207).
func (s *Server) DrainSignal() <-chan time.Duration {
	return s.drainCh
}

// Close releases daemon-owned resources that live outside the
// http.Server itself: killing every still-running agent Run (see
// internal/runs.Registry.CloseAll) and terminal session's shell/PTY (see
// internal/terminal.Registry.CloseAll), so a graceful daemon shutdown
// (cmdServe, in cmd/smind/serve.go) doesn't leave either kind of
// subprocess orphaned behind, and draining the proxy's async request_log
// writer (see proxy.Close) so a row enqueued just before shutdown isn't
// silently lost. Safe to call once, after http.Server.Shutdown has
// stopped accepting new /ws connections and new proxy requests.
func (s *Server) Close() {
	s.runs.CloseAll()
	s.terminals.CloseAll()
	if s.api != nil {
		s.api.CloseRequestLog()
	}
}

// Handler returns the root http handler.
//
// GET /healthz and the web UI (GET /, static assets) stay unauthenticated:
// the UI's own HTML/JS has to load before a user could enter a token
// anywhere in it, so gating it behind the same bearer check would make it
// impossible to use without already having the token through some other
// channel. The proxy endpoints carry real provider credentials downstream,
// so those require the token. /ws requires the token too, but checks it as
// a query parameter rather than through auth.RequireToken's Authorization
// header check -- a browser WebSocket client can't set request headers on
// the upgrade -- so it isn't wrapped in that middleware; see wsapi.Handler.
// POST /api/shutdown is token-gated exactly like the proxy routes
// (ADR-0029 D2): shutting the daemon down is as destructive as anything
// the token already authorizes.
// GET /api/token is served only to a true loopback caller (handleToken) and
// POST /api/login trades the password for an expiring session token that /ws
// accepts (ADR-0031 D8); both, like every other route, sit behind the Host
// allowlist (directAuth.guard).
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.handleHealth)
	mux.HandleFunc("GET /api/token", s.handleToken)
	mux.HandleFunc("POST /api/login", s.handleLogin)
	mux.Handle("POST /api/shutdown", s.requireAdminToken(http.HandlerFunc(s.handleShutdown)))
	mux.Handle("POST /api/drain", s.requireAdminToken(http.HandlerFunc(s.handleDrain)))
	mux.Handle("GET /ws", s.ws)
	// Model proxy routes (/v1/messages, /v1/chat/completions) were removed (#1442);
	// return 404 rather than falling through to the web UI's SPA catch-all.
	mux.Handle("/v1/", http.NotFoundHandler())
	if s.cfg.Debug.Pprof {
		mux.Handle("/debug/pprof/", s.pprofHandler())
	} else {
		// Without this the web UI's catch-all would answer 200 for it.
		mux.Handle("/debug/pprof/", http.NotFoundHandler())
	}
	mux.Handle("/", webUI())
	return recoverPanics(s.direct.guard(mux))
}

// Addr returns the configured listen address (127.0.0.1:4648 by default).
func (s *Server) Addr() string {
	host, port, err := s.cfg.Server.ListenHostPort()
	if err != nil { // newDirectAuth rejected it already; keep Addr total
		return net.JoinHostPort("127.0.0.1", strconv.Itoa(config.DefaultPort))
	}
	return net.JoinHostPort(host, strconv.Itoa(port))
}

// Binds is every listener the daemon opens (see config.ServerConfig.Binds):
// the configured address plus, when needed, 127.0.0.1 so local clients always
// reach the daemon.
func (s *Server) Binds() []config.Bind {
	b, _ := s.cfg.Server.Binds() // validated by newDirectAuth
	return b
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	body := map[string]any{
		"status":  "ok",
		"service": "smind",
		"version": version.Version,
		// Whether remote clients must log in (a password or users are configured).
		// Loopback clients never need to when auth is off.
		"authRequired": s.direct.HasPassword() || s.direct.UsersEnabled(),
	}
	if s.direct.UsersEnabled() {
		body["usersEnabled"] = true
	}
	if s.managedBy != "" {
		body["managedBy"] = s.managedBy
	}
	// Provider-host reachability (#1387) for `smind status` and other
	// unauthenticated probes. Never the raw provider error text: /healthz is
	// open, so only the host, provider, state and since instant go out.
	if ct := s.runs.Connectivity(); ct != nil {
		if hosts := ct.Snapshot(); len(hosts) > 0 {
			for i := range hosts {
				hosts[i].LastErr = ""
			}
			body["connectivity"] = hosts
		}
	}
	writeJSON(w, http.StatusOK, body)
}

// handleShutdown serves POST /api/shutdown (ADR-0029 D2): 202 Accepted,
// then the shutdown signal cmdServe selects on -- the same path SIGINT/
// SIGTERM take. The sync.Once makes repeat calls during shutdown
// idempotent: they still get their 202, and closing the channel twice
// (which would panic) is impossible. Only POST reaches this handler; the
// mux pattern routes every other method away from it, and
// auth.RequireToken has already rejected unauthenticated callers.
func (s *Server) handleShutdown(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "shutting-down"})
	s.shutdownOnce.Do(func() { close(s.shutdownCh) })
}

// handleDrain serves POST /api/drain (#1207): immediately stops admitting new
// runs (run.start queues instead of starting), then signals cmdServe to wait
// for in-flight runs up to the requested timeout before shutting down.
func (s *Server) handleDrain(w http.ResponseWriter, r *http.Request) {
	timeout := DefaultDrainTimeout
	if raw := strings.TrimSpace(r.URL.Query().Get("timeout")); raw != "" {
		d, err := time.ParseDuration(raw)
		if err != nil || d <= 0 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid timeout duration"})
			return
		}
		timeout = d
	}
	s.runs.BeginDrain()
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "draining", "timeout": timeout.String()})
	s.drainOnce.Do(func() {
		s.drainCh <- timeout
		close(s.drainCh)
	})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

// SetTailscaleManager attaches the exact listener identity used for admission.
func (s *Server) SetTailscaleManager(manager *TailscaleManager) {
	s.direct.mu.Lock()
	defer s.direct.mu.Unlock()
	s.direct.tailscale = manager
}

// ArmPassword arms password authentication without restarting listeners.
func (s *Server) ArmPassword(hash string) {
	s.direct.SetPasswordHash(hash)
	if m := s.direct.tailscaleManager(); m != nil {
		m.DropConnections() // admitted without a password: they sign in again
	}
}

// HasPassword reports the live authentication state.
func (s *Server) HasPassword() bool { return s.direct.HasPassword() }
