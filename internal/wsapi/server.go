package wsapi

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/spacingmind/smind/internal/connectivity"
	"github.com/spacingmind/smind/internal/toolsets"
	"log"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
	"github.com/spacingmind/smind/internal/accounts"
	"github.com/spacingmind/smind/internal/auth"
	"github.com/spacingmind/smind/internal/config"
	"github.com/spacingmind/smind/internal/forge"
	"github.com/spacingmind/smind/internal/gate"
	"github.com/spacingmind/smind/internal/ghctx"
	"github.com/spacingmind/smind/internal/gitstate"
	"github.com/spacingmind/smind/internal/history/native"
	"github.com/spacingmind/smind/internal/inbox"
	"github.com/spacingmind/smind/internal/knowledge"
	"github.com/spacingmind/smind/internal/mcpservers"
	"github.com/spacingmind/smind/internal/permpolicy"
	"github.com/spacingmind/smind/internal/plugins"
	"github.com/spacingmind/smind/internal/plugins/host"
	"github.com/spacingmind/smind/internal/plugins/skilldelivery"
	"github.com/spacingmind/smind/internal/profiles"
	"github.com/spacingmind/smind/internal/providers"
	"github.com/spacingmind/smind/internal/quota"
	"github.com/spacingmind/smind/internal/runhealth"
	"github.com/spacingmind/smind/internal/runs"
	"github.com/spacingmind/smind/internal/steward"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner"
	"github.com/spacingmind/smind/internal/terminal"
	"github.com/spacingmind/smind/internal/treechannel"
	"github.com/spacingmind/smind/internal/version"
	"github.com/spacingmind/smind/internal/workspace"
	"github.com/spacingmind/smind/internal/wsmode"
)

// Subprotocol is the WebSocket subprotocol every client may offer. Browsers
// cannot set an Authorization header on a WebSocket, so a session token (see
// internal/auth.SessionStore) travels as a second offered subprotocol,
// "smind.bearer.<token>"; the server always answers with Subprotocol itself,
// never the token, and never reads a session token from the URL (proxies log
// URLs).
const Subprotocol = "smind"

// BearerSubprotocolPrefix prefixes the token in the offered subprotocol.
const BearerSubprotocolPrefix = "smind.bearer."

// upgrader keeps gorilla's default CheckOrigin (a request with an Origin must
// be same-origin with its Host), ADR-0013 / ADR-0031 D8.
var upgrader = websocket.Upgrader{
	ReadBufferSize:  4096,
	WriteBufferSize: 4096,
	Subprotocols:    []string{Subprotocol},
}

// wsTransport adapts a real gorilla *websocket.Conn to Transport: it always
// sends text frames (the wire protocol is JSON text, per wsapi.go's doc
// comment) and discards the message type gorilla's ReadMessage returns,
// exactly as the pre-refactor conn.serve loop did.
type wsTransport struct {
	ws *websocket.Conn
	// writeTimeout bounds one write (0 = DefaultWriteTimeout): a peer that
	// stops reading fails the write, which closes the connection (#1374).
	writeTimeout time.Duration
}

// DefaultWriteTimeout is the per-message write deadline on /ws (#1374).
const DefaultWriteTimeout = 10 * time.Second

func (t wsTransport) Receive() ([]byte, error) {
	_, data, err := t.ws.ReadMessage()
	return data, err
}

func (t wsTransport) Send(data []byte) error {
	if t.writeTimeout <= 0 {
		t.writeTimeout = DefaultWriteTimeout
	}
	t.ws.SetWriteDeadline(time.Now().Add(t.writeTimeout))
	if err := t.ws.WriteMessage(websocket.TextMessage, data); err != nil {
		// A deadline-exceeded write leaves the stream corrupt: close it so
		// the read loop ends and the connection is torn down.
		t.ws.Close()
		return err
	}
	return nil
}

func (t wsTransport) Close() error { return t.ws.Close() }

// API bundles the /ws http.Handler with the registries New constructs
// internally, for callers that need to reach a registry directly rather
// than only through the wire protocol -- specifically, Runs.CloseAll and
// Terminals.CloseAll on graceful daemon shutdown, so no agent subprocess or
// PTY-backed shell outlives the daemon itself (each Registry's own CloseAll
// doc comment covers what "outlives" is verified to mean) -- and, via
// ServeTransport, for a non-WebSocket connection (a relay-bridged mobile
// session) to reach the exact same RPC dispatch table a browser tab's /ws
// connection uses. Every other caller (existing tests, wsclient) only needs
// the http.Handler and should keep using Handler below.
type API struct {
	// toolGuard checks run-scoped results with the run's content guardrail (#1155).
	toolGuard     *toolGuard
	humanPresence *humanPresence
	daemonHooks   *daemonHooks
	clones        *cloneHost
	// gate derives the picker gates (provider_gate.go).
	gate *gateSource

	Handler   http.Handler
	Runs      *runs.Registry
	Pruner    *runs.Pruner
	Terminals *terminal.Registry

	// requestLog records one JSON line per wsapi dispatch (issue #1415); nil disables it.
	requestLog *RequestLog

	automations *automationHost
	workflows   *workflowHost
	knowledge   *knowledge.Service
	browser     *browserHost
	inbox       *inboxHost
	policySweep *policySweeper
	// fleetAuditSweep stops the fleet audit sweeper, fleetWallSweep the
	// wall-limit sweeper and fleetIdemSweep the idempotency sweeper; all
	// nil until SetFleet enables their layer.
	fleetAuditSweep func()
	fleetWallSweep  func()
	fleetIdemSweep  func()
	// wm and runner are the workspace manager and task runner newAPI was
	// built with; the fleet write backend (fleet_write.go) drives the
	// callee's own tasks and runs through them, which is why they stay
	// reachable here after SetFleet.
	wm     *workspace.Manager
	runner *taskrunner.Runner
	hs     map[string]handlerFunc
	// heavyReadLimit is the per-connection heavy-read cap (issue #1374);
	// 0 means DefaultHeavyReadLimit.
	heavyReadLimit int
	// writeTimeout is the /ws write deadline; 0 = DefaultWriteTimeout.
	writeTimeout time.Duration
	plugins      *plugins.Manager
	// pluginEvents publishes plugin.updated and the owned-row diffs.
	pluginEvents *pluginEvents
	admit        *seatAdmission
	bus          *eventBus
	// jb is the journal-fed bus consumer (journal_bus.go); jbState its flag state.
	jb      *journalBus
	jbState journalBusState
	// stalled feeds task.tree's stalled marker (SetStalledSource).
	stalled *stalledSource
	// treeLimiter enforces the per-tree post rate cap (E9, #1278).
	treeLimiter *treechannel.Limiter
	// treeNarrator keeps the per-root tree channel overview (E9, #1278).
	treeNarrator *treechannel.Narrator

	// config reload state.
	configPrev    map[string]string
	configPrevCfg config.Config
	// configReloadMu serialises config.reload read-compare-apply-store sequences.
	configReloadMu sync.Mutex
	// configReloadApplyHook is the test seam (replaces the old package global).
	configReloadApplyHook func(key, oldVal, newVal string) error
	// ConfigReloadApplyHook is the exported alias of the test seam.
	ConfigReloadApplyHook func(key, oldVal, newVal string) error
	quotaPoller           *quota.Poller
	passive               *quota.Passive
	reloadStall           func(int) error
	// healthLimits are the live run-health thresholds (#1351).
	healthLimits *runhealth.Limits
	// ConfigReloadHandlers overrides the live apply function per key (tests).
	ConfigReloadHandlers map[string]func(*API, string, string, string, config.Config) error
	git                  *gitstate.Service
	focus                *focusRegistry
	prFocus              *focusRegistry
	info                 *DaemonInfo
	// pushRegistered reports whether a device has a push registration; set by SetPush when enabled.
	pushRegistered func(string) bool
	// clientViews serves client.view.* (#1143); SetRelayDevices hooks device revocation into it.
	clientViews *clientViewHost

	// connectivity tracks provider-host reachability (#1387); prober runs the
	// probe loop once StartConnectivityProbes starts it.
	connectivity *connectivity.Tracker
	proberMu     sync.Mutex
	// hostStop stops the hostwatch persistence loop (#1459).
	hostMu   sync.Mutex
	hostStop func()
	// criteria measures goals (#1576); criteriaStop stops its schedule.
	criteria     *criteriaRunner
	criteriaMu   sync.Mutex
	criteriaStop func()
	// plans applies approved goal plans (#1578); plansStop stops its loop.
	plans     *planApplier
	plansMu   sync.Mutex
	plansStop func()
	// digest writes the daily goal digest and goal alerts (#1582);
	// digestStop stops its loop.
	digest     *goalDigester
	digestMu   sync.Mutex
	digestStop func()
	// autoEnqueue enqueues merge-ready pull requests (#1420);
	// autoEnqueueStop stops its loop.
	autoEnqueue     *autoEnqueuer
	autoEnqueueMu   sync.Mutex
	autoEnqueueStop func()
	// goalRunner passes over active goals (#1580); goalRunnerStop stops
	// its loop.
	goalRunner     *goalRunner
	goalRunnerMu   sync.Mutex
	goalRunnerStop func()

	prober *connectivity.Prober

	// github backs forge.search (SetGithubClient).
	github *githubHolder

	// forgeAuth backs forge.status/setToken/logout and the https credential
	// helper for the daemon's own git network calls.
	forgeAuth *forgeAuth

	// learning backs the human-only learning.* RPCs (SetLearning).
	learning *learningHost

	// fleet is the ADR-0048 callee side; nil until SetFleet.
	fleet *fleetHost

	// authorize decides whether a /ws upgrade may proceed. New installs the
	// legacy rule (the daemon token in the "token" query parameter);
	// SetAuthorizer or SetAuthorizerWithPrincipal replaces it. Set before the
	// first request is served.
	authorize          func(*http.Request) bool
	authorizePrincipal func(*http.Request) (auth.Principal, bool)
	rolesEnabled       bool

	// connsMu guards conns and closing: the live /ws connections, and whether
	// CloseConnections has run (later upgrades are closed immediately).
	connsMu sync.Mutex
	conns   map[*websocket.Conn]struct{}
	closing bool
}

