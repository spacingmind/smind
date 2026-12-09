package runs

import (
	"context"
	"encoding/json"
	"sync"
	"time"

	"github.com/spacingmind/smind/internal/events"
	"github.com/spacingmind/smind/internal/taskrunner"
)

// ProgressConsumer (E6 of Discussion #1229, #1275) reads run.progress and
// run.status rows from the E0 journal and derives, per run:
//
//   - liveness: when the run last made MEANINGFUL progress (a new tool target,
//     a file write or a child dispatch) -- a busy-wait loop that keeps emitting
//     summaries is not live progress, which is what lets stall detection see it;
//   - the #1210 flags (no_progress, waiting_decision, wake_no_dispatch), from
//     the same window and closing facts the in-memory heuristic used.
//
// It is an events.Processor: its effect is in memory, so it is at-least-once
// and idempotent (a replayed summary rewrites the same state). internal/stall
// reads Liveness for its absence timer; TaskRunFacts reads Flags.
const ProgressConsumerName = "progress"

// progressFlags is the #1210 flag set of one run.
type progressFlags struct {
	NoProgress      bool
	WaitingDecision bool
	WakeNoDispatch  bool
}

// progressRunState is the consumer's state of one run.
type progressRunState struct {
	taskID int64
	state  string // ProgressStateRunning or ProgressStateDone
	// calls mirrors the producer's detector window.
	calls []toolCallTarget
	// lastText and the wake facts come from the closing summary.
	lastText         string
	orchestratorWake bool
	dispatched       bool
	// stuckAfter is the run's threshold, carried by its summaries.
	stuckAfter time.Duration
	// lastEvent is the newest summary or status time; lastProgress is the
	// newest meaningful progress (a changed window, a write, a dispatch).
	lastEvent    time.Time
	lastProgress time.Time
	at           time.Time // when this state was last written (pruning)
}

// ProgressConsumer is the journal consumer; get it with Registry.ProgressConsumer.
type ProgressConsumer struct {
	reg *Registry

	mu   sync.Mutex
	runs map[string]*progressRunState
}

// ProgressConsumer returns the registry's progress consumer (one per registry).
func (reg *Registry) ProgressConsumer() *ProgressConsumer {
	reg.progressOnce.Do(func() {
		c := &ProgressConsumer{reg: reg, runs: map[string]*progressRunState{}}
		reg.mu.Lock()
		reg.progress = c
		reg.mu.Unlock()
	})
	return reg.progress
}

// Name implements events.Processor.
func (c *ProgressConsumer) Name() string { return ProgressConsumerName }

// Process implements events.Processor: it folds a journal batch into the
// in-memory state. It has no database effect of its own, so a replay after a
// crash rewrites identical state.
func (c *ProgressConsumer) Process(_ context.Context, batch []events.Event) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, e := range batch {
		switch e.Kind {
		case events.KindRunProgress:
			c.applySummary(e)
		case events.KindRunStatus:
			c.applyStatus(e)
		case events.KindRunSettled:
			c.markDone(e.RunID, e.CreatedAt)
		}
	}
	c.pruneLocked(time.Now())
	return nil
}

// ResyncRequired implements events.Resyncer: after a journal gap the window is
// unknowable, so the state is dropped and rebuilt from the next summaries. The
// stall detector still sees the store's run start times in the meantime.
func (c *ProgressConsumer) ResyncRequired(context.Context, int64, int64) error {
	c.mu.Lock()
	c.runs = map[string]*progressRunState{}
	c.mu.Unlock()
	return nil
}

// applySummary folds one run.progress row.
func (c *ProgressConsumer) applySummary(e events.Event) {
	var s ProgressSummary
	if err := json.Unmarshal(e.Payload, &s); err != nil {
		return
	}
	if s.RunID == "" {
		s.RunID = e.RunID
	}
	if s.RunID == "" {
		return
	}
	st := c.runs[s.RunID]
	if st == nil {
		st = &progressRunState{lastProgress: s.At}
		c.runs[s.RunID] = st
	}
	st.taskID = s.TaskID
	st.at = s.At
	if s.At.After(st.lastEvent) {
		st.lastEvent = s.At
	}
	calls := make([]toolCallTarget, 0, len(s.Calls))
	for _, call := range s.Calls {
		calls = append(calls, toolCallTarget{key: call.Key, kind: progressKindFromCode(call.Kind), at: call.At})
	}
	if progressWindowAdvanced(st.calls, calls) && s.At.After(st.lastProgress) {
		st.lastProgress = s.At
	}
	st.calls = calls
	st.state = s.State
	if s.StuckAfterSeconds > 0 {
		st.stuckAfter = time.Duration(s.StuckAfterSeconds) * time.Second
	}
	if s.State == ProgressStateDone {
		st.lastText = s.LastText
		st.orchestratorWake = s.OrchestratorWake
		st.dispatched = s.Dispatched
	}
}

