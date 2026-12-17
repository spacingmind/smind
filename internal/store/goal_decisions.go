package store

import (
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/spacingmind/smind/internal/goal"
)

// Goal decisions (#1579). A producer raises one with RaiseGoalDecision; the
// Human answers it with AnswerGoalDecision, which records the answer and
// applies the option's effect on the goal in the same transaction.

// ErrGoalDecisionNotFound is returned for a decision id that does not exist.
var ErrGoalDecisionNotFound = errors.New("goal decision not found")

// ErrGoalDecisionAnswered is returned when a decision was already answered.
var ErrGoalDecisionAnswered = errors.New("goal decision already answered")

// GoalDecision is one stored decision.
type GoalDecision struct {
	ID         int64             `json:"id"`
	GoalID     int64             `json:"goalId"`
	Kind       goal.DecisionKind `json:"kind"`
	Question   string            `json:"question"`
	BudgetUSD  *float64          `json:"budgetUsd,omitempty"`
	RaisedBy   string            `json:"raisedBy,omitempty"`
	State      string            `json:"state"`
	Answer     string            `json:"answer,omitempty"`
	AnsweredBy string            `json:"answeredBy,omitempty"`
	AnsweredAt *time.Time        `json:"answeredAt,omitempty"`
	CreatedAt  time.Time         `json:"createdAt"`
}

const goalDecisionColumns = `id, goal_id, kind, question, budget_usd, raised_by, state, answer, answered_by, answered_at, created_at`

func scanGoalDecision(r rowScanner) (GoalDecision, error) {
	var (
		d        GoalDecision
		kind     string
		budget   sql.NullFloat64
		answered sql.NullTime
	)
	if err := r.Scan(&d.ID, &d.GoalID, &kind, &d.Question, &budget, &d.RaisedBy, &d.State, &d.Answer, &d.AnsweredBy, &answered, &d.CreatedAt); err != nil {
		return GoalDecision{}, err
	}
	d.Kind = goal.DecisionKind(kind)
	d.CreatedAt = d.CreatedAt.UTC()
	if budget.Valid {
		v := budget.Float64
		d.BudgetUSD = &v
	}
	if answered.Valid {
		t := answered.Time.UTC()
		d.AnsweredAt = &t
	}
	return d, nil
}