// StartGitState runs the git state service's loop (ADR-0039 §4) until ctx is
// done or the returned stop func is called. The loop does nothing while no
// connection is subscribed to task.git.
func (a *API) StartGitState(ctx context.Context) (stop func()) {
	a.git.Start(ctx)
	return a.git.Stop
}

// Close stops every still-running agent run and terminal session the API
// owns and waits for their goroutines to finish (runs.Registry.CloseAll,
// terminal.Registry.CloseAll). Call it after the HTTP server stops
// accepting connections and before the store closes, so no background
// writer is left touching the database or a worktree directory.
func (a *API) Close() {
	a.StopConnectivityProbes()
	a.StopHostWatch()
	a.StopGoalCriteria()
	a.StopGoalPlans()
	a.StopGoalDigest()
	a.StopAutoEnqueue()
	a.StopGoalRunner()
	a.clones.close()
	a.inbox.stop()
	a.policySweep.stop()
	a.gate.close()
	if a.fleetAuditSweep != nil {
		a.fleetAuditSweep()
	}
	if a.fleetWallSweep != nil {
		a.fleetWallSweep()
	}
	if a.fleetIdemSweep != nil {
		a.fleetIdemSweep()
	}
	a.StopPlugins()
	a.git.Stop()
	a.browser.close()
	a.Runs.CloseAll()
	a.Terminals.CloseAll()
	if a.requestLog != nil {
		_ = a.requestLog.Close()
	}
}

// SetAuthorizer replaces the /ws admission rule. internal/server uses it to
// accept session tokens (direct connections with a password, ADR-0031 D8) and
// to keep the daemon-token query rule for true loopback callers only. It is not
// safe to call while requests are being served.
func (a *API) SetAuthorizer(fn func(*http.Request) bool) {
	a.authorize = fn
	a.authorizePrincipal = nil
}

// SetAuthorizerWithPrincipal replaces the /ws admission rule with one that also
// returns the authenticated caller Principal (Issue #1299). Set before the first
// request is served.
func (a *API) SetAuthorizerWithPrincipal(fn func(*http.Request) (auth.Principal, bool)) {
	a.authorizePrincipal = fn
}

// SetRolesEnabled turns optional user/role enforcement on or off for all
// connections served by this API (Issue #1299). Default false. Set before the
// first request is served.
func (a *API) SetRolesEnabled(on bool) { a.rolesEnabled = on }

// SetRequestLog installs the wsapi request logger (issue #1415). nil disables it.
func (a *API) SetRequestLog(l *RequestLog) { a.requestLog = l }

// CloseRequestLog flushes and closes the wsapi request log, if configured.
func (a *API) CloseRequestLog() {
	if a.requestLog != nil {
		_ = a.requestLog.Close()
	}
}

// ServeTransport serves one RPC connection to completion over tr (channel
// "e2ee": a relay-bridged session) -- same
// handler dispatch table and event subscription as a WebSocket /ws
// connection, just over a different Transport. It blocks until tr's
// connection ends (a read error) or ctx is cancelled, exactly like a
// WebSocket connection's conn.serve. Used both by New's own /ws handler
// (via wsTransport) and by a relay bridge (cmd/smind) wrapping a
// *client.DataConn, so a mobile-originated request gets the same answer a
// browser tab's would.
func (a *API) ServeTransport(ctx context.Context, tr Transport) {
	a.serve(ctx, tr, false, RelayMaxMessage, "", ChannelE2EE, false, auth.Principal{})
}

// ServeDevice is ServeTransport for a relay session whose device proved its identity (device_hello): handlers see its device id in requestContext.deviceID.
func (a *API) ServeDevice(ctx context.Context, tr Transport, deviceID string) {
	a.serve(ctx, tr, false, RelayMaxMessage, deviceID, ChannelE2EE, false, auth.Principal{})
}

// ServeWithPrincipal serves one local connection bound to an explicit Principal
// (used by tests and direct-auth callers when optional roles are enabled).
func (a *API) ServeWithPrincipal(ctx context.Context, tr Transport, ch Channel, strict bool, p auth.Principal) {
	a.serve(ctx, tr, true, DirectMaxMessage, "", ch, strict, p)
}

// serveLocal is ServeTransport for the token-authenticated /ws connection:
// the one surface allowed to administer the daemon itself (relay.device.*).
func (a *API) serveLocal(ctx context.Context, tr Transport, ch Channel) {
	a.serveLocalStrict(ctx, tr, ch, false)
}

