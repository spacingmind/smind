package runs

import (
	"sort"
	"time"

	"github.com/spacingmind/smind/internal/runs/failure"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/tasktree"
)

// TaskRunFact is one task's run-derived facts for the task.tree read
// model: the latest run's state (tasktree's state vocabulary), the ids of
// the task's own running runs (oldest-started first), and how many
// permission or question requests are pending across the task's runs.
type TaskRunFact struct {
	State              tasktree.State
	RunningRunIDs      []string
	PendingPermissions int
	PendingQuestions   int
	// ExpiredPermissions counts requests that expired unanswered in the task's
	// runs within RecentExpiryWindow, and LastPermissionExpiredAt is the latest
	// such expiry (#1206): a seat that keeps timing out shows here.
	ExpiredPermissions      int
	LastPermissionExpiredAt *time.Time
	// Disposition is the latest finished run's DispositionFor, when the task
	// has no run going: "needs-continue" for a run that ended done at a cap.
	Disposition string
	// FailureKind/FailureWindow/FailureResetAt are the latest finished run's
	// typed failure (ADR-0041 B1), set only when the task has no run going.
	FailureKind    string
	FailureWindow  string
	FailureResetAt *time.Time
	// FailureResetInferred: FailureResetAt was read in an assumed zone.
	FailureResetInferred bool
	// FailureAction is the latest finished run's next action, derived.
	FailureAction *failure.Action
	// FailureRunID/FailureFinishedAt identify that run (set with FailureKind);
	// the inbox keys its run_failed item on them.
	FailureRunID      string
	FailureFinishedAt *time.Time

	// NoProgress marks a running run that looks like a busy-wait loop: the same
	// read/command repeated with no new tool target, file write or child
	// dispatch for orchestration.noProgressMinutes.
	NoProgress bool
	// WaitingDecision marks a done turn that ended with a blocked handoff or a
	// trailing question, so it needs a human decision rather than being treated
	// as finished work.
	WaitingDecision bool
	// WakeNoDispatch marks an orchestrator wake/run that ended without
	// starting or queueing a child run (no task_new/task_send tool call).
	WakeNoDispatch bool
	// Route is the structured routing decision recorded on the task's newest
	// run (#1280), nil when that run has none.
	Route *store.RunRoute
}

// taskRunFactSnapshot is one run's contribution to TaskRunFacts, read
// under that run's own mu.
type taskRunFactSnapshot struct {
	id               string
	taskID           int64
	startedAt        int64 // unix nanos, for oldest-first ordering
	status           Status
	stopReason       string
	pending          int
	pendingQuestions int
	hasSession       bool

	expired     int
	lastExpired time.Time

	failureKind          string
	failureWindow        string
	failureResetAt       *time.Time
	failureResetInferred bool
	provider             string
	model                string
	action               *failure.Action
	finishedAt           *time.Time

	noProgress      bool
	waitingDecision bool
	wakeNoDispatch  bool

	route string
}