func getGoalDecision(q goalQuerier, id int64) (GoalDecision, error) {
	d, err := scanGoalDecision(q.QueryRow(`SELECT `+goalDecisionColumns+` FROM goal_decisions WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return GoalDecision{}, fmt.Errorf("%w: %d", ErrGoalDecisionNotFound, id)
	}
	return d, err
}

// GetGoalDecision reads one decision.
func (s *Store) GetGoalDecision(id int64) (GoalDecision, error) { return getGoalDecision(s.db, id) }

// RaiseGoalDecision stores a new open decision on a goal. A finished goal
// takes no new decisions. raisedBy names the producer (for the record only).
func (s *Store) RaiseGoalDecision(goalID int64, nd goal.NewDecision, raisedBy string) (GoalDecision, error) {
	if err := nd.Validate(); err != nil {
		return GoalDecision{}, err
	}
	if nd.Kind == goal.DecisionRegressed {
		return GoalDecision{}, fmt.Errorf("%w: only the criteria runner raises a regressed decision", goal.ErrInvalid)
	}
	if nd.Kind == goal.DecisionCancelWindow {
		return GoalDecision{}, fmt.Errorf("%w: only a standing rule raises a cancel_window decision", goal.ErrInvalid)
	}
	tx, err := s.db.Begin()
	if err != nil {
		return GoalDecision{}, err
	}
	defer tx.Rollback()
	g, err := getGoal(tx, goalID)
	if err != nil {
		return GoalDecision{}, err
	}
	if g.State.Terminal() {
		return GoalDecision{}, fmt.Errorf("%w: goal %d is %s, which is final", goal.ErrInvalid, goalID, g.State)
	}
	res, err := tx.Exec(`INSERT INTO goal_decisions (goal_id, kind, question, budget_usd, raised_by, state, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		goalID, string(nd.Kind), nd.Question, goalNullFloat(nd.BudgetUSD), raisedBy, goal.DecisionOpen, time.Now().UTC())
	if err != nil {
		return GoalDecision{}, fmt.Errorf("raise goal decision: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return GoalDecision{}, err
	}
	d, err := getGoalDecision(tx, id)
	if err != nil {
		return GoalDecision{}, err
	}
	return d, tx.Commit()
}

// ListOpenGoalDecisions lists the open decisions of goals that are not
// finished, oldest first. A decision on a goal that has since finished is
// moot and left out, except a regressed decision on a met goal (#1576),
// which is about that goal being met.
func (s *Store) ListOpenGoalDecisions() ([]GoalDecision, error) {
	rows, err := s.db.Query(`SELECT `+prefixColumns("d", goalDecisionColumns)+` FROM goal_decisions d JOIN goals g ON g.id = d.goal_id
		WHERE d.state = ? AND (g.state NOT IN (?, ?, ?) OR (d.kind = ? AND g.state = ?)) ORDER BY d.id`,
		goal.DecisionOpen, string(goal.StateMet), string(goal.StateMissed), string(goal.StateStopped),
		string(goal.DecisionRegressed), string(goal.StateMet))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []GoalDecision
	for rows.Next() {
		d, err := scanGoalDecision(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// ListGoalDecisions lists every decision of one goal, newest first.
func (s *Store) ListGoalDecisions(goalID int64) ([]GoalDecision, error) {
	rows, err := s.db.Query(`SELECT `+goalDecisionColumns+` FROM goal_decisions WHERE goal_id = ? ORDER BY id DESC`, goalID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []GoalDecision
	for rows.Next() {
		d, err := scanGoalDecision(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// GoalDecisionAnswer is what answering did.
type GoalDecisionAnswer struct {
	Decision GoalDecision `json:"decision"`
	Goal     goal.Goal    `json:"goal"`
	// Stopped lists the child goals a stop answer stopped with the goal.
	Stopped []goal.Goal `json:"stopped"`
}

// AnswerGoalDecision records the Human's answer and applies its effect on the
// goal, in one transaction: a budget raise sets the proposed budget, pause
// pauses an active goal (a paused goal stays paused), resume makes a paused
// goal active again (the goal runner pauses a stalled goal), stop stops the goal and
// its unfinished children, reopen makes a met goal whose criteria regressed
// active again. A plan answer approves or rejects the plan that waits on the
// decision (#1577), and a draft answer approves or rejects the draft that
// waits on it (#1585). An
// answered decision, or one whose goal has finished, refuses.
func (s *Store) AnswerGoalDecision(id int64, option, actor string) (GoalDecisionAnswer, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return GoalDecisionAnswer{}, err
	}
	defer tx.Rollback()
	d, err := getGoalDecision(tx, id)
	if err != nil {
		return GoalDecisionAnswer{}, err
	}
	if d.State != goal.DecisionOpen {
		return GoalDecisionAnswer{}, fmt.Errorf("%w: decision %d", ErrGoalDecisionAnswered, id)
	}
	effect, err := goal.EffectOf(d.Kind, option)
	if err != nil {
		return GoalDecisionAnswer{}, err
	}
	g, err := getGoal(tx, d.GoalID)
	if err != nil {
		return GoalDecisionAnswer{}, err
	}
	regressedMet := d.Kind == goal.DecisionRegressed && g.State == goal.StateMet
	if g.State.Terminal() && !regressedMet {
		return GoalDecisionAnswer{}, fmt.Errorf("%w: goal %d is %s, which is final", goal.ErrInvalid, g.ID, g.State)
	}
	var stopped []goal.Goal
	switch effect {
	case goal.EffectSetBudget:
		if d.BudgetUSD == nil {
			return GoalDecisionAnswer{}, fmt.Errorf("%w: decision %d proposes no budget", goal.ErrInvalid, id)
		}
		budget := *d.BudgetUSD
		if g, err = editGoalTx(tx, g.ID, goal.Edit{BudgetUSD: &budget}, actor); err != nil {
			return GoalDecisionAnswer{}, err
		}
	case goal.EffectPause:
		if g.State != goal.StatePaused {
			if g, _, err = setGoalStateTx(tx, g.ID, goal.StatePaused); err != nil {
				return GoalDecisionAnswer{}, err
			}
		}
	case goal.EffectResume:
		if g.State == goal.StatePaused {
			if g, _, err = setGoalStateTx(tx, g.ID, goal.StateActive); err != nil {
				return GoalDecisionAnswer{}, err
			}
		}
	case goal.EffectStop:
		if g, stopped, err = setGoalStateTx(tx, g.ID, goal.StateStopped); err != nil {
			return GoalDecisionAnswer{}, err
		}
	case goal.EffectReopen:
		// The one way out of met: the Human reopens a goal whose criteria
		// regressed. It skips the state table on purpose.
		if g, err = reopenMetGoalTx(tx, g.ID); err != nil {
			return GoalDecisionAnswer{}, err
		}
	}
	now := time.Now().UTC()
	res, err := tx.Exec(`UPDATE goal_decisions SET state = ?, answer = ?, answered_by = ?, answered_at = ? WHERE id = ? AND state = ?`,
		goal.DecisionAnswered, option, actor, now, id, goal.DecisionOpen)
	if err != nil {
		return GoalDecisionAnswer{}, fmt.Errorf("answer goal decision: %w", err)
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return GoalDecisionAnswer{}, fmt.Errorf("%w: decision %d", ErrGoalDecisionAnswered, id)
	}
	if d.Kind == goal.DecisionPlanApproval {
		if err := answerGoalPlanTx(tx, id, option, actor, now); err != nil {
			return GoalDecisionAnswer{}, err
		}
	}
	if d.Kind == goal.DecisionDraftApproval {
		if err := answerGoalDraftTx(tx, id, option, actor, now); err != nil {
			return GoalDecisionAnswer{}, err
		}
	}
	if d.Kind == goal.DecisionCancelWindow {
		if err := answerRuleHoldTx(tx, id, option, actor, now); err != nil {
			return GoalDecisionAnswer{}, err
		}
	}
	if d, err = getGoalDecision(tx, id); err != nil {
		return GoalDecisionAnswer{}, err
	}
	if stopped == nil {
		stopped = []goal.Goal{}
	}
	return GoalDecisionAnswer{Decision: d, Goal: g, Stopped: stopped}, tx.Commit()
}