// serveLocal never claims the proxy-aware fact (strictLocal false: the safe default); serveLocalStrict is serveLocal with the proxy-aware fact of requestContext.strictLocal.
func (a *API) serveLocalStrict(ctx context.Context, tr Transport, ch Channel, strict bool) {
	a.serve(ctx, tr, true, DirectMaxMessage, "", ch, strict, auth.Principal{})
}

func (a *API) serve(ctx context.Context, tr Transport, local bool, maxMessage int, deviceID string, ch Channel, strict bool, principal auth.Principal) {
	c := newConn(tr, a.hs)
	c.local = local
	c.deviceID = deviceID
	c.channel = ch
	c.strictLocal = strict
	c.rolesEnabled = a.rolesEnabled
	c.principal = principal
	c.maxMessage = maxMessage
	c.heavyLimit = a.heavyReadLimit
	c.admit = a.admit
	c.guard = a.toolGuard
	c.runs = a.Runs // run-scoped identity is set later by session.identify
	c.reqLog = a.requestLog
	c.eventsSub = newSubscriber()
	c.eventsBus = a.bus
	c.eventsJournal = a.jb
	c.focus = a.focus
	c.prFocus = a.prFocus
	a.humanPresence.add(c)
	defer a.humanPresence.remove(c)
	c.serve(ctx)
}

// New builds the full /ws API: one shared *runs.Registry and one shared
// *terminal.Registry, both backed by db (see runs.New's and terminal.New's
// doc comments on the reconciliation/rehydration each performs
// synchronously here, so New itself can fail if that startup work does),
// for every connection the returned Handler accepts (see Handler's doc
// comment for why a Run or terminal session's lifetime must be independent
// of any one connection), plus the http.Handler itself.
// Option configures wsapi.NewWithOptions.
type Option func(*apiOptions)

type apiOptions struct {
	autoResumeAfterRestart bool
	heavyReadLimit         int
	writeTimeout           time.Duration
}

// WithAutoResumeAfterRestart sets whether interrupted runs with no side
// effects are automatically resumed once at startup (#1207). Default false.
func WithAutoResumeAfterRestart(on bool) Option {
	return func(o *apiOptions) { o.autoResumeAfterRestart = on }
}

// WithHeavyReadLimit sets the per-connection cap on concurrently running
// heavy reads (issue #1374). n <= 0 keeps DefaultHeavyReadLimit (the
// Human-decided 4).
func WithHeavyReadLimit(n int) Option {
	return func(o *apiOptions) { o.heavyReadLimit = n }
}

// WithWriteTimeout sets the /ws per-message write deadline (#1374); d <= 0
// keeps DefaultWriteTimeout.
func WithWriteTimeout(d time.Duration) Option {
	return func(o *apiOptions) { o.writeTimeout = d }
}

func New(wm *workspace.Manager, acctReg *accounts.Registry, runner *taskrunner.Runner, db *store.Store, token string) (*API, error) {
	return newAPI(wm, acctReg, runner, db, token, gitOptions{}, apiOptions{})
}

// NewWithOptions is New with optional daemon startup settings (such as
// orchestration.autoResumeAfterRestart).
func NewWithOptions(wm *workspace.Manager, acctReg *accounts.Registry, runner *taskrunner.Runner, db *store.Store, token string, opts ...Option) (*API, error) {
	var ao apiOptions
	for _, opt := range opts {
		opt(&ao)
	}
	return newAPI(wm, acctReg, runner, db, token, gitOptions{}, ao)
}