// applyStatus marks the run's lifecycle from a run.status row; a run that is
// no longer running is closed even when its closing summary was lost.
func (c *ProgressConsumer) applyStatus(e events.Event) {
	var p struct {
		Status string `json:"status"`
	}
	_ = json.Unmarshal(e.Payload, &p)
	st := c.runs[e.RunID]
	if st == nil {
		if p.Status == "" {
			return
		}
		// A run's start is its first liveness point; a run that ends without
		// a closing summary is closed here so its flags never linger.
		st = &progressRunState{taskID: e.TaskID, at: e.CreatedAt, lastEvent: e.CreatedAt, lastProgress: e.CreatedAt}
		if p.Status == string(StatusRunning) {
			st.state = ProgressStateRunning
		} else {
			st.state = ProgressStateDone
		}
		c.runs[e.RunID] = st
		return
	}
	st.at = e.CreatedAt
	if e.CreatedAt.After(st.lastEvent) {
		st.lastEvent = e.CreatedAt
	}
	if p.Status != "" && p.Status != string(StatusRunning) {
		st.state = ProgressStateDone
	}
}

// markDone closes a run that settled.
func (c *ProgressConsumer) markDone(runID string, at time.Time) {
	st := c.runs[runID]
	if st == nil {
		return
	}
	st.state = ProgressStateDone
	st.at = at
	if at.After(st.lastEvent) {
		st.lastEvent = at
	}
}

// progressWindowAdvanced reports whether the new detector window shows
// meaningful progress against the old one: a key that was not there before.
// A busy-wait loop repeats the same target, so its window stops changing.
func progressWindowAdvanced(old, next []toolCallTarget) bool {
	if len(next) == 0 {
		return false
	}
	seen := make(map[string]bool, len(old))
	for _, c := range old {
		seen[c.key] = true
	}
	for _, c := range next {
		if !seen[c.key] {
			return true
		}
	}
	return false
}

// pruneLocked bounds the state: a done run older than an hour is dropped, and
// beyond maxProgressRuns the oldest are evicted.
func (c *ProgressConsumer) pruneLocked(now time.Time) {
	const (
		maxProgressRuns = 2000
		keepDone        = time.Hour
	)
	for id, st := range c.runs {
		if st.state == ProgressStateDone && now.Sub(st.at) > keepDone {
			delete(c.runs, id)
		}
	}
	if len(c.runs) <= maxProgressRuns {
		return
	}
	oldestID, oldest := "", time.Time{}
	for id, st := range c.runs {
		if oldestID == "" || st.at.Before(oldest) {
			oldestID, oldest = id, st.at
		}
	}
	delete(c.runs, oldestID)
}

// Flags returns the #1210 flags of runID, derived from its journal state.
func (c *ProgressConsumer) Flags(runID string, now time.Time) progressFlags {
	f, _ := c.FlagsKnown(runID, now)
	return f
}

// FlagsKnown is Flags plus whether the consumer has state for runID: the
// caller falls back to the in-memory heuristic when it does not.
func (c *ProgressConsumer) FlagsKnown(runID string, now time.Time) (progressFlags, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	st := c.runs[runID]
	if st == nil {
		return progressFlags{}, false
	}
	switch st.state {
	case ProgressStateRunning:
		return progressFlags{NoProgress: noProgressLoop(st.calls, now, st.stuckAfter)}, true
	case ProgressStateDone:
		return progressFlags{
			WaitingDecision: waitingDecision([]Event{{Type: taskrunner.EventTypeText, Text: st.lastText}}),
			WakeNoDispatch:  st.orchestratorWake && !st.dispatched,
		}, true
	}
	return progressFlags{}, true
}

// Liveness returns each task's newest meaningful progress time across its
// runs: the absence timer's input (internal/stall).
func (c *ProgressConsumer) Liveness() map[int64]time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make(map[int64]time.Time, len(c.runs))
	for _, st := range c.runs {
		if st.taskID == 0 {
			continue
		}
		t := st.lastProgress
		if t.IsZero() {
			t = st.lastEvent
		}
		if prev, ok := out[st.taskID]; !ok || t.After(prev) {
			out[st.taskID] = t
		}
	}
	return out
}

// RunningTaskIDs returns the tasks with at least one run the consumer still
// sees as running.
func (c *ProgressConsumer) RunningTaskIDs() map[int64]bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := map[int64]bool{}
	for _, st := range c.runs {
		if st.state == ProgressStateRunning && st.taskID != 0 {
			out[st.taskID] = true
		}
	}
	return out
}

// TaskRunFlags maps each task to the flags of its newest run state.
func (c *ProgressConsumer) TaskRunFlags(now time.Time) map[int64]progressFlags {
	c.mu.Lock()
	defer c.mu.Unlock()
	type taskState struct {
		at time.Time
		st *progressRunState
		id string
	}
	newest := map[int64]taskState{}
	for id, st := range c.runs {
		cur, ok := newest[st.taskID]
		if !ok || st.at.After(cur.at) {
			newest[st.taskID] = taskState{at: st.at, st: st, id: id}
		}
	}
	out := make(map[int64]progressFlags, len(newest))
	for taskID, ts := range newest {
		switch ts.st.state {
		case ProgressStateRunning:
			out[taskID] = progressFlags{NoProgress: noProgressLoop(ts.st.calls, now, ts.st.stuckAfter)}
		case ProgressStateDone:
			out[taskID] = progressFlags{
				WaitingDecision: waitingDecision([]Event{{Type: taskrunner.EventTypeText, Text: ts.st.lastText}}),
				WakeNoDispatch:  ts.st.orchestratorWake && !ts.st.dispatched,
			}
		}
	}
	return out
}
