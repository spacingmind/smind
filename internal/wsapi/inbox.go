package wsapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/spacingmind/smind/internal/crash"
	"github.com/spacingmind/smind/internal/events"
	"github.com/spacingmind/smind/internal/forge"
	"github.com/spacingmind/smind/internal/inbox"
	"github.com/spacingmind/smind/internal/prwatch"
	"github.com/spacingmind/smind/internal/runs"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/tasktree"
	"github.com/spacingmind/smind/internal/validation"
	"github.com/spacingmind/smind/internal/wsmode"
)

// The inbox.* RPCs (ADR-0045 §5): one derived list of what needs a person.
// Reads (inbox.list, inbox.count) are open to Human connections (local and
// relay) and to run-scoped seats whose profile grants orchestrationTools
// (supervisor/lead seats, #1478); peers, validators and unprofiled runs are
// refused. The three setters (seen, snooze, resolve) and inbox.act stay
// Human-only and always refuse run-scoped agents. There is no method that
// answers a permission, approves anything or merges: acting on a permission
// from the inbox is the existing run.respondPermission, with the same params
// and the same audit.

// TopicInboxChanged is published (empty payload, coalesced) when what an
// inbox client would render changed: a permission appeared or left, a verdict
// landed or went stale, a stall began or ended, or a state setter ran. Clients
// refetch inbox.count and, if open, inbox.list.
const TopicInboxChanged = "inbox.changed"

// inboxPollPeriod is 0 (#1274, E5): the inbox is driven by the event journal
// consumer and explicit pokes instead of a periodic 2 s poll. inboxDebounce
// coalesces bursts of pokes.
const (
	inboxPollPeriod time.Duration = 0
	inboxDebounce                 = 250 * time.Millisecond
)

// InboxConsumerName is the durable cursor name in event_consumers for the inbox.
const InboxConsumerName = "inbox"

// inboxMethods lists every inbox RPC; a test walks it. inboxSetters are the
// ones that change state.
var (
	inboxMethods = []string{"inbox.list", "inbox.count", "inbox.seen", "inbox.snooze", "inbox.resolve", "inbox.act"}
	inboxSetters = []string{"inbox.seen", "inbox.snooze", "inbox.resolve"}
)

type inboxHost struct {
	svc   *inbox.Service
	admit *seatAdmission
	// git is the per-task git snapshot the merge_ready source reads its PR
	// head and CI rollup from; nil derives no merge_ready row.
	git gitStateService
	// forge is the forge client the enqueue action re-reads and calls; nil
	// refuses the action.
	forge func() forge.Provider
	// linkIssues is the fleet link-issue source SetFleet installs after the
	// inbox loop is already running, hence atomic.
	linkIssues atomic.Pointer[func() []inbox.HostLinkIssue]
	// reviews is the steward review source the server installs after the
	// inbox loop is already running, hence atomic.
	reviews atomic.Pointer[func() ([]inbox.Review, error)]
	// hostAdv is the host-pressure advisory source (#1460), installed after
	// the loop is running, hence atomic.
	hostAdv atomic.Pointer[func() []inbox.HostAdvisory]
	// integration names a task's workspace integration branch for the
	// merge_ready row (#1420), installed by the server; nil skips the check.
	integration  atomic.Pointer[func(taskID int64) string]
	fleetEnabled func() bool
	// goalAnswered is called after a goal decision is answered, so an
	// approved plan is applied soon (#1578); nil does nothing.
	goalAnswered func()
	bus          *eventBus
	poke         chan struct{}
	done         chan struct{}
	once         sync.Once

	mu   sync.Mutex
	last string
}