func newAPI(wm *workspace.Manager, acctReg *accounts.Registry, runner *taskrunner.Runner, db *store.Store, token string, gopts gitOptions, aopts apiOptions) (*API, error) {
	reg, err := runs.New(db)
	if err != nil {
		return nil, fmt.Errorf("wsapi: new: %w", err)
	}
	ct := connectivity.New()
	ct.OnUp(func(s connectivity.HostState) {
		if s.Provider != "" {
			_, _ = reg.ReleaseNetworkRetries(s.Provider)
		}
	})
	reg.SetConnectivity(ct)
	treg, err := terminal.New(db)
	if err != nil {
		return nil, fmt.Errorf("wsapi: new: %w", err)
	}
	profReg := profiles.New(db)
	mcpReg := mcpservers.New(db)
	bus := newEventBus()
	focus := newFocusRegistry()
	prFocus := newFocusRegistry()
	gh := &githubHolder{c: ghctx.New()}
	fauth := newForgeAuth(gh, bus)
	gitSvc := newGitService(wm, db, bus, focus, gh, reg, fauth.networkGit, gopts)
	fauth.git = gitSvc
	// task.create with a prNumber asks the same provider, looked up per
	// call, whether the PR comes from a fork (ADR-0039 section 7).
	wm.SetForge(func() forge.Provider {
		if gh.c == nil {
			return nil
		}
		return gh.c
	})
	// Archive's branch cleanup decides on the service's fresh snapshot, which
	// carries the poller's cached PR state (ADR-0039 section 9).
	wm.SetGitFacts(gitSvc.Fresh)
	wm.SetPRLookup(gitSvc.LookupPR)
	inboxRef := &atomic.Pointer[inboxHost]{}
	presence := &humanPresence{}
	wm.SetNotifier(busWorkspaceNotifier{bus: bus, db: db, git: gitSvc})
	reg.SetNotifier(busRunNotifier{bus: bus, db: db, git: gitSvc, inbox: inboxRef, presence: presence})
	profReg.SetNotifier(busProfileNotifier{bus: bus})
	mcpReg.SetNotifier(busMcpServerNotifier{bus: bus})

	// ADR-0021 §3/§5 & #1207: wire startup config and starter, reconcile
	// interrupted validations (#1204) before anything starts, run opt-in
	// auto-resume of eligible interrupted runs, deliver surviving queued
	// prompts, and finally announce any still-idle unnotified child runs.
	reg.SetAutoResumeAfterRestart(aopts.autoResumeAfterRestart)
	reg.SetStarter(wm, runner)
	valSvc := newValidationService(db, bus)
	reg.SetValidationMergeReady(func(v store.Validation) bool {
		view, err := valSvc.View(v.ID)
		return err == nil && view.MergeReady
	})
	valCI := func(ctx context.Context, taskID int64, sha string) (string, bool, error) {
		return validationCIGate(ctx, gitSvc, ghCIForge{gh}, db, taskID, sha)
	}
	valSeat := newValidationSeat(valSvc, wm, db, reg, runner, profReg, valCI)
	valSeat.reconcileAll()
	reg.ResumeInterruptedRuns()
	reg.DeliverQueued()
	// ADR-0024 §2: a prompt queued while a task's setup script ran is
	// delivered when setup finishes (ok or failed).
	wm.SetSetupFinishedHook(func(int64) { reg.DeliverQueued() })

	gs := newGateSource(acctReg, runner, reg, bus)
	reg.SetGate(gs.deriveFn)
	reg.SetFailureHook(gs.onFailure)
	reg.SetQuotaHook(gs.notifyIfChanged)
	acctReg.SetNotifier(busAccountNotifier{bus: bus, onChange: gs.credentialChanged})
	treeLim := treechannel.NewLimiter()
	treeNarr := treechannel.NewNarrator(db)
	pf := &preflightDeps{runner: runner, acctReg: acctReg, reg: reg, profReg: profReg, db: db, gate: gs, treeLim: treeLim}
	hs := methodHandlers(wm, acctReg, runner, reg, treg, profReg, mcpReg, db, gh, treeLim, treeNarr, pf)
	hs["profile.check"] = handleProfileCheck(pf)
	hs["provider.list"] = handleProviderList(runner, reg, gs, nil)
	info := newDaemonInfo(time.Now())
	for method, h := range gitHandlers(gitSvc, focus, prFocus) {
		hs[method] = h
	}
	for method, h := range prHandlers(wm, gitSvc, gh, reg, db) {
		hs[method] = h
	}
	for _, method := range []string{"task.commit", "task.stage", "task.setBase"} {
		hs[method] = invalidateAfter(hs[method], gitSvc)
	}
	// task.retrySetup carries the task as "id" and may clear untrusted_source,
	// which TaskGit.untrusted mirrors (ADR-0039 section 7).
	retrySetup := hs["task.retrySetup"]
	hs["task.retrySetup"] = func(ctx context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
		res, err := retrySetup(ctx, rc, raw)
		if err == nil {
			var p struct {
				ID int64 `json:"id"`
			}
			if json.Unmarshal(raw, &p) == nil && p.ID != 0 {
				gitSvc.Invalidate(p.ID)
			}
		}
		return res, err
	}
	stalled := &stalledSource{}
	hs["task.tree"] = handleTaskTree(db, reg, stalled)
	pruner := runs.NewPruner(reg, db, retentionDays)
	hs["runs.prune"] = handleRunsPrune(pruner)
	hs["config.get"] = handleConfigGet()
	hs["tools.list"] = handleToolsList()
	hooks := &daemonHooks{}
	hs["daemon.tailscale.get"] = handleTailscaleGet(hooks)
	hs["daemon.tailscale.set"] = handleTailscaleSet(hooks, func(key string) {
		bus.Publish(Event{Topic: TopicConfigUpdated, Payload: map[string]string{"key": key}})
	})
	hs["daemon.setPassword"] = handleDaemonSetPassword(hooks)
	hs["config.set"] = handleConfigSet(func(key string) {
		bus.Publish(Event{Topic: TopicConfigUpdated, Payload: map[string]string{"key": key}})
	})
	hs["doctor.sessions"] = handleDoctorSessions(db, runner)
	hs["db.compact"] = handleDBCompact(reg, db)
	hs["provider.setDefaultModel"] = handleProviderSetDefaultModel(runner, bus)
	hs["provider.setEnv"] = handleProviderSetEnv(runner, bus)
	hs["provider.setSecret"] = handleProviderSetSecret(runner, db, bus, nil)
	hs["provider.clearSecret"] = handleProviderClearSecret(runner, db, bus, nil)
	hs["provider.clearCooldown"] = handleProviderClearCooldown(runner, reg, bus)
	hs["provider.reload"] = handleProviderReload(runner, bus)
	hs["provider.addInstance"] = handleProviderAddInstance(runner, bus)
	hs["provider.updateInstance"] = handleProviderUpdateInstance(runner, bus)
	hs["provider.recipes"] = handleProviderRecipes()
	hs["provider.addFromRecipe"] = handleProviderAddFromRecipe(runner, db, bus)
	hs["provider.dirSuggestions"] = handleProviderDirSuggestions(runner, osDirLister{})
	pluginReg := newPluginRegistry() // bound to the handler map and bus below
	pluginMgr := plugins.New(plugins.Options{
		Home: config.Dir(), Store: db, Version: version.Version, Enabled: configPluginsEnabled,
		Host:            &host.Options{Registry: pluginReg}, // ADR-0042 Wave B: enabled process plugins run; their calls go through the plugin-scoped session (plugin_session.go)
		ValidateProfile: profReg.ValidateOwned,
		UserProfileNames: func() []string {
			rows, err := db.ListAgentProfiles()
			if err != nil {
				return nil
			}
			names := make([]string, len(rows))
			for i, p := range rows {
				names[i] = p.Name
			}
			return names
		},
	})
	// ADR-0042: the rows plugins contribute are derived from their manifests
	// while enabled (never written to the user's tables), so the one overlay
	// on the store reaches every registry over this db, the runner's included.
	db.SetOverlay(pluginMgr)
	profReg.SetSkillResolver(plugins.Resolver{M: pluginMgr})
	reg.SetPluginSkills(skilldelivery.New(pluginMgr, filepath.Join(config.Dir(), "plugin-projection")))
	pluginEv := newPluginEvents(bus, pluginMgr)
	pluginEv.runs = reg
	pluginEv.gate = gs
	gs.inactive = pluginMgr.InactiveProviders
	reg.SetPluginProviderState(pluginMgr.ProviderState)
	hs["provider.list"] = handleProviderList(runner, reg, gs, pluginMgr.InactiveProviders)
	// A plugin provider's secret joins the plugin log redactor the moment it is set.
	refreshPluginSecret := func(spec providers.Spec) {
		if spec.Plugin != "" {
			pluginMgr.RefreshProviderSecrets(spec.Plugin)
		}
		gs.notifyIfChanged()
	}
	hs["provider.setSecret"] = handleProviderSetSecret(runner, db, bus, refreshPluginSecret)
	hs["provider.clearSecret"] = handleProviderClearSecret(runner, db, bus, refreshPluginSecret)
	if runner != nil {
		pluginEv.providers = runner.Providers()
		pluginEv.syncProviders() // plugin providers join the registry once, after config.providers.custom
	}
	gs.seed()
	pluginMgr.SetOnChange(pluginEv.changed) // a crash, restart or failed breaker reaches clients as plugin.updated
	for method, h := range pluginHandlers(pluginMgr, pluginEv) {
		hs[method] = h
	}
	for method, h := range prWatchHandlers(&prWatchHost{db: db}) {
		hs[method] = h
	}
	automations := newAutomationHost(db, bus, config.Dir())
	for method, h := range automationHandlers(automations) {
		hs[method] = h
	}
	hs["skill.list"] = handleSkillList(pluginMgr)
	for method, h := range validationHandlers(valSvc) {
		hs[method] = h
	}
	hs["validation.request"] = valSeat.request
	for method, h := range lineStopHandlers(db, reg, bus) {
		hs[method] = h
	}
	for method, h := range memoryHandlers(db, reg, bus) {
		hs[method] = h
	}
	workflows := &workflowHost{db: db}
	for method, h := range workflowHandlers(workflows) {
		hs[method] = h
	}
	knowledgeSvc := knowledge.NewService(db, knowledge.Options{})
	for method, h := range knowledgeHandlers(db, knowledgeSvc) {
		hs[method] = h
	}
	stewardSvc := newStewardService(db, bus, valSvc)
	stewardH := newStewardHost(stewardHostOptions{Svc: stewardSvc, Rails: &steward.Rails{Store: db, Config: configSteward}, Collect: newStewardCollector(db, valSvc, gitSvc).withConfig(configSteward).collect, WM: wm, DB: db, Reg: reg, Runner: runner, ProfReg: profReg})
	for method, h := range stewardHandlers(stewardH) {
		hs[method] = h
	}
	reg.AddObserver(newStewardObserver(stewardH, db))
	hs["session.identify"] = handleSessionIdentify(reg)
	hs["session.projects"] = newSessionProjectsHost(wm, runner).handle
	browserH := newBrowserHost(db, reg)
	if runner != nil {
		browserH.reachList = runner.BrowserReachList
	}
	hs["browser.settings.get"] = browserLocalOnly("browser.settings.get", browserH.settingsGet)
	hs["browser.settings.set"] = browserLocalOnly("browser.settings.set", browserH.settingsSet)
	hs["browser.session.stop"] = browserLocalOnly("browser.session.stop", browserH.sessionStop)
	hs["browser.data.clear"] = browserLocalOnly("browser.data.clear", browserH.dataClear)
	reg.SetBrowserSockets(browserH)
	reg.SetBrowserGate(runs.StoreBrowserGate(db, func() bool { return browserH.killSwitch() }))
	reg.AddObserver(browserH)
	fleetEnabled, resetFleet := memoFleetEnabled(func() bool { return configFleetEnabled() })
	inboxH := newInboxHost(db, bus, reg, valSvc, stalled, fleetInboxPairs(db, fleetEnabled), gitSvc, fauth.provider, fleetEnabled, resetFleet)
	inboxRef.Store(inboxH)
	// #1420: the merge_ready row and the daemon's enqueuer read the task's
	// workspace integration branch (its default base).
	integration := func(ws store.Workspace) string { return wm.WorkspaceDefaultBase(ws) }
	inboxH.setIntegration(func(taskID int64) string {
		t, err := db.GetTask(taskID)
		if err != nil {
			return ""
		}
		ws, err := db.GetWorkspace(t.WorkspaceID)
		if err != nil {
			return ""
		}
		return integration(ws)
	})
	autoEnq := newAutoEnqueuer(db, latestValidationViews(db, valSvc), func(taskID int64) (*forge.PR, error) {
		tg, err := gitSvc.Get(taskID)
		if err != nil {
			return nil, err
		}
		return tg.PR, nil
	}, integration, fauth.provider, func(key string) {
		if err := inboxH.svc.Resolve([]string{key}, autoEnqueueActor); err != nil {
			log.Printf("auto-enqueue: resolve %q: %v", key, err)
		}
		inboxH.Poke()
	})
	origValPublish := valSvc.Publish
	valSvc.Publish = func(taskID, id int64, status string) {
		origValPublish(taskID, id, status)
		inboxH.Poke()
		autoEnq.Kick()
	}
	// The inbox's review rows come from the steward reviews: one current
	// (newest, finished) review per live task, with only the fields the
	// summary is allowed to carry.
	inboxH.setReviews(func() ([]inbox.Review, error) {
		views, err := stewardSvc.ListCurrent(200)
		if err != nil {
			return nil, err
		}
		taskArchived := map[int64]bool{}
		var out []inbox.Review
		for _, v := range views { // newest first
			if v.Status != "done" && v.Status != "blocked" {
				continue
			}
			archived, ok := taskArchived[v.TaskID]
			if !ok {
				t, err := db.GetTask(v.TaskID)
				archived = err != nil || t.ArchivedAt != nil
				taskArchived[v.TaskID] = archived
			}
			if archived {
				continue
			}
			failing := make([]string, 0, len(v.Gates))
			for _, g := range v.Gates {
				if g.Failing() {
					failing = append(failing, g.ID)
				}
			}
			var axes []inbox.ItemAxis
			for _, a := range v.Axes {
				axes = append(axes, inbox.ItemAxis{Axis: string(a.Axis), Verdict: a.SeatVerdict, Status: a.Status, Reason: a.BlockedReason})
			}
			out = append(out, inbox.Review{ID: v.ID, TaskID: v.TaskID, Verdict: v.Verdict, Status: v.Status, Stale: v.Stale,
				ValidationID: v.ValidationID, HeadSHA: v.HeadSHA, PRNumber: v.PRNumber, FailingGates: failing, CreatedAt: v.CreatedAt, Axes: axes})
		}
		return out, nil
	})
	// A landed review changes the inbox (a review row appears or replaces a
	// verdict row) and steward.updated alone does not re-derive it, so the
	// service's publish pokes the inbox too.
	origStewardPublish := stewardSvc.Publish
	stewardSvc.Publish = func(taskID, id int64, status string) {
		origStewardPublish(taskID, id, status)
		inboxH.Poke()
	}
	for method, h := range inboxHandlers(inboxH) {
		hs[method] = h
	}
	policyEngine := permpolicy.NewEngine(permpolicy.Options{
		Path: filepath.Join(config.Dir(), "steward", "policy.yaml"), Enabled: configStewardPolicyEnabled, Audit: db,
		SmindHome: config.Dir(), WorkspaceRules: wsmode.WorkspaceRules(db),
	})
	pf.policyEngine = policyEngine
	reg.SetPolicyEngine(policyEngine)
	valSvc.CommandPolicy = contractCommandPolicy(db, policyEngine)
	// Steward Mode (#1334, #1338): the approver reads each workspace's mode on
	// every ask, so a switch is live; Supervised workspaces never reach its
	// judge. In Steward Mode the model-backed Judge reads the task brief and
	// the ask detail and answers allow or deny with a one-line reason.
	reg.SetStewardApprover(wsmode.NewApprover(wsmode.Options{
		Store: db,
		Judge: wsmode.NewModelJudge(wsmode.ModelJudgeOptions{
			Complete: stewardModeCompleter(profReg, runner, config.Dir()),
		}),
		Brief: func(taskID int64) string { return wsmode.TaskBrief(db, taskID) },
		MaxPerHour: func() int {
			c, err := configSteward()
			if err != nil {
				return 0
			}
			return c.ModeMaxPerHour
		},
	}))
	for method, h := range workspaceModeHandlers(db) {
		hs[method] = h
	}
	for method, h := range workspaceSSHHandlers(db) {
		hs[method] = h
	}
	for method, h := range agentContextHandlers(db) {
		hs[method] = h
	}
	for method, h := range companyProfileHandlers(db) {
		hs[method] = h
	}
	for method, h := range goalHandlers(db) {
		hs[method] = h
	}
	plans := newPlanApplier(wm, db, fauth.provider)
	runnerG := newGoalRunner(db, plans.Kick, inboxH.Poke)
	runnerG.support = newSupportWatch(db, fauth.provider, wm, reg, runner)
	runnerG.reverts = newRevertWatch(db, fauth.provider)
	inboxH.goalAnswered = func() { plans.Kick(); runnerG.Kick() }
	bus.setWake(runnerG.wake)
	for method, h := range goalPassHandlers(db) {
		hs[method] = h
	}
	for method, h := range actionClassHandlers(db) {
		hs[method] = h
	}
	for method, h := range autoEnqueueHandlers(db, integration, autoEnq.Kick) {
		hs[method] = h
	}
	for method, h := range guardrailHandlers(db) {
		hs[method] = h
	}
	for method, h := range goalPlanHandlers(db, plans.Kick, inboxH.Poke) {
		hs[method] = h
	}
	digest := newGoalDigester(db, bus.Publish, inboxH.Poke)
	for method, h := range goalSeatHandlers(db, inboxH.Poke) {
		hs[method] = h
	}
	for method, h := range goalDraftHandlers(db, inboxH.Poke) {
		hs[method] = h
	}
	criteria := newCriteriaRunner(wm, db)
	for method, h := range goalCriteriaHandlers(criteria) {
		hs[method] = h
	}
	// ADR-0053: rebuild a finished run's history from the provider's own session
	// (the read contract that exposes it comes later). The reader may only open
	// files under the config roots the daemon launches providers with, and scrubs
	// the provider's secret values from what it returns.
	reg.SetRebuilder(native.New(native.Config{
		Roots: runner.SessionRoots,
		ACPReplay: func(ctx context.Context, ref native.Ref, maxBytes int64) ([]taskrunner.Event, error) {
			evs, err := runner.ReplayACPSession(ctx, taskrunner.Provider(ref.Provider), ref.SessionID, ref.Cwd, maxBytes)
			switch {
			case errors.Is(err, taskrunner.ErrACPNoLoadSession):
				return nil, native.ErrNoLoadSession
			case errors.Is(err, taskrunner.ErrACPSessionUnknown):
				return nil, native.ErrSessionUnknown
			case errors.Is(err, taskrunner.ErrACPReplayTooLarge):
				return nil, native.ErrReplayTooLarge
			}
			return evs, err
		},
		Scrub: func(provider, s string) string {
			for _, v := range runner.ProviderSecretValues(provider) {
				s = strings.ReplaceAll(s, v, "[redacted]")
			}
			return s
		},
	}))
	for method, h := range policyHandlers(policyEngine, db, wm.WorkspaceDefaultBase) {
		hs[method] = h
	}
	for method, h := range heredocRevealHandlers(reg, db) {
		hs[method] = h
	}
	policySweep := startPolicySweeper(db)
	admit := newSeatAdmission(reg, profReg, db)
	inboxH.admit = admit
	profileListRaw := hs["profile.list"] // the plugin session must not get the seat-filtered form
	hs["profile.list"] = admit.wrapProfileList(hs["profile.list"])
	// #1068 (ADR-0027 R6): the structured handoff pair. handoff.submit is a
	// reporting tool every contract run may call for its own run;
	// handoff.review records the Lead's accepted/rejected, with no
	// permission effect (the names deliberately match neither approve,
	// deny nor respond, ADR-0017 #1).
	bgate := newBuilderGate(wm, db)
	bgate.off = func() bool { return !reg.ToolOn(toolsets.BuilderGate) }
	hs["handoff.submit"] = handleHandoffSubmit(wm, reg, bgate)
	hs["handoff.review"] = handleHandoffReview(reg, admit, db)
	hs["review.labels.export"] = handleReviewLabelsExport(db)
	hs["handoff.show"] = handleHandoffShow(db)
	hs["daemon.info"] = handleDaemonInfo(info, reg)
	hs["run.attachment"] = handleRunAttachment(reg)
	hs["forge.repos"] = handleForgeRepos(gh)
	hs["forge.search"] = handleForgeSearch(wm, gh)
	hs["forge.status"] = handleForgeStatus(fauth)
	hs["forge.setToken"] = handleForgeSetToken(fauth)
	hs["forge.logout"] = handleForgeLogout(fauth)
	learning := newLearningHost(db, bus)
	for method, h := range learningHandlers(learning) {
		hs[method] = h
	}
	hs["workspace.delete"] = learning.beforeWorkspaceDelete(hs["workspace.delete"])
	clientViews := newClientViewHost(db)
	for method, h := range clientViewHandlers(clientViews) {
		hs[method] = h
	}
	for method, h := range appearanceHandlers(db) {
		hs[method] = h
	}
	pluginHS := make(map[string]handlerFunc, len(hs))
	for k, v := range hs {
		pluginHS[k] = v
	}
	pluginHS["profile.list"] = profileListRaw
	pluginReg.bind(pluginHS, bus)
	pluginReg.bindSender(&pluginSender{wm: wm, runner: runner, reg: reg, db: db, mgr: pluginMgr, lim: newSendLimiter()})
	pluginReg.bindPanels(panelDeclarations(pluginMgr))
	pluginReg.bindNotifier(&pluginNotifier{db: db, lim: newNoticeLimiter(), poke: inboxH.Poke})
	reg.SetLaunchHooks(pluginHooks{pluginMgr})
	reg.AddObserver(pluginHooks{pluginMgr})
	api := &API{toolGuard: &toolGuard{db: db, runs: reg}, daemonHooks: hooks, gate: gs, criteria: criteria, plans: plans, digest: digest, autoEnqueue: autoEnq, goalRunner: runnerG, inbox: inboxH, policySweep: policySweep, automations: automations, workflows: workflows, knowledge: knowledgeSvc, browser: browserH, plugins: pluginMgr, pluginEvents: pluginEv, Runs: reg, Pruner: pruner, Terminals: treg, hs: hs, admit: admit, bus: bus, jb: &journalBus{bus: bus, db: db, runState: reg.State}, stalled: stalled, info: info, learning: learning, clientViews: clientViews, github: gh, forgeAuth: fauth, git: gitSvc, focus: focus, prFocus: prFocus, conns: map[*websocket.Conn]struct{}{}, wm: wm, runner: runner, treeLimiter: treeLim, treeNarrator: treeNarr, heavyReadLimit: aopts.heavyReadLimit, writeTimeout: aopts.writeTimeout}
	api.connectivity = ct
	api.humanPresence = presence
	// Baseline for config.reload: the config the daemon started with.
	if cfg, err := config.Load(); err == nil {
		api.configPrevCfg = cfg
	} else {
		api.configPrevCfg = config.Default()
	}
	api.configPrev = map[string]string{}
	for _, ck := range config.ConfigKeys() {
		if ev, err := config.Effective(ck.Key); err == nil {
			api.configPrev[ck.Key] = ev.Value
		} else {
			api.configPrev[ck.Key] = ck.Default
		}
	}
	hs["config.reload"] = handleConfigReload(api, bus)
	api.healthLimits = runhealth.NewLimits(runhealth.FromConfig(api.configPrevCfg.Orchestration.Health))
	hs["run.health"] = handleRunHealth(db, api.healthLimits, api.connectivityHosts)
	api.clones = newCloneHost(wm)
	hs["workspace.clone"] = api.clones.start
	hs["workspace.clone.cancel"] = api.clones.cancel
	api.authorize = func(r *http.Request) bool {
		return subtle.ConstantTimeCompare([]byte(r.URL.Query().Get("token")), []byte(token)) == 1
	}
	api.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var principal auth.Principal
		var ok bool
		if api.authorizePrincipal != nil {
			principal, ok = api.authorizePrincipal(r)
		} else {
			ok = api.authorize(r)
		}
		if !ok {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}

		ws, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer ws.Close()
		api.connsMu.Lock()
		if api.closing {
			api.connsMu.Unlock()
			sendGoingAway(ws)
			return
		}
		api.conns[ws] = struct{}{}
		api.connsMu.Unlock()
		defer func() {
			api.connsMu.Lock()
			delete(api.conns, ws)
			api.connsMu.Unlock()
		}()
		// Gorilla answers an oversized message with close code 1009.
		ws.SetReadLimit(DirectMaxMessage)

		ch := ChannelOf(r)
		api.serve(r.Context(), wsTransport{ws: ws, writeTimeout: api.writeTimeout}, true, DirectMaxMessage, "", ch, ch == ChannelLoopback && auth.IsTrueLoopback(r), principal)
	})
	return api, nil
}

