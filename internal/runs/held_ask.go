package runs

import (
	"context"
	"time"
)

const DefaultHeldAskMinutes = 10

// HeldAskNotifier extends the lifecycle notifier with Human presence and a
// delayed escalation. Presence must exclude run-scoped and host connections.
// Escalation is notification-only: it never supplies an answer.
type HeldAskNotifier interface {
	HumanConnected() bool
	NotifyHeldAskEscalated(runID string, taskID, chatID int64, requestID, kind string)
}

func (reg *Registry) unattended() bool {
	n, ok := reg.getNotifier().(HeldAskNotifier)
	return ok && !n.HumanConnected()
}

// SetHeldAskEscalationAfter changes the wait from the initial ask; <= 0 uses
// the default ten minutes. The only supported policy is escalate.
func (reg *Registry) SetHeldAskEscalationAfter(wait time.Duration) {
	reg.heldAskWait.Store(int64(wait))
}

// RunHeldAskEscalation checks held asks until daemon shutdown.
func (reg *Registry) RunHeldAskEscalation(ctx context.Context) {
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-tick.C:
			reg.EscalateHeldAsks(now)
		}
	}
}

// EscalateHeldAsks emits at most one escalation per held request, only while
// no Human is connected. Requests remain answerable after escalation.
func (reg *Registry) EscalateHeldAsks(now time.Time) int {
	if reg.closing.Load() || !reg.unattended() {
		return 0
	}
	wait := time.Duration(reg.heldAskWait.Load())
	if wait <= 0 {
		wait = DefaultHeldAskMinutes * time.Minute
	}
	reg.mu.Lock()
	rs := make([]*run, 0, len(reg.runs))
	for _, r := range reg.runs {
		rs = append(rs, r)
	}
	reg.mu.Unlock()
	type notice struct {
		runID, requestID, kind string
		taskID, chatID         int64
	}
	var notices []notice
	for _, r := range rs {
		r.mu.Lock()
		if r.status == StatusRunning {
			for id, p := range r.pendingPermissions {
				if p.heldAt != nil && !p.escalated && !p.askedAt.IsZero() && now.Sub(p.askedAt) >= wait {
					p.escalated = true
					notices = append(notices, notice{r.id, id, "permission", r.taskID, r.chatID})
				}
			}
			for id, q := range r.pendingQuestions {
				if q.held && !q.escalated && !q.askedAt.IsZero() && now.Sub(q.askedAt) >= wait {
					q.escalated = true
					notices = append(notices, notice{r.id, id, "question", r.taskID, r.chatID})
				}
			}
		}
		r.mu.Unlock()
	}
	if n, ok := reg.getNotifier().(HeldAskNotifier); ok {
		for _, x := range notices {
			n.NotifyHeldAskEscalated(x.runID, x.taskID, x.chatID, x.requestID, x.kind)
		}
	}
	return len(notices)
}
