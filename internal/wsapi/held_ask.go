package wsapi

import "sync"

// Human presence counts live transports rather than subscriptions. Agent and
// paired-host sessions do not count as a Human watching the daemon.
type humanPresence struct {
	mu    sync.Mutex
	conns map[*conn]struct{}
}

func (p *humanPresence) add(c *conn) {
	p.mu.Lock()
	if p.conns == nil {
		p.conns = make(map[*conn]struct{})
	}
	p.conns[c] = struct{}{}
	p.mu.Unlock()
}

func (p *humanPresence) remove(c *conn) {
	p.mu.Lock()
	delete(p.conns, c)
	p.mu.Unlock()
}

func (p *humanPresence) connected() bool {
	if p == nil {
		return false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	for c := range p.conns {
		c.identMu.Lock()
		human := !c.runScoped && c.host == nil
		c.identMu.Unlock()
		if human {
			return true
		}
	}
	return false
}

const TopicHeldAskEscalated = "run.heldAskEscalated"

type heldAskEscalatedPayload struct {
	RunID     string `json:"runId"`
	TaskID    int64  `json:"taskId"`
	ChatID    int64  `json:"chatId"`
	RequestID string `json:"requestId"`
	Kind      string `json:"kind"`
}

func (b busRunNotifier) HumanConnected() bool { return b.presence.connected() }

func (b busRunNotifier) NotifyHeldAskEscalated(runID string, taskID, chatID int64, requestID, kind string) {
	if isSystemTask(b.db, taskID) {
		return
	}
	b.bus.Publish(Event{Topic: TopicHeldAskEscalated, Payload: heldAskEscalatedPayload{
		RunID: runID, TaskID: taskID, ChatID: chatID, RequestID: requestID, Kind: kind,
	}})
	// The request already has an inbox row: refresh attention without
	// creating a second actionable request or changing its resolution.
	b.bus.Publish(Event{Topic: TopicInboxChanged, Payload: struct{}{}})
	b.pokeInbox()
}
