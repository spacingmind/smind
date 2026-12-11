package store

import (
	"errors"
	"fmt"
	"time"
)

// Worktree GC decisions (#1425).
const (
	GCArchived     = "archived"
	GCSkipped      = "skipped"
	GCWouldArchive = "would_archive"
	// GCCleanupDone and GCCleanupFailed record one retry of an archived task's
	// worktree cleanup.
	GCCleanupDone   = "cleanup_done"
	GCCleanupFailed = "cleanup_failed"
)

// SetTaskKeep marks (keep) or unmarks task id as never to be garbage-collected
// (a standing Supervisor, for example). It is a Human decision: the only
// caller is the human-only task.setKeep RPC.
func (s *Store) SetTaskKeep(id int64, keep bool) error {
	if _, err := s.GetTask(id); err != nil {
		return err
	}
	if keep {
		_, err := s.db.Exec(`INSERT OR IGNORE INTO task_keep (task_id, created_at) VALUES (?, ?)`, id, time.Now().UTC())
		return err
	}
	_, err := s.db.Exec(`DELETE FROM task_keep WHERE task_id = ?`, id)
	return err
}

// TaskKept reports whether task id carries the keep marker.
func (s *Store) TaskKept(id int64) (bool, error) {
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM task_keep WHERE task_id = ?`, id).Scan(&n); err != nil {
		return false, err
	}
	return n > 0, nil
}

// ErrCleanupPending is returned (wrapped) by the GC archive when the task row
// was archived but the worktree cleanup failed: the task stays on the
// worktree_gc_cleanup list and later sweeps retry the cleanup.
var ErrCleanupPending = errors.New("archived, worktree cleanup pending")

// ListGCCleanupPending returns the archived tasks whose GC cleanup has not
// completed, oldest first.
func (s *Store) ListGCCleanupPending() ([]int64, error) {
	rows, err := s.db.Query(`SELECT task_id FROM worktree_gc_cleanup ORDER BY task_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// ClearGCCleanup removes task id from the pending-cleanup list.
func (s *Store) ClearGCCleanup(id int64) error {
	_, err := s.db.Exec(`DELETE FROM worktree_gc_cleanup WHERE task_id = ?`, id)
	return err
}

// ListActiveTaskIDs returns every non-archived task id, ordered by id.
func (s *Store) ListActiveTaskIDs() ([]int64, error) {
	rows, err := s.db.Query(`SELECT id FROM tasks WHERE archived_at IS NULL ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// WorktreeGCAudit is one GC decision about one task.
type WorktreeGCAudit struct {
	ID        int64
	TaskID    int64
	Decision  string
	Reason    string
	DryRun    bool
	CreatedAt time.Time
}

// InsertWorktreeGCAudit appends one decision.
func (s *Store) InsertWorktreeGCAudit(r WorktreeGCAudit) error {
	_, err := s.db.Exec(`INSERT INTO worktree_gc_audit (task_id, decision, reason, dry_run, created_at) VALUES (?, ?, ?, ?, ?)`,
		r.TaskID, r.Decision, r.Reason, r.DryRun, r.CreatedAt.UTC())
	if err != nil {
		return fmt.Errorf("worktree gc audit: %w", err)
	}
	return nil
}

// ListWorktreeGCAudit returns the newest limit decisions, newest first.
func (s *Store) ListWorktreeGCAudit(limit int) ([]WorktreeGCAudit, error) {
	rows, err := s.db.Query(`SELECT id, task_id, decision, reason, dry_run, created_at FROM worktree_gc_audit ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []WorktreeGCAudit
	for rows.Next() {
		var r WorktreeGCAudit
		if err := rows.Scan(&r.ID, &r.TaskID, &r.Decision, &r.Reason, &r.DryRun, &r.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// PruneWorktreeGCAudit deletes decisions older than before.
func (s *Store) PruneWorktreeGCAudit(before time.Time) (int64, error) {
	res, err := s.db.Exec(`DELETE FROM worktree_gc_audit WHERE created_at < ?`, before.UTC())
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
