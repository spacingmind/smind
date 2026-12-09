package store

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// LineStop is the active workspace line stop (issue #1432). One row per
// workspace: presence means the line is stopped.
type LineStop struct {
	WorkspaceID int64
	PulledBy    string
	Reason      string
	PulledAt    time.Time
}

// ErrLineStopRateLimited means the actor already pulled this workspace line
// within the rate-limit window.
var ErrLineStopRateLimited = errors.New("line stop: rate limited")

// LineStopPullWindow is the minimum time between pulls by the same actor.
const LineStopPullWindow = time.Hour

func (s *Store) GetLineStop(workspaceID int64) (LineStop, bool, error) {
	var ls LineStop
	var pulledAt string
	err := s.db.QueryRow(
		`SELECT workspace_id, pulled_by, reason, pulled_at FROM workspace_line_stops WHERE workspace_id = ?`,
		workspaceID,
	).Scan(&ls.WorkspaceID, &ls.PulledBy, &ls.Reason, &pulledAt)
	if errors.Is(err, sql.ErrNoRows) {
		return LineStop{}, false, nil
	}
	if err != nil {
		return LineStop{}, false, fmt.Errorf("store: get line stop workspace %d: %w", workspaceID, err)
	}
	t, err := time.Parse(time.RFC3339Nano, pulledAt)
	if err != nil {
		t, err = time.Parse("2006-01-02 15:04:05.999999999-07:00", pulledAt)
	}
	if err != nil {
		t, _ = time.Parse(time.RFC3339, pulledAt)
	}
	ls.PulledAt = t
	return ls, true, nil
}

// PullLineStop records a line stop for workspaceID. It enforces one pull per
// actor per LineStopPullWindow. If the workspace is already stopped it returns
// the existing stop with created=false and no error. When the stop is newly
// created it returns created=true.
func (s *Store) PullLineStop(workspaceID int64, actor, reason string, now time.Time) (LineStop, bool, error) {
	actor = strings.TrimSpace(actor)
	reason = strings.TrimSpace(reason)
	if actor == "" {
		return LineStop{}, false, fmt.Errorf("store: pull line stop: actor is required")
	}
	if reason == "" {
		return LineStop{}, false, fmt.Errorf("store: pull line stop: reason is required")
	}
	now = now.UTC()
	tx, err := s.db.Begin()
	if err != nil {
		return LineStop{}, false, fmt.Errorf("store: pull line stop: begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var lastPulled string
	err = tx.QueryRow(`SELECT pulled_at FROM workspace_line_stop_pulls WHERE workspace_id = ? AND actor = ?`, workspaceID, actor).Scan(&lastPulled)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		// no prior pull
	case err != nil:
		return LineStop{}, false, fmt.Errorf("store: pull line stop: rate limit: %w", err)
	default:
		last, perr := parseStoreTime(lastPulled)
		if perr == nil {
			cutoff := now.Add(-LineStopPullWindow)
			if !last.Before(cutoff) {
				return LineStop{}, false, fmt.Errorf("%w: actor %q may pull again after %s", ErrLineStopRateLimited, actor, last.Add(LineStopPullWindow).Format(time.RFC3339))
			}
		}
	}

	var existingBy, existingReason, existingAt string
	err = tx.QueryRow(`SELECT pulled_by, reason, pulled_at FROM workspace_line_stops WHERE workspace_id = ?`, workspaceID).Scan(&existingBy, &existingReason, &existingAt)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		// create
	case err != nil:
		return LineStop{}, false, fmt.Errorf("store: pull line stop: read: %w", err)
	default:
		// Already stopped; record this pull attempt time for rate limiting, keep existing stop.
		if _, err := tx.Exec(`INSERT INTO workspace_line_stop_pulls(workspace_id, actor, pulled_at) VALUES(?, ?, ?)
			ON CONFLICT(workspace_id, actor) DO UPDATE SET pulled_at = excluded.pulled_at`, workspaceID, actor, now.Format(time.RFC3339Nano)); err != nil {
			return LineStop{}, false, fmt.Errorf("store: pull line stop: record pull: %w", err)
		}
		if err := tx.Commit(); err != nil {
			return LineStop{}, false, fmt.Errorf("store: pull line stop: commit: %w", err)
		}
		t, _ := parseStoreTime(existingAt)
		return LineStop{WorkspaceID: workspaceID, PulledBy: existingBy, Reason: existingReason, PulledAt: t}, false, nil
	}

	if _, err := tx.Exec(`INSERT INTO workspace_line_stops(workspace_id, pulled_by, reason, pulled_at) VALUES(?, ?, ?, ?)`,
		workspaceID, actor, reason, now.Format(time.RFC3339Nano)); err != nil {
		return LineStop{}, false, fmt.Errorf("store: pull line stop: insert: %w", err)
	}
	if _, err := tx.Exec(`INSERT INTO workspace_line_stop_pulls(workspace_id, actor, pulled_at) VALUES(?, ?, ?)
		ON CONFLICT(workspace_id, actor) DO UPDATE SET pulled_at = excluded.pulled_at`, workspaceID, actor, now.Format(time.RFC3339Nano)); err != nil {
		return LineStop{}, false, fmt.Errorf("store: pull line stop: record pull: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return LineStop{}, false, fmt.Errorf("store: pull line stop: commit: %w", err)
	}
	return LineStop{WorkspaceID: workspaceID, PulledBy: actor, Reason: reason, PulledAt: now}, true, nil
}

// ReleaseLineStop clears the active line stop for workspaceID. It is
// idempotent.
func (s *Store) ReleaseLineStop(workspaceID int64) error {
	if _, err := s.db.Exec(`DELETE FROM workspace_line_stops WHERE workspace_id = ?`, workspaceID); err != nil {
		return fmt.Errorf("store: release line stop workspace %d: %w", workspaceID, err)
	}
	return nil
}

// ListLineStops returns all active line stops.
func (s *Store) ListLineStops() ([]LineStop, error) {
	rows, err := s.db.Query(`SELECT workspace_id, pulled_by, reason, pulled_at FROM workspace_line_stops ORDER BY workspace_id`)
	if err != nil {
		return nil, fmt.Errorf("store: list line stops: %w", err)
	}
	defer rows.Close()
	var out []LineStop
	for rows.Next() {
		var ls LineStop
		var pulledAt string
		if err := rows.Scan(&ls.WorkspaceID, &ls.PulledBy, &ls.Reason, &pulledAt); err != nil {
			return nil, fmt.Errorf("store: list line stops: scan: %w", err)
		}
		t, _ := parseStoreTime(pulledAt)
		ls.PulledAt = t
		out = append(out, ls)
	}
	return out, rows.Err()
}

func parseStoreTime(s string) (time.Time, error) {
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02 15:04:05.999999999-07:00", "2006-01-02 15:04:05"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("store: parse time %q", s)
}
