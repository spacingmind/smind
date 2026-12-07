package automation

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/spacingmind/smind/internal/events"
	"github.com/spacingmind/smind/internal/store"
)

const (
	// eventPollLimit bounds one tick's journal read per automation; the rest
	// waits for the next tick.
	eventPollLimit = 200
	// maxEventPromptBytes caps the event payload the prompt receives (4 KB).
	maxEventPromptBytes = 4 << 10
)

// EventSource is the smind.event source (#1276, E7): it reads the daemon's
// event journal after the automation's cursor (automations.poll_cursor, a
// journal seq) and turns matching events into signals. The first poll primes
// the cursor at the journal head, so enabling an automation never replays
// history.
//
// One journal event becomes one signal:
//   - kind (`event` in the payload): run.done, run.failed, run.stopped or
//     run.interrupted for a terminal run.status event, else the journal kind
//     itself (task.archived, task.status, run.failover, ...);
//   - detail: the run's failure kind (run.failed), its stop reason
//     (run.stopped), or "interrupted";
//   - handoff: the submitted handoff's outcome and summary, when there is one.
//
// A filter entry matches the kind, the detail, the handoff outcome, or
// "kind:detail" -- so run.failed, run.failed:plan_window_exhausted,
// handoff_blocked and task.archived all work.
type EventSource struct {
	st  *store.Store
	Now func() time.Time
}

// NewEventSource builds the event source over st.
func NewEventSource(st *store.Store) *EventSource {
	return &EventSource{st: st, Now: time.Now}
}

// Kind implements Source.
func (s *EventSource) Kind() string { return KindEvent }

// Poll implements Source: the events after the cursor, oldest first, filtered
// by workspace and EventKinds. The returned cursor advances past every event it
// read (matching or not), so one event is offered to the engine once.
func (s *EventSource) Poll(_ context.Context, a store.Automation, d Def, _ time.Time) (PollResult, error) {
	head, err := s.st.JournalHead()
	if err != nil {
		return PollResult{}, fmt.Errorf("journal head: %w", err)
	}
	if a.PollCursor == "" {
		return PollResult{Cursor: strconv.FormatInt(head, 10)}, nil
	}
	after, err := strconv.ParseInt(a.PollCursor, 10, 64)
	if err != nil || after < 0 {
		return PollResult{Cursor: strconv.FormatInt(head, 10)}, nil // a corrupt cursor re-primes instead of replaying
	}
	if after >= head {
		return PollResult{Cursor: a.PollCursor}, nil
	}
	evs, err := s.st.ReadJournalEventsAfter(after, eventPollLimit)
	if err != nil {
		return PollResult{}, fmt.Errorf("read journal: %w", err)
	}
	cursor := after
	var signals []Signal
	for _, ev := range evs {
		cursor = ev.Seq
		if ev.WorkspaceID != 0 && ev.WorkspaceID != a.WorkspaceID {
			continue
		}
		sig, ok, err := s.signal(ev)
		if err != nil {
			return PollResult{}, err
		}
		if ok && matchesEventFilter(d.Signal.EventKinds, sig) {
			signals = append(signals, sig)
		}
	}
	return PollResult{Signals: signals, Cursor: strconv.FormatInt(cursor, 10)}, nil
}

// Latest implements Source for a human's fire now: the newest matching event
// still in the journal.
func (s *EventSource) Latest(_ context.Context, a store.Automation, d Def) (Signal, error) {
	head, err := s.st.JournalHead()
	if err != nil {
		return Signal{}, fmt.Errorf("journal head: %w", err)
	}
	after := head - eventPollLimit
	if after < 0 {
		after = 0
	}
	evs, err := s.st.ReadJournalEventsAfter(after, eventPollLimit)
	if err != nil {
		return Signal{}, fmt.Errorf("read journal: %w", err)
	}
	for i := len(evs) - 1; i >= 0; i-- {
		ev := evs[i]
		if ev.WorkspaceID != 0 && ev.WorkspaceID != a.WorkspaceID {
			continue
		}
		sig, ok, err := s.signal(ev)
		if err != nil {
			return Signal{}, err
		}
		if ok && matchesEventFilter(d.Signal.EventKinds, sig) {
			return sig, nil
		}
	}
	return Signal{}, fmt.Errorf("no recent event matches %v", d.Signal.EventKinds)
}

