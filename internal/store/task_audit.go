package store

import (
	"database/sql"
	"fmt"
	"time"
)

// TaskAuditRow is one append-only audit entry recorded on a task (e.g.
// profile_auto_pick from #1430).
type TaskAuditRow struct {
	ID          int64     `json:"id"`
	TaskID      int64     `json:"taskId"`
	Kind        string    `json:"kind"`
	ProfileID   *int64    `json:"profileId,omitempty"`
	ProfileName string    `json:"profileName,omitempty"`
	Reason      string    `json:"reason,omitempty"`
	CreatedAt   time.Time `json:"createdAt"`
}

// AppendTaskAudit writes one immutable audit row for row.TaskID.
func (s *Store) AppendTaskAudit(row TaskAuditRow) (int64, error) {
	if row.TaskID <= 0 {
		return 0, fmt.Errorf("append task audit: taskId must be > 0")
	}
	if row.Kind == "" {
		return 0, fmt.Errorf("append task audit: kind is required")
	}
	at := row.CreatedAt
	if at.IsZero() {
		at = time.Now().UTC()
	} else {
		at = at.UTC()
	}
	var pid any
	if row.ProfileID != nil && *row.ProfileID != 0 {
		pid = *row.ProfileID
	}
	res, err := s.db.Exec(
		`INSERT INTO task_audit (task_id, kind, profile_id, profile_name, reason, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
		row.TaskID, row.Kind, pid, row.ProfileName, row.Reason, at,
	)
	if err != nil {
		return 0, fmt.Errorf("append task audit: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("append task audit: last id: %w", err)
	}
	return id, nil
}

// ListTaskAudit returns the audit rows for taskID, oldest first.
func (s *Store) ListTaskAudit(taskID int64) ([]TaskAuditRow, error) {
	rows, err := s.db.Query(
		`SELECT id, task_id, kind, profile_id, profile_name, reason, created_at FROM task_audit WHERE task_id = ? ORDER BY id`,
		taskID,
	)
	if err != nil {
		return nil, fmt.Errorf("list task audit: %w", err)
	}
	defer rows.Close()
	var out []TaskAuditRow
	for rows.Next() {
		var r TaskAuditRow
		var pid sql.NullInt64
		if err := rows.Scan(&r.ID, &r.TaskID, &r.Kind, &pid, &r.ProfileName, &r.Reason, &r.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan task audit: %w", err)
		}
		if pid.Valid {
			v := pid.Int64
			r.ProfileID = &v
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
