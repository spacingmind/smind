package store

import (
	"context"
	"database/sql"
	"fmt"
	"sync/atomic"
	"time"

	"github.com/spacingmind/smind/internal/events"
)

// The event journal (#1230, internal/events) is written by the store methods
// that commit a state transition, in the SAME transaction as the change (the
// outbox rule): a rollback removes the journal row with the change, and a crash
// after the commit leaves both.

// SetEventWake registers the commit signal (events.Dispatcher.Notify), called
// after a journalling transaction commits. nil clears it.
func (s *Store) SetEventWake(fn func()) {
	if fn == nil {
		s.eventWake.Store(nil)
		return
	}
	s.eventWake.Store(&fn)
}

type eventWake = atomic.Pointer[func()]

// writeJournaled runs fn in one transaction. fn does the state write and
// returns the journal events to append in that transaction; the commit makes
// both visible, then the dispatcher is signalled. One commit per transition.
func (s *Store) writeJournaled(fn func(tx *sql.Tx) ([]events.Event, error)) error {
	_, err := s.writeJournaledReturning(fn)
	return err
}

func (s *Store) writeJournaledReturning(fn func(tx *sql.Tx) ([]events.Event, error)) ([]events.Event, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	evs, err := fn(tx)
	if err != nil {
		return nil, err
	}
	stored, err := appendAll(tx, evs)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit: %w", err)
	}
	s.wakeEvents(len(stored))
	return stored, nil
}

// appendAll appends evs inside tx and returns the stored rows.
func appendAll(tx *sql.Tx, evs []events.Event) ([]events.Event, error) {
	out := make([]events.Event, 0, len(evs))
	for _, e := range evs {
		se, err := events.Append(tx, e)
		if err != nil {
			return nil, err
		}
		out = append(out, se)
	}
	return out, nil
}

// wakeEvents signals the dispatcher after a commit that appended n events.
func (s *Store) wakeEvents(n int) {
	if n > 0 {
		if w := s.eventWake.Load(); w != nil {
			(*w)()
		}
	}
}

// jev builds a journal event; a marshal failure is impossible for the map and
// struct payloads used here, so it panics rather than drop a transition.
func jev(kind string, payload any) events.Event {
	e, err := events.New(kind, payload)
	if err != nil {
		panic(err)
	}
	return e
}

func withIDs(e events.Event, workspaceID, taskID int64, runID string, chatID int64) events.Event {
	e.WorkspaceID, e.TaskID, e.RunID, e.ChatID = workspaceID, taskID, runID, chatID
	return e
}

// workspaceOfTaskTx returns the workspace of taskID within tx (0 when unknown).
func workspaceOfTaskTx(tx *sql.Tx, taskID int64) int64 {
	var id int64
	_ = tx.QueryRow(`SELECT workspace_id FROM tasks WHERE id = ?`, taskID).Scan(&id)
	return id
}

// taskEventTx is the journal event of kind for task id, with its workspace id
// read inside tx; nil when the task does not exist (nothing transitioned).
func taskEventTx(tx *sql.Tx, kind string, id int64, payload map[string]any) []events.Event {
	var ws int64
	var kindCol string
	if err := tx.QueryRow(`SELECT workspace_id, kind FROM tasks WHERE id = ?`, id).Scan(&ws, &kindCol); err != nil || kindCol == TaskKindSystem {
		return nil // no such task, or a hidden system task (the notifiers drop those too)
	}
	if payload == nil {
		payload = map[string]any{}
	}
	return []events.Event{withIDs(jev(kind, payload), ws, id, "", 0)}
}

// chatEventTx is the journal event of kind for chat id (nil for a missing chat
// or a chat of a hidden system task).
func chatEventTx(tx *sql.Tx, kind string, id int64, payload map[string]any) []events.Event {
	var taskID int64
	if err := tx.QueryRow(`SELECT task_id FROM chats WHERE id = ?`, id).Scan(&taskID); err != nil {
		return nil
	}
	var ws int64
	var kindCol string
	if err := tx.QueryRow(`SELECT workspace_id, kind FROM tasks WHERE id = ?`, taskID).Scan(&ws, &kindCol); err != nil || kindCol == TaskKindSystem {
		return nil
	}
	return []events.Event{withIDs(jev(kind, payload), ws, taskID, "", id)}
}