// signal turns one journal event into a Signal, with ok=false for an event
// that carries nothing to report (a run that is still running).
func (s *EventSource) signal(ev events.Event) (Signal, bool, error) {
	kind, detail := ev.Kind, ""
	payload := map[string]any{
		"eventId":     ev.ID,
		"journalKind": ev.Kind,
		"seq":         ev.Seq,
		"at":          ev.CreatedAt.UTC().Format(time.RFC3339),
	}
	if ev.TaskID != 0 {
		payload["taskId"] = ev.TaskID
		if t, err := s.st.GetTask(ev.TaskID); err == nil {
			payload["taskTitle"] = t.Title
		}
	}
	// The run.status payload is the state AT THE EVENT, never the row's current
	// state: a replayed "running" event must not become a second failure
	// signal once the run has ended.
	var status string
	if ev.Kind == events.KindRunStatus {
		var p struct {
			Status string `json:"status"`
		}
		_ = json.Unmarshal(ev.Payload, &p)
		status = p.Status
	}
	var run store.Run
	if ev.RunID != "" {
		payload["runId"] = ev.RunID
		if status != "" {
			payload["runStatus"] = status
		}
		r, err := s.st.GetRun(ev.RunID)
		switch {
		case err == nil:
			run = r
			if r.FailureKind != "" {
				payload["failureKind"] = r.FailureKind
			}
		case errors.Is(err, sql.ErrNoRows):
		default:
			return Signal{}, false, fmt.Errorf("event %s: read run %s: %w", ev.ID, ev.RunID, err)
		}
		if h, err := s.st.GetRunHandoff(ev.RunID); err == nil {
			payload["handoff"] = h.Outcome
			payload["handoffSummary"] = h.Summary
		} else if !errors.Is(err, sql.ErrNoRows) {
			return Signal{}, false, fmt.Errorf("event %s: read handoff of %s: %w", ev.ID, ev.RunID, err)
		}
	}
	switch ev.Kind {
	case events.KindRunStatus:
		switch status {
		case "", "running":
			return Signal{}, false, nil
		case "done":
			kind = "run.done"
		case "error":
			kind, detail = "run.failed", run.FailureKind
		case "interrupted":
			kind, detail = "run.failed", "interrupted"
		case "stopped":
			kind, detail = "run.stopped", run.StopReason
		default:
			kind = "run." + status
		}
	case events.KindRunSettled:
		return Signal{}, false, nil // run.status already carried the run
	}
	payload["event"] = kind
	payload["kind"] = kind
	if detail != "" {
		payload["detail"] = detail
	}
	capEventPayload(payload, maxEventPromptBytes)
	return Signal{Kind: KindEvent, Fingerprint: "event:" + ev.ID, Payload: payload}, true, nil
}

// matchesEventFilter: a filter entry matches the signal's kind, its detail (a
// failure kind or stop reason), the handoff outcome, or "kind:detail". For a
// handoff, "handoff_blocked" / "handoff_<outcome>" and "handoff:blocked" also
// match (the names people use in filters).
func matchesEventFilter(filter []string, sig Signal) bool {
	kind, _ := sig.Payload["kind"].(string)
	detail, _ := sig.Payload["detail"].(string)
	handoff, _ := sig.Payload["handoff"].(string)
	for _, f := range filter {
		switch {
		case f == kind:
			return true
		case detail != "" && f == detail:
			return true
		case handoff != "" && f == handoff:
			return true
		case handoff != "" && f == "handoff_"+handoff:
			return true
		case handoff != "" && f == "handoff:"+handoff:
			return true
		case detail != "" && f == kind+":"+detail:
			return true
		}
	}
	return false
}

// capEventPayload keeps the sanitized JSON payload within max bytes by cutting
// the longest string value until it fits (the handoff summary is the longest
// in practice). Scalars alone are left as they are.
func capEventPayload(p map[string]any, max int) {
	const marker = "…"
	for eventPayloadSize(p) > max {
		key, longest := "", 0
		for k, v := range p {
			if str, ok := v.(string); ok && len(str) > longest {
				key, longest = k, len(str)
			}
		}
		if key == "" {
			return
		}
		over := eventPayloadSize(p) - max
		cut := longest - over - len(marker)
		if cut <= 0 || cut >= longest {
			delete(p, key) // cannot shrink this value enough; drop it
			continue
		}
		r := []rune(p[key].(string))
		if cut > len(r) {
			cut = len(r)
		}
		next := string(r[:cut]) + marker
		if len(next) >= longest {
			delete(p, key)
			continue
		}
		p[key] = next
	}
}

// eventPayloadSize is the sanitized payload's JSON size, the bytes the prompt
// envelope will carry.
func eventPayloadSize(p map[string]any) int {
	b, err := json.Marshal(sanitizePayload(p))
	if err != nil {
		return 0
	}
	return len(b)
}
