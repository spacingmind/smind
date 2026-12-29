package runs

import (
	"container/list"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"runtime/debug"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/spacingmind/smind/internal/attach"
	"github.com/spacingmind/smind/internal/config"
	"github.com/spacingmind/smind/internal/connectivity"
	"github.com/spacingmind/smind/internal/crash"
	"github.com/spacingmind/smind/internal/gate"
	"github.com/spacingmind/smind/internal/guardrail"
	"github.com/spacingmind/smind/internal/history/native"
	"github.com/spacingmind/smind/internal/memscope"
	"github.com/spacingmind/smind/internal/permpolicy"
	"github.com/spacingmind/smind/internal/providers"
	"github.com/spacingmind/smind/internal/runs/failure"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner"
	"github.com/spacingmind/smind/internal/trace"
	"github.com/spacingmind/smind/internal/workspace"
)

// finishedRetentionCap bounds how many finished runs' METADATA the Registry
// keeps in memory: once more than this many runs have finished, the oldest
// finished ones (by finish order) are evicted -- their entries removed from
// the registry (run.list no longer shows them). History/Subscribe/Tail on such
// a run are still served, complete, from the store.
//
// It is the secondary bound. What bounds memory is the byte budget on resident
// finished-run history (hist.go, DefaultHistoryBudget): a run's event history
// is not loaded at startup and is dropped (not truncated) from the oldest-used
// finished run first once the budget is exceeded. Running runs are never
// touched, so a run's own output is never silently incomplete.
const finishedRetentionCap = 200

// ChatBusyError is the "one running run per chat" rejection (ADR-0016
// §4): a typed error so the queue's delivery path can distinguish "someone
// else won the race" (leave the item queued; that run's finish will
// deliver) from a real validation failure (cancel the item). Its text is
// byte-identical to the pre-queue error, so old clients see no change.
type ChatBusyError struct {
	ChatID int64
	RunID  string
}

func (e *ChatBusyError) Error() string {
	return fmt.Sprintf("runs: start: chat %d already has a running run (%s)", e.ChatID, e.RunID)
}

// defaultPermissionTimeout is how long an unanswered permission request waits
// before being held for the Human (or rejected when onAskTimeout is deny).
// Unattended held asks have a separate escalation wait; escalation never
// answers them.
const defaultPermissionTimeout = 5 * time.Minute

// Registry owns the lifetime of every Run started through it: Start
// launches a Run's background goroutine (outliving whatever request
// called Start), and Subscribe/History/Stop/List let any caller -- on any
// connection, at any later time -- observe or stop it by ID.
type Registry struct {
	restartResumeOnce sync.Once
	heldAskWait       atomic.Int64
	mu                sync.Mutex
	runs              map[string]*run

	// finishWG counts finish calls in flight; CloseAll waits for it so a
	// finish that already published "done" still completes before the store
	// is closed. finishStage is a test hook (nil in production), set before
	// any run starts.
	finishWG    sync.WaitGroup
	finishStage func(stage string)
	// forwardHook is a test hook (nil in production): drive's event forwarder
	// calls it for every event before recording it, so a test can force a
	// panic there.
	forwardHook func(e taskrunner.Event)
	// testSteer replaces the provider steer write (nil in production).
	testSteer func(ctx context.Context, chatID int64, provider taskrunner.Provider, text string) (taskrunner.SteerAck, error)
	// turnCaptureTimeout overrides the snapshot budget in tests (0 = default).
	turnCaptureTimeout time.Duration

	// browserGate answers "may a run of this workspace get the browser?" (the
	// workspace switch, a later PR); nil means no. Guarded by mu.
	browserGate func(workspaceID int64) bool
	// browserSockets opens the per-run browser sockets (nil: no run gets the row). Guarded by mu.
	browserSockets BrowserSockets
	// bgRuns is the per-run state of the browser permission gate (grants, denial
	// limiter), keyed by run id. Guarded by bgMu.
	bgMu   sync.Mutex
	bgRuns map[string]*browserRunState

	// traceMu guards traceCfg. traceCfg is the live tracing config.
	traceMu  sync.Mutex
	traceCfg config.TracingConfig

	providerQuota ProviderQuota // guarded by mu
	// providerUsageRecorder stores passive CLI rate-limit signals per instance.
	providerUsageRecorder ProviderUsageRecorder // guarded by mu
	// gateFn, failureHook and quotaHook: the picker gate wiring (cooldown_window.go), guarded by mu.
	gateFn      func(provider string, now time.Time) *gate.Gate
	failureHook func(provider, model, kind string)
	quotaHook   func()
	// pluginProviderStateFn classifies why a missing "<plugin>/<provider>" id
	// is unavailable ("disabled", "global_off", "removed", "invalid"). Guarded by mu.
	pluginProviderStateFn func(providerID string) (pluginID, state string, ok bool)

	// attachStore holds queued prompts' attachment sets (ADR-0038); nil
	// when the feature is off. Guarded by mu.
	attachStore *attach.Store

	// connectivity tracks provider-host reachability; nil disables the feature.
	// Guarded by mu.
	connectivity *connectivity.Tracker

	// finishedOrder records finished run IDs in finish order, so eviction
	// (see finishedRetentionCap) always drops the oldest first.
	finishedOrder []string
	// hist tracks which finished runs' histories are resident (hist.go). Guarded by mu.
	hist histState
	// retentionDays is the configured retention shown in a pruned run's marker (0 = unknown). Guarded by mu.
	retentionDays int
	// histLoadHook, when non-nil, runs before each store load of a finished
	// run's history. A test seam (hist_test.go) to hold a load open; nil in production.
	histLoadHook func()

	// rebuilder reads a finished run's full history from the provider's own
	// session (rebuild.go); nil = none can be rebuilt. Guarded by mu.
	rebuilder *native.Rebuilder
	// rcache holds rebuilt histories (rebuild_cache.go); it has its own lock.
	rcache rebuildCache
	// acp tracks the in-flight loads of ACP histories (acp_load.go); own lock.
	acp acpLoads
	// systemFinishedOrder is finishedOrder for system runs (see retain).
	systemFinishedOrder []string

	// noProgressThreshold is how long a running run may loop with no meaningful
	// progress before TaskRunFacts reports no_progress. 0 disables. Guarded by mu.
	noProgressThreshold time.Duration
	// noProgressNanos mirrors noProgressThreshold for record, which reads it
	// while holding r.mu (never reg.mu: the lock order is reg.mu then r.mu).
	noProgressNanos atomic.Int64
	// routeFloorBits is math.Float64bits of orchestration.routeConfidenceFloor
	// (#1280); 0 = off. Atomic: run.start reads it without reg.mu.
	routeFloorBits atomic.Uint64
	// loopCfg is the repeat-loop detector setting (#1282); nil or repeats 0 = off.
	loopCfg atomic.Pointer[loopConfig]
	// memoryCfg is orchestration.memory (#1293); nil = the defaults.
	memoryCfg atomic.Pointer[MemorySettings]
	// toolSwitch answers which optional tool sets are on; nil = all of them.
	toolSwitch atomic.Pointer[func(string) bool]
	// maxExchanges caps agent sends between one parent and child task (#1282); 0 = off.
	maxExchanges atomic.Int64
	exchanges    exchangeCounter
	// progressDigest is the least time between two run.progress summaries of
	// one run (E6, #1275); atomic for the same reason as noProgressNanos.
	progressDigest atomic.Int64
	// progressSink journals a summary (nil drops it); atomic for the same reason.
	progressSink atomic.Pointer[ProgressSink]

	// observers receive RunFinished from finish (AddObserver). Guarded by
	// observersMu, not mu: finish snapshots it without holding any lock.
	observersMu     sync.Mutex
	launchHooksSlot launchHooksSlot
	observers       []Observer

	// deliveryProvider, set by SetDeliveryProvider, prepares each user
	// run's learned-skill delivery in drive. Guarded by observersMu.
	deliveryProvider DeliveryProvider
	// pluginSkills delivers plugin skills (SetPluginSkills; ADR-0042).
	pluginSkills PluginSkillSource

	// st persists every Run's row and event history so both survive a
	// daemon restart -- see New's doc comment for reconciliation/rehydration
	// and Start/record/finish for the write path.
	st *store.Store

	// treeRootStoreRead, when non-nil, is called before each store read treeRootOf
	// makes. A test seam (tree_guard_test.go) for "root resolution never reads the
	// store under reg.mu"; nil in production.
	treeRootStoreRead func()

	// budgetCostRead, when non-nil, is called before each TreeKnownCost query
	// checkBudget makes. A test seam (budget_test.go) that pins the admission
	// query count; nil in production.
	budgetCostRead func()

	// notifier, if set via SetNotifier, receives run.status lifecycle
	// notifications (Start, finish) and permission.pending notifications
	// (runPermissionDecider), so the wsapi server can push them as
	// subscription events from the points the state actually changes.
	notifier Notifier

	// permissionTimeout overrides defaultPermissionTimeout when non-zero --
	// see SetPermissionTimeout.
	permissionTimeout time.Duration
	// denyOnAskTimeout is permissions.onAskTimeout "deny": an ask that reaches
	// the permission timeout is answered with a reject. The default (false)
	// holds it, blocked on the Human (#1479).
	denyOnAskTimeout bool

	// starterWM/starterRunner, wired via SetStarter (ADR-0021 §3), are the
	// dependencies queue delivery needs to start runs itself -- the same
	// wm/runner Start's callers pass in. Nil until wsapi.New wires them;
	// delivery is a no-op before that (except in tests, which call
	// SetStarter explicitly).
	starterWM     *workspace.Manager
	starterRunner *taskrunner.Runner

	// deliveryAttempts counts delivery attempts per chat_queue item id, so
	// a test can prove delivery never tight-loops on one bad item
	// (ADR-0021 §3: cancel and move on). Guarded by mu.
	deliveryAttempts map[int64]int

	// testAfterSetupCheck, when non-nil, runs in StartWhenBusy between the
	// task's setup-status read and the enqueue. Test seam only; nil in
	// production.
	testAfterSetupCheck func()

	// deliverMu serializes queue delivery per Registry (see queue.go's
	// deliverOne): the busy-check -> NextQueued -> Start -> MarkDelivered
	// sequence must be atomic, so concurrent callers (finish and the
	// enqueue path's race-coverage call) can't both start the same item.
	// Lock ordering: deliverMu before mu, never the reverse.
	deliverMu sync.Mutex

	// testHookAfterLatch, when non-nil, is called by TryBeginArchive
	// between setting the archive latch and the active-run check -- a test
	// seam so a test can deterministically attempt a run start inside the
	// exact window the latch must close. Nil in production. Guarded by mu
	// for writes; read on the TryBeginArchive path only.
	testHookAfterLatch func()
	// testHookAfterSyncLatch is testHookAfterLatch for TryBeginSync.
	testHookAfterSyncLatch func()

	// closing latches once CloseAll begins: queue delivery must not start
	// a chat's next prompt while the daemon is shutting down (a run
	// started there would miss CloseAll's snapshot and its subprocess
	// could outlive the daemon; the item would also be marked delivered,
	// losing it for the restart's redelivery, ADR-0021 §5).
	closing atomic.Bool

	// draining latches once BeginDrain/Drain begins (#1207): new run.start
	// requests queue instead of starting and queue delivery pauses so the
	// queue survives the restart while in-flight runs finish up to a deadline.
	draining atomic.Bool

	// autoResumeAfterRestart controls opt-in automatic resumption of
	// interrupted runs with no side effects after a daemon restart (#1207).
	// Default false (off); live-reloadable via config.reload.
	autoResumeAfterRestart atomic.Bool

	// notifyMu serialises parent-notification evaluation (ADR-0041 B3) and
	// guards the notify* settings below. Never held with mu or deliverMu.
	notifyMu       sync.Mutex
	notifyParent   bool
	compact        compactState // chat compaction settings and summariser seam (#1151)
	notifyDebounce time.Duration
	notifyMaxHold  time.Duration
	treeEvaluated  func(taskID int64)
	// validationMergeReady labels a verdict merge-ready in follow notices (#1341).
	validationMergeReady func(store.Validation) bool
	// test hooks for reconcile observability
	notifyPendingHook func()
	deliverQueuedHook func()
	// follows (#1246)
	followPendingLimit  time.Duration
	followOnSend        atomic.Bool // true = per-send follows are OFF (zero value: on)
	followOnce          sync.Once
	follow              *FollowConsumer
	onAutomationDeliver func(auditID int64, taskID int64, runID string)
	// progress is the E6 journal consumer (progress_consumer.go) whose flags
	// TaskRunFacts reads; nil until ProgressConsumer is first called.
	progressOnce sync.Once
	progress     *ProgressConsumer
	// budgetMu guards budgetNotified: the roots whose tree budget crossing was
	// already announced to their chat (ADR-0041 A5). In memory on purpose: a
	// restart may announce a still-over-budget tree once more. Never held
	// with another lock.
	budgetMu       sync.Mutex
	budgetNotified map[int64]bool
	// budgetNow is the clock of the budget notification; nil = time.Now.
	// A test seam.
	budgetNow func() time.Time
	// wakeMeterNow is the clock of the wake meter's chat age; nil =
	// time.Now. A test seam.
	wakeMeterNow func() time.Time

	// Quota headroom configuration (#1430). All guarded by mu.
	headroomSource     QuotaHeadroomSource
	headroomStaleAfter time.Duration
	headroomScope      string
	headroomExhaustPct float64
	headroomPreference []string

	// grantClock is the clock saved grants expire by; nil = time.Now (tests).
	grantClock func() time.Time
	// retryGrace is added to a rate limit's reset instant for a "wait"
	// retry (ADR-0041 F2b); tests lower it.
	retryGrace time.Duration
	// rateLimitWaitMax is the longest reset a profile's onRateLimit: wait
	// holds a retry for (#1208); 0 = defaultRateLimitWaitMax.
	rateLimitWaitMax time.Duration

	// wakeMu guards wakeTimer: the single timer that delivers a held queue
	// item (chat_queue.not_before, ADR-0041) when its time arrives. Taken
	// alone -- never while holding mu or deliverMu.
	wakeMu    sync.Mutex
	wakeTimer *time.Timer

	// maxConcurrentRunsPerTree is the per-tree running-run cap, 0 = no limit
	// (see SetMaxConcurrentRunsPerTree). Guarded by mu.
	maxConcurrentRunsPerTree int
	// goalShareRunSlots and goalShareDailyUSD (#1590) are the run slots
	// and daily spend active goals share; 0 turns that share off. Guarded
	// by mu.
	goalShareRunSlots int
	goalShareDailyUSD float64

	// smindHome is the daemon home passed to seats' built-in MCP server
	// (SetSmindHome). Guarded by mu.
	smindHome string
	// runEnvSource supplies a run's extra MCP environment by task (ADR-0045:
	// the validator seat's verdict entry). Nil = none.
	runEnvSource func(taskID int64) (map[string]string, bool)
	// seatSource supplies a daemon-owned seat's spec by task (ADR-0047: the
	// Steward review seat). Nil = none.
	seatSource func(taskID int64) (SeatSpec, bool)

	// archiving holds the task ids currently mid-archive (TryBeginArchive
	// adds, its release func removes). While a task id is in it, every
	// run-start path (Start, StartWhenBusy, queue delivery) refuses with
	// ErrTaskArchiving: closing the TOCTOU window where the archive guard
	// sees no active run but a run starts between the check and the
	// worktree removal. Guarded by mu.
	archiving map[int64]bool

	// syncing holds the task ids mid git sync (TryBeginSync): push, update
	// from base or update PR. Like archiving it refuses every run-start path
	// (ErrTaskSyncing) so a run cannot start between the handler's
	// precondition check and its git operation. Guarded by mu.
	syncing map[int64]bool

	// policy is the permission policy engine consulted before a request is
	// parked for a human (ADR-0047); nil = none. Guarded by mu.
	policy *permpolicy.Engine
	// steward answers asks in Steward Mode (#1334); nil = every ask waits for the Human.
	steward StewardApprover
}

// SetPermissionTimeout overrides how long a pending permission request
// waits for a human response
// before runPermissionDecider.Decide auto-resolves it to deny instead of
// blocking the run forever (see defaultPermissionTimeout). d <= 0 restores
// the default. Exists so a test can shrink the timeout to something it can
// actually wait out in a few milliseconds; production code (cmd/smind)
// never calls this today, since defaultPermissionTimeout is the right
// value for real use.
// SetConnectivity installs the connectivity tracker (nil disables).
func (reg *Registry) SetConnectivity(c *connectivity.Tracker) {
	reg.mu.Lock()
	reg.connectivity = c
	reg.mu.Unlock()
}

// Connectivity returns the installed connectivity tracker, or nil.
func (reg *Registry) Connectivity() *connectivity.Tracker {
	reg.mu.Lock()
	c := reg.connectivity
	reg.mu.Unlock()
	return c
}

// WorkActive reports whether seat work is in flight or waiting: a running run,
// or any queued chat prompt (a held network/rate-limit retry included). The
// connectivity prober runs only while it is true, so an idle daemon never
// probes. A store error counts as inactive.
func (reg *Registry) WorkActive() bool {
	reg.mu.Lock()
	for _, r := range reg.runs {
		r.mu.Lock()
		running := r.status == StatusRunning
		r.mu.Unlock()
		if running {
			reg.mu.Unlock()
			return true
		}
	}
	reg.mu.Unlock()
	queued, err := reg.st.HasQueuedPrompts()
	return err == nil && queued
}

func (reg *Registry) SetPermissionTimeout(d time.Duration) {
	reg.mu.Lock()
	reg.permissionTimeout = d
	reg.mu.Unlock()
}

// SetHoldOnAskTimeout sets permissions.onAskTimeout: true (the default) holds
// an unanswered ask past the timeout; false answers it with a reject.
func (reg *Registry) SetHoldOnAskTimeout(hold bool) {
	reg.mu.Lock()
	reg.denyOnAskTimeout = !hold
	reg.mu.Unlock()
}

func (reg *Registry) holdOnAskTimeout() bool {
	reg.mu.Lock()
	defer reg.mu.Unlock()
	return !reg.denyOnAskTimeout
}

func (reg *Registry) getPermissionTimeout() time.Duration {
	reg.mu.Lock()
	d := reg.permissionTimeout
	reg.mu.Unlock()
	if d <= 0 {
		return defaultPermissionTimeout
	}
	return d
}

// Notifier receives run lifecycle and permission notifications, for
// pushing wsapi subscription events from the points the state actually
// changes.
type Notifier interface {
	NotifyRunStatus(s RunStatus)
	NotifyPermissionPending(runID string, taskID, chatID int64, requestID, summary string, options []taskrunner.PermissionOption)
	// NotifyPermissionResolved fires when a request that was announced via
	// NotifyPermissionPending leaves the pending state. reason is one of
	// "human", "timeout", "providerCancelled", "runEnded"; optionID is empty
	// when no option was chosen. Never called for AutoAccept (never pending).
	NotifyPermissionResolved(runID string, taskID, chatID int64, requestID, optionID, reason string)
	NotifyChatQueueUpdated(chatID int64, items []store.ChatQueueItem)
	// NotifyRunFailover fires when a run that continues a rate-limited one
	// (a "wait" retry or a "fallback" successor, ADR-0041) has been
	// registered; toChatID is the chat the new run is on.
	NotifyRunFailover(fromRunID, toRunID string, taskID, toChatID int64)
}