func newInboxHost(db *store.Store, bus *eventBus, reg *runs.Registry, vals *validation.Service, stalled *stalledSource, hostPairs func() []inbox.HostPair, git gitStateService, forgeFn func() forge.Provider, fleetEnabled func() bool, resetFleet func()) *inboxHost {
	h := &inboxHost{bus: bus, poke: make(chan struct{}, 1), done: make(chan struct{}), git: git, forge: forgeFn, fleetEnabled: fleetEnabled}
	latestVals := latestValidationViews(db, vals)
	h.svc = &inbox.Service{
		BeforeDerive:      resetFleet,
		DB:                db,
		Permissions:       reg.PendingPermissions,
		Questions:         reg.PendingQuestions,
		ResolvedQuestions: reg.ResolvedQuestions,
		Validations:       latestVals,
		MergeReady: mergeReadySource(latestVals, func(taskID int64) (*forge.PR, error) {
			if git == nil {
				return nil, nil
			}
			tg, err := git.Get(taskID)
			if err != nil {
				return nil, err
			}
			return tg.PR, nil
		}, func(taskID int64) string {
			if f := h.integration.Load(); f != nil {
				return (*f)(taskID)
			}
			return ""
		}),
		Reviews: func() ([]inbox.Review, error) {
			if f := h.reviews.Load(); f != nil {
				return (*f)()
			}
			return nil, nil
		},
		HostAdvisories: func() []inbox.HostAdvisory {
			if f := h.hostAdv.Load(); f != nil {
				return (*f)()
			}
			return nil
		},
		PRChanges: func() []inbox.PRChange { return prwatch.Changes(db) },
		AckPR:     prwatch.Ack(db, time.Now),
		ConnectivityDown: func() []inbox.ConnectivityDown {
			ct := reg.Connectivity()
			if ct == nil {
				return nil
			}
			downs := ct.Down()
			out := make([]inbox.ConnectivityDown, 0, len(downs))
			for _, d := range downs {
				out = append(out, inbox.ConnectivityDown{Host: d.Host, Provider: d.Provider, Since: d.Since})
			}
			return out
		},
		LineStops: func() []inbox.LineStop {
			stops, err := db.ListLineStops()
			if err != nil {
				return nil
			}
			out := make([]inbox.LineStop, 0, len(stops))
			for _, ls := range stops {
				out = append(out, inbox.LineStop{WorkspaceID: ls.WorkspaceID, PulledBy: ls.PulledBy, Reason: ls.Reason, PulledAt: ls.PulledAt})
			}
			return out
		},
		FailedRuns: func() []inbox.FailedRun {
			var out []inbox.FailedRun
			for taskID, f := range reg.TaskRunFacts() {
				if f.State != tasktree.StateError || f.FailureKind == "" || f.FailureRunID == "" {
					continue
				}
				if t, err := db.GetTask(taskID); err != nil || t.ArchivedAt != nil {
					continue
				}
				fr := inbox.FailedRun{RunID: f.FailureRunID, TaskID: taskID, Kind: f.FailureKind, Action: f.FailureAction}
				if f.FailureFinishedAt != nil {
					fr.FinishedAt = f.FailureFinishedAt.UTC()
				}
				out = append(out, fr)
			}
			return out
		},
		BlockedHandoffs: func() []inbox.BlockedHandoff {
			sigs, err := db.ListRootHandoffSignals()
			if err != nil {
				return nil
			}
			out := make([]inbox.BlockedHandoff, 0, len(sigs))
			for _, g := range sigs {
				out = append(out, inbox.BlockedHandoff{RunID: g.RunID, TaskID: g.TaskID, Outcome: g.Outcome, Summary: g.Summary, SubmittedAt: g.SubmittedAt.UTC()})
			}
			return out
		},
		InterruptedRuns: func() []inbox.InterruptedRun {
			rows, err := db.ListRecentRuns(200)
			if err != nil {
				return nil
			}
			seenTask := map[int64]bool{}
			var out []inbox.InterruptedRun
			for _, r := range rows {
				if seenTask[r.TaskID] {
					continue
				}
				seenTask[r.TaskID] = true
				if r.Purpose != "" && r.Purpose != store.RunPurposeUser {
					continue
				}
				interrupted := r.Status == string(runs.StatusInterrupted) ||
					(r.Status == string(runs.StatusStopped) && (r.StopReason == runs.StopReasonDaemonRestart || r.StopReason == runs.StopReasonHostSleep || r.StopReason == runs.StopReasonProcessGone))
				if !interrupted {
					continue
				}
				held := r.SideEffects == store.SideEffectsSome
				second := r.Origin == store.ChatQueueSourceAutoResume
				if !held && !second {
					continue
				}
				if t, err := db.GetTask(r.TaskID); err != nil || t.ArchivedAt != nil {
					continue
				}
				at := r.StartedAt
				if r.FinishedAt != nil {
					at = *r.FinishedAt
				}
				out = append(out, inbox.InterruptedRun{
					RunID: r.ID, TaskID: r.TaskID, SideEffects: r.SideEffects,
					SecondInterruption: second, FinishedAt: at.UTC(),
				})
			}
			return out
		},
		StewardDecisions: func() []inbox.StewardDecision {
			rows, err := db.ListPolicyAudit(store.PolicyAuditFilter{Limit: 200})
			if err != nil {
				return nil
			}
			overridden := map[string]bool{}
			for _, r := range rows {
				if r.Decision == wsmode.DecisionOverride {
					overridden[r.RequestID] = true
				}
			}
			var out []inbox.StewardDecision
			for _, r := range rows {
				if (r.Decision != wsmode.DecisionAllow && r.Decision != wsmode.DecisionDeny && r.Decision != wsmode.DecisionError) ||
					overridden[r.RequestID] || time.Since(r.CreatedAt) > 24*time.Hour {
					continue
				}
				out = append(out, inbox.StewardDecision{RequestID: r.RequestID, TaskID: r.TaskID, Decision: strings.TrimPrefix(r.Decision, "steward_"), Target: r.Target, Reason: r.Reasons, At: r.CreatedAt})
			}
			return out
		},
		GoalDecisions: func() []inbox.GoalDecision {
			rows, err := db.ListOpenGoalDecisions()
			if err != nil {
				return nil
			}
			out := make([]inbox.GoalDecision, 0, len(rows))
			for _, d := range rows {
				title := ""
				if g, err := db.GetGoal(d.GoalID); err == nil {
					title = g.Title
				}
				out = append(out, inbox.GoalDecision{ID: d.ID, GoalID: d.GoalID, GoalTitle: title, Kind: d.Kind, Question: d.Question, BudgetUSD: d.BudgetUSD, At: d.CreatedAt})
			}
			return out
		},
		GoalDigests: func() []inbox.GoalDigest { return goalDigestItems(db) },
		PluginNotices: func() []store.PluginNotice {
			ns, _ := db.ListPluginNotices()
			return ns
		},
		Stalls:    stalled.current,
		HostPairs: hostPairs,
		HostLinkIssues: func() []inbox.HostLinkIssue {
			if f := h.linkIssues.Load(); f != nil {
				return (*f)()
			}
			return nil
		},
		TaskTitle: func(id int64) string {
			if t, err := db.GetTask(id); err == nil {
				return t.Title
			}
			return ""
		},
	}
	crash.GoFatal("wsapi.inboxLoop", func() { h.loop() })
	return h
}

