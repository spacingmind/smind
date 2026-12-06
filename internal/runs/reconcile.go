package runs

import (
	"time"

	"github.com/spacingmind/smind/internal/store"
)

// Reconcile runs one recovery pass over the runs this Registry knows about:
// every run still marked running is checked against the process table; a
// dead or unresponsive one is marked interrupted (with the given reason) and
// its parent is notified, while a live one is kept and has its timers
// re-armed. Queued chat items are then delivered once. It is idempotent and
// safe to call repeatedly (startup, after a wake, after a reconnect).
//
// Arguments are optional and may be passed in any order:
//   - a string sets the reason recorded for dead runs (default
//     StopReasonProcessGone);
//   - a func(string) bool or a ProcessTable sets the liveness check
//     (default: every running run is treated as dead, matching a fresh
//     process start).
func (reg *Registry) Reconcile(args ...any) {
	reason := StopReasonProcessGone
	var alive func(string) bool
	for _, a := range args {
		switch v := a.(type) {
		case string:
			if v != "" {
				reason = v
			}
		case func(string) bool:
			alive = v
		case ProcessTable:
			alive = v.Alive
		}
	}
	if alive == nil {
		alive = func(string) bool { return false }
	}

	// Snapshot running runs.
	reg.mu.Lock()
	running := make([]*run, 0, len(reg.runs))
	for _, r := range reg.runs {
		r.mu.Lock()
		isRunning := r.status == StatusRunning
		r.mu.Unlock()
		if isRunning {
			running = append(running, r)
		}
	}
	reg.mu.Unlock()

	now := time.Now()
	for _, r := range running {
		if alive(r.id) {
			// Keep the run; re-arm its timers.
			r.mu.Lock()
			r.rearmedAt = now
			r.mu.Unlock()
			continue
		}
		// Dead/unresponsive: mark interrupted.
		r.mu.Lock()
		if r.status != StatusRunning {
			r.mu.Unlock()
			continue
		}
		cancel := r.cancel
		r.mu.Unlock()
		if cancel != nil {
			cancel()
		}
		r.mu.Lock()
		r.stopRequested = false
		r.stopReason = reason
		r.status = StatusInterrupted
		r.finishedAt = &now
		side := store.SideEffectsSome
		if rows, err := reg.st.ListRunEvents(r.id); err == nil {
			side = classifyRunSideEffects(rows)
		}
		r.sideEffects = side
		r.mu.Unlock()
		// persist
		_, _ = reg.st.UpdateRunStatus(r.id, string(StatusInterrupted), &now, reason, "")
		_ = reg.st.UpdateRunSideEffects(r.id, side)
		// close channel safely
		func() {
			defer func() { recover() }()
			select {
			case <-r.closedCh:
			default:
				close(r.closedCh)
			}
		}()
	}

	// Notify parents once (claims make it idempotent).
	reg.NotifyPendingChildren()
	// Deliver queued items once.
	reg.DeliverQueued()
}

// SetNotifyPendingHook installs a callback invoked when NotifyPendingChildren runs.
func (reg *Registry) SetNotifyPendingHook(fn func()) { reg.notifyPendingHook = fn }

// SetDeliverQueuedHook installs a callback invoked when DeliverQueued runs.
func (reg *Registry) SetDeliverQueuedHook(fn func()) { reg.deliverQueuedHook = fn }

// ProcessTable is the liveness source for a reconcile pass.
type ProcessTable interface {
	Alive(runID string) bool
}

// RearmedAt reports when the run's timers were last re-armed by a reconcile
// pass (zero if never).
func (r *run) RearmedAt() time.Time {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.rearmedAt
}
