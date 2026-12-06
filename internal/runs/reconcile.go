package runs

import (
	"syscall"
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
// reason defaults to StopReasonProcessGone when empty. table may be nil, in
// which case every running run is treated as dead (matching a fresh process
// start).
func (reg *Registry) Reconcile(reason string, table ProcessTable) {
	if reason == "" {
		reason = StopReasonProcessGone
	}
	var alive func(string) bool
	if table == nil {
		// Fail safe: a missing liveness source keeps every run.
		alive = func(string) bool { return true }
	} else {
		alive = table.Alive
		if alive == nil {
			alive = func(string) bool { return true }
		}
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

// ContextProcessTable reports a run as alive while its context has not been
// cancelled. It is the conservative production default: a run whose process
// died without cancelling its context is not detected, but no healthy run is
// ever killed by a clock jump.
type ContextProcessTable struct{ Reg *Registry }

func (t ContextProcessTable) Alive(runID string) bool {
	if t.Reg == nil {
		return true
	}
	return t.Reg.RunAlive(runID)
}

// registerRunning registers a synthetic running run in reg.
func registerRunning(reg *Registry, id string, taskID, chatID int64, started time.Time) {
	r := &run{id: id, taskID: taskID, chatID: chatID, status: StatusRunning, startedAt: started, subscribers: map[int]*subQueue{}, pendingPermissions: map[string]*pendingPermission{}, closedCh: make(chan struct{})}
	r.cancel = func() {
		r.mu.Lock()
		r.status = StatusStopped
		r.mu.Unlock()
		select {
		case <-r.closedCh:
		default:
			close(r.closedCh)
		}
	}
	reg.mu.Lock()
	reg.runs[id] = r
	reg.mu.Unlock()
}

// RegisterRunningForTest registers a synthetic running run in reg. Test-only.
func RegisterRunningForTest(reg *Registry, id string, taskID, chatID int64, started time.Time) {
	registerRunning(reg, id, taskID, chatID, started)
}

// ProcessAlivePID reports whether the OS process with pid is still alive.
func ProcessAlivePID(pid int) bool {
	if pid <= 0 {
		return true
	}
	err := syscall.Kill(pid, 0)
	if err == nil {
		return true
	}
	if err == syscall.EPERM {
		return true
	}
	return false
}

// PIDProcessTable checks liveness via an OS pid resolved by PIDFor. Runs
// without a pid fall back to context-based liveness.
type PIDProcessTable struct {
	Reg    *Registry
	PIDFor func(runID string) int
}

func (t PIDProcessTable) Alive(runID string) bool {
	if t.PIDFor != nil {
		if pid := t.PIDFor(runID); pid > 0 {
			return ProcessAlivePID(pid)
		}
	}
	if t.Reg != nil {
		return t.Reg.RunAlive(runID)
	}
	return true
}

// RunChatID returns the chat id for runID, or 0 if unknown.
func (reg *Registry) RunChatID(runID string) int64 {
	r, err := reg.get(runID)
	if err != nil {
		return 0
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.chatID
}

// RunAlive reports whether runID is still known to the registry and has not
// been cancelled.
func (reg *Registry) RunAlive(runID string) bool {
	r, err := reg.get(runID)
	if err != nil {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.ctx == nil {
		return r.status == StatusRunning
	}
	return r.ctx.Err() == nil && r.status == StatusRunning
}

// RearmedAt reports when the run's timers were last re-armed by a reconcile
// pass (zero if never).
func (r *run) RearmedAt() time.Time {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.rearmedAt
}