// setLinkIssues installs the source of host link issues.
func (h *inboxHost) setLinkIssues(f func() []inbox.HostLinkIssue) {
	h.linkIssues.Store(&f)
}

// setReviews installs the source of steward reviews.
func (h *inboxHost) setReviews(f func() ([]inbox.Review, error)) {
	h.reviews.Store(&f)
}

// setIntegration installs the task to integration branch lookup (#1420).
func (h *inboxHost) setIntegration(f func(taskID int64) string) {
	h.integration.Store(&f)
}

// setHostAdvisories installs the source of host-pressure advisories.
func (h *inboxHost) setHostAdvisories(f func() []inbox.HostAdvisory) {
	h.hostAdv.Store(&f)
}

func (h *inboxHost) stop() {
	if h == nil {
		return
	}
	h.once.Do(func() { close(h.done) })
}

// Poke asks the host to re-check soon (a journal event, live signal or setter ran).
func (h *inboxHost) Poke() {
	if h == nil {
		return
	}
	// Drop the cached snapshot now so a read before the debounce fires
	// derives fresh state.
	h.svc.Invalidate()
	select {
	case h.poke <- struct{}{}:
	default:
	}
}

func (h *inboxHost) loop() {
	var tick <-chan time.Time
	if inboxPollPeriod > 0 {
		t := time.NewTicker(inboxPollPeriod)
		defer t.Stop()
		tick = t.C
	}
	for {
		select {
		case <-h.done:
			return
		case <-tick:
			if h.bus.HasSubscribers(TopicInboxChanged) {
				h.check()
			}
		case <-h.poke:
			select {
			case <-h.done:
				return
			case <-time.After(inboxDebounce):
			}
			if h.bus != nil && !h.bus.HasSubscribers(TopicInboxChanged) && !h.bus.hasTap() {
				h.svc.Invalidate()
				continue
			}
			h.check()
		}
	}
}

// InboxConsumer returns the durable event-journal consumer for the inbox
// (#1274, E5). Register it on the daemon's events.Dispatcher so matching
// committed transitions poke the inbox without polling.
func (a *API) InboxConsumer() events.Consumer {
	return &inboxConsumer{host: a.inbox}
}

type inboxConsumer struct {
	host  *inboxHost
	dirty atomic.Bool
}

func (c *inboxConsumer) Name() string { return InboxConsumerName }

func (c *inboxConsumer) Handle(_ context.Context, _ *sql.Tx, batch []events.Event) error {
	c.dirty.Store(false)
	for _, ev := range batch {
		if inboxEventMatches(ev.Kind) {
			c.dirty.Store(true)
			break
		}
	}
	return nil
}

func (c *inboxConsumer) AfterCommit(_ context.Context, _ []events.Event) {
	if c.dirty.Swap(false) && c.host != nil {
		c.host.Poke()
	}
}

func (c *inboxConsumer) ResyncRequired(_ context.Context, _, _ int64) error {
	if c.host != nil {
		c.host.Poke()
	}
	return nil
}