// TaskRunFacts summarizes the registry's in-memory runs per task id in
// ONE pass over reg.runs, matching ListFiltered's lock pattern: reg.mu to
// snapshot the run set, then each r.mu briefly, never nested. The latest
// run is the newest-started; a still-StatusRunning run outranks finished
// ones (and reports waiting_permission while any of them has a pending
// request). Tasks absent from the result are idle as far as the caller is
// concerned; runs absent from memory (persisted only, or evicted) are
// deliberately not reconstructed from the store.
func (reg *Registry) TaskRunFacts() map[int64]TaskRunFact {
	// Before reg.mu: ProgressConsumer may take it on first use.
	prog := reg.ProgressConsumer()
	reg.mu.Lock()
	noProgressAfter := reg.noProgressThreshold
	now := time.Now()
	snaps := make([]taskRunFactSnapshot, 0, len(reg.runs))
	for _, r := range reg.runs {
		r.mu.Lock()
		// E6 (#1275): the #1210 flags come from the journal-fed progress
		// consumer when it has this run; the in-memory heuristic is the
		// fallback for a run whose summaries have not arrived yet.
		noProgress := r.status == StatusRunning && noProgressLoop(r.recentToolCalls, now, noProgressAfter)
		waitingDecisionFlag, wakeNoDispatchFlag := r.waitingDecision, r.wakeNoDispatch
		if f, ok := prog.FlagsKnown(r.id, now); ok {
			noProgress, waitingDecisionFlag, wakeNoDispatchFlag = f.NoProgress, f.WaitingDecision, f.WakeNoDispatch
		}
		snaps = append(snaps, taskRunFactSnapshot{
			id:               r.id,
			taskID:           r.taskID,
			startedAt:        r.startedAt.UnixNano(),
			status:           r.status,
			stopReason:       r.stopReason,
			pending:          len(r.pendingPermissions),
			pendingQuestions: len(r.pendingQuestions),
			hasSession:       r.hasSession,
			expired:          r.expiredPermissions,
			lastExpired:      r.lastExpiredAt,

			failureKind:          r.failureKind,
			failureWindow:        r.failureWindow,
			failureResetAt:       cloneTimePtr(r.failureResetAt),
			failureResetInferred: r.failureResetInferred,
			provider:             string(r.provider),
			model:                r.model,
			action:               r.failureAction(),
			finishedAt:           cloneTimePtr(r.finishedAt),

			noProgress:      noProgress,
			waitingDecision: waitingDecisionFlag,
			wakeNoDispatch:  wakeNoDispatchFlag,

			route: r.route,
		})
		r.mu.Unlock()
	}
	reg.mu.Unlock()

	type acc struct {
		latest           taskRunFactSnapshot
		hasLatest        bool
		running          []taskRunFactSnapshot
		pending          int
		pendingQuestions int
		hasRunning       bool
		expired          int
		lastExpired      time.Time
		noProgress       bool
		newest           taskRunFactSnapshot // newest-started run of any state
		hasNewest        bool
	}
	byTask := make(map[int64]*acc, len(snaps))
	for _, s := range snaps {
		a := byTask[s.taskID]
		if a == nil {
			a = &acc{}
			byTask[s.taskID] = a
		}
		if !a.hasNewest || s.startedAt > a.newest.startedAt {
			a.newest = s
			a.hasNewest = true
		}
		a.pending += s.pending
		a.pendingQuestions += s.pendingQuestions
		if s.expired > 0 && time.Since(s.lastExpired) <= RecentExpiryWindow {
			a.expired += s.expired
			if s.lastExpired.After(a.lastExpired) {
				a.lastExpired = s.lastExpired
			}
		}
		if s.status == StatusRunning {
			a.hasRunning = true
			a.noProgress = a.noProgress || s.noProgress
			a.running = append(a.running, s)
			continue
		}
		if !a.hasLatest || s.startedAt > a.latest.startedAt {
			a.latest = s
			a.hasLatest = true
		}
	}

	out := make(map[int64]TaskRunFact, len(byTask))
	for taskID, a := range byTask {
		f := TaskRunFact{PendingPermissions: a.pending, PendingQuestions: a.pendingQuestions, RunningRunIDs: []string{}}
		f.ExpiredPermissions, f.LastPermissionExpiredAt = a.expired, timePtrIfSet(a.lastExpired)
		if rt, ok := store.DecodeRunRoute(a.newest.route); ok {
			f.Route = &rt
		}
		if a.hasRunning {
			// A running run is the task's live state; waiting_permission /
			// waiting_question win while any run has a pending request (§4.1, ADR-0055 §3).
			f.State = tasktree.StateRunning
			f.NoProgress = a.noProgress
			switch {
			case a.pending > 0:
				f.State = tasktree.StateWaitingPermission
			case a.pendingQuestions > 0:
				f.State = tasktree.StateWaitingQuestion
			}
			sort.Slice(a.running, func(i, j int) bool { return a.running[i].startedAt < a.running[j].startedAt })
			ids := make([]string, 0, len(a.running))
			for _, s := range a.running {
				ids = append(ids, s.id)
			}
			f.RunningRunIDs = ids
		} else if a.hasLatest {
			f.State = mapStatusToState(a.latest.status)
			f.Disposition = DispositionOf(DispositionFacts{
				Status: a.latest.status, StopReason: a.latest.stopReason, FailureKind: a.latest.failureKind,
				FailureResetAt: a.latest.failureResetAt, HasSession: a.latest.hasSession, Now: time.Now(),
			})
			f.FailureKind = a.latest.failureKind
			f.FailureWindow = a.latest.failureWindow
			f.FailureResetAt = a.latest.failureResetAt
			f.FailureResetInferred = a.latest.failureResetInferred
			f.FailureAction = a.latest.action
			f.FailureRunID = a.latest.id
			f.FailureFinishedAt = a.latest.finishedAt
			if a.latest.waitingDecision && a.latest.status == StatusDone {
				f.WaitingDecision = true
				f.State = tasktree.StateWaitingDecision
			}
			f.WakeNoDispatch = a.latest.wakeNoDispatch
		} else {
			f.State = tasktree.StateIdle
		}
		out[taskID] = f
	}
	return out
}

// RecentExpiryWindow is how long an expired permission request keeps showing in
// the task.tree facts after it expired.
const RecentExpiryWindow = time.Hour

func timePtrIfSet(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

// mapStatusToState maps a run status to tasktree's state vocabulary;
// interrupted (fate unknown after a restart) reports as error.
func mapStatusToState(s Status) tasktree.State {
	switch s {
	case StatusRunning:
		return tasktree.StateRunning
	case StatusDone:
		return tasktree.StateDone
	case StatusStopped:
		return tasktree.StateStopped
	case StatusError, StatusInterrupted:
		return tasktree.StateError
	default:
		return tasktree.StateIdle
	}
}
