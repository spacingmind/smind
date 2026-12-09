package store

import (
	"database/sql"
	"fmt"
	"time"
)

// Builder gate states (HandoffGate.State, #1431).
const (
	GatePass         = "PASS"
	GateFail         = "FAIL"
	GateInconclusive = "INCONCLUSIVE"
)

// HandoffGate is the stored result of the builder gate (#1431): the
// workspace verify command run once at one candidate SHA of one task. It is
// the cache key (TaskID, SHA) for a repeated handoff.submit and the evidence
// a validator prompt cites.
type HandoffGate struct {
	TaskID     int64
	SHA        string
	Command    string
	State      string // PASS | FAIL | INCONCLUSIVE
	ExitCode   int
	DurationMs int64
	OutputTail string
	CreatedAt  time.Time
}

// GetHandoffGate returns the stored gate result for (taskID, sha); ok is
// false when none was stored.
func (s *Store) GetHandoffGate(taskID int64, sha string) (HandoffGate, bool, error) {
	var g HandoffGate
	err := s.db.QueryRow(
		`SELECT task_id, sha, command, state, exit_code, duration_ms, output_tail, created_at
		 FROM handoff_gates WHERE task_id = ? AND sha = ?`, taskID, sha,
	).Scan(&g.TaskID, &g.SHA, &g.Command, &g.State, &g.ExitCode, &g.DurationMs, &g.OutputTail, &g.CreatedAt)
	if err == sql.ErrNoRows {
		return HandoffGate{}, false, nil
	}
	if err != nil {
		return HandoffGate{}, false, fmt.Errorf("read handoff gate %d/%s: %w", taskID, sha, err)
	}
	return g, true, nil
}

// PutHandoffGate stores g; a second put for the same (task, sha) replaces it.
func (s *Store) PutHandoffGate(g HandoffGate) error {
	if g.CreatedAt.IsZero() {
		g.CreatedAt = time.Now().UTC()
	}
	_, err := s.db.Exec(
		`INSERT OR REPLACE INTO handoff_gates (task_id, sha, command, state, exit_code, duration_ms, output_tail, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		g.TaskID, g.SHA, g.Command, g.State, g.ExitCode, g.DurationMs, g.OutputTail, g.CreatedAt,
	)
	if err != nil {
		return fmt.Errorf("store handoff gate %d/%s: %w", g.TaskID, g.SHA, err)
	}
	return nil
}