func inboxEventMatches(kind string) bool {
	switch kind {
	case events.KindRunStatus, events.KindTaskStatus, events.KindTaskUpdated, events.KindTaskArchived, events.KindTaskDeleted, events.KindWatchPR:
		return true
	}
	return false
}

// check publishes inbox.changed when the fingerprint moved.
func (h *inboxHost) check() {
	h.svc.Invalidate()
	fp, err := h.svc.Fingerprint()
	if err != nil {
		return
	}
	h.mu.Lock()
	changed := fp != h.last
	h.last = fp
	h.mu.Unlock()
	if changed {
		h.bus.Publish(Event{Topic: TopicInboxChanged, Payload: struct{}{}})
	}
}

func inboxActor(rc *requestContext) string {
	if rc != nil && rc.principal.Name != "" && rc.principal.Name != "local" {
		return rc.principal.ActorString()
	}
	if rc != nil && rc.deviceID != "" {
		return "device:" + rc.deviceID
	}
	if rc != nil && !rc.local {
		return "relay"
	}
	return "local"
}

func inboxErr(method string, err error) error {
	if errors.Is(err, inbox.ErrNotAllowed) {
		return &rpcCodeError{code: codeInvalid, msg: method + ": " + err.Error(), err: err}
	}
	return err
}

func inboxHandlers(h *inboxHost) map[string]handlerFunc {
	hs := map[string]handlerFunc{}

	hs["inbox.list"] = func(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
		const m = "inbox.list"
		if err := h.allowRead(m, rc); err != nil {
			return nil, err
		}
		var p struct {
			Kinds  []string `json:"kinds"`
			States []string `json:"states"`
			Limit  int      `json:"limit"`
		}
		if err := pluginParams(m, raw, &p); err != nil {
			return nil, err
		}
		items, err := h.svc.List(inbox.Filter{Kinds: p.Kinds, States: p.States, Limit: p.Limit})
		return map[string]any{"items": items}, err
	}

	hs["inbox.count"] = func(_ context.Context, rc *requestContext, _ json.RawMessage) (any, error) {
		if err := h.allowRead("inbox.count", rc); err != nil {
			return nil, err
		}
		return h.svc.Count()
	}

	setter := func(m string, apply func(p inboxSetParams, actor string) error) handlerFunc {
		return func(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
			if err := refuseAgent(m, rc); err != nil {
				return nil, err
			}
			var p inboxSetParams
			if err := pluginParams(m, raw, &p); err != nil {
				return nil, err
			}
			if err := apply(p, inboxActor(rc)); err != nil {
				return nil, inboxErr(m, err)
			}
			h.Poke()
			return map[string]any{"ok": true}, nil
		}
	}
	hs["inbox.seen"] = setter("inbox.seen", func(p inboxSetParams, actor string) error { return h.svc.MarkSeen(p.Keys, actor) })
	hs["inbox.snooze"] = setter("inbox.snooze", func(p inboxSetParams, actor string) error {
		until, err := time.Parse(time.RFC3339, p.Until)
		if err != nil {
			return errors.Join(inbox.ErrNotAllowed, errors.New("until must be an RFC 3339 time"))
		}
		return h.svc.Snooze(p.Keys, until, actor)
	})
	hs["inbox.resolve"] = setter("inbox.resolve", func(p inboxSetParams, actor string) error { return h.svc.Resolve(p.Keys, actor) })
	mergeInboxHandlers(h, hs)
	return hs
}

type inboxSetParams struct {
	Keys  []string `json:"keys"`
	Until string   `json:"until"`
}

// allowRead admits Human connections (local or relay) and run-scoped seats
// whose profile grants orchestrationTools (supervisor/lead seats). Peers,
// validators, unmanaged profiles, and unprofiled runs are refused with the
// existing agent-refusal error.
func (h *inboxHost) allowRead(method string, rc *requestContext) error {
	if rc == nil {
		return forbidden(method + " is not available to agents")
	}
	if !rc.runScoped {
		return nil
	}
	if h.admit == nil {
		return forbidden(method + " is not available to agents")
	}
	seat, ok, err := h.admit.managedProfile(rc)
	if err != nil {
		return err
	}
	if !ok || seat.OrchestrationTools == nil || !*seat.OrchestrationTools {
		return forbidden(method + " is not available to agents")
	}
	return nil
}

// refuseAgent: inbox state setters (seen, snooze, resolve) and inbox.act are
// Human-only. None is in RunScopedMethods, and a handler reached with a
// run-scoped context (a task a seat or an automation started) refuses too.
func refuseAgent(method string, rc *requestContext) error {
	if rc == nil || rc.runScoped {
		return forbidden(method + " is not available to agents")
	}
	return nil
}