// JournalHead is the highest journal seq ever appended (0 for an empty
// history). It survives pruning (the AUTOINCREMENT counter).
func (s *Store) JournalHead() (int64, error) {
	return events.Head(context.Background(), s.db)
}

// ReadJournalEventsAfter returns the journal events with seq > after, oldest
// first, at most limit of them (#1276: the smind.event automation source and
// the explicit-follow tests read the journal through the store).
func (s *Store) ReadJournalEventsAfter(after int64, limit int) ([]events.Event, error) {
	head, err := s.JournalHead()
	if err != nil {
		return nil, err
	}
	return events.ReadRange(context.Background(), s.db, after, head, limit)
}

// JournalRunSettled appends the run.settled event of a finished run: the
// state is already recorded, so this only marks the point the follow consumer
// may evaluate its target's subtree (#1246).
func (s *Store) JournalRunSettled(taskID int64, runID string, chatID int64) error {
	return s.writeJournaled(func(tx *sql.Tx) ([]events.Event, error) {
		return []events.Event{withIDs(jev(events.KindRunSettled, map[string]any{}), workspaceOfTaskTx(tx, taskID), taskID, runID, chatID)}, nil
	})
}

// JournalRunProgress appends one run.progress summary of a run (E6, #1275).
// It changes no table: the progress consumer rebuilds its state from the rows.
func (s *Store) JournalRunProgress(taskID int64, runID string, payload any) error {
	return s.writeJournaled(func(tx *sql.Tx) ([]events.Event, error) {
		return []events.Event{withIDs(jev(events.KindRunProgress, payload), workspaceOfTaskTx(tx, taskID), taskID, runID, 0)}, nil
	})
}

// JournalTaskStalled appends one stall episode of a seat (E6, #1275): the
// follow consumer wakes the follower from it and the bus publishes it.
func (s *Store) JournalTaskStalled(taskID int64, title string, minutes int, since time.Time) error {
	payload := map[string]any{"title": title, "minutes": minutes, "since": since.UTC().Format(time.RFC3339)}
	return s.writeJournaled(func(tx *sql.Tx) ([]events.Event, error) {
		return []events.Event{withIDs(jev(events.KindTaskStalled, payload), workspaceOfTaskTx(tx, taskID), taskID, "", 0)}, nil
	})
}

// JournalWatchPR appends one poll's changes of a watched PR (#1385). The
// payload carries ids and enums only: never review, comment or log text.
func (s *Store) JournalWatchPR(taskID int64, payload any) error {
	return s.writeJournaled(func(tx *sql.Tx) ([]events.Event, error) {
		return []events.Event{withIDs(jev(events.KindWatchPR, payload), workspaceOfTaskTx(tx, taskID), taskID, "", 0)}, nil
	})
}

// AppendEvents appends journal-only events (no other table write). Use this
// when the event IS the state change, e.g. a tree channel post (#1278).
func (s *Store) AppendEvents(evs []events.Event) error {
	_, err := s.AppendEventsReturning(evs)
	return err
}

// AppendEventsReturning appends journal-only events and returns the stored rows
// (with seq/id/wake/timestamps stamped).
func (s *Store) AppendEventsReturning(evs []events.Event) ([]events.Event, error) {
	return s.writeJournaledReturning(func(tx *sql.Tx) ([]events.Event, error) { return evs, nil })
}

// WorkspaceOfTask returns the workspace of taskID (0 when unknown).
func (s *Store) WorkspaceOfTask(taskID int64) int64 {
	var id int64
	_ = s.db.QueryRow(`SELECT workspace_id FROM tasks WHERE id = ?`, taskID).Scan(&id)
	return id
}
