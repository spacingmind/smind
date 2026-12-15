package wsapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"sync"
	"sync/atomic"

	"github.com/spacingmind/smind/internal/events"
	"github.com/spacingmind/smind/internal/runs"
	"github.com/spacingmind/smind/internal/store"
)

// The journal-fed live bus (E1 of the event-driven core, #1272). With
// events.busFromJournal on, the topics of the journal's kinds reach clients
// through a dispatcher consumer instead of straight from the notifier hooks:
// each committed journal row becomes one bus event stamped with the journal seq,
// its payload rebuilt from the current tables with the same builders the
// notifiers use. Topics with no journal row keep publishing directly, stamped
// seq 0 ("live-only, not resumable") until a later stage journals them.

// journalBusConsumer is the consumer's name in event_consumers.
const journalBusConsumer = "wsapi.bus"

// TopicResync is the synthetic notification a journal-mode connection gets
// after its queue overflowed: {seq, count}, where seq is the last journal seq
// delivered to the connection. Clients treat it like event.dropped.
const TopicResync = "resync"

// resyncPayload is the payload of the synthetic resync notification.
type resyncPayload struct {
	// Seq is the journal seq the client must resume after.
	Seq int64 `json:"seq"`
	// Count is how many events were dropped.
	Count int `json:"count"`
	// Reason is set on the resync a resuming subscribe gets ("floor": the
	// client's seq is below the retention floor or past the head; "tooMany":
	// too many rows to list); empty for an overflow resync.
	Reason string `json:"reason,omitempty"`
}

// journaledTopics are the wsapi topics the journal feeds (the registry's
// Kind.Topic values). While the flag is on the notifiers do not publish them.
var journaledTopics = func() map[string]bool {
	m := map[string]bool{}
	for _, k := range events.Kinds() {
		m[k.Topic] = true
	}
	return m
}()

// runStater returns a run's current status (runs.Registry.State).
type runStater func(runID string) (runs.RunStatus, error)

// journalBus is the dispatcher consumer that fans journal rows out on the bus.
type journalBus struct {
	bus      *eventBus
	db       *store.Store
	runState runStater
	// onFrom is the journal seq at the moment the flag turned on: rows at or
	// below it were already published by the notifier path (or predate the
	// flag) and are skipped.
	onFrom atomic.Int64
}

func (j *journalBus) Name() string { return journalBusConsumer }

// Handle has no database effect: the cursor advances with the dispatcher's
// transaction, and the publish happens in AfterCommit. While the flag is off the
// rows are consumed and dropped so the cursor keeps up.
func (j *journalBus) Handle(context.Context, *sql.Tx, []events.Event) error { return nil }

// AfterCommit publishes the committed batch (events.AfterCommitter). It is
// live-only: a crash between the cursor commit and this call skips the batch for
// the bus, and clients refetch (E2 resumes from the journal).
func (j *journalBus) AfterCommit(_ context.Context, batch []events.Event) {
	if !j.bus.journal.Load() {
		return
	}
	from := j.onFrom.Load()
	// Rebuilding from the latest state makes earlier rows of the same entity in
	// one batch redundant: keep the last.
	last := map[string]int64{}
	for _, e := range batch {
		if k := coalesceKey(e); k != "" {
			last[k] = e.Seq
		}
	}
	for _, e := range batch {
		if e.Seq <= from {
			continue
		}
		if k := coalesceKey(e); k != "" && last[k] != e.Seq {
			continue
		}
		topic, payload, ok := j.build(e)
		if !ok {
			continue
		}
		j.bus.publishJournaled(Event{Topic: topic, Payload: payload, Seq: e.Seq})
	}
}

// coalesceKey groups the kinds whose payload is the entity's latest state.
func coalesceKey(e events.Event) string {
	switch e.Kind {
	case events.KindRunStatus:
		return fmt.Sprintf("%s/%s", e.Kind, e.RunID)
	case events.KindTaskUpdated:
		return fmt.Sprintf("%s/%d", e.Kind, e.TaskID)
	case events.KindChatUpdated, events.KindChatQueueUpdated:
		return fmt.Sprintf("%s/%d", e.Kind, e.ChatID)
	}
	return ""
}

// rowPayload decodes the journal row's own (small) payload.
func rowPayload(e events.Event) map[string]any {
	m := map[string]any{}
	_ = json.Unmarshal(e.Payload, &m)
	return m
}

func rowInt(m map[string]any, key string) int64 {
	if f, ok := m[key].(float64); ok {
		return int64(f)
	}
	return 0
}

func rowString(m map[string]any, key string) string {
	s, _ := m[key].(string)
	return s
}