// sendGoingAway writes a 1001 close frame; errors are ignored (peer may be gone).
func sendGoingAway(ws *websocket.Conn) {
	_ = ws.WriteControl(websocket.CloseMessage,
		websocket.FormatCloseMessage(websocket.CloseGoingAway, "daemon shutting down"),
		time.Now().Add(time.Second))
}

// CloseConnections closes every live /ws connection with a 1001 (going away)
// close frame and makes later upgrades close immediately the same way. The
// daemon calls it first on shutdown so clients see the stop at once instead of
// after run teardown. Safe to call more than once.
func (a *API) CloseConnections() {
	a.connsMu.Lock()
	a.closing = true
	snapshot := make([]*websocket.Conn, 0, len(a.conns))
	for ws := range a.conns {
		snapshot = append(snapshot, ws)
	}
	a.connsMu.Unlock()
	for _, ws := range snapshot {
		sendGoingAway(ws)
		_ = ws.Close()
	}
}

// busWorkspaceNotifier adapts the shared event bus to workspace.Notifier,
// translating each Manager lifecycle notification into its ADR-0005/0009
// wire payload.
type busWorkspaceNotifier struct {
	bus *eventBus
	db  *store.Store
	git *gitstate.Service
}

// isSystemTask reports whether taskID is a hidden system task (ADR-0026);
// notifications about one are dropped. A lookup failure (e.g. the row was
// just deleted) counts as not-system so a user task's event is never lost.
func isSystemTask(db *store.Store, taskID int64) bool {
	if db == nil {
		return false
	}
	t, err := db.GetTask(taskID)
	return err == nil && t.Kind == store.TaskKindSystem
}

