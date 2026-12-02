package store

import (
	"database/sql"
	"fmt"
	"time"
)

// TurnTrees is the per-turn snapshot record (ADR-0057 §4). Empty trees mean
// the side was not captured. Status "too_large" means the worktree was over
// the cap and nothing was anchored. Status "ok" means both sides exist.
type TurnTrees struct {
	Before string
	After  string
	Status string
}

// SetTurnTreeBefore records the start-of-turn tree. It leaves a too_large
// status alone so a later capture cannot erase the reason.
func (s *Store) SetTurnTreeBefore(id, sha string) error {
	res, err := s.db.Exec(
		`UPDATE runs SET tree_before = ? WHERE id = ? AND tree_status != 'too_large'`, sha, id)
	if err != nil {
		return fmt.Errorf("set turn tree before %q: %w", id, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		if _, gerr := s.GetTurnTrees(id); gerr != nil {
			return fmt.Errorf("set turn tree before %q: no such run", id)
		}
	}
	return nil
}

// SetTurnTreeAfter records the end-of-turn tree and marks the pair ok when
// the start side is present.
func (s *Store) SetTurnTreeAfter(id, sha string) error {
	res, err := s.db.Exec(
		`UPDATE runs SET tree_after = ?,
			tree_status = CASE WHEN tree_before != '' AND tree_status != 'too_large' THEN 'ok' ELSE tree_status END
		 WHERE id = ? AND tree_status != 'too_large'`, sha, id)
	if err != nil {
		return fmt.Errorf("set turn tree after %q: %w", id, err)
	}
	if _, err := res.RowsAffected(); err != nil {
		return err
	}
	return nil
}

// SetTurnTreeTooLarge records that the worktree was over the capture cap.
func (s *Store) SetTurnTreeTooLarge(id string) error {
	_, err := s.db.Exec(`UPDATE runs SET tree_status = 'too_large' WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("set turn tree too large %q: %w", id, err)
	}
	return nil
}

// GetTurnTrees reads the snapshot columns. A missing run is sql.ErrNoRows.
func (s *Store) GetTurnTrees(id string) (TurnTrees, error) {
	var t TurnTrees
	err := s.db.QueryRow(`SELECT tree_before, tree_after, tree_status FROM runs WHERE id = ?`, id).Scan(&t.Before, &t.After, &t.Status)
	if err != nil {
		return TurnTrees{}, err
	}
	return t, nil
}

// TaskHasRunningRun reports whether the task has a run still status running.
func (s *Store) TaskHasRunningRun(taskID int64) (bool, error) {
	var n int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM runs WHERE task_id = ? AND status = 'running'`, taskID).Scan(&n)
	if err != nil {
		return false, err
	}
	return n > 0, nil
}

// RunOverlapsAnother reports whether another user run of the task has a
// started_at..finished_at window that overlaps [started, finished]. A still
// running other run counts as overlapping.
func (s *Store) RunOverlapsAnother(taskID int64, runID string, started, finished time.Time) (bool, error) {
	var n int
	err := s.db.QueryRow(`
		SELECT COUNT(*) FROM runs
		WHERE task_id = ? AND id != ? AND purpose = 'user'
		  AND started_at < ?
		  AND ? < COALESCE(finished_at, '9999-12-31T00:00:00Z')`,
		taskID, runID, finished, started).Scan(&n)
	if err != nil {
		return false, err
	}
	return n > 0, nil
}

// ListTaskRunIDs returns every run id of a task, for snapshot-ref cleanup.
func (s *Store) ListTaskRunIDs(taskID int64) ([]string, error) {
	rows, err := s.db.Query(`SELECT id FROM runs WHERE task_id = ?`, taskID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// TurnUndo is the audit row that also refuses a second undo.
type TurnUndo struct {
	RunID     string
	UndoneAt  time.Time
	Actor     string
	FilesJSON string
	Outcome   string
}

// GetTurnUndo returns the undo row. sql.ErrNoRows means the turn was not undone.
func (s *Store) GetTurnUndo(runID string) (TurnUndo, error) {
	var u TurnUndo
	err := s.db.QueryRow(
		`SELECT run_id, undone_at, actor, files_json, outcome FROM turn_undos WHERE run_id = ?`, runID,
	).Scan(&u.RunID, &u.UndoneAt, &u.Actor, &u.FilesJSON, &u.Outcome)
	if err != nil {
		return TurnUndo{}, err
	}
	return u, nil
}

// InsertTurnUndo records a completed undo. A second insert for the same run
// fails, which is the already_undone guard.
func (s *Store) InsertTurnUndo(u TurnUndo) error {
	if u.UndoneAt.IsZero() {
		u.UndoneAt = time.Now().UTC()
	}
	_, err := s.db.Exec(
		`INSERT INTO turn_undos (run_id, undone_at, actor, files_json, outcome) VALUES (?, ?, ?, ?, ?)`,
		u.RunID, u.UndoneAt, u.Actor, u.FilesJSON, u.Outcome,
	)
	if err != nil {
		return fmt.Errorf("insert turn undo %q: %w", u.RunID, err)
	}
	return nil
}

// turnUndoTable is checked by tests that the migration created the table.
func turnUndoColumns(db *sql.DB) error {
	_, err := db.Exec(`SELECT run_id, undone_at, actor, files_json, outcome FROM turn_undos LIMIT 0`)
	return err
}
