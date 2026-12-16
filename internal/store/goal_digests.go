package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/spacingmind/smind/internal/goal"
)

// Daily goal digests and immediate goal alerts (#1582).

// GoalDigest is one stored daily digest.
type GoalDigest struct {
	ID          int64       `json:"id"`
	WorkspaceID int64       `json:"workspaceId"`
	Day         string      `json:"day"`
	Body        goal.Digest `json:"body"`
	CreatedAt   time.Time   `json:"createdAt"`
}

const goalDigestColumns = `id, workspace_id, day, body, created_at`

func scanGoalDigest(r rowScanner) (GoalDigest, error) {
	var (
		d    GoalDigest
		body string
	)
	if err := r.Scan(&d.ID, &d.WorkspaceID, &d.Day, &body, &d.CreatedAt); err != nil {
		return GoalDigest{}, err
	}
	if err := json.Unmarshal([]byte(body), &d.Body); err != nil {
		return GoalDigest{}, fmt.Errorf("goal digest %d: %w", d.ID, err)
	}
	return d, nil
}

// SaveGoalDigest stores the digest of workspaceID for day. saved is false
// when that workspace already has a digest for that day.
func (s *Store) SaveGoalDigest(workspaceID int64, day string, body goal.Digest, at time.Time) (d GoalDigest, saved bool, err error) {
	raw, err := json.Marshal(body)
	if err != nil {
		return GoalDigest{}, false, err
	}
	res, err := s.db.Exec(`INSERT INTO goal_digests (workspace_id, day, body, created_at) VALUES (?, ?, ?, ?)
		ON CONFLICT (workspace_id, day) DO NOTHING`, workspaceID, day, string(raw), at.UTC())
	if err != nil {
		return GoalDigest{}, false, fmt.Errorf("save goal digest: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return GoalDigest{}, false, nil
	}
	id, err := res.LastInsertId()
	if err != nil {
		return GoalDigest{}, false, err
	}
	d, err = scanGoalDigest(s.db.QueryRow(`SELECT `+goalDigestColumns+` FROM goal_digests WHERE id = ?`, id))
	return d, err == nil, err
}

// LastGoalDigest returns the newest digest of workspaceID; ok is false when
// it has none.
func (s *Store) LastGoalDigest(workspaceID int64) (d GoalDigest, ok bool, err error) {
	d, err = scanGoalDigest(s.db.QueryRow(`SELECT `+goalDigestColumns+` FROM goal_digests WHERE workspace_id = ? ORDER BY id DESC LIMIT 1`, workspaceID))
	if errors.Is(err, sql.ErrNoRows) {
		return GoalDigest{}, false, nil
	}
	return d, err == nil, err
}

// ListGoalDigestsSince lists the digests written at or after since, oldest
// first.
func (s *Store) ListGoalDigestsSince(since time.Time) ([]GoalDigest, error) {
	rows, err := s.db.Query(`SELECT `+goalDigestColumns+` FROM goal_digests WHERE created_at >= ? ORDER BY id`, since.UTC())
	if err != nil {
		return nil, fmt.Errorf("list goal digests: %w", err)
	}
	defer rows.Close()
	var out []GoalDigest
	for rows.Next() {
		d, err := scanGoalDigest(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// NoteGoalAlert records that goalID raised an alert of kind on day. first is
// true only the first time for that goal, kind and day.
func (s *Store) NoteGoalAlert(goalID int64, kind, day string) (first bool, err error) {
	res, err := s.db.Exec(`INSERT INTO goal_alerts (goal_id, kind, day) VALUES (?, ?, ?) ON CONFLICT (goal_id, kind, day) DO NOTHING`, goalID, kind, day)
	if err != nil {
		return false, fmt.Errorf("note goal alert: %w", err)
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}
