package store

import (
	"database/sql"
	"fmt"
	"time"

	"github.com/spacingmind/smind/internal/events"
)

const autoResumeConsumerName = "auto_resume"

// ConsumeAutoResumeCandidates returns the distinct run IDs that recorded a
// run.status transition in the event journal since the last call, and advances
// the durable auto_resume consumer cursor to the current journal head (#1207).
// This gives startup auto-resume the exact set of runs interrupted by shutdown
// or crash reconciliation without guessing from historical rows.
func (s *Store) ConsumeAutoResumeCandidates() ([]string, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return nil, fmt.Errorf("consume auto-resume candidates: begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var cursor int64
	err = tx.QueryRow(`SELECT cursor FROM event_consumers WHERE name = ?`, autoResumeConsumerName).Scan(&cursor)
	if err != nil && err != sql.ErrNoRows {
		return nil, fmt.Errorf("consume auto-resume candidates: read cursor: %w", err)
	}

	var maxSeq int64
	if err := tx.QueryRow(`SELECT COALESCE(MAX(seq), 0) FROM events`).Scan(&maxSeq); err != nil {
		return nil, fmt.Errorf("consume auto-resume candidates: max seq: %w", err)
	}

	rows, err := tx.Query(
		`SELECT DISTINCT run_id FROM events
		 WHERE seq > ? AND seq <= ? AND kind = ? AND run_id != ''
		 ORDER BY seq ASC`,
		cursor, maxSeq, events.KindRunStatus,
	)
	if err != nil {
		return nil, fmt.Errorf("consume auto-resume candidates: query: %w", err)
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			_ = rows.Close()
			return nil, fmt.Errorf("consume auto-resume candidates: scan: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, fmt.Errorf("consume auto-resume candidates: %w", err)
	}
	_ = rows.Close()

	if _, err := tx.Exec(
		`INSERT INTO event_consumers (name, cursor, updated_at) VALUES (?, ?, ?)
		 ON CONFLICT(name) DO UPDATE SET cursor = excluded.cursor, updated_at = excluded.updated_at`,
		autoResumeConsumerName, maxSeq, time.Now().UTC(),
	); err != nil {
		return nil, fmt.Errorf("consume auto-resume candidates: advance cursor: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("consume auto-resume candidates: commit: %w", err)
	}
	return ids, nil
}

// IsValidatorTask reports whether taskID is the validator task of any stored
// validation (#1207). Validator runs lose their in-memory verdict token across
// restarts and are reconciled to blocked/interrupted (#1204), never resumed.
func (s *Store) IsValidatorTask(taskID int64) (bool, error) {
	var one int
	err := s.db.QueryRow(`SELECT 1 FROM validations WHERE validator_task_id = ? LIMIT 1`, taskID).Scan(&one)
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("check validator task %d: %w", taskID, err)
	}
	return true, nil
}

// HasValidationVerdict reports whether a validation bound to runID or taskID
// already has a recorded verdict (#1207).
func (s *Store) HasValidationVerdict(runID string, taskID int64) (bool, error) {
	var one int
	err := s.db.QueryRow(
		`SELECT 1 FROM validations
		 WHERE (validator_run_id = ? OR validator_task_id = ?) AND verdict_json != ''
		 LIMIT 1`,
		runID, taskID,
	).Scan(&one)
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("check validation verdict for run %s: %w", runID, err)
	}
	return true, nil
}
