package store

import (
	"database/sql"
	"fmt"
	"time"
)

// RunHealthRow is the raw facts of one running run for the run-health view
// (#1351): no verdict logic lives here.
type RunHealthRow struct {
	RunID     string
	TaskID    int64
	TaskTitle string
	ProfileID int64 // 0 = none
	StartedAt time.Time
	// LastEventAt is the time of the run's newest event, else StartedAt.
	LastEventAt time.Time
	// TaskSize is the task's complexity points; nil = unscored.
	TaskSize *int64
	// Validator is true when a validations row names this run as its validator.
	Validator bool
	// RetryCandidates are the event_data of the run's events that look like a
	// provider rate-limit retry report (a cheap SQL prefilter; the caller
	// confirms each with the real parser).
	RetryCandidates []string
}

// ListRunHealth reads the facts of every run whose stored status is
// 'running'. Read-only: it writes nothing and calls no provider.
func (s *Store) ListRunHealth() ([]RunHealthRow, error) {
	rows, err := s.db.Query(
		`SELECT r.id, r.task_id, COALESCE(t.title, ''), COALESCE(r.profile_id, 0), r.started_at, t.size,
		        EXISTS (SELECT 1 FROM validations v WHERE v.run_id = r.id)
		 FROM runs r LEFT JOIN tasks t ON t.id = r.task_id
		 WHERE r.status = 'running' ORDER BY r.started_at, r.id`)
	if err != nil {
		return nil, fmt.Errorf("list run health: %w", err)
	}
	var out []RunHealthRow
	for rows.Next() {
		var (
			r    RunHealthRow
			size sql.NullInt64
		)
		if err := rows.Scan(&r.RunID, &r.TaskID, &r.TaskTitle, &r.ProfileID, &r.StartedAt, &size, &r.Validator); err != nil {
			_ = rows.Close()
			return nil, fmt.Errorf("list run health: scan: %w", err)
		}
		if size.Valid {
			v := size.Int64
			r.TaskSize = &v
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, fmt.Errorf("list run health: %w", err)
	}
	if err := rows.Close(); err != nil {
		return nil, fmt.Errorf("list run health: %w", err)
	}
	for i := range out {
		r := &out[i]
		r.LastEventAt = r.StartedAt
		var last sql.NullTime
		err := s.db.QueryRow(`SELECT created_at FROM run_events WHERE run_id = ? ORDER BY seq DESC LIMIT 1`, r.RunID).Scan(&last)
		if err != nil && err != sql.ErrNoRows {
			return nil, fmt.Errorf("list run health: last event of %s: %w", r.RunID, err)
		}
		if last.Valid && last.Time.After(r.LastEventAt) {
			r.LastEventAt = last.Time
		}
		cand, err := s.db.Query(
			`SELECT event_data FROM run_events
			 WHERE run_id = ? AND event_data LIKE '%retryAfterMs%'
			   AND (event_data LIKE '%rate-limit%' OR event_data LIKE '%rate_limit%')
			 ORDER BY seq`, r.RunID)
		if err != nil {
			return nil, fmt.Errorf("list run health: retry events of %s: %w", r.RunID, err)
		}
		for cand.Next() {
			var data string
			if err := cand.Scan(&data); err != nil {
				_ = cand.Close()
				return nil, fmt.Errorf("list run health: scan retry event: %w", err)
			}
			r.RetryCandidates = append(r.RetryCandidates, data)
		}
		if err := cand.Err(); err != nil {
			_ = cand.Close()
			return nil, fmt.Errorf("list run health: retry events of %s: %w", r.RunID, err)
		}
		_ = cand.Close()
	}
	return out, nil
}