func (b busWorkspaceNotifier) NotifyTaskStatus(taskID int64, status string) {
	if isSystemTask(b.db, taskID) {
		return
	}
	b.bus.PublishNotifier(Event{Topic: TopicTaskStatus, Payload: taskStatusPayload{TaskID: taskID, Status: status}})
}

func (b busWorkspaceNotifier) NotifyWorkspaceCreated(w store.Workspace) {
	b.bus.PublishNotifier(Event{Topic: TopicWorkspaceCreated, Payload: workspaceCreatedPayload{Workspace: w}})
}

func (b busWorkspaceNotifier) NotifyWorkspaceDeleted(id int64) {
	b.bus.PublishNotifier(Event{Topic: TopicWorkspaceDeleted, Payload: workspaceDeletedPayload{ID: id}})
}

func (b busWorkspaceNotifier) NotifySpaceCreated(sp store.Space) {
	b.bus.PublishNotifier(Event{Topic: TopicSpaceCreated, Payload: spaceCreatedPayload{Space: sp}})
}

func (b busWorkspaceNotifier) NotifySpaceDeleted(id, workspaceID int64) {
	b.bus.PublishNotifier(Event{Topic: TopicSpaceDeleted, Payload: spaceDeletedPayload{ID: id, WorkspaceID: workspaceID}})
}

