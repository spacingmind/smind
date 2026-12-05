package store

import (
	"database/sql"
	"fmt"
	"sync/atomic"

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
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	evs, err := fn(tx)
	if err != nil {
		return err
	}
	for _, e := range evs {
		if _, err := events.Append(tx, e); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	if len(evs) > 0 {
		if w := s.eventWake.Load(); w != nil {
			(*w)()
		}
	}
	return nil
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
	if err := tx.QueryRow(`SELECT workspace_id FROM tasks WHERE id = ?`, id).Scan(&ws); err != nil {
		return nil
	}
	if payload == nil {
		payload = map[string]any{}
	}
	return []events.Event{withIDs(jev(kind, payload), ws, id, "", 0)}
}