// SetNotifier registers n; nil-safe (notifications with no notifier are
// no-ops).
func (reg *Registry) SetNotifier(n Notifier) {
	reg.mu.Lock()
	reg.notifier = n
	reg.mu.Unlock()
}

func (reg *Registry) getNotifier() Notifier {
	reg.mu.Lock()
	n := reg.notifier
	reg.mu.Unlock()
	return n
}

// notifyRunStatus fires the notifier (if any) with r's current status.
// Neither reg.mu nor r.mu is held across the callback itself: each is
// dropped before calling into the notifier, which reaches other
// packages' locks (wsapi's bus/subscriber) -- holding either here could
// deadlock against a path acquiring them in the opposite order (e.g.
// Start's registration taking reg.mu while this snapshot takes r.mu).
func (reg *Registry) notifyRunStatus(r *run) {
	reg.mu.Lock()
	n := reg.notifier
	reg.mu.Unlock()
	if n == nil {
		return
	}
	r.mu.Lock()
	st := r.statusLocked()
	r.mu.Unlock()
	n.NotifyRunStatus(st)
}

// New returns a Registry backed by st for persistence, after two
// synchronous startup steps so the returned Registry is immediately
// consistent with what's on disk:
//
//  1. Reconciliation: any persisted run row still status "running" is
//     transitioned to StatusInterrupted. Surviving to a fresh process start
//     with that status means the subprocess that was driving it is
//     definitely gone (nothing ties a run.start-originated subprocess's
//     lifetime to the daemon's -- see CloseAll's doc comment), so "running"
//     would be a lie and there is no way to resume it.
//  2. Rehydration: the most recent finishedRetentionCap persisted runs are
//     loaded into the in-memory map as already-terminal runs, METADATA ONLY:
//     their event history stays in the store and is read on demand
//     (finishedHistory), so run.list/run.attach/run.logs serve the same
//     complete history as before, but boot holds no history at all.
func New(st *store.Store) (*Registry, error) {
	reg := &Registry{runs: make(map[string]*run), st: st, deliveryAttempts: make(map[int64]int), archiving: make(map[int64]bool), syncing: make(map[int64]bool), notifyParent: true, notifyDebounce: defaultNotifyDebounce, notifyMaxHold: defaultNotifyMaxHold, retryGrace: defaultRetryGrace}
	reg.SetProgressDigest(defaultProgressDigest)

	// A question parked in memory dies with the process: write its resolution
	// before the run is marked interrupted, so history never holds an orphan
	// question_request that a client would draw as a live card (ADR-0055).
	if err := closeOrphanQuestions(st); err != nil {
		return nil, fmt.Errorf("runs: close orphan questions: %w", err)
	}
	sideEffects, err := interruptedSideEffects(st)
	if err != nil {
		return nil, fmt.Errorf("runs: classify interrupted runs: %w", err)
	}
	if _, err := st.MarkRunningRunsInterrupted(string(StatusInterrupted), func(chatID int64) string { return restartStopReason(st, chatID) }, func(id string) string { return sideEffects[id] }); err != nil {
		return nil, fmt.Errorf("runs: reconcile interrupted runs: %w", err)
	}
	// #1218: an item whose run exists but was never marked delivered (a crash
	// between starting the run and the mark) converges now, before the startup
	// DeliverQueued could start it a second time.
	if n, err := st.ReconcileQueueDelivered(); err != nil {
		return nil, fmt.Errorf("runs: reconcile queue items: %w", err)
	} else if n > 0 {
		log.Printf("runs: marked %d queue item(s) delivered whose run already existed", n)
	}

	rows, err := st.ListRecentRuns(finishedRetentionCap)
	if err != nil {
		return nil, fmt.Errorf("runs: rehydrate: %w", err)
	}
	for _, row := range rows {
		r := rehydrateMeta(st, row)
		reg.runs[r.id] = r
		reg.finishedOrder = append(reg.finishedOrder, r.id)
	}
	// ListRecentRuns orders most-recent-first; finishedOrder must be
	// oldest-first (retain/CloseAll assume eviction drops index 0 first).
	for i, j := 0, len(reg.finishedOrder)-1; i < j; i, j = i+1, j-1 {
		reg.finishedOrder[i], reg.finishedOrder[j] = reg.finishedOrder[j], reg.finishedOrder[i]
	}

	return reg, nil
}

// chatHasSession reports whether chat has a stored agent session and provider:
// what a "continue" resumes (restartStopReason, DispositionOf).
func chatHasSession(st *store.Store, chatID int64) bool {
	chat, err := st.GetChat(chatID)
	return err == nil && chat.AgentSession != nil && chat.Provider != nil
}

// recordCarry records how r's provider session begins (#1147): a summary when
// a seed was put ahead of the prompt, a native resume when the chat holds a
// session handle for r's provider, otherwise a fresh session with nothing
// carried. A store failure is logged: the timeline then shows no carry mode.
func (reg *Registry) recordCarry(r *run, carried string) {
	mode := store.RunCarryNone
	switch {
	case carried != "":
		mode = store.RunCarrySummary
	case chatHasSessionFor(reg.st, r.chatID, string(r.provider)):
		mode = store.RunCarryNative
	}
	r.mu.Lock()
	r.carryMode = mode
	boundaryID := r.boundaryID
	r.mu.Unlock()
	if err := reg.st.SetRunCarry(r.id, mode, carried); err != nil {
		log.Printf("runs: run %s: record carry: %v", r.id, err)
	}
	if boundaryID != 0 {
		if err := reg.st.UpdateTimelineBoundaryCarry(boundaryID, mode); err != nil {
			log.Printf("runs: run %s: record boundary %d carry: %v", r.id, boundaryID, err)
		}
	}
}

// chatHasSessionFor reports whether chatID holds a stored session handle for
// provider: the one RunPrompt resumes, read by taskrunner.ChatSessionStore's
// rule (a handle made for another provider is never resumed).
func chatHasSessionFor(st *store.Store, chatID int64, provider string) bool {
	_, ok := taskrunner.NewChatSessionStore(st).Get(chatID)
	if !ok {
		return false
	}
	chat, err := st.GetChat(chatID)
	return err == nil && chat.Provider != nil && *chat.Provider == provider
}

// resumableKind is a failure kind DispositionOf may offer a continue for;
// only those runs pay the chat lookup. The human-action classes never
// resume: a plain "continue" on the same session cannot fix an outgrown
// context window, a spent provider session budget, a denial-stopped run or
// a run killed at its memory cap (it would do the same work again).
func resumableKind(kind string) bool {
	return failure.IsKnown(kind) && kind != failure.KindContextWindowExceeded &&
		kind != failure.KindSessionBudgetExceeded && kind != failure.KindTooManyDenials &&
		kind != failure.KindAccountBlocked && kind != failure.KindGatewayAutoUnavailable &&
		kind != failure.KindMemoryLimit
}

// restartStopReason is the stop reason for a run the daemon's going down cut
// off: StopReasonDaemonRestart when its chat has a stored agent session (a
// "continue" resumes it), StopReasonDaemonRestartFresh when it has not.
func restartStopReason(st *store.Store, chatID int64) string {
	if chatHasSession(st, chatID) {
		return StopReasonDaemonRestart
	}
	return StopReasonDaemonRestartFresh
}

// closedChan returns an already-closed channel, used for rehydrated runs:
// they have no live driving goroutine to close closedCh for them, but the
// field must still be non-nil and already-signaled so a caller that happens
// to wait on it (CloseAll skips them via status != StatusRunning, but the
// invariant should hold regardless) never blocks.
func closedChan() chan struct{} {
	ch := make(chan struct{})
	close(ch)
	return ch
}

// rehydrateMeta rebuilds an in-memory run from a persisted store.Run row,
// without its event history (histEvicted: finishedHistory reads it from the
// store on demand). The result is always terminal (StatusRunning never
// survives reconciliation, which runs before this), so it carries no live
// ctx/cancel and an already-closed closedCh.
func rehydrateMeta(st *store.Store, row store.Run) *run {
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // rehydrated runs are always already-terminal; ctx is inert.

	return &run{
		hasSession:           row.Status == string(StatusError) && resumableKind(row.FailureKind) && chatHasSession(st, row.ChatID),
		id:                   row.ID,
		taskID:               row.TaskID,
		chatID:               row.ChatID,
		provider:             taskrunner.Provider(row.Provider),
		prompt:               row.Prompt,
		perm:                 taskrunner.PermissionSettings{Mode: row.PermissionMode, AutoAccept: row.AutoAccept},
		model:                row.Model,
		purpose:              rowPurpose(row.Purpose),
		origin:               row.Origin,
		replyChatID:          row.ReplyChatID,
		profileID:            row.ProfileID,
		failoverOf:           row.FailoverOf,
		carryMode:            row.CarryMode,
		retiredAt:            cloneTimePtr(row.RetiredAt),
		interrupt:            row.Interrupt,
		route:                row.Route,
		attachments:          decodeStoredAttachments(row.Attachments),
		startedAt:            row.StartedAt,
		ctx:                  ctx,
		cancel:               cancel,
		closedCh:             closedChan(),
		status:               Status(row.Status),
		finishedAt:           row.FinishedAt,
		stopReason:           row.StopReason,
		sideEffects:          row.SideEffects,
		errMsg:               row.ErrMsg,
		failureKind:          row.FailureKind,
		failureWindow:        row.FailureWindow,
		failureResetAt:       cloneTimePtr(row.FailureResetAt),
		failureResetInferred: row.FailureResetInferred,
		failureResetZone:     row.FailureResetZone,
		histEvicted:          true,
		histPrunedAt:         cloneTimePtr(row.HistoryPrunedAt),
		baseSHA:              row.BaseSHA,
		headSHA:              row.HeadSHA,
		dirty:                row.Dirty,
		subscribers:          make(map[int]*subQueue),
		pendingPermissions:   make(map[string]*pendingPermission),
	}
}

// run is a Registry's internal bookkeeping for one Run: identity fields
// are immutable after Start, everything else is guarded by mu.
type run struct {
	// denies counts policy denies per rule for this run (#1505).
	denies policyDenyState

	// streamedAtFinish: the run had streamed assistant text when finish ran,
	// before retain could evict its history (the fallback guard reads it).
	streamedAtFinish bool

	// Folder identity is captured before reg.mu, and immutable for the run.
	folderKey       string
	folderTaskTitle string

	id       string
	taskID   int64
	chatID   int64
	provider taskrunner.Provider
	prompt   string
	// deliveredPrompt is what the provider was actually given when that differs from
	// prompt (a seeded fork's first turn); "" otherwise. Guarded by mu.
	deliveredPrompt string
	startedAt       time.Time

	// treeRoot is the root task id of this run's task tree, resolved via
	// treeRootOf before reg.mu is taken and immutable thereafter -- the
	// per-tree concurrency guard counts runs by it. 0 on a rehydrated run
	// (those are never StatusRunning, so they never count).
	treeRoot int64

	// ancestors is the chain of task ids from this run's task up to the
	// tree root (both ends included), resolved on the same pre-reg.mu walk
	// as treeRoot and immutable thereafter. It is what the caller-subtree
	// concurrency count (#1068) reads under reg.mu without another store
	// pass. Nil on a rehydrated run (never StatusRunning, never counted).
	ancestors []int64

	// limits is the profile's per-run contract (#1068, ADR-0027 R5) as
	// resolved at Start: nil when the profile set no limit. Immutable
	// after Start; the budget stop reads BudgetUSD from it.
	limits *RunLimits

	// contract marks a run whose profile carries a seat contract or any
	// per-run limit (#1068): a contract run that ends done with no handoff
	// row reports the "unreported" disposition. Immutable after Start.
	contract bool

	// hasHandoff is set when this run's structured handoff arrives
	// (handoff.submit, #1068) and handoff keeps its in-memory copy (plus
	// the review recorded later). Guarded by mu. A daemon restart reads
	// both back from run_handoffs.
	hasHandoff bool
	handoff    *RunHandoff

	// writeScope is the run's declared write scope (#1068, R8): advisory,
	// used only to warn a later start in the same tree about overlap.
	// Immutable after Start.
	writeScope []string

	// runner is the Runner Start drove (will drive) this run with,
	// captured so ListConfigOptions/SetConfigOption can reach the run's
	// ACP session state after Start returns. Immutable after Start; nil
	// on a rehydrated run (nothing drove it in this process), which the
	// config-option methods treat as no session info rather than
	// dereferencing.
	runner *taskrunner.Runner

	// thinkingLevel is this run's taskrunner.ThinkingLevel, set at Start and
	// immutable thereafter -- passed straight through to RunPrompt in
	// drive; only ever meaningful for ProviderClaudeNative (see
	// ThinkingLevel's doc comment). Not persisted to the store row (unlike
	// perm): it only matters for the live call drive makes, and a
	// rehydrated run never re-drives, so there's nothing for a stored value
	// to feed.
	thinkingLevel taskrunner.ThinkingLevel

	// modeNote is a session note recorded once at launch when an inherited
	// permission mode was dropped (#1061 AC15). Empty when there is nothing
	// to say. Not persisted on its own; the session note is.
	modeNote string

	// guard is the content guardrail config this run's tool results are
	// checked with, resolved once at launch (#1155); guardWorkspaceID is
	// the workspace its hits and exceptions belong to. guardNote is the
	// timeline marker for a redacted prompt, recorded at launch.
	guard            guardrail.Config
	guardWorkspaceID int64
	guardNote        string

	// appliedEffort / effortUnconfirmed are what the run header shows after
	// the CLI's system/init frame (#1061 AC11, D6). Set from EventTypeEffort
	// on the forwarder; not persisted (a rehydrated run has neither).
	appliedEffort     string
	effortUnconfirmed bool

	// model is the model this run was asked to use (ADR-0025), "" for the
	// provider's default; set at Start, immutable thereafter, and also
	// persisted on the run row (store.Run.Model) so history shows the ask.
	model string

	// purpose is "" for a user run, else the system purpose ("reflect",
	// "curate"; ADR-0026). Set at Start, immutable, persisted on the row.
	purpose string

	// origin is who authored the prompt (human|orchestrator|agent, "" =
	// unknown) and interrupt whether it was delivered as a mid-run
	// interrupt. Set at start, immutable, persisted on the row.
	origin    string
	interrupt bool
	// route is the JSON store.RunRoute the sender recorded (#1280); "" = none.
	route string

	// originHost is the paired fleet host a remote-origin run arrived
	// from ("" = local), persisted to runs.origin_host (ADR-0048) so the
	// per-origin budget and audit attribute the run from its first
	// running moment. Set at start, immutable.
	originHost string

	// replyChatID is the parent chat to notify when this run finishes
	// (ADR-0041 B3); 0 = none. Set at start, immutable, persisted on the row.
	replyChatID int64
	// noNotify: the send opted out of the finish notice (#1246).
	noNotify bool

	// profileID is the agent profile the run was launched with (ADR-0041
	// F2); 0 = none. Set at start, immutable, persisted on the row.
	profileID int64

	// failoverOf is the id of the run this one continues after a rate limit
	// (ADR-0041 F2b); "" = none. Set at start, immutable, persisted.
	failoverOf string
	// carryMode is how the run's provider session began (#1147, store.RunCarry*);
	// "" until drive records it, and for system runs. Guarded by mu.
	carryMode string
	// retiredAt is set when a timeline rewind (#1295) retired this turn. Guarded by mu.
	retiredAt *time.Time
	// Cross-provider timeline switch context (#1295): set at start when this
	// run applied a provider switch on chatID.
	switchedFrom       string
	switchReason       string
	switchFromModel    string
	switchBeforeRunID  string
	hadProviderSession bool
	boundaryID         int64
	// queueItemID is the chat_queue item this run delivered (#1218); 0 = none.
	queueItemID int64

	// attachments is the accepted prompt attachment set (ADR-0038) and
	// attachStore the store holding its files; set at start, immutable,
	// persisted on the row. attachStore is nil on a rehydrated run.
	attachments attach.Set
	attachStore *attach.Store

	// offered is what the delivery provider offered this run (ADR-0026);
	// set once in drive before the turn starts, read by finish. Guarded
	// by mu.
	offered OfferedInfo

	// rateSignal is the latest rejected rate-limit signal the backend
	// reported during the run (nil = none); failureKind/Window/ResetAt are
	// the classified terminal reason of an error run (ADR-0041 B1). Guarded
	// by mu.
	rateSignal  *failure.Signal
	failureKind string
	// retryAttempt/retryNextAt: the transient_429 retry queued for this
	// failure (1-based attempt, its not-before time); in memory only.
	retryAttempt   int
	retryNextAt    *time.Time
	failureWindow  string
	failureResetAt *time.Time
	// failureResetInferred: failureResetAt was read in an assumed zone.
	failureResetInferred bool
	failureResetZone     string
	// hasSession: at the terminal state of an error run with a resumable
	// failure kind, its chat had a stored agent session (DispositionOf). A
	// session is only ever replaced, never cleared, so it stays true. Guarded
	// by mu.
	hasSession bool

	// isolation, when set, drives the turn through RunPromptIsolated
	// (system runs only; see WithIsolation). Not persisted: nothing
	// re-drives a rehydrated run.
	isolation *taskrunner.IsolationOptions

	// probe, when set, drives the turn through RunPromptProbe (a sandboxed
	// learning probe arm, system runs only; see WithProbe). Not persisted.
	probe *taskrunner.ProbeOptions

	// toolCallIDs is the set of distinct non-empty ToolCallIDs record saw
	// on EventTypeToolCall events; its size is RunFinished.ToolCalls.
	// Guarded by mu.
	toolCallIDs map[string]struct{}

	// recentToolCalls tracks recent distinct tool call targets for the
	// no-progress loop detector (orchestration.noProgressMinutes). Guarded by mu.
	recentToolCalls []toolCallTarget
	// lastProgressSummaryAt is when the last run.progress summary was
	// emitted (the digest rate limit). Guarded by mu.
	lastProgressSummaryAt time.Time
	// stuckAfter is this run's stuck-after threshold, resolved from its
	// seat profile at Start (E6, #1275); immutable afterwards.
	stuckAfter time.Duration
	// waitingDecision is set at finish when a done turn ended with a blocked
	// handoff or a trailing question, so task.tree can report waiting_decision.
	// Guarded by mu.
	waitingDecision bool
	// wakeNoDispatch is set at finish when an orchestrator wake/run ended
	// without starting or queueing a child run.
	wakeNoDispatch bool

	// ctx is this run's own background context (the one Start derived via
	// context.WithCancel and handed to drive/RunPrompt) -- cancel closes
	// it. runPermissionDecider selects on it directly (not just on
	// whatever ctx the provider itself passes to Decide) because ACP's own
	// session/request_permission dispatch runs with context.Background(),
	// not anything derived from this run's ctx -- see runPermissionDecider.
	ctx    context.Context
	cancel context.CancelFunc

	// closedCh closes once finish has run for this run (its subprocess has
	// exited and every subscriber has been notified) -- see CloseAll, which
	// blocks on it so a caller can rely on "the process is actually gone"
	// rather than just "we asked it to stop", the same guarantee
	// internal/terminal.Registry.Close already gives its own callers.
	closedCh chan struct{}

	mu         sync.Mutex
	status     Status
	finishedAt *time.Time
	stopReason string
	// budgetExceeded is sticky once checkRunBudget sees a reported cost
	// over the profile's budget (#1336): neither a racing agent Done
	// event (end_turn) nor a Done-before-Usage ordering can replace
	// StopReasonBudgetExceeded with end_turn. Guarded by mu.
	budgetExceeded bool
	// loopDetected is sticky once the repeat detector fired (#1282); loop is its
	// per-run memory. Guarded by mu.
	loopDetected bool
	loop         loopState
	// rearmedAt is set when a reconcile pass keeps this run alive and
	// re-arms its timers (#1244).
	rearmedAt time.Time
	// sideEffects is the persisted classification of an interrupted run.
	sideEffects       string
	errMsg            string
	stopRequested     bool
	pluginStoppedNote string

	// steer is the in-flight mid-turn steer (ADR-0021 amendment), nil when
	// none has been written. Guarded by mu. A copy is recorded so a later
	// state change does not rewrite the event already in history.
	steer *taskrunner.SteerEvent

	// perm is this run's provider-native permission settings (ADR-0019),
	// set at Start and live-switchable thereafter via
	// Registry.SetPermissionMode (Mode, applied through the provider's own
	// session) and Registry.SetAutoAccept (AutoAccept, read by
	// runPermissionDecider.Decide). Guarded by mu. A switch never
	// retroactively affects a request already pending a human.
	perm taskrunner.PermissionSettings

	// modeSwitchMu serializes Registry.SetPermissionMode for this run, so
	// two concurrent switches can't interleave their provider calls with
	// their perm.Mode writes (leaving RunStatus naming one mode while the
	// agent is in the other). Held across the provider round trip -- never
	// while holding mu.
	modeSwitchMu sync.Mutex

	// explicitModeSwitches is bumped when a live switch begins; a
	// start-mode report seen after that is stale.
	explicitModeSwitches atomic.Int64

	history []Event
	// histEvicted: history is not resident (rehydrated metadata-only, or
	// dropped by the budget); histBytes is its estimated size, histElem its
	// LRU node (finished runs only), loadCh a store read in flight (hist.go).
	histEvicted bool
	// histPrunedAt is set once retention pruned the run's events (they are gone
	// or going from the store); readers serve prunedSummary instead.
	histPrunedAt *time.Time
	histBytes    int64
	histElem     *list.Element
	loadCh       chan struct{}
	subscribers  map[int]*subQueue
	nextSubID    int

	// nextEventSeq is the seq to assign the next persisted run_events row
	// (see Registry.record) -- strictly increasing per run, starting at 0,
	// carried forward from a rehydrated run's last persisted seq so a run
	// that somehow kept going past a restart (it can't today; reconciliation
	// always marks a still-"running" row interrupted first) wouldn't reuse
	// seq values. Guarded by mu for consistency with every other run field,
	// even though record's own single-writer-per-run guarantee (see its doc
	// comment) would make that unnecessary on its own.
	nextEventSeq int64

	// pbuf coalesces the persisted rows of consecutive text/thinking chunks
	// (persistbuf.go). Own lock: record's persistence runs outside mu.
	pbuf persistBuf

	// pendingPermissions holds, per permission request currently awaiting
	// an answer (one buffered(1) answer channel plus its options), keyed by request
	// id -- see runPermissionDecider and RespondPermission.
	pendingPermissions map[string]*pendingPermission

	// expiredPermissions counts this run's permission requests that expired
	// unanswered (#1206) and lastExpiredAt is when the latest did, so a seat
	// that keeps timing out stays visible after each request left the
	// pending views. In memory only, like the other live-run facts.
	expiredPermissions int
	lastExpiredAt      time.Time

	// permNotes/permCause/permWait: the permission that ended this run (#1479,
	// endcause.go). In memory only; finish copies the cause into the run's err.
	permNotes map[string]permRequestNote
	permCause string
	permWait  time.Duration

	// bg is the background-job state that says a turn ended waiting on a
	// job that died with it (#1524, background_wait.go). In memory only.
	bg bgState

	// pendingQuestions and questionAsks are ADR-0055's question state:
	// the parked requests of this run by request id, and the recent asks the
	// repeat guard counts. Both lazily initialised under mu (question.go).
	pendingQuestions map[string]*pendingQuestion
	questionAsks     []questionAsk

	// usage is the latest usage event this run recorded (ADR-0020); nil if
	// it never emitted one, and always nil on a rehydrated run (List/History
	// read the persisted run_usage row for those). Guarded by mu.
	usage *taskrunner.Usage

	// worktree is this run's task worktree dir ("" when the task has
	// none), read once at Start for O1 provenance capture. Immutable
	// after Start.
	worktree string

	// baseSHA/headSHA/dirty are the run's git provenance (O1): captured in
	// drive (base, before the agent is spawned) and finish (head, before
	// the terminal status is persisted). nil = unknown; a git failure
	// never fails the run. Guarded by mu.
	baseSHA *string
	headSHA *string
	dirty   *bool

	// tracing (issue #1152): per-run trace. Immutable after startRunTrace.
	traceID   string
	tracer    trace.Tracer
	traceSpan trace.Span
	traceCtx  context.Context
	// toolSpans tracks open tool call spans by ToolCallID. Guarded by mu.
	toolSpans map[string]trace.Span
}

