package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/spacingmind/smind/internal/goal"
)

// Goal runner passes (#1580): one row per recorded pass of the daemon's goal
// runner, with the goal's Mark at that pass so the next pass can tell
// progress.

// GoalPass is one recorded pass.
type GoalPass struct {
	ID      int64            `json:"id"`
	GoalID  int64            `json:"goalId"`
	Trigger goal.PassTrigger `json:"trigger"`
	Outcome goal.PassOutcome `json:"outcome"`
	// Reason says why, in words for the Human ("" for plain progress).
	Reason string `json:"reason,omitempty"`
	// Next is the work the pass woke ("" when none).
	Next string    `json:"next,omitempty"`
	Mark goal.Mark `json:"mark"`
	At   time.Time `json:"at"`
}

const goalPassColumns = `id, goal_id, pass_trigger, outcome, reason, next, mark, passed_at`

func scanGoalPass(r rowScanner) (GoalPass, error) {
	var (
		p                GoalPass
		trigger, outcome string
		mark             string
	)
	if err := r.Scan(&p.ID, &p.GoalID, &trigger, &outcome, &p.Reason, &p.Next, &mark, &p.At); err != nil {
		return GoalPass{}, err
	}
	p.Trigger, p.Outcome = goal.PassTrigger(trigger), goal.PassOutcome(outcome)
	if err := json.Unmarshal([]byte(mark), &p.Mark); err != nil {
		return GoalPass{}, fmt.Errorf("goal pass %d mark: %w", p.ID, err)
	}
	p.At = p.At.UTC()
	return p, nil
}

// RecordGoalPass stores one pass.
func (s *Store) RecordGoalPass(p GoalPass) (GoalPass, error) {
	mark, err := json.Marshal(p.Mark)
	if err != nil {
		return GoalPass{}, err
	}
	if p.At.IsZero() {
		p.At = time.Now()
	}
	res, err := s.db.Exec(`INSERT INTO goal_passes (goal_id, pass_trigger, outcome, reason, next, mark, passed_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		p.GoalID, string(p.Trigger), string(p.Outcome), p.Reason, p.Next, string(mark), p.At.UTC())
	if err != nil {
		return GoalPass{}, fmt.Errorf("record goal pass: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return GoalPass{}, err
	}
	return scanGoalPass(s.db.QueryRow(`SELECT `+goalPassColumns+` FROM goal_passes WHERE id = ?`, id))
}

// ListGoalPasses lists goalID's newest passes first, at most limit (1 to
// 200; 0 means 20).
func (s *Store) ListGoalPasses(goalID int64, limit int) ([]GoalPass, error) {
	if limit <= 0 {
		limit = 20
	}
	if limit > 200 {
		limit = 200
	}
	rows, err := s.db.Query(`SELECT `+goalPassColumns+` FROM goal_passes WHERE goal_id = ? ORDER BY id DESC LIMIT ?`, goalID, limit)
	if err != nil {
		return nil, fmt.Errorf("list goal passes: %w", err)
	}
	defer rows.Close()
	out := []GoalPass{}
	for rows.Next() {
		p, err := scanGoalPass(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// GoalMark reads where goalID stands now (see goal.Mark).
func (s *Store) GoalMark(goalID int64) (goal.Mark, error) {
	var m goal.Mark
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM goal_plan_items WHERE goal_id = ?`, goalID).Scan(&m.PlanItems); err != nil {
		return goal.Mark{}, fmt.Errorf("goal mark: %w", err)
	}
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM goal_task_links WHERE goal_id = ?`, goalID).Scan(&m.LinkedTasks); err != nil {
		return goal.Mark{}, fmt.Errorf("goal mark: %w", err)
	}
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM goal_runs g JOIN runs r ON r.id = g.run_id WHERE g.goal_id = ? AND r.status = 'done'`, goalID).Scan(&m.RunsDone); err != nil {
		return goal.Mark{}, fmt.Errorf("goal mark: %w", err)
	}
	var value sql.NullFloat64
	err := s.db.QueryRow(`SELECT id, state, value FROM goal_criteria_results WHERE goal_id = ? ORDER BY id DESC LIMIT 1`, goalID).Scan(&m.CriteriaID, &m.CriteriaState, &value)
	switch {
	case errors.Is(err, sql.ErrNoRows):
	case err != nil:
		return goal.Mark{}, fmt.Errorf("goal mark: %w", err)
	case value.Valid:
		v := value.Float64
		m.CriteriaValue = &v
	}
	return m, nil
}

// GoalFailedRuns counts goalID's newest finished runs that failed in a row,
// among runs that finished after since. It reads the goal's 50 newest runs
// and compares times in Go, since finished_at is not stored in one zone.
func (s *Store) GoalFailedRuns(goalID int64, since time.Time) (int, error) {
	rows, err := s.db.Query(`SELECT r.status, r.finished_at FROM goal_runs g JOIN runs r ON r.id = g.run_id
		WHERE g.goal_id = ? AND r.finished_at IS NOT NULL AND r.status IN ('done', 'error')
		ORDER BY g.recorded_at DESC LIMIT 50`, goalID)
	if err != nil {
		return 0, fmt.Errorf("goal failed runs: %w", err)
	}
	defer rows.Close()
	type finished struct {
		failed bool
		at     time.Time
	}
	var runs []finished
	for rows.Next() {
		var (
			status string
			at     time.Time
		)
		if err := rows.Scan(&status, &at); err != nil {
			return 0, err
		}
		if at.After(since) {
			runs = append(runs, finished{failed: status == "error", at: at})
		}
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	sort.SliceStable(runs, func(i, j int) bool { return runs[i].at.After(runs[j].at) })
	n := 0
	for _, r := range runs {
		if !r.failed {
			break
		}
		n++
	}
	return n, nil
}
