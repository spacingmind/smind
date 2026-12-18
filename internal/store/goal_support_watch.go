package store

import (
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// Support watch (#1585): when the goal runner last looked for new GitHub
// issues and Discussions for a goal's Support seat.

// GoalSupportSeenAt returns when the Support watch last moved on for goalID;
// ok is false when it never looked.
func (s *Store) GoalSupportSeenAt(goalID int64) (time.Time, bool, error) {
	var at time.Time
	err := s.db.QueryRow(`SELECT seen_at FROM goal_support_watch WHERE goal_id = ?`, goalID).Scan(&at)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, false, nil
	}
	if err != nil {
		return time.Time{}, false, fmt.Errorf("goal %d support watch: %w", goalID, err)
	}
	return at.UTC(), true, nil
}

// SetGoalSupportSeenAt moves the Support watch of goalID to at.
func (s *Store) SetGoalSupportSeenAt(goalID int64, at time.Time) error {
	if _, err := s.db.Exec(`INSERT INTO goal_support_watch (goal_id, seen_at) VALUES (?, ?)
		ON CONFLICT(goal_id) DO UPDATE SET seen_at = excluded.seen_at`, goalID, at.UTC()); err != nil {
		return fmt.Errorf("goal %d support watch: %w", goalID, err)
	}
	return nil
}
