package store

import (
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// Auto-enqueue settings and audit (#1420). A workspace auto-enqueues
// merge-ready pull requests unless the Human turned it off; every enqueue,
// failed enqueue and skip of a head leaves one audit row with its reason.

// Enqueue audit outcomes.
const (
	EnqueueOutcomeEnqueued = "enqueued"
	EnqueueOutcomeFailed   = "failed"
	EnqueueOutcomeSkipped  = "skipped"
)

// DefaultAutoEnqueue is the setting of a workspace the Human never set: on.
const DefaultAutoEnqueue = true

// AutoEnqueueSetting is a workspace's auto-enqueue choice.
type AutoEnqueueSetting struct {
	WorkspaceID int64 `json:"workspaceId"`
	Enabled     bool  `json:"enabled"`
	// Set is false when the Human never chose and the default applies.
	Set       bool       `json:"set"`
	UpdatedBy string     `json:"updatedBy,omitempty"`
	UpdatedAt *time.Time `json:"updatedAt,omitempty"`
}

// EnqueueAudit is one audit row.
type EnqueueAudit struct {
	ID        int64     `json:"id"`
	TaskID    int64     `json:"taskId"`
	PRNumber  int       `json:"prNumber"`
	HeadSHA   string    `json:"headSha"`
	Outcome   string    `json:"outcome"`
	Reason    string    `json:"reason,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
}

// GetAutoEnqueue returns the workspace's setting, the default when unset.
func (s *Store) GetAutoEnqueue(workspaceID int64) (AutoEnqueueSetting, error) {
	out := AutoEnqueueSetting{WorkspaceID: workspaceID, Enabled: DefaultAutoEnqueue}
	var (
		enabled int
		at      time.Time
	)
	err := s.db.QueryRow(`SELECT enabled, updated_by, updated_at FROM workspace_auto_enqueue WHERE workspace_id = ?`, workspaceID).
		Scan(&enabled, &out.UpdatedBy, &at)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return out, nil
	case err != nil:
		return AutoEnqueueSetting{}, fmt.Errorf("get auto-enqueue %d: %w", workspaceID, err)
	}
	at = at.UTC()
	out.Enabled, out.Set, out.UpdatedAt = enabled != 0, true, &at
	return out, nil
}

// SetAutoEnqueue stores the Human's choice for an existing workspace.
func (s *Store) SetAutoEnqueue(workspaceID int64, enabled bool, actor string) (AutoEnqueueSetting, error) {
	if _, err := s.GetWorkspace(workspaceID); err != nil {
		return AutoEnqueueSetting{}, err
	}
	v := 0
	if enabled {
		v = 1
	}
	if _, err := s.db.Exec(`INSERT INTO workspace_auto_enqueue (workspace_id, enabled, updated_by, updated_at) VALUES (?, ?, ?, ?)
		ON CONFLICT(workspace_id) DO UPDATE SET enabled = excluded.enabled, updated_by = excluded.updated_by, updated_at = excluded.updated_at`,
		workspaceID, v, actor, time.Now().UTC()); err != nil {
		return AutoEnqueueSetting{}, fmt.Errorf("set auto-enqueue %d: %w", workspaceID, err)
	}
	return s.GetAutoEnqueue(workspaceID)
}

// RecordEnqueueAudit adds an audit row. A row equal to one already stored
// (same task, PR, head, outcome and reason) is not added again; added says
// whether this call stored it.
func (s *Store) RecordEnqueueAudit(a EnqueueAudit) (added bool, err error) {
	if a.CreatedAt.IsZero() {
		a.CreatedAt = time.Now()
	}
	res, err := s.db.Exec(`INSERT OR IGNORE INTO merge_enqueue_audit (task_id, pr_number, head_sha, outcome, reason, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
		a.TaskID, a.PRNumber, a.HeadSHA, a.Outcome, a.Reason, a.CreatedAt.UTC())
	if err != nil {
		return false, fmt.Errorf("record enqueue audit: %w", err)
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// EnqueueAttempted reports whether the daemon already tried to enqueue this
// head of this pull request (it enqueued it or the forge refused). A head is
// tried once; a refused head stays in the Inbox for the Human.
func (s *Store) EnqueueAttempted(taskID int64, prNumber int, headSHA string) (bool, error) {
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM merge_enqueue_audit WHERE task_id = ? AND pr_number = ? AND head_sha = ? AND outcome IN (?, ?)`,
		taskID, prNumber, headSHA, EnqueueOutcomeEnqueued, EnqueueOutcomeFailed).Scan(&n); err != nil {
		return false, fmt.Errorf("enqueue attempted: %w", err)
	}
	return n > 0, nil
}

// ListEnqueueAudit returns a task's newest audit rows first (all tasks when
// taskID is 0), at most limit.
func (s *Store) ListEnqueueAudit(taskID int64, limit int) ([]EnqueueAudit, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	q := `SELECT id, task_id, pr_number, head_sha, outcome, reason, created_at FROM merge_enqueue_audit`
	args := []any{}
	if taskID != 0 {
		q += ` WHERE task_id = ?`
		args = append(args, taskID)
	}
	q += ` ORDER BY created_at DESC, id DESC LIMIT ?`
	args = append(args, limit)
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, fmt.Errorf("list enqueue audit: %w", err)
	}
	defer rows.Close()
	out := []EnqueueAudit{}
	for rows.Next() {
		var a EnqueueAudit
		if err := rows.Scan(&a.ID, &a.TaskID, &a.PRNumber, &a.HeadSHA, &a.Outcome, &a.Reason, &a.CreatedAt); err != nil {
			return nil, err
		}
		a.CreatedAt = a.CreatedAt.UTC()
		out = append(out, a)
	}
	return out, rows.Err()
}