// getPerm returns r's current permission settings under its mutex.
func (r *run) getPerm() taskrunner.PermissionSettings {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.perm
}

// rowPurpose maps a stored purpose to the in-memory form ("" = user).
func rowPurpose(p string) string {
	if p == store.RunPurposeUser {
		return ""
	}
	return p
}

// noteExpiredPermission records that a request of this run expired unanswered.
func (r *run) noteExpiredPermission(at time.Time) {
	r.mu.Lock()
	r.expiredPermissions++
	r.lastExpiredAt = at
	r.mu.Unlock()
}

func (r *run) setPermWait(w time.Duration) {
	r.mu.Lock()
	r.permWait = w
	r.mu.Unlock()
}

func (r *run) statusLocked() RunStatus {
	rs := RunStatus{
		TraceID:     trace.TraceIDFromRunID(r.id),
		ID:          r.id,
		TaskID:      r.taskID,
		ChatID:      r.chatID,
		Provider:    r.provider,
		Prompt:      r.prompt,
		Status:      r.status,
		StartedAt:   r.startedAt,
		FinishedAt:  r.finishedAt,
		StopReason:  r.stopReason,
		SideEffects: r.sideEffects,
		Disposition: DispositionOf(DispositionFacts{
			Status: r.status, StopReason: r.stopReason, FailureKind: r.failureKind,
			FailureResetAt: r.failureResetAt, HasSession: r.hasSession, Now: time.Now(),
			Contract: r.contract, Handoff: r.hasHandoff,
		}),
		Err:               r.errMsg,
		PermissionMode:    r.perm.Mode,
		AutoAccept:        r.perm.AutoAccept,
		ThinkingLevel:     r.thinkingLevel,
		AppliedEffort:     r.appliedEffort,
		EffortUnconfirmed: r.effortUnconfirmed,
		Model:             r.model,
		Usage:             UsageFromEvent(r.usage),
		Purpose:           r.purpose,
		Origin:            r.origin,
		Attachments:       publicItems(r.attachments),
		ProfileID:         r.profileID,
		FailoverOf:        r.failoverOf,
		Carry:             r.carryMode,

		HistoryPrunedAt: cloneTimePtr(r.histPrunedAt),
		FailureKind:     r.failureKind,
		FailureWindow:   r.failureWindow,
	}
	if r.limits != nil {
		l := *r.limits
		l.NotEnforced = l.notEnforced(r.provider, r.status, r.usageCost())
		rs.Limits = &l
	}
	rs.Handoff = r.runHandoffView()
	rs.ExpiredPermissions = r.expiredPermissions
	rs.LastPermissionExpiredAt = timePtrIfSet(r.lastExpiredAt)
	rs.PendingPermission = len(r.pendingPermissions) > 0
	for _, p := range r.pendingPermissions {
		if p.heldAt != nil {
			rs.PermissionHeld = true
		}
	}
	rs.FailureResetAt = cloneTimePtr(r.failureResetAt)
	rs.FailureResetInferred = r.failureResetInferred
	rs.FailureResetZone = r.failureResetZone
	rs.FailureAction = r.failureAction()
	rs.BaseSHA = cloneStrPtr(r.baseSHA)
	rs.HeadSHA = cloneStrPtr(r.headSHA)
	rs.Dirty = cloneBoolPtr(r.dirty)
	return rs
}

