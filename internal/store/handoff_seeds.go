package store

import (
	"database/sql"
	"errors"
	"time"
)

// CurrentTaskHandoff is the latest submitted report, including rewrites of an
// existing run's report. Reviews do not change the current note.
func (s *Store) CurrentTaskHandoff(taskID int64) (RunHandoff, error) {
	var runID string
	if err := s.db.QueryRow(`SELECT run_id FROM run_handoffs WHERE task_id = ? ORDER BY submitted_at DESC, rowid DESC LIMIT 1`, taskID).Scan(&runID); err != nil {
		return RunHandoff{}, err
	}
	return s.GetRunHandoff(runID)
}

// HandoffSeedPending excludes opted-out, consumed, and pre-feature chats.
func (s *Store) HandoffSeedPending(chatID int64) (bool, error) {
	var pending bool
	err := s.db.QueryRow(`SELECT no_seed = 0 AND used_at IS NULL FROM chat_handoff_seeds WHERE chat_id = ?`, chatID).Scan(&pending)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return pending, err
}

// ClaimHandoffSeed stores and claims a seed in one conditional update. An empty
// seed also consumes eligibility: a later run never acquires earlier context.
func (s *Store) ClaimHandoffSeed(chatID int64, seed string) (string, bool, error) {
	var claimed string
	err := s.db.QueryRow(`UPDATE chat_handoff_seeds SET seed = ?, used_at = ? WHERE chat_id = ? AND no_seed = 0 AND used_at IS NULL RETURNING seed`, seed, time.Now().UTC(), chatID).Scan(&claimed)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	return claimed, err == nil && claimed != "", err
}