func (b busWorkspaceNotifier) NotifyTaskCreated(t store.Task) {
	if t.Kind == store.TaskKindSystem {
		return
	}
	b.bus.PublishNotifier(Event{Topic: TopicTaskCreated, Payload: taskCreatedPayload{Task: t}})
}

func (b busWorkspaceNotifier) NotifyTaskUpdated(t store.Task) {
	if t.Kind == store.TaskKindSystem {
		return
	}
	b.bus.PublishNotifier(Event{Topic: TopicTaskUpdated, Payload: taskUpdatedPayload{Task: t}})
}

func (b busWorkspaceNotifier) NotifyTaskArchived(t store.Task) {
	b.git.Drop(t.ID)
	if t.Kind == store.TaskKindSystem {
		return
	}
	b.bus.PublishNotifier(Event{Topic: TopicTaskArchived, Payload: taskArchivedPayload{Task: t}})
}

func (b busWorkspaceNotifier) NotifyTaskDeleted(id, workspaceID int64, spaceID *int64) {
	b.git.Drop(id)
	if isSystemTask(b.db, id) {
		return
	}
	b.bus.PublishNotifier(Event{Topic: TopicTaskDeleted, Payload: taskDeletedPayload{ID: id, WorkspaceID: workspaceID, SpaceID: spaceID}})
}

func (b busWorkspaceNotifier) NotifyChatCreated(c store.Chat) {
	if isSystemTask(b.db, c.TaskID) {
		return
	}
	b.bus.PublishNotifier(Event{Topic: TopicChatCreated, Payload: chatCreatedPayload{Chat: chatViewOf(b.db, c)}})
}

func (b busWorkspaceNotifier) NotifyChatUpdated(c store.Chat) {
	if isSystemTask(b.db, c.TaskID) {
		return
	}
	b.bus.PublishNotifier(Event{Topic: TopicChatUpdated, Payload: chatUpdatedPayload{Chat: chatViewOf(b.db, c)}})
}

func (b busWorkspaceNotifier) NotifyChatArchived(c store.Chat) {
	if isSystemTask(b.db, c.TaskID) {
		return
	}
	b.bus.PublishNotifier(Event{Topic: TopicChatArchived, Payload: chatArchivedPayload{Chat: c}})
}

// busAccountNotifier adapts the shared event bus to accounts.Notifier,
// translating each Registry lifecycle notification into its ADR-0015 wire
// payload -- the accountResult snapshot for account.updated (never a bare
// store.Account, so no credential_data can ride along), just the id for
// account.removed.
type busAccountNotifier struct {
	bus *eventBus
	// onChange, when set, runs after each account change (the picker gate's
	// recent-failure marks and gates depend on credentials).
	onChange func()
}

func (b busAccountNotifier) NotifyAccountUpdated(a store.Account) {
	result := accountResult{
		ID: a.ID, Provider: a.Provider, Label: a.Label, CredentialType: a.CredentialType,
		CreatedAt: a.CreatedAt.Format(time.RFC3339), UpdatedAt: a.UpdatedAt.Format(time.RFC3339),
	}
	b.bus.Publish(Event{Topic: TopicAccountUpdated, Payload: accountUpdatedPayload{Account: result}})
	if b.onChange != nil {
		b.onChange()
	}
}

func (b busAccountNotifier) NotifyAccountRemoved(id int64) {
	b.bus.Publish(Event{Topic: TopicAccountRemoved, Payload: accountRemovedPayload{ID: id}})
	if b.onChange != nil {
		b.onChange()
	}
}

// busProfileNotifier adapts the shared event bus to profiles.Notifier,
// translating each Registry lifecycle notification into its ADR-0014 wire
// payload -- mirrors busWorkspaceNotifier's shape.
type busProfileNotifier struct {
	bus *eventBus
}

func (b busProfileNotifier) NotifyProfileCreated(p store.AgentProfile) {
	b.bus.Publish(Event{Topic: TopicProfileCreated, Payload: profileCreatedPayload{Profile: p}})
}

func (b busProfileNotifier) NotifyProfileUpdated(p store.AgentProfile) {
	b.bus.Publish(Event{Topic: TopicProfileUpdated, Payload: profileUpdatedPayload{Profile: p}})
}

func (b busProfileNotifier) NotifyProfileDeleted(id int64) {
	b.bus.Publish(Event{Topic: TopicProfileDeleted, Payload: profileDeletedPayload{ID: id}})
}