func cloneStrPtr(p *string) *string {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func cloneBoolPtr(p *bool) *bool {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

// upsertUsage persists u as r's run_usage row. Best-effort: a store failure
// is logged, never fails the run.
func (reg *Registry) upsertUsage(r *run, u *taskrunner.Usage) {
	row := store.RunUsage{
		RunID: r.id, TaskID: r.taskID, Provider: string(r.provider),
		Model: u.Model, InputTokens: u.Input, CachedInputTokens: u.CachedInput,
		CacheWriteTokens: u.CacheWrite, OutputTokens: u.Output, ReasoningTokens: u.Reasoning,
		CostUSD: u.CostUSD, ContextUsed: u.ContextUsed, ContextSize: u.ContextSize,
		Source: string(u.Source),
	}
	if r.chatID != 0 {
		row.ChatID = &r.chatID
	}
	if u.SessionSnapshot != nil {
		if b, err := json.Marshal(u.SessionSnapshot); err == nil {
			snap := string(b)
			row.SessionSnapshot = &snap
		}
	}
	if err := reg.st.UpsertRunUsage(row); err != nil {
		log.Printf("runs: persist usage for run %s: %v", r.id, err)
	}
}

// withStoredUsage fills in Usage on finished/rehydrated summaries that have
// none in memory, from run_usage, in one batched query.
func (reg *Registry) withStoredUsage(out []RunSummary) {
	var ids []string
	for _, s := range out {
		if s.Usage == nil && s.Status != StatusRunning {
			ids = append(ids, s.ID)
		}
	}
	if len(ids) == 0 {
		return
	}
	rows, err := reg.st.ListRunUsage(ids)
	if err != nil {
		log.Printf("runs: load usage: %v", err)
		return
	}
	for i := range out {
		if u, ok := rows[out[i].ID]; ok && out[i].Usage == nil {
			out[i].Usage = runUsageFromStore(u)
		}
	}
}

// Start allocates a Run for a taskID/chatID/provider/prompt turn and drives
// it to completion in a background goroutine owned by the Registry, not by
// the caller: ctx is the run's own background context (Stop cancels it; it
// is not, and must not be, a request's own context, since the whole point
// is that the run outlives whatever request started it). Start itself
// returns as soon as the Run is registered, with the new run's ID -- it
// does not wait for the turn to finish.
//
// wm is used to fail fast on an unknown taskID/chatID before committing to
// a background goroutine (runner.RunPrompt performs the task lookup again
// itself, so that part is a redundant, cheap check purely for a synchronous
// error return instead of one only surfacing asynchronously), and to
// resolve chatID and bind/validate the chat's provider -- see below.
//
// chatID is (removed 2026-12-09, see git history)'s P1.3/P1.5: 0
// means "the task's default chat" (wm.DefaultChat), preserving every
// pre-chats caller's behavior unchanged; a nonzero value must name a
// non-archived chat belonging to taskID. A chat's provider binds on its
// first run. Starting on a different provider is refused unless WithSwitchProvider
// is set (#1146), in which case the chat is rebound atomically for that send and
// restored if the send fails before the run is registered. A chat already bound to the
// same provider proceeds normally. At most one run may be StatusRunning
// per chat at a time -- a second Start for a chat that already has one
// running is also rejected; different chats of the same task may run
// concurrently (the whole point of this ADR).
//
// perm is this run's provider-native permission settings (ADR-0019),
// validated against runner.ProviderCatalogFor(provider): an unknown mode
// for the provider, or AutoAccept on a provider without it, is rejected
// rather than silently falling back. An empty Mode resolves to the
// provider's DefaultMode, so the run records the mode it actually ran in.
//
// thinkingLevel is this run's taskrunner.ThinkingLevel -- Claude-only (see
// its doc comment), ignored entirely by every other provider. The empty
// string (taskrunner.ThinkingLevelUnspecified) preserves today's behavior
// exactly.
//
// WithModel (ADR-0025) names the model the run is asked to use; omitted or
// empty resolves through resolveModel (the profile's model, then the
// provider's configured default; a claude-native run that resolves none is
// refused with a *taskrunner.NoModelError, never launched unpinned).
func (reg *Registry) Start(ctx context.Context, wm *workspace.Manager, runner *taskrunner.Runner, taskID, chatID int64, provider taskrunner.Provider, prompt string, perm taskrunner.PermissionSettings, thinkingLevel taskrunner.ThinkingLevel, opts ...StartOption) (string, error) {
	if reg.draining.Load() {
		return "", fmt.Errorf("runs: start: %w", ErrDraining)
	}
	if err := validateIsolation(provider, opts); err != nil {
		return "", err
	}
	if err := validateProbe(provider, opts); err != nil {
		return "", err
	}
	p, err := reg.prepareStart(wm, runner, taskID, chatID, provider, prompt, perm, thinkingLevel, startModel(opts), reg.explicitLevel(opts, thinkingLevel), reg.explicitMode(opts, perm.Mode), resolveStartOptions(opts).switchProvider, false)
	if err != nil {
		return "", err
	}
	restoreSwitched := func() {
		if p.switchedChat != nil {
			if rerr := reg.st.RestoreChatProvider(p.chatID, string(p.provider), *p.switchedChat); rerr != nil {
				log.Printf("runs: restore chat %d provider after failed start: %v", p.chatID, rerr)
			}
		}
	}
	taskID, chatID, prompt, perm, thinkingLevel = p.taskID, p.chatID, p.prompt, p.perm, p.thinkingLevel
	o := resolveStartOptions(opts)
	reqProfileID, reqProfileSet := o.profileID, o.profileSet
	// #1295: an in-chat provider switch keeps the chat's owning profile unless
	// the caller explicitly pinned one.
	if !reqProfileSet && startPurpose(opts) == "" && p.switchedChat != nil && p.prevRun != nil && p.prevRun.ProfileID != 0 {
		reqProfileID = p.prevRun.ProfileID
	}
	profileID, model := reg.applyWorkspaceDefaults(p.task.WorkspaceID, reqProfileID, reqProfileSet, startModel(opts))
	// Only after the request itself validated: the model the CLI launches with.
	model, err = reg.resolveModel(runner, provider, model, profileID)
	if err != nil {
		restoreSwitched()
		return "", err
	}
	if err := taskrunner.ValidateModel(p.catalog, model); err != nil {
		restoreSwitched()
		return "", fmt.Errorf("runs: start: %w", err)
	}
	if err := reg.enforceWorkspacePolicy(p.task, provider, model, profileID); err != nil {
		restoreSwitched()
		return "", err
	}

	// ADR-0024 §2: never start a run in a worktree whose setup script is
	// still running (StartWhenBusy and the queue check this too).
	if t, terr := wm.GetTask(taskID); terr == nil && t.SetupStatus == workspace.SetupRunning {
		restoreSwitched()
		return "", &SetupBusyError{TaskID: taskID}
	}

	// The tree root is resolved from the store BEFORE reg.mu is taken:
	// parent links are immutable while a run exists, and the store call
	// must not run under the registry lock (it would serialize every
	// start behind one store round trip). The same walk yields the
	// ancestor chain the caller-subtree count reads under the lock.
	treeRoot, rootTask, ancestors, err := reg.treeRootTask(taskID)
	if err != nil {
		restoreSwitched()
		return "", err
	}
	// ADR-0041 A5: the tree budget, also before reg.mu. A queued agent
	// item reaches here again at delivery, so it is re-checked then.
	if err := reg.checkBudget(resolveStartOptions(opts).origin, rootTask); err != nil {
		restoreSwitched()
		return "", err
	}
	// #1574: the goal budget, also before reg.mu (store reads).
	if err := reg.checkGoalBudget(resolveStartOptions(opts).origin, startPurpose(opts), taskID); err != nil {
		restoreSwitched()
		return "", err
	}
	// #1590: a goal at its share of runs or of today's spend waits.
	if busy, err := reg.checkGoalShare(resolveStartOptions(opts).origin, startPurpose(opts), taskID); err != nil || busy != nil {
		restoreSwitched()
		if err != nil {
			return "", err
		}
		return "", busy
	}

	// The profile's per-run limits (#1068, ADR-0027 R5) and the contract
	// flag the disposition reads: resolved once here (immutable for the
	// run), never under reg.mu.
	limits, contract, stuckAfter, err := reg.profileContract(profileID)
	if err != nil {
		restoreSwitched()
		return "", err
	}
	if stuckAfter <= 0 {
		stuckAfter = time.Duration(reg.noProgressNanos.Load())
	}

	// O1 provenance: the worktree dir the run's captures read, resolved
	// before driving ("" when the task has none; capture then no-ops).
	worktree := ""
	if !wm.IsSSHTask(taskID) {
		if t, terr := wm.GetTask(taskID); terr == nil && t.WorktreePath != nil {
			worktree = *t.WorktreePath
		}
	}

	id, err := newRunID()
	if err != nil {
		restoreSwitched()
		return "", fmt.Errorf("runs: start: %w", err)
	}

	runCtx, cancel := context.WithCancel(ctx)
	r := &run{
		folderKey:          p.folderKey,
		folderTaskTitle:    p.task.Title,
		id:                 id,
		taskID:             taskID,
		chatID:             chatID,
		provider:           provider,
		prompt:             prompt,
		runner:             runner,
		perm:               perm,
		thinkingLevel:      thinkingLevel,
		model:              model,
		modeNote:           p.modeNote,
		purpose:            startPurpose(opts),
		origin:             resolveStartOptions(opts).origin,
		interrupt:          resolveStartOptions(opts).interrupt,
		route:              resolveStartOptions(opts).route,
		replyChatID:        resolveStartOptions(opts).replyChatID,
		noNotify:           resolveStartOptions(opts).notifySet && !resolveStartOptions(opts).notify,
		profileID:          profileID,
		failoverOf:         resolveStartOptions(opts).failoverOf,
		queueItemID:        resolveStartOptions(opts).queueItemID,
		attachments:        resolveStartOptions(opts).attachments,
		attachStore:        resolveStartOptions(opts).attachStore,
		isolation:          resolveStartOptions(opts).isolation,
		probe:              resolveStartOptions(opts).probe,
		worktree:           worktree,
		startedAt:          time.Now(),
		ctx:                runCtx,
		cancel:             cancel,
		closedCh:           make(chan struct{}),
		status:             StatusRunning,
		subscribers:        make(map[int]*subQueue),
		pendingPermissions: make(map[string]*pendingPermission),
		treeRoot:           treeRoot,
		ancestors:          ancestors,
		limits:             limits,
		contract:           contract,
		writeScope:         resolveStartOptions(opts).writeScope,
		stuckAfter:         stuckAfter,
	}
	applySwitchMetadata(r, p, o.switchReason)
	reg.startRunTrace(r)

	// The "at most one running run per chat" guard and this run's
	// registration happen under the same reg.mu critical section, so two
	// concurrent Start calls for the same chat can't both observe "no
	// running run yet" and both proceed -- whichever acquires reg.mu first
	// registers and the other sees it on its own check. The same section
	// also refuses a task mid-archive (TryBeginArchive), closing the
	// guard-vs-removal TOCTOU window on the start side. The per-tree
	// concurrency count and the registration share the same section, so
	// concurrent Starts in one tree can't both slip past the limit.
	var busyRunID string
	var archiving, syncingTask bool
	var treeFull *TreeBusyError
	var folderBusy *FolderBusyError
	func() {
		reg.mu.Lock()
		defer reg.mu.Unlock()
		if reg.taskArchivingLocked(taskID) {
			archiving = true
			return
		}
		if reg.syncing[taskID] {
			syncingTask = true
			return
		}
		if folderBusy = reg.folderBusyLocked(p.task, p.folderKey); folderBusy != nil {
			return
		}
		for _, existing := range reg.runs {
			if existing.chatID != chatID {
				continue
			}
			existing.mu.Lock()
			running := existing.status == StatusRunning
			existing.mu.Unlock()
			if running {
				busyRunID = existing.id
				return
			}
		}
		if treeFull = reg.treeFullLocked(treeRoot); treeFull != nil {
			return
		}
		// #1068 (ADR-0027 R5): the caller-profile cap on running runs in
		// the caller's own subtree, checked in the tree guard's own
		// critical section so it is atomic with it and can never disagree.
		// Only a start ON a strict descendant of the caller's task is
		// capped: the caller's own follow-up runs are not children.
		if o := resolveStartOptions(opts); o.callerTaskID != 0 && o.callerMaxRuns > 0 && strictDescendantOf(ancestors, o.callerTaskID) {
			if running := reg.runningInSubtreeLocked(o.callerTaskID); running >= o.callerMaxRuns {
				treeFull = &TreeBusyError{RootTaskID: o.callerTaskID, Limit: o.callerMaxRuns, Running: running}
				return
			}
		}
		reg.runs[id] = r
		reg.cancelACPLoads(r.chatID)
	}()
	if archiving {
		cancel()
		restoreSwitched()
		return "", fmt.Errorf("runs: start: %w", ErrTaskArchiving)
	}
	if syncingTask {
		cancel()
		restoreSwitched()
		return "", fmt.Errorf("runs: start: %w", ErrTaskSyncing)
	}
	if folderBusy != nil {
		cancel()
		restoreSwitched()
		return "", folderBusy
	}
	if busyRunID != "" {
		cancel()
		restoreSwitched()
		return "", &ChatBusyError{ChatID: chatID, RunID: busyRunID}
	}
	if treeFull != nil {
		cancel()
		restoreSwitched()
		return "", treeFull
	}
	if err := reg.registerAndDrive(r, runCtx, runner); err != nil {
		cancel()
		restoreSwitched()
		return "", err
	}
	return id, nil
}

// registerAndDrive is Start's tail after a run is registered in the
// in-memory map under reg.mu: persist the run row (rolling the in-memory
// registration back on failure, so the concurrency guard stays correct and
// no subprocess is started for a run whose row didn't reach disk), notify,
// and launch the driving goroutine. Shared by Start and the queue's
// delivery path so a delivered prompt runs through the exact same code
// (ADR-0021 §3).
func (reg *Registry) registerAndDrive(r *run, runCtx context.Context, runner *taskrunner.Runner) error {
	reg.mu.Lock()
	reg.runs[r.id] = r
	reg.cancelACPLoads(r.chatID)
	reg.mu.Unlock()

	// #1155: the content guardrail on the outbound prompt, before the
	// prompt reaches the store or the provider.
	if err := reg.applyPromptGuardrail(r); err != nil {
		reg.mu.Lock()
		delete(reg.runs, r.id)
		reg.mu.Unlock()
		return err
	}

	// Persisted after registration but before driving the turn: a
	// persistence failure here still leaves the concurrency guard above
	// correct (this run is removed again immediately), and never starts an
	// agent subprocess for a run whose row didn't make it to disk.
	if _, err := reg.st.CreateRun(store.Run{
		ID: r.id, TaskID: r.taskID, ChatID: r.chatID, Provider: string(r.provider), Prompt: r.prompt,
		Status: string(StatusRunning), StartedAt: r.startedAt,
		PermissionMode: r.perm.Mode, AutoAccept: r.perm.AutoAccept, Model: r.model, Purpose: r.purpose, Origin: r.origin, Interrupt: r.interrupt, Route: r.route,
		ReplyChatID: r.replyChatID, NoFollowNotify: r.noNotify, ProfileID: r.profileID, FailoverOf: r.failoverOf, QueueItemID: r.queueItemID,
		Attachments: attach.EncodeSet(r.attachments),
	}); err != nil {
		reg.mu.Lock()
		delete(reg.runs, r.id)
		reg.mu.Unlock()
		return fmt.Errorf("runs: start: persist run: %w", err)
	}

	// ADR-0048: a remote run records which host it arrived from, so the
	// per-origin budget and audit can count it from the row's first
	// running moment. Failure rolls the registration back exactly like
	// the CreateRun branch above: no subprocess drives a run whose origin
	// did not reach disk.
	if r.originHost != "" {
		if err := reg.st.SetRunOrigin(r.id, r.originHost); err != nil {
			// The row CreateRun already wrote must not stay "running"
			// forever (and count as a live agent in the per-origin
			// budget, ADR-0048) just because its origin did not persist.
			now := time.Now()
			if _, uerr := reg.st.UpdateRunStatus(r.id, string(StatusError), &now, "", "persist run origin: "+err.Error()); uerr != nil {
				log.Printf("runs: mark run %s errored after origin persist failure: %v", r.id, uerr)
			}
			reg.mu.Lock()
			delete(reg.runs, r.id)
			reg.mu.Unlock()
			return fmt.Errorf("runs: start: persist run origin: %w", err)
		}
	}

	// #1574: a run for a goal records the goal before it drives, rolled
	// back like the origin above so no run's spend escapes its goal.
	if err := reg.recordGoalRun(r); err != nil {
		now := time.Now()
		if _, uerr := reg.st.UpdateRunStatus(r.id, string(StatusError), &now, "", "record goal run: "+err.Error()); uerr != nil {
			log.Printf("runs: mark run %s errored after goal record failure: %v", r.id, uerr)
		}
		reg.mu.Lock()
		delete(reg.runs, r.id)
		reg.mu.Unlock()
		return fmt.Errorf("runs: start: record goal run: %w", err)
	}

	if r.switchedFrom != "" && r.chatID != 0 && r.purpose == "" {
		reason := r.switchReason
		if reason == "" {
			reason = store.BoundaryReasonSwitch
		}
		b, berr := reg.st.CreateTimelineBoundary(store.TimelineBoundary{
			ChatID:       r.chatID,
			FromProvider: r.switchedFrom,
			ToProvider:   string(r.provider),
			FromModel:    r.switchFromModel,
			ToModel:      r.model,
			BeforeRunID:  r.switchBeforeRunID,
			AfterRunID:   r.id,
			Reason:       reason,
		})
		if berr != nil {
			log.Printf("runs: run %s: record timeline boundary: %v", r.id, berr)
		} else {
			r.mu.Lock()
			r.boundaryID = b.ID
			r.mu.Unlock()
		}
	}

	reg.notifyRunStatus(r)
	if r.failoverOf != "" {
		if n := reg.getNotifier(); n != nil {
			n.NotifyRunFailover(r.failoverOf, r.id, r.taskID, r.chatID)
		}
	}

	crash.Go("runs.drive", func() { reg.drive(runCtx, r, runner) })
	return nil
}

// startParams is everything a validated Start needs: the inputs after
// resolution/normalization (chatID resolved to a concrete chat, an empty
// permission mode filled in with the provider default). Extracted so the
// queue's enqueue path (StartWhenBusy) validates exactly like a direct
// Start -- ADR-0021 AC2's "validates the run config exactly as a direct
// start would".
type startParams struct {
	task          store.Task
	folderKey     string // captured before reg.mu
	taskID        int64
	chatID        int64
	provider      taskrunner.Provider
	prompt        string
	perm          taskrunner.PermissionSettings
	thinkingLevel taskrunner.ThinkingLevel
	model         string
	// modeNote is set when an inherited mode was dropped (#1061 AC15).
	// drive records it once, before the CLI is launched.
	modeNote string
	// catalog is the resolved provider catalog StartWhenBusy's
	// orchestrator guard (ADR-0019 decision 6 at enqueue time,
	// ADR-0021 §6) checks against.
	catalog taskrunner.ProviderInfo
	// switchedChat is the chat state before a provider switch applied by
	// prepareStart. On any start failure after the switch, the caller restores it.
	switchedChat *store.Chat
	// hadProviderSession (#1295) is true when the target provider of a switch
	// already had a saved session handle restored onto the chat.
	hadProviderSession bool
	// prevRun (#1295) is the chat's latest active run before a switch (nil if none).
	prevRun *store.Run
}

func applySwitchMetadata(r *run, p startParams, reason string) {
	if p.switchedChat == nil || p.switchedChat.Provider == nil {
		return
	}
	r.switchedFrom = *p.switchedChat.Provider
	r.switchReason = reason
	if r.switchReason == "" {
		r.switchReason = store.BoundaryReasonSwitch
	}
	r.hadProviderSession = p.hadProviderSession
	if p.prevRun != nil {
		r.switchBeforeRunID = p.prevRun.ID
		r.switchFromModel = p.prevRun.Model
	}
}

// resolveModel is the model a run launches with: requested, else the model of
// the profile it runs under (when that profile is for provider), else the
// provider's configured default. Every claude-native launch goes through it,
// so a run can no longer reach the CLI without an explicit --model unless a
// human asked for the literal "default" (see Runner.ResolveModel).
func (reg *Registry) resolveModel(runner *taskrunner.Runner, provider taskrunner.Provider, requested string, profileID int64) (string, error) {
	if requested == "" && profileID != 0 {
		if p, err := reg.st.GetAgentProfile(profileID); err == nil && p.Provider == string(provider) {
			requested = p.Model
		}
	}
	return runner.ResolveModel(provider, requested)
}

// explicitLevel reports whether a caller named thinkingLevel for this send
// (it is then validated against the run's provider and model at send time)
// rather than inheriting it: a queue delivery, a failover or retry, a seat or
// automation run, or a profile's own pinned level sent back by a client are
// all inherited and only ever dropped with a note.
func (reg *Registry) explicitLevel(opts []StartOption, level taskrunner.ThinkingLevel) bool {
	if level == "" {
		return false
	}
	o := resolveStartOptions(opts)
	if o.inheritedLevel {
		return false
	}
	if o.profileSet && o.profileID != 0 {
		if p, err := reg.st.GetAgentProfile(o.profileID); err == nil && p.ThinkingLevel == string(level) {
			return false
		}
	}
	return true
}

// explicitMode reports whether a caller named the permission mode for this
// send. A queue delivery, a failover or retry (WithInheritedLevel), or a
// profile's own pinned mode sent back by a client is inherited: a disabled
// mode is then dropped to the provider default with a note (#1061 AC15).
func (reg *Registry) explicitMode(opts []StartOption, mode string) bool {
	if mode == "" {
		return false
	}
	o := resolveStartOptions(opts)
	if o.inheritedLevel {
		return false
	}
	if o.profileSet && o.profileID != 0 {
		if p, err := reg.st.GetAgentProfile(o.profileID); err == nil && p.PermissionMode == mode {
			return false
		}
	}
	return true
}

// prepareStart is Start's validation half: unknown task, chat resolution
// and archiving, provider bind/match, the provider catalog, permission
// settings (with default-mode normalization), and thinking level. Every
// error is wrapped "runs: start: ..." exactly as before. refuseAutoApprove
// says the caller may not pick settings that approve tool calls by themselves.
func (reg *Registry) prepareStart(wm *workspace.Manager, runner *taskrunner.Runner, taskID, chatID int64, provider taskrunner.Provider, prompt string, perm taskrunner.PermissionSettings, thinkingLevel taskrunner.ThinkingLevel, model string, explicitLevel, explicitMode, switchProvider, refuseAutoApprove bool) (startParams, error) {
	var switched *store.Chat
	restore := func() {
		if switched != nil {
			if rerr := reg.st.RestoreChatProvider(switched.ID, string(provider), *switched); rerr != nil {
				log.Printf("runs: restore chat %d provider after failed start: %v", switched.ID, rerr)
			}
		}
	}
	fail := func(e error) (startParams, error) {
		restore()
		return startParams{}, e
	}
	task, err := wm.GetTask(taskID)
	if err != nil {
		return fail(fmt.Errorf("runs: start: %w", err))
	}
	// Shared by Start and StartWhenBusy, before any busy decision or
	// registration. A failed re-check is advisory: the run can still start.
	if err := wm.RecheckVcs(task.WorkspaceID); err != nil {
		log.Printf("runs: re-check workspace %d VCS: %v", task.WorkspaceID, err)
	}
	if task.ArchivedAt != nil {
		return fail(fmt.Errorf("runs: start: task %d is archived", taskID))
	}
	if stop, ok, serr := reg.st.GetLineStop(task.WorkspaceID); serr == nil && ok {
		return fail(&LineStoppedError{WorkspaceID: task.WorkspaceID, PulledBy: stop.PulledBy, Reason: stop.Reason, PulledAt: stop.PulledAt})
	} else if serr != nil {
		return fail(fmt.Errorf("runs: start: check line stop: %w", serr))
	}

	chat, err := resolveChat(wm, taskID, chatID)
	if err != nil {
		return fail(fmt.Errorf("runs: start: %w", err))
	}
	if chat.ArchivedAt != nil {
		return fail(fmt.Errorf("runs: start: chat %d is archived", chat.ID))
	}
	// No explicit provider: inherit the chat's bound provider so the 2-positional
	// CLI form (<taskId> <prompt>) can continue the chat's last profile/provider.
	if provider == "" && chat.Provider != nil {
		provider = taskrunner.Provider(*chat.Provider)
	}
	// AD14: refuse a missing plugin provider for every caller before binding an
	// unbound chat or spawning anything, leaving profiles/automations untouched.
	checkProv := provider
	if checkProv == "" && chat.Provider != nil {
		checkProv = taskrunner.Provider(*chat.Provider)
	}
	if err := reg.checkPluginProviderAvailable(runner, checkProv); err != nil {
		return fail(err)
	}
	boundElsewhere := func() error {
		return fmt.Errorf("runs: start: chat %d is bound to provider %q, got %q: start a new chat for this provider (CLI: smind task chat new %d, then --chat <id>)", chat.ID, *chat.Provider, provider, taskID)
	}
	var prevRun *store.Run
	hadProviderSession := false
	if chat.Provider != nil && *chat.Provider != string(provider) {
		if !switchProvider {
			return fail(boundElsewhere())
		}
		if g := reg.gateFor(string(provider), time.Now()); g != nil && g.Hard() {
			switch g.Reason {
			case gate.ReasonNotSignedIn, gate.ReasonUnsupportedByHarness, gate.ReasonPluginUnavailable:
				return fail(&GatedError{Provider: string(provider), Gate: *g})
			}
		}
		if lr, ok, lerr := reg.st.LatestRunForChat(chat.ID); lerr == nil && ok {
			prevRun = &lr
		}
		prev, err := reg.st.SwitchChatProvider(chat.ID, *chat.Provider, string(provider))
		if err != nil {
			return fail(fmt.Errorf("runs: start: switch chat %d provider: %w", chat.ID, err))
		}
		switched = &prev
		p := string(provider)
		chat.Provider = &p
		if updated, uerr := reg.st.GetChat(chat.ID); uerr == nil {
			chat.AgentSession = updated.AgentSession
			hadProviderSession = updated.AgentSession != nil && *updated.AgentSession != ""
		} else {
			chat.AgentSession = nil
		}
	}

	catalog, ok := runner.ProviderCatalogFor(provider)
	if !ok {
		return fail(fmt.Errorf("runs: start: unknown provider %q", provider))
	}
	// #1295: when switching providers without an explicit permission mode,
	// carry forward the chat's prior permission policy (and drop AutoAccept if
	// the new provider does not support it). ResolveMode safely falls back to
	// the new provider's default mode if the inherited mode does not exist.
	if switched != nil && !explicitMode {
		if perm.Mode == "" && prevRun != nil && prevRun.PermissionMode != "" {
			perm.Mode = prevRun.PermissionMode
		}
		if !perm.AutoAccept && prevRun != nil && prevRun.AutoAccept && catalog.SupportsAutoAccept {
			perm.AutoAccept = true
		}
		if perm.AutoAccept && !catalog.SupportsAutoAccept {
			perm.AutoAccept = false
		}
	}
	// Drop an inherited disabled mode before validation so it starts on the
	// provider default instead of failing the run (AC15). An explicit one
	// is refused with the catalog's reason (AC13).
	mode, modeNote, err := taskrunner.ResolveMode(catalog, perm.Mode, explicitMode)
	if err != nil {
		return fail(fmt.Errorf("runs: start: %w", err))
	}
	perm.Mode = mode
	if err := taskrunner.ValidatePermissionSettings(catalog, perm); err != nil {
		return fail(fmt.Errorf("runs: start: %w", err))
	}
	// An empty mode resolves to the provider default -- for an ACP agent
	// whose modes aren't discovered yet that's ACPModeDefault, which runACP
	// treats as "leave the agent in its own start mode" unless the agent
	// really has a mode by that name; the run then records the agent's
	// actual mode as soon as its session reports it (applyReportedMode).
	if perm.Mode == "" {
		perm.Mode = catalog.DefaultMode
	}
	if refuseAutoApprove && taskrunner.ModeAutoApproves(catalog, perm) {
		return fail(fmt.Errorf("runs: start: a non-human caller may not pick an auto-approving permission configuration (permissionMode %q, autoAccept %t; ADR-0019); ask a human, or use a human-authored profile: pass profileId of a human-authored profile with the mode you need (see profile_list), or choose a mode that is not marked autoApproves in provider_list; a human can allow it for agents with `smind tools enable full-auto`", perm.Mode, perm.AutoAccept))
	}

	if !thinkingLevel.IsValid() {
		return fail(fmt.Errorf("runs: start: invalid thinking level %q", thinkingLevel))
	}
	if err := taskrunner.ValidateModel(catalog, model); err != nil {
		return fail(fmt.Errorf("runs: start: %w", err))
	}
	// An explicitly requested level must fit the provider and model it is
	// sent to; an inherited one is dropped with a note when the run starts
	// (taskrunner.RunPrompt), never refused here.
	if explicitLevel {
		if _, _, err := taskrunner.ResolveLevel(catalog, runner.RunnerKind(provider), model, thinkingLevel, true); err != nil {
			return fail(fmt.Errorf("runs: start: %w", err))
		}
	}

	// The bind is permanent, so it comes after every check above: a refused mode
	// or a mistyped provider must not stay on the chat. It is a
	// write-if-still-NULL: of two concurrent first prompts with different
	// providers one wins, and the other is refused here.
	if chat.Provider == nil {
		if chat, err = wm.BindChatProvider(chat.ID, string(provider)); err != nil {
			return fail(fmt.Errorf("runs: start: bind chat %d provider: %w", chat.ID, err))
		}
		if *chat.Provider != string(provider) {
			return fail(boundElsewhere())
		}
	}

	return startParams{task: task, folderKey: folderKey(task), taskID: taskID, chatID: chat.ID, provider: provider, prompt: prompt, perm: perm, thinkingLevel: thinkingLevel, model: model, modeNote: modeNote, catalog: catalog, switchedChat: switched, hadProviderSession: hadProviderSession, prevRun: prevRun}, nil
}

// runningRunForChat reports whether chatID has a StatusRunning run, and
// that run's id. The scan happens under reg.mu so the "busy, so enqueue"
// vs "idle, so start" decision in StartWhenBusy is atomic with every other
// Start and with finish's own state transitions.
func (reg *Registry) runningRunForChat(chatID int64) (string, bool) {
	reg.mu.Lock()
	defer reg.mu.Unlock()
	for _, existing := range reg.runs {
		if existing.chatID != chatID {
			continue
		}
		existing.mu.Lock()
		running := existing.status == StatusRunning
		existing.mu.Unlock()
		if running {
			return existing.id, true
		}
	}
	return "", false
}

// resolveChat returns the chat Start should use: wm.DefaultChat(taskID) if
// chatID is 0 (an omitted wire chatId, ADR-0016 P1.3's backward-compat
// path), otherwise wm.GetChat(chatID) after confirming it belongs to
// taskID -- a chat id from a different task is a clear error, not a
// same-worktree convenience.
func resolveChat(wm *workspace.Manager, taskID, chatID int64) (store.Chat, error) {
	if chatID == 0 {
		return wm.DefaultChat(taskID)
	}
	chat, err := wm.GetChat(chatID)
	if err != nil {
		return store.Chat{}, err
	}
	if chat.TaskID != taskID {
		return store.Chat{}, fmt.Errorf("chat %d belongs to task %d, not %d", chatID, chat.TaskID, taskID)
	}
	return chat, nil
}

func (reg *Registry) drive(ctx context.Context, r *run, runner *taskrunner.Runner) {
	// A panic anywhere below must not leave the run "running" forever (its
	// queue slot, its tree's concurrency guard, its clients): record it, then
	// finish the run as an error. Not when the panic came from finish itself:
	// finish already started persisting the terminal state and a second call
	// could double it.
	finishing := false
	defer func() {
		if v := recover(); v != nil {
			crash.Default().Record("runs.drive", v, debug.Stack())
			if !finishing {
				reg.finish(r, errors.New("the run stopped on an internal error"))
			}
		}
	}()
	events := make(chan taskrunner.Event)
	// resumeMsg / capErr are the forwarder's verdict on a turn a policy deny
	// cut short (#1505); drive reads them only after forwardDone closes.
	var resumeMsg string
	var capErr error
	forward := func(events chan taskrunner.Event) chan struct{} {
		forwardDone := make(chan struct{})
		// If this forwarder panics, nobody would drain events and the runner could
		// block on its next send while the run sat "running" forever: record it,
		// then cancel the run and drain what is still coming so the runner can end
		// and drive finishes the run (as an error, since it was cancelled).
		crash.GoThen("runs.forwardEvents", func() {
			defer close(forwardDone)
			for e := range events {
				if e.Type == taskrunner.EventTypeDone && e.StopReason == "cancelled" {
					// A provider that ends its turn "cancelled" after a policy deny
					// is resumed (below the per-rule cap), not ended (#1505).
					resume, cerr := r.onCancelledDone()
					capErr = cerr
					if resume != "" {
						resumeMsg = resume
						reg.record(r, taskrunner.Event{Type: taskrunner.EventTypeSessionNote, Text: "a policy deny ended the turn; resuming with the rule named"})
						continue
					}
				}
				reg.forwardEvent(r, e)
			}
		}, func() {
			r.cancel() // set once at construction: no lock (the panic may have been inside one)
			for range events {
			}
		})
		return forwardDone
	}
	forwardDone := forward(events)

	// No second "running" notification for the base: clients treat each
	// run.status as a status change. A live run's base reaches the UI with
	// the next run.list; the terminal run.status carries base and head.
	reg.captureProvenance(ctx, r, true)

	decider := runPermissionDecider{reg: reg, r: r}
	var err error
	if r.probe != nil {
		err = runner.RunPromptProbe(ctx, r.taskID, r.chatID, r.provider, r.prompt, r.model, *r.probe, events)
	} else if r.isolation != nil {
		err = runner.RunPromptIsolated(ctx, r.taskID, r.chatID, r.provider, r.prompt, r.model, *r.isolation, events)
	} else {
		prompt := r.prompt
		var hookErr error
		ctx, prompt, hookErr = reg.applyLaunchHooks(ctx, r, prompt)
		if hookErr != nil {
			// A closed plugin hook failed: nothing is spawned. RunPrompt owns
			// closing events, so do it here.
			close(events)
			err = hookErr
		} else {
			ctx = reg.withDelivery(ctx, r)
			ctx = reg.withRunContract(ctx, r)
			ctx = reg.withBrowserPolicy(ctx, r)
			ctx = taskrunner.WithElicitation(ctx, reg.elicitationEnabled(r))
			if pa, ok := r.promptAttachments(); ok {
				ctx = taskrunner.WithPromptAttachments(ctx, pa)
			}
			// carried is every seed put ahead of the prompt below, in the
			// order the agent reads them (#1147 records it on the run).
			carried := ""
			// A new chat carries its task handoff in the first prompt once;
			// the stored prompt stays the user's own text.
			if r.chatID != 0 && r.purpose == "" {
				if seed, err := reg.claimHandoffSeed(ctx, r); err != nil {
					log.Printf("runs: run %s: handoff seed: %v", r.id, err)
				} else if seed != "" {
					prompt = seed + prompt
					carried = seed + carried
					r.mu.Lock()
					r.deliveredPrompt = prompt
					r.mu.Unlock()
				}
			}
			// Seeded forks (ADR-0057) and compactions retain their own claims.
			seeded := false
			compactSeeded := false
			if r.chatID != 0 {
				// A compacted chat (#1151) starts a fresh provider session from its
				// stored view; with chat.autoCompact on, a chat past the budget is
				// compacted first. Both leave the stored prompt as the user's text.
				reg.autoCompactBeforeRun(ctx, r)
				if seed, ok, cerr := reg.st.ClaimChatCompactionSeed(r.chatID, time.Now()); cerr != nil {
					log.Printf("runs: run %s: claim compaction seed: %v", r.id, cerr)
				} else if ok {
					prompt = seed + prompt
					carried = seed + carried
					compactSeeded = true
					r.mu.Lock()
					r.deliveredPrompt = prompt
					r.mu.Unlock()
				}
			}
			if r.chatID != 0 {
				if seed, ok, serr := reg.st.ClaimChatForkSeed(r.chatID, time.Now()); serr != nil {
					log.Printf("runs: run %s: claim fork seed: %v", r.id, serr)
				} else if ok {
					prompt = seed + prompt
					carried = seed + carried
					seeded = true
					// The provider's session records the prompt it was given, so the
					// native_ref hash that finds this turn again is of that text.
					r.mu.Lock()
					r.deliveredPrompt = prompt
					r.mu.Unlock()
				}
			}
			// #1295: on an in-chat provider switch without a saved handle for
			// the target provider (or after a rewind that invalidated the
			// restored provider's handle), seed the fresh provider session
			// with bounded history and the task's brief.
			rewindSeeded := false
			if r.chatID != 0 && r.purpose == "" && carried == "" {
				needSeed := r.switchedFrom != "" && !r.hadProviderSession
				if !needSeed {
					if pending, perr := reg.st.ClaimRewindSeedPending(r.chatID); perr != nil {
						log.Printf("runs: run %s: claim rewind seed: %v", r.id, perr)
					} else if pending {
						needSeed = true
						rewindSeeded = true
					}
				}
				if needSeed {
					if seed, serr := reg.buildSwitchSeed(ctx, r); serr != nil {
						log.Printf("runs: run %s: build switch seed: %v", r.id, serr)
					} else if seed != "" {
						prompt = seed + prompt
						carried = seed + carried
						r.mu.Lock()
						r.deliveredPrompt = prompt
						r.mu.Unlock()
					}
				}
			}
			// A new chat's first run reads its workspace context first
			// (#1170). It is not carried history, so it stays out of carried.
			if seed := reg.workspaceContextSeed(ctx, r); seed != "" {
				prompt = seed + prompt
				r.mu.Lock()
				r.deliveredPrompt = prompt
				r.mu.Unlock()
			}
			if r.chatID != 0 && r.purpose == "" {
				reg.recordCarry(r, carried)
			}
			if note := r.guardNote; note != "" {
				select {
				case events <- taskrunner.Event{Type: taskrunner.EventTypeSessionNote, Text: note}:
				case <-ctx.Done():
				}
			}
			if note := r.modeNote; note != "" {
				select {
				case events <- taskrunner.Event{Type: taskrunner.EventTypeSessionNote, Text: note}:
				case <-ctx.Done():
				}
			}
			var turnSpan trace.Span
			if r.tracer != nil && r.tracer.Enabled() {
				_, turnSpan = reg.startSpan(r, "model.turn",
					trace.StringAttr("provider", string(r.provider)),
					trace.StringAttr("model", r.model),
				)
			}
			originalPrompt := prompt
			err = runner.RunPrompt(ctx, r.taskID, r.chatID, r.provider, prompt, decider, r.getPerm(), r.thinkingLevel, r.model, events)
			// A turn a policy deny cut short is resumed with the rule named,
			// until one rule has denied MaxPolicyDeniesPerRule calls (#1505).
			for err == nil {
				<-forwardDone
				if resumeMsg == "" {
					break
				}
				prompt, resumeMsg = r.denyContinuePrompt(originalPrompt, resumeMsg), ""
				events = make(chan taskrunner.Event)
				forwardDone = forward(events)
				err = runner.RunPrompt(ctx, r.taskID, r.chatID, r.provider, prompt, decider, r.getPerm(), r.thinkingLevel, r.model, events)
			}
			if err == nil && capErr != nil {
				err = capErr
			}
			if turnSpan != nil {
				turnStatus := trace.StatusOK
				if err != nil {
					turnStatus = trace.StatusError
				}
				turnSpan.End(turnStatus, err)
			}
			if err != nil && compactSeeded {
				if uerr := reg.st.UnclaimChatCompactionSeed(r.chatID); uerr != nil {
					log.Printf("runs: run %s: unclaim compaction seed: %v", r.id, uerr)
				}
			}
			if err != nil && seeded {
				// The first run failed: give the seed back so the retry carries it
				// (if the provider did see it, the retry repeats it: redundant, not lost).
				if uerr := reg.st.UnclaimChatForkSeed(r.chatID); uerr != nil {
					log.Printf("runs: run %s: unclaim fork seed: %v", r.id, uerr)
				}
			}
			if err != nil && rewindSeeded {
				if uerr := reg.st.UnclaimRewindSeedPending(r.chatID); uerr != nil {
					log.Printf("runs: run %s: unclaim rewind seed: %v", r.id, uerr)
				}
			}
		}
	}
	<-forwardDone
	finishing = true
	reg.finish(r, err)
}

// forwardEvent processes one runner event in drive's event-forwarder loop.
func (reg *Registry) forwardEvent(r *run, e taskrunner.Event) {
	if reg.forwardHook != nil {
		reg.forwardHook(e)
	}
	if e.Type == taskrunner.EventTypePermissionModeChanged {
		reg.applyReportedMode(r, e.Text, e.Initial)
		return
	}
	if e.Type == taskrunner.EventTypeRateLimit {
		reg.applyRateLimit(r, e.RateLimit)
		return
	}
	// #1068 (ADR-0027 R5): the daemon-side budget stop for
	// providers with no budget flag. Strictly before finish (the
	// forwarder drains before finish reads stopReason), and only
	// on a REPORTED cost -- unreported usage is never estimated.
	if e.Type == taskrunner.EventTypeUsage {
		reg.checkRunBudget(r, e.Usage)
	}
	reg.checkLoop(r, e)
	if e.Type == taskrunner.EventTypeEffort {
		reg.applyReportedEffort(r, e.Text, e.EffortUnconfirmed)
		return
	}
	// Claude replays user lines. A line equal to the pending steer
	// becomes user_steer echoed; a line equal to the prompt is the
	// human's own text and is dropped. ACP user lines are recorded.
	if e.Type == taskrunner.EventTypeUserMessage && r.runner != nil && r.runner.IsClaude(r.provider) {
		if reg.absorbClaudeUserLine(r, e.Text) {
			return
		}
	}
	reg.record(r, e)
}

// runPermissionDecider implements taskrunner.PermissionDecider for one run,
// bridging the provider's own blocking Decide call to Registry.RespondPermission
// via a pending-response channel recorded on the run itself.
//
// This deliberately never touches the events chan<- taskrunner.Event that
// drive's forwarder goroutine owns: Decide runs on whatever goroutine the
// provider dispatches the permission callback on (a distinct goroutine from
// RunPrompt's own forwarding, and, for ACP, one that doesn't even share
// RunPrompt's ctx -- see acp/rpc.go's handleInboundRequest, dispatched with
// context.Background()). A second concurrent writer on that events channel
// would be exactly the close-vs-send race class this project has already
// hit; going through reg.record instead sidesteps it entirely, since record
// was already designed (by Stop/History/List) to be called safely from any
// goroutine.
type runPermissionDecider struct {
	reg *Registry
	r   *run

	// browser marks the daemon's own browser gate card (ADR-0061): the provider's
	// permission mode must not answer it (no AutoAccept shortcut), the policy
	// engine was already consulted by the gate, and no saved "always" grant exists
	// for it. timeout, when set, replaces the registry's permission timeout, and
	// timedOut (when set) is told whether the wait ended by timeout.
	browser  bool
	timeout  time.Duration
	timedOut *bool
}

func (d runPermissionDecider) waitFor() time.Duration {
	if d.timeout > 0 {
		return d.timeout
	}
	return d.reg.getPermissionTimeout()
}

func (d runPermissionDecider) Decide(ctx context.Context, summary string, options []taskrunner.PermissionOption) (string, error) {
	return d.DecideDetailed(ctx, summary, nil, options)
}

// notifyResolved publishes permission.resolved for a request that was
// pending (nil-safe when no notifier is set).
func (d runPermissionDecider) notifyResolved(requestID, optionID, reason string) {
	if n := d.reg.getNotifier(); n != nil {
		n.NotifyPermissionResolved(d.r.id, d.r.taskID, d.r.chatID, requestID, optionID, reason)
	}
}

// DecideDetailed implements taskrunner.DetailedPermissionDecider: detail
// (possibly nil) is recorded on the permission_request event.
func (d runPermissionDecider) DecideDetailed(ctx context.Context, summary string, detail *taskrunner.PermissionDetail, options []taskrunner.PermissionOption) (string, error) {
	optionID, _, err := d.decide(ctx, summary, detail, options, false)
	return optionID, err
}

// DecideDetailedWithReason implements taskrunner.DenyReasonDecider: like
// DecideDetailed, plus why it denied ("" otherwise): the policy engine's
// reason, or the text a human typed with the Deny. Only the Claude Code
// adapter calls this, and only it can pass the reason to the model, so a
// request that arrives here is marked as carrying a human reason.
func (d runPermissionDecider) DecideDetailedWithReason(ctx context.Context, summary string, detail *taskrunner.PermissionDetail, options []taskrunner.PermissionOption) (string, string, error) {
	return d.decide(ctx, summary, detail, options, true)
}

// autoAcceptActive reports whether this run should auto-approve the current
// permission request: either the explicit AutoAccept toggle is on, or the run's
// live permission mode is the provider's synthetic auto-accept mode (e.g.
// Antigravity's "full-access"). Read per request so live SetPermissionMode
// switches take effect immediately.
func (d runPermissionDecider) autoAcceptActive() bool {
	perm := d.r.getPerm()
	if perm.AutoAccept {
		return true
	}
	var (
		spec providers.Spec
		ok   bool
	)
	if d.r.runner != nil {
		spec, ok = d.r.runner.ProviderSpecFor(d.r.provider)
	} else {
		spec, ok = providers.Default().Get(string(d.r.provider))
	}
	return ok && taskrunner.IsSyntheticAutoAcceptMode(spec, perm.Mode)
}

func (d runPermissionDecider) decide(ctx context.Context, summary string, detail *taskrunner.PermissionDetail, options []taskrunner.PermissionOption, carriesReason bool) (string, string, error) {
	requestID, err := newRunID()
	if err != nil {
		return "", "", fmt.Errorf("runs: permission request id: %w", err)
	}
	// The grant offer is the daemon's alone: one an adapter or an agent put on the
	// request detail is dropped, so it can neither show a forged offer nor claim a class.
	if detail != nil && detail.Grant != nil {
		c := *detail
		c.Grant = nil
		detail = &c
	}

	// System runs (ADR-0026) never wait on a human: reject immediately,
	// record the request/resolution pair, and publish no notification.
	if d.r.purpose != "" {
		optionID, ok := firstOptionByKind(options, "reject_once", "reject_always")
		if !ok {
			return "", "", fmt.Errorf("runs: system run permission request %q: no reject option offered: %+v", requestID, options)
		}
		d.reg.record(d.r, taskrunner.Event{
			Type:                taskrunner.EventTypePermissionRequest,
			PermissionRequestID: requestID,
			PermissionSummary:   summary,
			PermissionOptions:   options,
			PermissionDetail:    detail,
		})
		d.reg.record(d.r, taskrunner.Event{
			Type:                 taskrunner.EventTypePermissionResolved,
			PermissionRequestID:  requestID,
			PermissionOptionID:   optionID,
			PermissionResolution: PermissionResolvedBySystem,
		})
		return optionID, "", nil
	}

	// A daemon-owned seat's floor (ADR-0047) judges every request before
	// AutoAccept and the policy engine: it is always on, never parks a
	// request and never notifies, and allow=false resolves to a deny.
	if optionID, denyReason, handled := d.applySeatFloor(requestID, summary, detail, options); handled {
		if optionID == "" {
			return "", "", fmt.Errorf("runs: seat floor: no reject option offered for request %q: %+v", requestID, options)
		}
		return optionID, denyReason, nil
	}

	// A goal run's money and legal MCP calls (#1583) are refused before
	// AutoAccept, the policy engine or a human could allow them; every other
	// MCP call above read is logged for the goal and goes on as before.
	if optionID, denyReason, handled := d.applyGoalActionClass(ctx, requestID, summary, detail, options); handled {
		if optionID == "" {
			return "", "", fmt.Errorf("runs: goal action class: no reject option offered for request %q: %+v", requestID, options)
		}
		return optionID, denyReason, nil
	}

	// AutoAccept (ACP only, validated at Start): the human chose to approve
	// every prompt for this run, so allow immediately without registering
	// a pending channel -- recorded back-to-back as a request and its
	// resolution, tagged PermissionResolvedByAutoAccept so the timeline can
	// tell it apart from a real human answer. This is the only auto-allow
	// smind performs, and it's the human's own per-run choice (ADR-0019).
	// A remote run (ADR-0048) never takes this shortcut: the callee's
	// policy floor and standing rules must see every request, defence in
	// depth on top of StartWhenBusy forcing AutoAccept off.
	// Auto-accept never reaches outside the task (#1259): one floor decides
	// that for every provider and seat, and a hit leaves the shortcut for the
	// engine or the human.
	var floorHit *permpolicy.FloorHit
	autoAccept := !d.browser && d.autoAcceptActive() && d.r.origin != store.ChatQueueSourceRemote
	if autoAccept {
		if hit, ok := d.autoAcceptFloor(requestID, summary, detail); ok {
			autoAccept, floorHit = false, &hit
		}
	}
	if autoAccept {
		if optionID, ok := firstOptionByKind(options, "allow_once", "allow_always"); ok {
			d.reg.record(d.r, taskrunner.Event{
				Type:                taskrunner.EventTypePermissionRequest,
				PermissionRequestID: requestID,
				PermissionSummary:   summary,
				PermissionOptions:   options,
				PermissionDetail:    detail,
			})
			d.reg.record(d.r, taskrunner.Event{
				Type:                 taskrunner.EventTypePermissionResolved,
				PermissionRequestID:  requestID,
				PermissionOptionID:   optionID,
				PermissionResolution: taskrunner.PermissionResolvedByAutoAccept,
			})
			return optionID, "", nil
		}
	}

	// The policy engine (ADR-0047) answers what a standing rule or the
	// floor decides; only an `ask` (or an engine that is off) parks the
	// request for a human, with the policy footprint on its detail.
	var optionID, denyReason, grantClass string
	var handled bool
	if !d.browser { // the browser gate consulted the engine itself, with the right tool name
		optionID, denyReason, handled, detail, grantClass = d.applyPolicy(requestID, summary, detail, options)
	}
	if handled {
		if optionID == "" {
			return "", "", fmt.Errorf("runs: policy denied permission request %q: no reject option offered: %+v", requestID, options)
		}
		return optionID, denyReason, nil
	}
	// A validator runs the commands its contract names without asking (#1211).
	if !d.browser {
		if id, ok := d.applyValidatorContract(requestID, summary, detail, options); ok {
			return id, "", nil
		}
	}
	if floorHit != nil && (detail == nil || detail.Policy == nil) {
		detail = withPolicy(detail, floorInfo(*floorHit))
	}
	policyOn := detail != nil && detail.Policy != nil
	askedByRule := detail != nil && detail.Policy != nil && detail.Policy.RuleID != "" && detail.Policy.Action == string(permpolicy.ActionAsk)

	// A saved grant ((removed 2026-12-09, see git history)) only ever turns the
	// engine's plain, grantable `ask` into allow_once, after the floor and every
	// rule; a request that qualifies and has no usable grant is offered one.
	var grant *grantOffer
	if grantClass != "" {
		if grant = d.buildGrantOffer(detail, options, grantClass); grant != nil {
			if id, ok := d.applyGrant(requestID, summary, detail, options, grant); ok {
				return id, "", nil
			}
			detail = withGrantOffer(detail, grant)
		}
	}

	// Steward Mode (#1334): an ask that stays inside the task worktree is
	// answered by the Steward seat, audited; everything else waits for the Human.
	// A skip carries its reason on the pending detail (#1349).
	id, reason, ok, stewardDetail := d.applySteward(ctx, requestID, summary, detail, options, askedByRule)
	detail = stewardDetail
	if ok {
		return id, reason, nil
	}

	ch := make(chan permissionAnswer, 1)
	d.r.mu.Lock()
	d.r.pendingPermissions[requestID] = &pendingPermission{ch: ch, options: options, carriesReason: carriesReason, grant: grant, askedAt: time.Now()}
	d.r.mu.Unlock()

	if n := d.reg.getNotifier(); n != nil {
		n.NotifyPermissionPending(d.r.id, d.r.taskID, d.r.chatID, requestID, summary, options)
	}

	d.reg.record(d.r, taskrunner.Event{
		Type:                taskrunner.EventTypePermissionRequest,
		PermissionRequestID: requestID,
		PermissionSummary:   summary,
		PermissionOptions:   options,
		PermissionDetail:    detail,
	})

	var permSpan trace.Span
	if d.r.tracer != nil && d.r.tracer.Enabled() {
		_, permSpan = d.reg.startSpan(d.r, "permission.wait",
			trace.StringAttr("permission.request_id", requestID),
			trace.StringAttr("provider", string(d.r.provider)),
		)
	}

	timer := time.NewTimer(d.waitFor())
	defer timer.Stop()
	timerC := timer.C

	// A timeout holds the request by default (#1479): the run stays blocked on
	// it, shown as waiting on the Human, so the loop goes round once more with
	// no timer. The browser gate (its own timeout) and permissions.onAskTimeout
	// "deny" keep the old answer-with-a-reject.
	for {
		select {
		case answer := <-ch:
			optionID := answer.optionID
			// Recorded here, on the same goroutine right after Decide wakes up
			// -- not by RespondPermission directly -- so there's exactly one
			// code path appending both the request and its resolution to
			// history, in the correct order relative to Decide actually
			// returning (see RespondPermission's own doc comment).
			resolved := taskrunner.Event{
				Type:                 taskrunner.EventTypePermissionResolved,
				PermissionRequestID:  requestID,
				PermissionOptionID:   optionID,
				PermissionResolution: taskrunner.PermissionResolvedByHuman,
				PermissionActor:      answer.actor,
			}
			if answer.saveGrant && grant != nil {
				if id := d.saveGrant(requestID, grant, answer.actor, answer.runnerOptIn); id != 0 {
					resolved.PermissionRuleID = fmt.Sprintf("grant-saved:%d", id)
				}
			}
			d.reg.record(d.r, resolved)
			d.notifyResolved(requestID, optionID, "human")
			if policyOn {
				outcome := permpolicy.OutcomeHumanDeny
				if o, ok := optionByID(options, optionID); ok && strings.HasPrefix(o.Kind, "allow") {
					outcome = permpolicy.OutcomeHumanAllow
				}
				d.recordPolicyOutcomeBy(d.policyRequest(requestID, summary, detail), outcome, answer.actor)
			}
			if permSpan != nil {
				permSpan.End(trace.StatusOK, nil, trace.StringAttr("permission.resolution", "human"))
			}
			return optionID, answer.reason, nil

		case <-timerC:
			if d.timedOut == nil && d.timeout == 0 && d.reg.holdOnAskTimeout() {
				timerC = nil
				d.hold(requestID, summary)
				continue
			}
			// Nobody answered within the timeout: auto-resolve to deny (never
			// allow, regardless of permission mode -- see
			// PermissionResolvedByTimeout) so the run continues instead of
			// hanging forever on one unanswered request. abandon first, so a
			// RespondPermission call that arrives right after this fires gets a
			// clear "already resolved" error instead of racing a send into a
			// channel nobody will read from again (same reasoning as the
			// ctx.Done()/d.r.ctx.Done() cases below).
			d.abandon(requestID)
			if d.timedOut != nil {
				*d.timedOut = true
			}
			optionID, ok := firstOptionByKind(options, "reject_once", "reject_always")
			if !ok {
				return "", "", fmt.Errorf("runs: permission request %q timed out with no reject option offered: %+v", requestID, options)
			}
			wait := d.waitFor()
			d.r.noteExpiredPermission(time.Now())
			d.r.setPermWait(wait)
			log.Printf("runs: run %s: permission request %s (%s) expired unanswered after %s: resolved as a timeout, not a human denial", d.r.id, requestID, summary, wait)
			d.reg.record(d.r, taskrunner.Event{
				Type:                 taskrunner.EventTypePermissionResolved,
				PermissionRequestID:  requestID,
				PermissionOptionID:   optionID,
				PermissionResolution: taskrunner.PermissionResolvedByTimeout,
			})
			d.notifyResolved(requestID, optionID, "timeout")
			if policyOn {
				d.recordPolicyOutcome(d.policyRequest(requestID, summary, detail), permpolicy.OutcomeTimeoutDeny)
			}
			// The reason lets a provider that can carry a message (claude-native)
			// say "timed out". ACP and Codex answer with an option only: the agent
			// sees the reject choice, while the run log records the timeout.
			if permSpan != nil {
				permSpan.End(trace.StatusOK, nil, trace.StringAttr("permission.resolution", "timeout"))
			}
			return optionID, taskrunner.TimeoutReason(wait), nil

		case <-ctx.Done():
			// The provider's own per-request ctx was cancelled out from under
			// us -- for claude-native, this is the real `claude` CLI
			// subprocess's own internal auto-deny fallback firing (see
			// PermissionResolvedByProviderCancellation and
			// (removed 2026-12-09, see git history)), well
			// before either a human or smind's own timeout got a chance to
			// resolve it. No option was actually chosen -- there may not even
			// be a relevant one to synthesize -- so this only records *that*
			// it was cancelled, distinguishably from the other three
			// resolution reasons.
			d.abandon(requestID)
			d.reg.record(d.r, taskrunner.Event{
				Type:                 taskrunner.EventTypePermissionResolved,
				PermissionRequestID:  requestID,
				PermissionResolution: taskrunner.PermissionResolvedByProviderCancellation,
			})
			d.notifyResolved(requestID, "", "providerCancelled")
			if permSpan != nil {
				permSpan.End(trace.StatusError, ctx.Err(), trace.StringAttr("permission.resolution", "providerCancelled"))
			}
			return "", "", ctx.Err()

		case <-d.r.ctx.Done():
			// The run itself was stopped. ctx above is the provider's own
			// per-request context, which for ACP is context.Background() and
			// so would never fire here on its own -- d.r.ctx (the run's own
			// cancellable context, cancelled by Registry.Stop) is what
			// guarantees this Decide call unblocks instead of hanging forever
			// once a pending permission request's run is stopped.
			d.abandon(requestID)
			d.notifyResolved(requestID, "", "runEnded")
			if permSpan != nil {
				permSpan.End(trace.StatusError, d.r.ctx.Err(), trace.StringAttr("permission.resolution", "runEnded"))
			}
			return "", "", d.r.ctx.Err()
		}
	}
}

// hold marks requestID as held past the timeout: it stays pending, the run
// shows as waiting on the Human, and a later approve or deny still resolves it.
func (d runPermissionDecider) hold(requestID, summary string) {
	now := time.Now()
	d.r.noteExpiredPermission(now)
	d.reg.record(d.r, taskrunner.Event{
		Type: taskrunner.EventTypeSessionNote,
		Text: fmt.Sprintf("Permission %s is held: nobody answered within %s, so the run stays blocked until the Human approves or denies it (smind task approve / deny).", quoteSummary(summary), d.waitFor().Round(time.Second)),
	})
	// heldAt is set last: a reader that sees the hold sees the count and the note.
	d.r.mu.Lock()
	if p := d.r.pendingPermissions[requestID]; p != nil {
		p.heldAt = &now
	}
	d.r.mu.Unlock()
	d.reg.notifyRunStatus(d.r)
	if !d.r.noNotify {
		block := BuildChildEventBlock(ChildEventFacts{
			TaskID: d.r.taskID, RunID: d.r.id, Status: string(StatusRunning),
			EndCause: "waiting on the Human: permission held; approve or deny the pending request",
		})
		if err := d.reg.FollowConsumer().noticeFollowers(d.r.taskID, block, "permission-held:"+d.r.id+":"+requestID, "permission hold"); err != nil {
			log.Printf("runs: permission hold notice: %v", err)
		}
	}
	log.Printf("runs: run %s: permission request %s (%s) unanswered after %s: held for the Human, the run stays blocked", d.r.id, requestID, summary, d.waitFor())
}

// firstOptionByKind returns the ID of the first option in options whose
// Kind matches any of kinds, mirroring acp.AutoApprovePolicy/AutoDenyPolicy's
// own "first option of a matching kind" selection logic -- used both for
// AutoAccept's auto-allow and for the timeout's auto-deny.
func firstOptionByKind(options []taskrunner.PermissionOption, kinds ...string) (string, bool) {
	for _, o := range options {
		for _, k := range kinds {
			if o.Kind == k {
				return o.ID, true
			}
		}
	}
	return "", false
}

// abandon removes requestID's pending channel so a RespondPermission call
// that arrives after Decide already gave up (via ctx cancellation) gets a
// clear "unknown/already resolved" error instead of silently succeeding
// into a channel nobody will ever read from again.
func (d runPermissionDecider) abandon(requestID string) {
	d.r.mu.Lock()
	delete(d.r.pendingPermissions, requestID)
	d.r.mu.Unlock()
}

// RespondPermission answers runID's pending permission request requestID
// with optionID, from any caller regardless of which connection (if any) is
// watching the run -- mirroring Stop's cross-connection reasoning. The
// blocked Decide call (see runPermissionDecider) wakes up and itself
// records the EventTypePermissionResolved event once it does.
//
// Looking up the channel and sending into it happen under the same r.mu
// critical section as deleting the map entry on success, which is what
// makes double-answering (or answering after Decide already gave up)
// reliably detectable as an error rather than racy: the buffered(1) channel
// starts empty, so the first successful send both delivers the answer and
// atomically removes requestID from the map before releasing the lock: any
// second call -- whether truly concurrent (blocked on the same mutex) or
// merely later -- finds no entry and returns a clear error, never a silent
// no-op, a panic, or (worse) a second value nobody will ever receive.
func (reg *Registry) RespondPermission(runID, requestID, optionID string) error {
	_, err := reg.RespondPermissionWithReason(runID, requestID, optionID, "")
	return err
}

// MaxDenyReasonRunes caps the text a human can attach to a Deny.
const MaxDenyReasonRunes = 500

// ErrDenyReason marks a refused deny reason (too long, not text, or sent with
// an option that is not a deny).
var ErrDenyReason = errors.New("deny reason refused")

// SanitizeDenyReason trims reason and checks it is plain text of at most
// MaxDenyReasonRunes runes. Control characters other than a newline are
// replaced by a space; invalid UTF-8 and NUL are refused. The result is only
// ever shown to the model as the deny message; which option is chosen never
// depends on it (RespondPermissionWithReason checks the option kind).
func SanitizeDenyReason(reason string) (string, error) {
	if !utf8.ValidString(reason) || strings.ContainsRune(reason, 0) {
		return "", fmt.Errorf("%w: not valid text", ErrDenyReason)
	}
	reason = strings.TrimSpace(strings.Map(func(r rune) rune {
		if r != '\n' && unicode.IsControl(r) {
			return ' '
		}
		return r
	}, reason))
	if utf8.RuneCountInString(reason) > MaxDenyReasonRunes {
		return "", fmt.Errorf("%w: longer than %d characters", ErrDenyReason, MaxDenyReasonRunes)
	}
	return reason, nil
}

// RespondPermissionWithReason is RespondPermission plus the text a human typed
// with a Deny. A non-empty reason is only accepted with a reject option of
// the pending request, and is passed on to the model only when the provider
// can carry it and the answer was handed to the waiting decider (delivered: a
// timeout firing at the same instant can still win, as for the option itself); otherwise the Deny is sent as usual and delivered
// is false. An empty reason behaves exactly like RespondPermission.
func (reg *Registry) RespondPermissionWithReason(runID, requestID, optionID, reason string) (delivered bool, err error) {
	return reg.RespondPermissionAs(runID, requestID, optionID, reason, "")
}

// RespondPermissionAs is RespondPermissionWithReason attributed to actor
// (e.g. "user:alice" when optional users and roles are enabled; Issue #1299).
// An empty actor behaves identically to RespondPermissionWithReason.
func (reg *Registry) RespondPermissionAs(runID, requestID, optionID, reason, actor string) (delivered bool, err error) {
	if reason != "" {
		if reason, err = SanitizeDenyReason(reason); err != nil {
			return false, err
		}
	}
	r, err := reg.get(runID)
	if err != nil {
		return false, err
	}

	r.mu.Lock()
	pp, ok := r.pendingPermissions[requestID]
	if !ok {
		r.mu.Unlock()
		return false, fmt.Errorf("runs: permission request %q: %w", requestID, ErrNotFound)
	}
	if reason != "" {
		if o, found := optionByID(pp.options, optionID); !found || !strings.HasPrefix(o.Kind, "reject") {
			r.mu.Unlock()
			return false, fmt.Errorf("%w: only a deny option can carry a reason", ErrDenyReason)
		}
	}
	answer := permissionAnswer{optionID: optionID, actor: actor}
	if pp.carriesReason {
		answer.reason = reason
	}
	select {
	case pp.ch <- answer:
		delete(r.pendingPermissions, requestID)
		r.mu.Unlock()
		return reason != "" && pp.carriesReason, nil
	default:
		r.mu.Unlock()
		return false, fmt.Errorf("runs: permission request %q already resolved", requestID)
	}
}

// permissionAnswer is what a human's answer sends to the blocked Decide call.
type permissionAnswer struct {
	optionID string
	reason   string
	// saveGrant is a human's "allow always in this project" (RespondPermissionScoped,
	// validated against the request's offer before it is sent); actor names who.
	saveGrant   bool
	actor       string
	runnerOptIn bool
}

// pendingPermission is one parked permission request: the channel its answer
// arrives on, the options it offered, and whether the provider can pass a
// human's deny reason to the model.
type pendingPermission struct {
	askedAt       time.Time
	escalated     bool
	ch            chan permissionAnswer
	options       []taskrunner.PermissionOption
	carriesReason bool
	// grant is the saved-grant offer this request carried, nil when it could not be saved.
	grant *grantOffer
	// heldAt is when the request passed the permission timeout and was held
	// for the Human instead of denied (#1479); nil = still inside the timeout.
	heldAt *time.Time
}

// record appends e to r's history and broadcasts it to every subscriber
// current at the time of the append. It's only ever called serially, in
// finish order, by the one drive goroutine for r -- so subscribers always
// see a single, globally consistent event order with no interleaving to
// worry about here (the harder ordering question, backfill racing a new
// subscriber joining, is Subscribe's, addressed in its own doc comment).
func (reg *Registry) record(r *run, e Event) {
	var digest *ProgressSummary
	var toolSpanEnd trace.Span
	var toolSpanEndStatus trace.Status
	var toolSpanEndErr error
	r.mu.Lock()
	// Raw is the backend-native value and is never persisted or replayed:
	// subscribers get e with it, but the resident history drops it at append so
	// a long-running run's history does not grow with it (#1376).
	he := e
	he.Raw = nil
	r.notePermissionEventLocked(e)
	r.noteBackgroundEventLocked(e)
	r.history = append(r.history, he)
	r.histBytes += eventBytes(he)
	if e.Type == taskrunner.EventTypeDone && !r.budgetExceeded && !r.loopDetected && r.stopReason == "" {
		// Keep the first terminal reason (#1336, #1368): a daemon-set reason
		// such as budget_exceeded may already be in place when the agent's
		// Done event arrives (runner select can race ctx cancellation vs
		// Done send). The agent's end_turn must not overwrite it.
		r.stopReason = e.StopReason
	}
	if e.Type == taskrunner.EventTypeUsage && e.Usage != nil {
		r.usage = e.Usage
	}
	if e.Type == taskrunner.EventTypeToolCall && e.ToolCallID != "" {
		if r.toolCallIDs == nil {
			r.toolCallIDs = make(map[string]struct{})
		}
		if _, seen := r.toolCallIDs[e.ToolCallID]; !seen {
			r.toolCallIDs[e.ToolCallID] = struct{}{}
			now := time.Now()
			r.recentToolCalls = noteToolProgressTarget(r.recentToolCalls, e, now)
			digest = reg.progressSummaryLocked(r, now, false)
		}
		toolSpanEnd, toolSpanEndStatus, toolSpanEndErr = reg.noteToolSpanLocked(r, e)
	}
	seq := r.nextEventSeq
	r.nextEventSeq++
	subs := make([]*subQueue, 0, len(r.subscribers))
	for _, q := range r.subscribers {
		subs = append(subs, q)
	}
	r.mu.Unlock()
	if toolSpanEnd != nil {
		toolSpanEnd.End(toolSpanEndStatus, toolSpanEndErr)
	}
	reg.emitProgress(digest)

	// Best-effort: a transient persistence failure here doesn't corrupt or
	// stop the run itself (the in-memory history/subscriber delivery above
	// already happened), and record has no caller able to act on an error --
	// it runs on drive's internal forwarding goroutine, not on behalf of any
	// request. A run whose events failed to persist just won't survive a
	// restart with full history; it still finishes and streams normally in
	// the current process.
	reg.persist(r, seq, e)

	if e.Type == taskrunner.EventTypeUsage && e.Usage != nil {
		reg.upsertUsage(r, e.Usage)
	}

	for _, q := range subs {
		q.push(e)
	}
}

// applyRateLimit keeps the latest rejected rate-limit signal on the run for
// finish to classify with. Non-rejected signals are recorded as passive plan
// usage for the provider instance instead.
func (reg *Registry) applyRateLimit(r *run, sig *taskrunner.RateLimitSignal) {
	if sig == nil {
		return
	}
	if sig.Status != "rejected" {
		reg.mu.Lock()
		rec := reg.providerUsageRecorder
		reg.mu.Unlock()
		if rec != nil {
			rec.RecordClaudeRateLimit(string(r.provider), sig)
		}
		return
	}
	r.mu.Lock()
	r.rateSignal = &failure.Signal{Status: sig.Status, ResetsAt: sig.ResetsAt, Type: sig.Type}
	r.mu.Unlock()
}

func cloneTimePtr(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	v := *t
	return &v
}

func (reg *Registry) finish(r *run, err error) {
	reg.finishWG.Add(1)
	defer reg.finishWG.Done()
	// An unacked steer is queued while the run is still running, before the
	// terminal status, so deliverOne later in finish can start it and a
	// write-error path cannot enqueue the same text again.
	reg.enqueueUnackedSteer(r)
	now := time.Now()

	// Rows still buffered for the store (persistbuf.go) go out before anything
	// that depends on the run's rows being complete.
	reg.flushPersist(r)

	r.mu.Lock()
	stopRequested := r.stopRequested
	pluginStoppedNote := r.pluginStoppedNote
	stopReason := r.stopReason
	if r.budgetExceeded && (stopReason == "" || stopReason == "end_turn") {
		stopReason = StopReasonBudgetExceeded
		r.stopReason = stopReason
	}
	if r.loopDetected && (stopReason == "" || stopReason == "end_turn") {
		stopReason = StopReasonLoopDetected
		r.stopReason = stopReason
	}
	usage := r.usage
	toolCalls := len(r.toolCallIDs)
	offered := r.offered
	cause := agentErrorCause(r.history)
	rateSignal := r.rateSignal
	permCause := r.permCause
	bgCause := r.backgroundWaitCauseLocked(stopReason)
	r.mu.Unlock()

	if pluginStoppedNote != "" {
		reg.record(r, Event{Type: taskrunner.EventTypeSessionNote, Text: pluginStoppedNote})
		reg.flushPersist(r)
	}

	// Idempotent re-upsert so the row reflects the final value. A run that
	// never emitted usage gets no row.
	if usage != nil {
		reg.upsertUsage(r, usage)
	}
	// #1574: a goal run's final spend may cross a budget threshold.
	reg.goalSpendAfterRun(r)

	var status Status
	var errMsg string
	switch {
	case pluginStoppedNote != "":
		status = StatusError
		errMsg = pluginStoppedNote
	case stopRequested:
		status = StatusStopped
	case stopReason == StopReasonLoopDetected:
		// #1282: the daemon cut a repeating run; it ends done with the
		// stop reason saying why (never an error, never needs-continue).
		status = StatusDone
	case stopReason == StopReasonBudgetExceeded:
		// #1068 (ADR-0027 R5): the daemon cut the run at the budget cap.
		// It ends done (no new status): the disposition and stop reason
		// say what happened, and a budget raise plus "continue" resumes.
		status = StatusDone
	case err != nil:
		status = StatusError
		errMsg = err.Error()
		if cause != "" {
			// The agent said why in its own words before the generic error
			// ("[error] 429 Usage limit reached ... resets 17:35"): lead with it.
			errMsg = joinErrorCause(cause, errMsg)
		}
		if permissionCause := permissionFailureCause(stopReason, permCause, err); permissionCause != "" {
			errMsg = joinErrorCause(permissionCause, errMsg)
		}
		if r.isolation != nil || r.probe != nil {
			errMsg = clipErrMsg(errMsg)
		}
	default:
		status = StatusDone
		// A turn a permission cut short says why (#1479).
		errMsg = EndCause(stopReason, permCause)
		if errMsg == "" {
			// A turn that ended waiting on a background job that died with
			// it says so, so the parent acts on it (#1524).
			errMsg = bgCause
		}
		// Claude Code answers an exhausted account with a normal, EMPTY result
		// whose only text is its refusal ("You've hit your session limit ·
		// resets 1pm"): the run "succeeds" with zero work and the tree stalls
		// silently (the second in-smind dogfood tree lost two hours to it).
		// Such a run is a rate-limited error, so the typed reason, the cooldown,
		// the failover policies and the parent notification all apply.
		if text := reg.limitRefusal(r, usage, toolCalls); text != "" {
			status, errMsg = StatusError, text
		}
	}

	// O1: capture the terminal-state provenance BEFORE the terminal status
	// is persisted, so the row and the in-memory status agree. The ctx is
	// fresh (not the run's), so a Stop-cancelled run still captures.
	reg.captureProvenance(context.Background(), r, false)

	// ADR-0053: point at the provider's session BEFORE the terminal status is
	// persisted and published, so a reader that sees "done" always finds
	// native_ref. It needs only the run and the finish time, never the status.
	reg.captureNativeRef(r, now)

	// End the per-run trace before persisting or publishing terminal status.
	// The root "run" span is only on disk once ended+closed; if we end it
	// later (after the in-memory/DB status becomes terminal) a poller like
	// waitForTerminal can observe terminal status before the root span exists,
	// which made trace tests flaky (#1350). Ending here keeps the trace
	// consistent with the terminal state observers can see.
	var finalErr error
	if errMsg != "" {
		finalErr = errors.New(errMsg)
	}
	reg.finishRunTrace(r, status, finalErr)
	log.Printf("runs: run %s trace=%s finished status=%s", r.id, r.traceID, status)

	// Persist before the in-memory status transition below becomes
	// visible, not after: otherwise a caller that observes the terminal
	// status in memory (History/List, CloseAll's own callers, a test
	// polling waitForStatus) has no guarantee the persisted row already
	// matches -- a real, CI-reproducible race (30/30 passing locally,
	// failing under CI's slower scheduling), not hypothetical. Best-effort
	// past this point: finish has no caller able to act on a persistence
	// error, and the in-memory transition below (what every other Registry
	// method actually relies on) happens regardless of whether this
	// succeeds.
	_, _ = reg.st.UpdateRunStatus(r.id, string(status), &now, stopReason, errMsg)

	var sideEffects string
	if status == StatusStopped && (stopReason == StopReasonDaemonRestart || stopReason == StopReasonDaemonRestartFresh) {
		sideEffects = store.SideEffectsSome
		if rows, err := reg.st.ListRunEvents(r.id); err == nil {
			sideEffects = classifyRunSideEffects(rows)
		}
		_ = reg.st.UpdateRunSideEffects(r.id, sideEffects)
	}

	// ADR-0041 B1: classify only error runs, stored with the same ordering
	// rule. Never alters status, stop reason, error text or disposition.
	var fail failure.Result
	if status == StatusError {
		code, retryAfter := taskrunner.FailureHint(err)
		fail = failure.Classify(failure.Input{Provider: string(r.provider), Err: errMsg, Signal: rateSignal, Vendor: providers.VendorOf(string(r.provider)), Model: r.model, Code: code, RetryAfter: retryAfter}, time.Now())
		// A CLI that died without a result is its own typed failure; a stderr
		// that says it hit a usage limit is still a rate limit, the more
		// actionable of the two.
		var cliExit *taskrunner.CLIExitError
		if memscope.IsLimit(err) {
			// #1141: the run's own scope recorded a kill at its memory cap.
			// That is the cause, whatever the dying CLI's last text said.
			fail = failure.Result{Kind: failure.KindMemoryLimit}
		} else if pluginStoppedNote != "" {
			fail.Kind = failure.KindCLIExited
		} else if fail.Kind == "" && errors.As(err, &cliExit) {
			fail.Kind = failure.KindCLIExited
		}
		if fail.Kind != "" {
			_ = reg.st.UpdateRunFailure(r.id, fail.Kind, fail.Window, fail.ResetAt, fail.ResetInferred, fail.ResetZone)
		}
		// ADR-0041 F1: a rate limit with a known, future reset puts the
		// provider on cooldown. An unknown reset sets none (never guess a
		// time); system runs (probe/reflect/curate) and model-scoped windows
		// never do.
		now := time.Now()
		if failure.IsPlanLimit(fail.Kind) && fail.ResetAt != nil && fail.ResetAt.After(now) && r.purpose == "" && windowBlocksProvider(fail.Window) {
			_ = reg.st.SetProviderCooldown(string(r.provider), *fail.ResetAt, r.id, now)
		}
		// The picker gate may have changed (a stored cooldown, a signed-out
		// provider, a model outside the plan): tell its owner.
		if fail.Kind != "" && (failure.IsHumanFix(fail.Kind) || failure.IsPlanLimit(fail.Kind)) {
			reg.notifyFailureHook(string(r.provider), r.model, fail.Kind)
		}
	}

	hasSession := status == StatusError && resumableKind(fail.Kind) && chatHasSession(reg.st, r.chatID)
	var waitingDecisionFlag bool
	var wakeNoDispatchFlag bool
	if status != StatusRunning {
		r.mu.Lock()
		hist := append([]Event(nil), r.history...)
		prompt, origin := r.prompt, r.origin
		r.mu.Unlock()
		if status == StatusDone {
			waitingDecisionFlag = waitingDecision(hist)
		}
		wakeNoDispatchFlag = isOrchestratorWake(prompt, origin) && !hasChildDispatch(hist)
	}
	r.mu.Lock()
	r.hasSession = hasSession
	r.waitingDecision = waitingDecisionFlag
	r.wakeNoDispatch = wakeNoDispatchFlag
	r.failureKind, r.failureWindow, r.failureResetAt = fail.Kind, fail.Window, cloneTimePtr(fail.ResetAt)
	r.failureResetInferred = fail.ResetInferred
	r.failureResetZone = fail.ResetZone
	r.finishedAt = &now
	r.status = status
	r.errMsg = errMsg
	if sideEffects != "" {
		r.sideEffects = sideEffects
	}
	subs := make([]*subQueue, 0, len(r.subscribers))
	for _, q := range r.subscribers {
		subs = append(subs, q)
	}
	r.subscribers = make(map[int]*subQueue)
	// The closing summary carries the turn's last text and wake facts, so the
	// progress consumer can derive waiting_decision and wake_no_dispatch from
	// the journal alone. One per run, outside the periodic rate limit.
	closingDigest := reg.progressSummaryLocked(r, now, true)
	r.mu.Unlock()
	reg.emitProgress(closingDigest)

	reg.notifyRunStatus(r)

	reg.notifyObservers(RunFinished{
		RunID: r.id, TaskID: r.taskID, ChatID: r.chatID, Provider: string(r.provider),
		Purpose: observerPurpose(r.purpose), Status: string(status), StopReason: stopReason, Model: r.model, Origin: r.origin, FailureKind: fail.Kind, FailureAction: failureActionOf(fail.Kind, string(r.provider), r.model, fail.Window, fail.ResetAt, nil, 0), ToolCalls: toolCalls,
		OfferedSkillIDs: offered.SkillIDs, OfferedMeasured: offered.Measured,
	})
	reg.stage("published")

	// Close every subscriber still attached: their relay goroutines drain
	// whatever's already queued (nothing is lost) and then close their out
	// channel, which is how Subscribe's caller learns the run went
	// terminal without polling.
	for _, q := range subs {
		q.closeQueue()
	}

	// Read before retain: retain may evict this run's history under the
	// budget, and the fallback guard must not lose sight of streamed output.
	r.mu.Lock()
	r.streamedAtFinish = r.streamedTextLocked()
	r.mu.Unlock()

	reg.retain(r.id)

	// ADR-0041 F2b: the profile's rate-limit policy. Before the parent
	// notification: a queued retry keeps the subtree busy.
	failedChildWake := r.origin == store.ChatQueueSourceChildEvent && status == StatusError && toolCalls == 0 &&
		(!r.streamedAtFinish || failure.IsPlanLimit(fail.Kind) || failure.IsHumanFix(fail.Kind))
	if failedChildWake {
		reg.restoreFailedChildWake(r)
	} else {
		reg.applyRateLimitPolicy(r, fail)
	}

	// ADR-0041 B3: tell the parent when this run settles its subtree. Before
	// deliverOne, so a child with its own queued follow-up is not yet quiet.
	// #1246: the run.settled event wakes the follow consumer (E3), which
	// notices the followers once the subtree is quiet.
	if err := reg.st.JournalRunSettled(r.taskID, r.id, r.chatID); err != nil {
		log.Printf("runs: journal run.settled for %s: %v", r.id, err)
	}
	reg.fireTreeEvaluated(r.taskID)

	// Queue delivery (ADR-0021 §3): the finished run is recorded and every
	// lock (reg.mu, r.mu) has been released by this point, so starting the
	// chat's next queued prompt here can never deadlock against finish.
	// Runs after retain but before the closedCh signal so a CloseAll
	// caller that waits on closedCh still sees "this run is fully done"
	// including its queue hand-off.
	reg.deliverOne(r.chatID)
	// The freed slot may belong to a different chat than this one (the
	// per-tree guard spans the whole tree, and the in-place folder guard
	// spans tasks of the workspace), so also retry delivery for
	// every chat with something queued -- a cheap query that no-ops when
	// nothing is. finish holds no locks here and DeliverQueued takes only
	// deliverMu -> reg.mu, so no deadlock.
	reg.DeliverQueued()

	// ADR-0053: collapse the rows to skeleton form. Skeletonize needs the DB
	// status to be terminal, so this stays after UpdateRunStatus; the skeleton
	// form MAY LAG the "done" state (a reader that sees done may still read the
	// full rows; every reader handles both forms), while native_ref is already
	// present as soon as done is visible. Before the closedCh signal and inside
	// finishWG, so CloseAll never closes the store under a conversion.
	reg.stage("finalizing")
	reg.finalizeRun(r.id)

	// Trace was ended before terminal status was published (see above) so
	// observers never see "terminal" without the root span on disk.

	// Signal last, same reasoning as internal/terminal.Registry's own
	// finish: CloseAll blocks on this to know the run's subprocess is
	// actually gone and every subscriber has been notified, not just that
	// a stop signal was sent.
	close(r.closedCh)
}

// systemRetentionCap bounds finished system runs kept in memory; they have
// their own order so they never evict user runs from finishedRetentionCap.
const systemRetentionCap = 50

// stage reports a finish milestone to the test hook, if one is set.
func (reg *Registry) stage(s string) {
	if reg.finishStage != nil {
		reg.finishStage(s)
	}
}

func (reg *Registry) retain(id string) {
	reg.mu.Lock()
	defer reg.mu.Unlock()
	order, limit := &reg.finishedOrder, finishedRetentionCap
	if r, ok := reg.runs[id]; ok && r.purpose != "" {
		order, limit = &reg.systemFinishedOrder, systemRetentionCap
	}
	*order = append(*order, id)
	if r, ok := reg.runs[id]; ok {
		reg.admitFinishedLocked(r)
	}
	for len(*order) > limit {
		evict := (*order)[0]
		*order = (*order)[1:]
		if r, ok := reg.runs[evict]; ok {
			reg.dropHistLocked(r, false)
		}
		delete(reg.runs, evict)
	}
}

func (reg *Registry) get(runID string) (*run, error) {
	reg.mu.Lock()
	r, ok := reg.runs[runID]
	reg.mu.Unlock()
	if !ok {
		return nil, ErrNotFound
	}
	return r, nil
}

// Subscribe returns runID's event history so far, followed by its
// remaining live events as they arrive, with no gap and no duplicate
// between the two -- and unsubscribe, which detaches without stopping the
// run (see Registry's doc comment). events closes once runID reaches a
// terminal state, whether that happens before or after this call.
//
// The race this has to get right: between "read the current history" and
// "start receiving future broadcasts", a broadcast landing in that gap
// must appear exactly once in what the caller sees, not zero times (a
// gap) and not twice (once in the stale backfill snapshot, once live).
// The fix is holding r.mu across both steps -- copying (in fact, pushing)
// every already-recorded event into this subscriber's queue, and only
// then registering that queue to receive future ones -- for the entire
// duration of that hold. record (the only writer of new events) also
// takes r.mu before it can append to history or reach the subscriber map,
// so it cannot interleave with this critical section: either a given
// event is already in history when Subscribe reads it (delivered via the
// backfill push, once) or it isn't yet, in which case Subscribe's queue is
// registered before record gets a chance to add it, so it's delivered
// live (also once). The backfill push itself happens synchronously inside
// this critical section (subQueue.push never blocks), so it can't be
// preempted by a live push landing in between.
func (reg *Registry) Subscribe(runID string) (<-chan Event, func(), error) {
	r, err := reg.get(runID)
	if errors.Is(err, ErrNotFound) {
		return reg.storedSubscribe(runID)
	}
	if err != nil {
		return nil, nil, err
	}

	q := newSubQueue()

	r.mu.Lock()
	live := r.status == StatusRunning
	var id int
	if live {
		// A running run's history is always resident (never evicted).
		for _, e := range r.history {
			q.push(e)
		}
		id = r.nextSubID
		r.nextSubID++
		r.subscribers[id] = q
		r.mu.Unlock()
	} else {
		r.mu.Unlock()
		// Terminal: finishedHistory reads from memory or the store. A run
		// never goes back to running, so there is no live tail to miss.
		hist, err := reg.finishedHistory(r)
		if err != nil {
			return nil, nil, fmt.Errorf("history of run %s: %w", runID, err)
		}
		for _, e := range hist {
			q.push(e)
		}
		// Already terminal: there will never be a live tail, so the
		// backfill just pushed is the whole story.
		q.closeQueue()
	}

	out := make(chan Event)
	done := make(chan struct{})
	crash.GoFatal("runs.subscribeRelay", func() { relay(q, out, done) })

	var once sync.Once
	unsubscribe := func() {
		once.Do(func() {
			if live {
				r.mu.Lock()
				delete(r.subscribers, id)
				r.mu.Unlock()
			}
			q.closeQueue()
			close(done)
		})
	}
	return out, unsubscribe, nil
}

// History returns runID's full recorded event history and current status
// snapshot, without blocking on the run reaching any particular state --
// it works identically whether the run is still going or already
// finished.
func (reg *Registry) History(runID string) ([]Event, RunStatus, error) {
	r, err := reg.get(runID)
	if errors.Is(err, ErrNotFound) {
		return reg.storedHistory(runID)
	}
	if err != nil {
		return nil, RunStatus{}, err
	}
	r.mu.Lock()
	if r.status == StatusRunning {
		hist := append([]Event(nil), r.history...)
		status := r.statusLocked()
		r.mu.Unlock()
		return hist, status, nil
	}
	status := r.statusLocked()
	r.mu.Unlock()
	hist, err := reg.finishedHistory(r)
	if err != nil {
		return nil, RunStatus{}, fmt.Errorf("history of run %s: %w", runID, err)
	}
	return hist, reg.withUsage(status), nil
}

// storedHistory is History for a run the Registry no longer lists (past
// finishedRetentionCap): read from the store without re-registering it.
// Unknown ids stay ErrNotFound.
func (reg *Registry) storedHistory(runID string) ([]Event, RunStatus, error) {
	row, err := reg.st.GetRun(runID)
	if err != nil {
		return nil, RunStatus{}, ErrNotFound
	}
	if row.Status == string(StatusRunning) || row.Purpose != "" && row.Purpose != "user" {
		return nil, RunStatus{}, ErrNotFound
	}
	var hist []Event
	if row.HistoryPrunedAt != nil {
		hist = reg.prunedSummary(runID, row.StopReason, *row.HistoryPrunedAt)
	} else {
		var err error
		if hist, _, err = loadStoredEvents(reg.st, runID); err != nil {
			return nil, RunStatus{}, fmt.Errorf("history of run %s: %w", runID, err)
		}
		reg.mu.Lock()
		reg.hist.storeReads++
		reg.mu.Unlock()
	}
	status := rehydrateMeta(reg.st, row).statusLocked()
	if u, err := reg.st.GetRunUsage(runID); err == nil {
		status.Usage = runUsageFromStore(u)
	}
	return hist, status, nil
}

// storedSubscribe is Subscribe for a finished run the Registry no longer lists:
// the whole stored history, then the channel closes.
func (reg *Registry) storedSubscribe(runID string) (<-chan Event, func(), error) {
	hist, _, err := reg.storedHistory(runID)
	if err != nil {
		return nil, nil, err
	}
	q := newSubQueue()
	for _, e := range hist {
		q.push(e)
	}
	q.closeQueue()
	out := make(chan Event)
	done := make(chan struct{})
	crash.GoFatal("runs.storedRelay", func() { relay(q, out, done) })
	var once sync.Once
	return out, func() {
		once.Do(func() {
			q.closeQueue()
			close(done)
		})
	}, nil
}

// Stop cancels runID's background context, from any caller regardless of
// which connection (if any) started it. It's a no-op, not an error, if the
// run has already reached a terminal state -- Stop expresses intent
// ("this run should not still be going"), which is already satisfied once
// it's no longer running.
//
// Stop also synchronously clears every pending permission request on r,
// rather than leaving that to runPermissionDecider.Decide's own goroutine
// noticing r.ctx's cancellation on its own schedule. Decide's own select
// also watches r.ctx.Done() and calls abandon on wakeup, but that goroutine
// and drive's goroutine (which runs RunPrompt to completion and then calls
// finish once ctx cancellation unwinds it) are two independent watchers of
// the same cancellation signal with no ordering between them -- finish
// could set StatusStopped before Decide's goroutine gets scheduled to call
// abandon. Doing it here, under the same lock, means a request is
// guaranteed gone by the time Stop returns, regardless of that race:
// RespondPermission called right after Stop always sees it already
// abandoned. Decide's later abandon call becomes a harmless no-op delete of
// an already-missing key.
func (reg *Registry) Stop(runID string) error {
	r, err := reg.get(runID)
	if err != nil {
		return err
	}
	r.mu.Lock()
	if r.status != StatusRunning {
		r.mu.Unlock()
		return nil
	}
	r.stopRequested = true
	cancel := r.cancel
	for id := range r.pendingPermissions {
		delete(r.pendingPermissions, id)
	}
	for id := range r.pendingQuestions {
		delete(r.pendingQuestions, id)
	}
	r.mu.Unlock()
	cancel()
	return nil
}

// CloseAll stops every still-running Run the Registry knows about -- used
// at daemon shutdown so no agent subprocess outlives the daemon process
// itself. Without this, a Run started via run.start (the path both the CLI
// and the web UI's prompt form use) has no connection tying its lifetime
// to anything, and Go's os/exec sets no death-signal/process-group
// propagation for the subprocess it spawns -- so the daemon process exiting
// would not, on its own, terminate an in-flight agent subprocess. Each Run
// is stopped concurrently (in its own goroutine) rather than serially, so
// one slow-to-exit Run doesn't hold up shutdown behind the others;
// CloseAll returns once every one of them has actually finished stopping
// (blocking on each run's closedCh, mirroring
// internal/terminal.Registry.CloseAll's exact same reasoning and shape).
func (reg *Registry) CloseAll() {
	reg.closing.Store(true)
	reg.stopQueueWake()
	reg.closeACPLoads()

	// Loop until a pass finds nothing running: a finish that was already
	// inside its queue hand-off when closing latched can still register a
	// new run after the first snapshot, and that run is only visible to the
	// next pass. Delivery refuses once closing is set, so this terminates.
	for {
		reg.mu.Lock()
		running := make([]*run, 0, len(reg.runs))
		for _, r := range reg.runs {
			r.mu.Lock()
			isRunning := r.status == StatusRunning
			r.mu.Unlock()
			if !isRunning {
				continue
			}
			select {
			case <-r.closedCh:
				// Rebuilt from a row that still said running: nothing drives
				// it, so stopping it changes nothing and this would never end.
			default:
				running = append(running, r)
			}
		}
		reg.mu.Unlock()
		if len(running) == 0 {
			// A run that was seen running is waited for through closedCh, and
			// finish's Add happens-before that close, so every finish still in
			// flight has already Added; runs whose status is already terminal
			// (finish past its publish step) are covered by this Wait.
			reg.finishWG.Wait()
			return
		}

		var wg sync.WaitGroup
		for _, r := range running {
			// Say why it ends: shutdown, not the user's Stop. A "done" event
			// from the agent's own finish still overrides this.
			r.mu.Lock()
			if r.stopReason == "" {
				r.stopReason = restartStopReason(reg.st, r.chatID)
			}
			r.mu.Unlock()
			wg.Add(1)
			rr := r
			crash.GoFatal("runs.stopRun", func() {
				defer wg.Done()
				_ = reg.Stop(rr.id)
				<-rr.closedCh
			})
		}
		wg.Wait()
	}
}

// List returns a summary of every Run the Registry currently knows about
// (runs evicted per finishedRetentionCap are absent), most recently started
// first. chatID, when nonzero, restricts the result to that chat's runs
// (ADR-0016 P1.4's additive run.list filter); 0 preserves today's
// unfiltered behavior exactly.
func (reg *Registry) List(chatID int64) []RunSummary {
	reg.mu.Lock()
	rs := make([]*run, 0, len(reg.runs))
	for _, r := range reg.runs {
		if chatID != 0 && r.chatID != chatID {
			continue
		}
		if r.purpose != "" {
			continue
		}
		rs = append(rs, r)
	}
	reg.mu.Unlock()

	out := make([]RunSummary, 0, len(rs))
	for _, r := range rs {
		r.mu.Lock()
		out = append(out, r.statusLocked())
		r.mu.Unlock()
	}
	reg.withStoredUsage(out)
	sort.Slice(out, func(i, j int) bool { return out[i].StartedAt.After(out[j].StartedAt) })
	return out
}

func newRunID() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// ErrTaskArchiving is the run-start refusal while a task is mid-archive:
// starting a run inside a worktree that is being checkpointed and removed
// would destroy the run's working directory out from under it.
var ErrTaskArchiving = errors.New("task is being archived")

// TryBeginArchive is the archive path's half of closing the TOCTOU window
// around the active-run guard: under reg.mu it refuses (nil, error) when
// the task already has an active run or queued prompt (the same
// ActiveRunForTask outcome), and otherwise marks the task as archiving --
// from that instant until the returned release func runs, every run-start
// path (Start, StartWhenBusy, queue delivery) refuses with
// ErrTaskArchiving. The caller must call release exactly once, typically
// via defer, whether or not the archive itself succeeds.
func (reg *Registry) TryBeginArchive(taskID int64) (func(), error) {
	// The latch is set BEFORE the active-run check, and that order is the
	// whole point: once reg.archiving[taskID] is set (under reg.mu), no
	// run-start path -- Start, StartWhenBusy, queue delivery -- can
	// register a run for the task, because each refuses with
	// ErrTaskArchiving while the latch is held. The subsequent
	// ActiveRunForTask scan therefore sees every run that existed before
	// the latch, and none can appear after it; a run racing in before the
	// latch is either already in reg.runs (seen by the scan) or blocked
	// by it. Had the check run first, a run starting between the check
	// and the latch would be invisible -- the exact TOCTOU this closes.
	reg.mu.Lock()
	if reg.archiving[taskID] {
		reg.mu.Unlock()
		return nil, fmt.Errorf("task %d is already being archived", taskID)
	}
	if reg.syncing[taskID] {
		reg.mu.Unlock()
		return nil, fmt.Errorf("a git sync (push or update) is in progress; try again in a moment")
	}
	reg.archiving[taskID] = true
	hook := reg.testHookAfterLatch
	reg.mu.Unlock()

	if hook != nil {
		hook()
	}

	unlatch := func() {
		reg.mu.Lock()
		delete(reg.archiving, taskID)
		reg.mu.Unlock()
	}

	runID, queued, active, err := reg.ActiveRunForTask(taskID)
	if err != nil {
		unlatch()
		return nil, err
	}
	if active {
		unlatch()
		if queued {
			return nil, fmt.Errorf("has a queued prompt waiting to run; cancel it or let it finish first")
		}
		return nil, fmt.Errorf("has a running run (%s); stop it (run.stop) first", runID)
	}
	var once sync.Once
	return func() {
		once.Do(unlatch)
	}, nil
}

// ErrTaskSyncing is the run-start refusal while a git sync (push, update from
// base or update PR) holds the task: a run starting mid-sync would work in a
// worktree the sync is about to rewrite.
var ErrTaskSyncing = errors.New("A git sync (push or update) is in progress in this task; try again in a moment.")

// ErrSyncRunActive is TryBeginSync's refusal when an agent run is running, or
// a prompt is queued, in the task.
var ErrSyncRunActive = errors.New("an agent is still working in this task")

// TryBeginSync is the git sync handlers' half of closing the TOCTOU window
// between their precondition check and the git operation, mirroring
// TryBeginArchive: under reg.mu it refuses a task that is archiving or already
// syncing, latches the task, and then (latch first, so no run can slip in
// unseen) refuses with ErrSyncRunActive when a run is active or a prompt is
// queued. From then until release runs, every run-start path refuses with
// ErrTaskSyncing; queued prompts stay queued and are redelivered by release.
// The caller must call release exactly once, typically via defer.
func (reg *Registry) TryBeginSync(taskID int64) (release func(), err error) {
	return reg.beginSync(taskID, true)
}

// TryBeginSyncAllowRun is TryBeginSync for a sync that only publishes commits
// (push, update PR) and so does not need the task idle: it takes the same
// latch but does not refuse over an active run.
func (reg *Registry) TryBeginSyncAllowRun(taskID int64) (release func(), err error) {
	return reg.beginSync(taskID, false)
}

func (reg *Registry) beginSync(taskID int64, needIdle bool) (func(), error) {
	reg.mu.Lock()
	if reg.archiving[taskID] {
		reg.mu.Unlock()
		return nil, fmt.Errorf("task %d: %w", taskID, ErrTaskArchiving)
	}
	if reg.syncing[taskID] {
		reg.mu.Unlock()
		return nil, ErrTaskSyncing
	}
	reg.syncing[taskID] = true
	hook := reg.testHookAfterSyncLatch
	reg.mu.Unlock()

	if hook != nil {
		hook()
	}
	var once sync.Once
	release := func() {
		once.Do(func() {
			reg.mu.Lock()
			delete(reg.syncing, taskID)
			reg.mu.Unlock()
			// Anything a start refused meanwhile is still queued.
			reg.DeliverQueued()
		})
	}
	if needIdle {
		_, _, active, err := reg.ActiveRunForTask(taskID)
		if err != nil {
			release()
			return nil, err
		}
		if active {
			release()
			return nil, ErrSyncRunActive
		}
	}
	return release, nil
}

// taskArchivingLocked reports whether taskID is mid-archive; callers must
// hold reg.mu.
func (reg *Registry) taskArchivingLocked(taskID int64) bool {
	return reg.archiving[taskID]
}

// ActiveRunForTask reports whether any of taskID's chats has an active
// run: one that is StatusRunning, or (queued=true) a chat_queue item
// still waiting to be delivered. It exists for the daemon's archive
// guard (task.archive must refuse while work is in flight), scanning the
// registry's in-memory runs plus the persisted queue, since queued items
// belong to chats that have no run yet. The runID of the running run is
// returned when one exists; for the queued case it is "" and queued is
// true.
//
// A store failure is returned as err rather than silently reported as
// "not active": the archive guard must fail closed -- answering "no
// active runs" off a broken store read could archive a task out from
// under a live run.
func (reg *Registry) ActiveRunForTask(taskID int64) (runID string, queued bool, active bool, err error) {
	reg.mu.Lock()
	for _, r := range reg.runs {
		if r.taskID != taskID {
			continue
		}
		r.mu.Lock()
		running := r.status == StatusRunning
		r.mu.Unlock()
		if running {
			reg.mu.Unlock()
			return r.id, false, true, nil
		}
	}
	reg.mu.Unlock()

	chats, err := reg.st.ListChatsByTask(taskID, true)
	if err != nil {
		return "", false, false, fmt.Errorf("list chats for task %d: %w", taskID, err)
	}
	for _, c := range chats {
		items, err := reg.st.ListChatQueue(c.ID)
		if err != nil {
			return "", false, false, fmt.Errorf("list queue for chat %d: %w", c.ID, err)
		}
		for _, item := range items {
			if item.Status == store.ChatQueueStatusQueued {
				return "", true, true, nil
			}
		}
	}
	return "", false, false, nil
}

// maxIsolatedErrMsg bounds the error text stored for an isolated run.
const maxIsolatedErrMsg = 500

// clipErrMsg truncates s to maxIsolatedErrMsg bytes on a rune boundary.
// minDedupeCause is the shortest cause worth removing from the original error
// text: a few characters could match inside unrelated words.
const minDedupeCause = 12

// joinErrorCause is "<cause> (<original>)", the cause leading. Some agents
// (GLM) also put the same text in the JSON-RPC error's data, so the original
// already contains it; that second copy becomes an ellipsis instead of
// repeating the sentence.
func joinErrorCause(cause, orig string) string {
	if len([]rune(cause)) >= minDedupeCause {
		orig = strings.ReplaceAll(orig, cause, "…")
	}
	return cause + " (" + orig + ")"
}

// maxAgentErrorCause bounds the cause text promoted into a run's error.
const maxAgentErrorCause = 300

// agentErrorCause is the reason an ACP agent gave for a failed turn: some
// agents (GLM) write "[error] <cause>" as a message chunk and then fail the
// prompt with a generic JSON-RPC error ("Internal error") that hides it. It
// looks at the text chunks at the very end of history (nothing but text after
// the last non-text event, so an old error the agent got past does not count),
// finds the last "[error]" marker and returns what follows up to the end of
// that line, whitespace-collapsed and bounded; "" when there is none.
func agentErrorCause(history []Event) string {
	i := len(history)
	for i > 0 && history[i-1].Type == taskrunner.EventTypeText {
		i--
	}
	var b strings.Builder
	for _, e := range history[i:] {
		b.WriteString(e.Text)
	}
	text := b.String()
	k := strings.LastIndex(text, "[error]")
	if k < 0 {
		return ""
	}
	cause := text[k+len("[error]"):]
	if nl := strings.IndexByte(cause, '\n'); nl >= 0 {
		cause = cause[:nl]
	}
	cause = strings.Join(strings.Fields(cause), " ")
	if r := []rune(cause); len(r) > maxAgentErrorCause {
		cause = string(r[:maxAgentErrorCause]) + "…"
	}
	return cause
}

func clipErrMsg(s string) string {
	if len(s) <= maxIsolatedErrMsg {
		return s
	}
	n := maxIsolatedErrMsg
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// limitRefusal returns the refusal text when a run that ended "done" ended on
// a usage-limit notice. claude-native: it did no work (no tool calls, no
// tokens reported) and its whole answer is Claude Code's refusal, a short text
// failure.IsLimitRefusal accepts. antigravity (#1208): its trailing text is the
// short "Individual quota reached ... Resets in ..." notice (failure.IsQuotaNotice);
// work done before it does not matter, the next turn cannot run. Otherwise "".
func (reg *Registry) limitRefusal(r *run, usage *taskrunner.Usage, toolCalls int) string {
	if string(r.provider) == providers.IDAntigravity {
		r.mu.Lock()
		text := strings.TrimSpace(trailingAgentText(r.history))
		r.mu.Unlock()
		if failure.IsQuotaNotice(text) {
			return text
		}
		return ""
	}
	if !providers.IsClaude(string(r.provider)) || toolCalls > 0 {
		return ""
	}
	if usage != nil {
		if (usage.Input != nil && *usage.Input > 0) || (usage.Output != nil && *usage.Output > 0) {
			return ""
		}
	}
	r.mu.Lock()
	text := strings.TrimSpace(trailingAgentText(r.history))
	r.mu.Unlock()
	if !failure.IsLimitRefusal(text) {
		return ""
	}
	return text
}
