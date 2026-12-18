package store

import (
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// Reverts of a goal's merged work (#1587), for the autonomy evidence. A goal's
// merged pull requests are those of its linked tasks' PR watches that saw a
// merge; the goal runner looks for GitHub revert pull requests of them and
// records each one it finds here.

// PRWatchEventMerged is the PR watch event of a merge (prwatch.EvMerged).
const PRWatchEventMerged = "merged"

// GoalMergedPR is one merged pull request of a goal's linked task.
type GoalMergedPR struct {
	WorkspaceID int64
	Repo        string
	Number      int
}

// GoalMergedPRs lists the merged pull requests of goalID's linked tasks, one
// row per repository and number, oldest watch first.
func (s *Store) GoalMergedPRs(goalID int64) ([]GoalMergedPR, error) {
	rows, err := s.db.Query(`SELECT MIN(w.workspace_id), w.repo, w.pr_number FROM pr_watches w
		JOIN goal_task_links l ON l.task_id = w.task_id
		WHERE l.goal_id = ? AND EXISTS (SELECT 1 FROM pr_watch_events e WHERE e.watch_id = w.id AND e.event = ?)
		GROUP BY w.repo, w.pr_number
		ORDER BY MIN(w.id)`, goalID, PRWatchEventMerged)
	if err != nil {
		return nil, fmt.Errorf("goal %d merged prs: %w", goalID, err)
	}
	defer rows.Close()
	var out []GoalMergedPR
	for rows.Next() {
		var p GoalMergedPR
		if err := rows.Scan(&p.WorkspaceID, &p.Repo, &p.Number); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// GoalRevertedPRs returns the goal's merged pull requests already found
// reverted, keyed "repo#number".
func (s *Store) GoalRevertedPRs(goalID int64) (map[string]bool, error) {
	rows, err := s.db.Query(`SELECT repo, pr_number FROM goal_pr_reverts WHERE goal_id = ?`, goalID)
	if err != nil {
		return nil, fmt.Errorf("goal %d reverts: %w", goalID, err)
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var (
			repo string
			n    int
		)
		if err := rows.Scan(&repo, &n); err != nil {
			return nil, err
		}
		out[GoalPRKey(repo, n)] = true
	}
	return out, rows.Err()
}

// GoalPRKey is the key GoalRevertedPRs uses for one pull request.
func GoalPRKey(repo string, number int) string {
	return fmt.Sprintf("%s#%d", repo, number)
}

// RecordGoalRevert records that pull request repo#number of goalID was
// reverted by pull request revertedBy. A second record of the same pull
// request changes nothing.
func (s *Store) RecordGoalRevert(goalID int64, repo string, number, revertedBy int, at time.Time) error {
	if _, err := s.db.Exec(`INSERT OR IGNORE INTO goal_pr_reverts (goal_id, repo, pr_number, reverted_by, found_at)
		VALUES (?, ?, ?, ?, ?)`, goalID, repo, number, revertedBy, at.UTC()); err != nil {
		return fmt.Errorf("goal %d revert: %w", goalID, err)
	}
	return nil
}

// GoalRevertsCheckedAt returns the goal's newest complete look for reverts;
// ok is false when there was none, so reverts are not measured.
func (s *Store) GoalRevertsCheckedAt(goalID int64) (time.Time, bool, error) {
	var at time.Time
	err := s.db.QueryRow(`SELECT checked_at FROM goal_revert_watch WHERE goal_id = ?`, goalID).Scan(&at)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, false, nil
	}
	if err != nil {
		return time.Time{}, false, fmt.Errorf("goal %d revert watch: %w", goalID, err)
	}
	return at.UTC(), true, nil
}

// SetGoalRevertsCheckedAt records a complete look for the goal's reverts.
func (s *Store) SetGoalRevertsCheckedAt(goalID int64, at time.Time) error {
	if _, err := s.db.Exec(`INSERT INTO goal_revert_watch (goal_id, checked_at) VALUES (?, ?)
		ON CONFLICT(goal_id) DO UPDATE SET checked_at = excluded.checked_at`, goalID, at.UTC()); err != nil {
		return fmt.Errorf("goal %d revert watch: %w", goalID, err)
	}
	return nil
}