// busMcpServerNotifier adapts the shared event bus to mcpservers.Notifier,
// translating each Registry lifecycle notification into its ADR-0018 wire
// payload -- mirrors busProfileNotifier's shape, redacting env/headers via
// mcpServerResultFrom on every publish (created/updated, including the
// setEnabled toggle, which also calls NotifyMcpServerUpdated).
type busMcpServerNotifier struct {
	bus *eventBus
}

func (b busMcpServerNotifier) NotifyMcpServerCreated(m store.McpServer) {
	b.bus.Publish(Event{Topic: TopicMcpServerCreated, Payload: mcpServerCreatedPayload{Server: mcpServerResultFrom(m)}})
}

func (b busMcpServerNotifier) NotifyMcpServerUpdated(m store.McpServer) {
	b.bus.Publish(Event{Topic: TopicMcpServerUpdated, Payload: mcpServerUpdatedPayload{Server: mcpServerResultFrom(m)}})
}

func (b busMcpServerNotifier) NotifyMcpServerDeleted(id int64) {
	b.bus.Publish(Event{Topic: TopicMcpServerDeleted, Payload: mcpServerDeletedPayload{ID: id}})
}

// busRunNotifier adapts the shared event bus to runs.Notifier, translating
// each Registry lifecycle notification into its ADR-0005 wire payload.
type busRunNotifier struct {
	presence *humanPresence
	bus      *eventBus
	db       *store.Store
	git      *gitstate.Service
	inbox    *atomic.Pointer[inboxHost]
}

func (b busRunNotifier) pokeInbox() {
	if b.inbox != nil {
		if h := b.inbox.Load(); h != nil {
			h.Poke()
		}
	}
}

func (b busRunNotifier) NotifyRunStatus(s runs.RunStatus) {
	if s.Purpose != "" {
		return
	}
	// A run starting blocks Create PR (run_active); one ending may have
	// changed the branch.
	b.git.Invalidate(s.TaskID)
	b.bus.PublishNotifier(Event{Topic: TopicRunStatus, Payload: runStatusPayloadOf(s)})
}

// runStatusPayloadOf is the run.status wire payload for s; the notifier and the
// journal consumer share it so both paths send the same bytes.
func runStatusPayloadOf(s runs.RunStatus) runStatusPayload {
	return runStatusPayload{
		RunID: s.ID, TaskID: s.TaskID, ChatID: s.ChatID, Status: string(s.Status),
		StopReason: s.StopReason, Disposition: s.Disposition, SideEffects: s.SideEffects, Err: s.Err,
		TraceID:     s.TraceID,
		FailureKind: s.FailureKind, Window: s.FailureWindow, ResetAt: runs.FailureResetRFC3339(s), ResetInferred: s.FailureResetInferred,
		Action:  s.FailureAction,
		BaseSHA: derefStr(s.BaseSHA), HeadSHA: derefStr(s.HeadSHA), Dirty: s.Dirty,
		ProfileID: s.ProfileID, FailoverOf: s.FailoverOf, Carry: s.Carry,
		AppliedEffort: s.AppliedEffort, EffortUnconfirmed: s.EffortUnconfirmed,
	}
}

func (b busRunNotifier) NotifyRunFailover(fromRunID, toRunID string, taskID, toChatID int64) {
	if isSystemTask(b.db, taskID) {
		return
	}
	b.bus.PublishNotifier(Event{Topic: TopicRunFailover, Payload: runFailoverPayload{
		FromRunID: fromRunID, ToRunID: toRunID, TaskID: taskID, ToChatID: toChatID,
	}})
}

func (b busRunNotifier) NotifyPermissionPending(runID string, taskID, chatID int64, requestID, summary string, options []taskrunner.PermissionOption) {
	if isSystemTask(b.db, taskID) {
		return
	}
	b.bus.Publish(Event{Topic: TopicPermissionPending, Payload: permissionPendingPayload{
		RunID: runID, TaskID: taskID, ChatID: chatID, RequestID: requestID, Summary: summary,
		Options: toPermissionOptionParams(options),
	}})
	b.pokeInbox()
}

func (b busRunNotifier) NotifyPermissionResolved(runID string, taskID, chatID int64, requestID, optionID, reason string) {
	if isSystemTask(b.db, taskID) {
		return
	}
	b.bus.Publish(Event{Topic: TopicPermissionResolved, Payload: permissionResolvedPayload{
		RunID: runID, TaskID: taskID, ChatID: chatID, RequestID: requestID, OptionID: optionID, Reason: reason,
	}})
	b.pokeInbox()
}

func (b busRunNotifier) NotifyQuestionPending(runID string, taskID, chatID int64, requestID string, req taskrunner.QuestionRequest) {
	if isSystemTask(b.db, taskID) {
		return
	}
	b.bus.Publish(Event{Topic: TopicQuestionPending, Payload: questionPendingPayload{
		RunID: runID, TaskID: taskID, ChatID: chatID, RequestID: requestID, Request: req,
	}})
	b.pokeInbox()
}

func (b busRunNotifier) NotifyQuestionResolved(runID string, taskID, chatID int64, requestID, reason string) {
	if isSystemTask(b.db, taskID) {
		return
	}
	b.bus.Publish(Event{Topic: TopicQuestionResolved, Payload: questionResolvedPayload{
		RunID: runID, TaskID: taskID, ChatID: chatID, RequestID: requestID, Reason: reason,
	}})
	b.pokeInbox()
}

func (b busRunNotifier) NotifyChatQueueUpdated(chatID int64, items []store.ChatQueueItem) {
	if b.db != nil {
		if c, err := b.db.GetChat(chatID); err == nil && isSystemTask(b.db, c.TaskID) {
			return
		}
	}
	b.bus.PublishNotifier(Event{Topic: TopicChatQueueUpdated, Payload: chatQueueUpdatedPayload{
		ChatID: chatID, Items: toChatQueueItemParams(items),
	}})
}

// Handler returns the http.Handler for the /ws endpoint alone -- a thin
// wrapper over New for callers that don't need direct registry access.
// See New's doc comment for what it wires up; see API's doc comment for
// why a separate constructor exists at all.
//
// Each accepted connection gets its own conn (see conn.go) serving requests
// until the client disconnects; conn.serve blocks for the connection's
// whole lifetime, so this handler doesn't return until then.
//
// All connections Handler accepts share one *runs.Registry, since a Run
// started on one connection (via task.prompt or a future run.start) must
// be reachable from any other connection's run.list/run.attach/run.logs/
// run.stop -- that's the whole point of tracking it server-side instead of
// inline in the request that started it. The same reasoning applies to the
// shared *terminal.Registry for terminal.create/attach/write/resize/close/
// list.
func Handler(wm *workspace.Manager, acctReg *accounts.Registry, runner *taskrunner.Runner, db *store.Store, token string) (http.Handler, error) {
	api, err := New(wm, acctReg, runner, db, token)
	if err != nil {
		return nil, err
	}
	return api.Handler, nil
}

// AttachGateWindows gives the picker gate the router's cache-only account
// window verdict. Call it before the API serves any connection.
func (a *API) AttachGateWindows(w gate.WindowReader) {
	if a.gate != nil {
		a.gate.SetWindows(w)
	}
}