// build returns the wire topic and payload for row e, or ok=false when the
// notifier would not have published it (a purpose run, a missing entity).
func (j *journalBus) build(e events.Event) (string, any, bool) {
	k, known := events.KindInfo(e.Kind)
	if !known {
		return "", nil, false
	}
	row := rowPayload(e)
	switch e.Kind {
	case events.KindRunStatus:
		st, err := j.runState(e.RunID)
		if err != nil || st.Purpose != "" {
			return "", nil, false
		}
		return k.Topic, runStatusPayloadOf(st), true
	case events.KindRunFailover:
		return k.Topic, runFailoverPayload{FromRunID: rowString(row, "from"), ToRunID: e.RunID, TaskID: e.TaskID, ToChatID: e.ChatID}, true
	case events.KindTaskStatus:
		return k.Topic, taskStatusPayload{TaskID: e.TaskID, Status: rowString(row, "status")}, true
	case events.KindTaskCreated, events.KindTaskUpdated, events.KindTaskArchived:
		t, err := j.db.GetTask(e.TaskID)
		if err != nil || t.Kind == store.TaskKindSystem {
			return "", nil, false
		}
		switch e.Kind {
		case events.KindTaskCreated:
			return k.Topic, taskCreatedPayload{Task: t}, true
		case events.KindTaskUpdated:
			return k.Topic, taskUpdatedPayload{Task: t}, true
		}
		return k.Topic, taskArchivedPayload{Task: t}, true
	case events.KindTaskStalled:
		return k.Topic, stalledPayload{TaskID: e.TaskID, Title: rowString(row, "title"), Minutes: int(rowInt(row, "minutes")), Since: rowString(row, "since")}, true
	case events.KindWatchPR:
		p := watchPRPayload{WatchID: rowInt(row, "watchId"), TaskID: e.TaskID, PRNumber: int(rowInt(row, "prNumber"))}
		if evs, ok := row["events"].([]any); ok {
			for _, it := range evs {
				if m, ok := it.(map[string]any); ok {
					p.Events = append(p.Events, watchPREvent{ID: rowInt(m, "id"), Event: rowString(m, "event"), HeadSha: rowString(m, "headSha"), High: m["high"] == true})
				}
			}
		}
		return k.Topic, p, true
	case events.KindMemoryChanged:
		return k.Topic, memoryChangedPayload{ID: rowInt(row, "id"), WorkspaceID: e.WorkspaceID, TaskID: e.TaskID, Op: rowString(row, "op"),
			Version: int(rowInt(row, "version")), Status: rowString(row, "status"), Kind: rowString(row, "kind"), Scope: rowString(row, "scope")}, true
	case events.KindTaskDeleted:
		var space *int64
		if _, ok := row["spaceId"]; ok {
			v := rowInt(row, "spaceId")
			space = &v
		}
		return k.Topic, taskDeletedPayload{ID: e.TaskID, WorkspaceID: e.WorkspaceID, SpaceID: space}, true
	case events.KindChatCreated, events.KindChatUpdated, events.KindChatArchived:
		c, err := j.db.GetChat(e.ChatID)
		if err != nil || isSystemTask(j.db, c.TaskID) {
			return "", nil, false
		}
		switch e.Kind {
		case events.KindChatCreated:
			return k.Topic, chatCreatedPayload{Chat: chatViewOf(j.db, c)}, true
		case events.KindChatUpdated:
			return k.Topic, chatUpdatedPayload{Chat: chatViewOf(j.db, c)}, true
		}
		return k.Topic, chatArchivedPayload{Chat: c}, true
	case events.KindChatQueueUpdated:
		c, err := j.db.GetChat(e.ChatID)
		if err != nil || isSystemTask(j.db, c.TaskID) {
			return "", nil, false
		}
		items, err := j.db.ListChatQueue(e.ChatID)
		if err != nil {
			return "", nil, false
		}
		return k.Topic, chatQueueUpdatedPayload{ChatID: e.ChatID, Items: toChatQueueItemParams(items)}, true
	case events.KindWorkspaceCreated:
		w, err := j.db.GetWorkspace(e.WorkspaceID)
		if err != nil {
			return "", nil, false
		}
		return k.Topic, workspaceCreatedPayload{Workspace: w}, true
	case events.KindWorkspaceDeleted:
		return k.Topic, workspaceDeletedPayload{ID: e.WorkspaceID}, true
	case events.KindSpaceCreated:
		sp, err := j.db.GetSpace(rowInt(row, "spaceId"))
		if err != nil {
			return "", nil, false
		}
		return k.Topic, spaceCreatedPayload{Space: sp}, true
	case events.KindSpaceDeleted:
		return k.Topic, spaceDeletedPayload{ID: rowInt(row, "spaceId"), WorkspaceID: e.WorkspaceID}, true
	}
	return "", nil, false
}

// journalBusState holds the dispatcher side of the flag on the API.
type journalBusState struct {
	mu         sync.Mutex
	disp       *events.Dispatcher
	registered bool
}

// SetEventDispatcher gives the API the journal dispatcher the bus consumer
// registers with (serve.go, once the dispatcher exists).
func (a *API) SetEventDispatcher(d *events.Dispatcher) {
	a.jbState.mu.Lock()
	a.jbState.disp = d
	a.jbState.mu.Unlock()
}

// SetBusFromJournal turns events.busFromJournal on or off at runtime. Turning
// it on registers the consumer (once) and starts it at the current journal
// head, so rows already published by the notifier path are never repeated;
// turning it off first drains the rows committed while it was on, so none is
// lost, then lets the notifiers publish again. Each event reaches a connection
// once: while on, the notifiers skip the journaled topics.
func (a *API) SetBusFromJournal(ctx context.Context, on bool) error {
	st := &a.jbState
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.disp == nil {
		if on {
			return fmt.Errorf("events.busFromJournal: no event dispatcher")
		}
		return nil
	}
	if on == a.bus.journal.Load() {
		return nil
	}
	if on {
		if !st.registered {
			if err := st.disp.Register(ctx, a.jb, events.FromLatest); err != nil {
				return err
			}
			st.registered = true
		}
		var seq int64
		if err := a.jb.db.DB().QueryRowContext(ctx, `SELECT COALESCE((SELECT seq FROM sqlite_sequence WHERE name='events'), 0)`).Scan(&seq); err != nil {
			return err
		}
		a.jb.onFrom.Store(seq)
		a.bus.journal.Store(true)
		return nil
	}
	if _, err := st.disp.DispatchOnce(ctx); err != nil {
		return err
	}
	a.bus.journal.Store(false)
	return nil
}
