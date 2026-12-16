package store

import (
	"database/sql"
	"fmt"
	"time"

	"github.com/spacingmind/smind/internal/goal"
)

// Goal criteria results (#1576). The criteria runner stores every run of a
// goal's criteria script with RecordCriteriaResult, which also moves the
// goal: a pass marks an active goal met, and a failure of a met goal raises
// one regressed decision in the Inbox.

// Criteria run triggers.
const (
	CriteriaTriggerSchedule = "schedule"
	CriteriaTriggerHuman    = "human"
)

// CriteriaResult is one run of a goal's criteria.
type CriteriaResult struct {
	ID         int64     `json:"id"`
	GoalID     int64     `json:"goalId"`
	Trigger    string    `json:"trigger"`
	Script     string    `json:"script"`
	State      string    `json:"state"`
	Value      *float64  `json:"value,omitempty"`
	ExitCode   int       `json:"exit"`
	DurationMs int64     `json:"durationMs"`
	OutputTail string    `json:"outputTail"`
	RanAt      time.Time `json:"ranAt"`
}

// CriteriaOutcome is what recording a result did.
type CriteriaOutcome struct {
	Result CriteriaResult `json:"result"`
	Goal   goal.Goal      `json:"goal"`
	// Met is true when this result marked the goal met.
	Met bool `json:"met"`
	// Regressed is the regressed decision this result raised, if any.
	Regressed *GoalDecision `json:"regressed,omitempty"`
}

const criteriaResultColumns = `id, goal_id, run_trigger, script, state, value, exit_code, duration_ms, output_tail, ran_at`

func scanCriteriaResult(r rowScanner) (CriteriaResult, error) {
	var (
		c     CriteriaResult
		value sql.NullFloat64
	)
	if err := r.Scan(&c.ID, &c.GoalID, &c.Trigger, &c.Script, &c.State, &value, &c.ExitCode, &c.DurationMs, &c.OutputTail, &c.RanAt); err != nil {
		return CriteriaResult{}, err
	}
	if value.Valid {
		v := value.Float64
		c.Value = &v
	}
	c.RanAt = c.RanAt.UTC()
	return c, nil
}

// RecordCriteriaResult stores r and applies it to the goal in one
// transaction:
//   - a pass marks an active goal met;
//   - a failure of a met goal raises a regressed decision, unless one is
//     still open (one Inbox item per regression).
//
// Inconclusive results, and results for goals in any other state, are only
// stored.
func (s *Store) RecordCriteriaResult(r CriteriaResult) (CriteriaOutcome, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return CriteriaOutcome{}, err
	}
	defer tx.Rollback()
	g, err := getGoal(tx, r.GoalID)
	if err != nil {
		return CriteriaOutcome{}, err
	}
	if r.RanAt.IsZero() {
		r.RanAt = time.Now().UTC()
	}
	res, err := tx.Exec(`INSERT INTO goal_criteria_results (goal_id, run_trigger, script, state, value, exit_code, duration_ms, output_tail, ran_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		r.GoalID, r.Trigger, r.Script, r.State, goalNullFloat(r.Value), r.ExitCode, r.DurationMs, r.OutputTail, r.RanAt.UTC())
	if err != nil {
		return CriteriaOutcome{}, fmt.Errorf("record criteria result: %w", err)
	}
	if r.ID, err = res.LastInsertId(); err != nil {
		return CriteriaOutcome{}, err
	}
	out := CriteriaOutcome{Result: r, Goal: g}
	switch {
	case r.State == goal.CriteriaPass && g.State == goal.StateActive:
		if out.Goal, _, err = setGoalStateTx(tx, g.ID, goal.StateMet); err != nil {
			return CriteriaOutcome{}, err
		}
		out.Met = true
	case r.State == goal.CriteriaFail && g.State == goal.StateMet:
		var open int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM goal_decisions WHERE goal_id = ? AND kind = ? AND state = ?`,
			g.ID, string(goal.DecisionRegressed), goal.DecisionOpen).Scan(&open); err != nil {
			return CriteriaOutcome{}, err
		}
		if open == 0 {
			q := regressedQuestion(g.Title, r)
			ins, err := tx.Exec(`INSERT INTO goal_decisions (goal_id, kind, question, raised_by, state, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
				g.ID, string(goal.DecisionRegressed), q, "daemon", goal.DecisionOpen, time.Now().UTC())
			if err != nil {
				return CriteriaOutcome{}, fmt.Errorf("raise regressed decision: %w", err)
			}
			id, err := ins.LastInsertId()
			if err != nil {
				return CriteriaOutcome{}, err
			}
			d, err := getGoalDecision(tx, id)
			if err != nil {
				return CriteriaOutcome{}, err
			}
			out.Regressed = &d
		}
	}
	return out, tx.Commit()
}

// regressedQuestion is the regressed decision's question, within the
// question limit.
func regressedQuestion(title string, r CriteriaResult) string {
	what := fmt.Sprintf("its criteria %s failed (exit %d)", r.Script, r.ExitCode)
	if r.Value != nil {
		what = fmt.Sprintf("its criteria %s failed (exit %d, value %g)", r.Script, r.ExitCode, *r.Value)
	}
	q := fmt.Sprintf("Goal %q was met, but %s. Reopen the goal?", title, what)
	if len(q) > goal.QuestionMaxBytes {
		q = fmt.Sprintf("A met goal's criteria failed (exit %d). Reopen the goal?", r.ExitCode)
	}
	return q
}

// reopenMetGoalTx makes a met goal active again: the answer to a regressed
// decision, and the only way out of met.
func reopenMetGoalTx(tx *sql.Tx, id int64) (goal.Goal, error) {
	res, err := tx.Exec(`UPDATE goals SET state = ?, updated_at = ? WHERE id = ? AND state = ?`,
		string(goal.StateActive), time.Now().UTC(), id, string(goal.StateMet))
	if err != nil {
		return goal.Goal{}, fmt.Errorf("reopen goal: %w", err)
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return goal.Goal{}, fmt.Errorf("%w: goal %d is not met", goal.ErrInvalid, id)
	}
	return getGoal(tx, id)
}

// ListCriteriaResults lists goalID's newest criteria results first, at most
// limit (1 to 200; 0 means 20).
func (s *Store) ListCriteriaResults(goalID int64, limit int) ([]CriteriaResult, error) {
	if limit <= 0 {
		limit = 20
	}
	if limit > 200 {
		limit = 200
	}
	rows, err := s.db.Query(`SELECT `+criteriaResultColumns+` FROM goal_criteria_results WHERE goal_id = ? ORDER BY id DESC LIMIT ?`, goalID, limit)
	if err != nil {
		return nil, fmt.Errorf("list criteria results: %w", err)
	}
	defer rows.Close()
	out := []CriteriaResult{}
	for rows.Next() {
		c, err := scanCriteriaResult(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// ListCriteriaGoals lists the goals the schedule measures: active or met,
// with a script criterion.
func (s *Store) ListCriteriaGoals() ([]goal.Goal, error) {
	rows, err := s.db.Query(`SELECT `+goalColumns+` FROM goals WHERE state IN (?, ?) AND criteria LIKE 'script:%' ORDER BY id`,
		string(goal.StateActive), string(goal.StateMet))
	if err != nil {
		return nil, fmt.Errorf("list criteria goals: %w", err)
	}
	defer rows.Close()
	var out []goal.Goal
	for rows.Next() {
		g, err := scanGoal(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}
