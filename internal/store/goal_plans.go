package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/spacingmind/smind/internal/goal"
)

// Goal plans (#1577). SubmitGoalPlan stores a planner's plan for a goal and,
// by the goal's autonomy level, refuses it, makes it wait for the Human as a
// plan_approval decision, or approves it on its own. The Human's answer to
// that decision (AnswerGoalDecision) approves or rejects the plan.

// GoalPlan is a stored plan.
type GoalPlan struct {
	ID          int64      `json:"id"`
	GoalID      int64      `json:"goalId"`
	Plan        goal.Plan  `json:"plan"`
	State       string     `json:"state"`
	SubmittedBy string     `json:"submittedBy,omitempty"`
	RunID       string     `json:"runId,omitempty"`
	TaskID      *int64     `json:"taskId,omitempty"`
	DecisionID  *int64     `json:"decisionId,omitempty"`
	DecidedBy   string     `json:"decidedBy,omitempty"`
	CreatedAt   time.Time  `json:"createdAt"`
	DecidedAt   *time.Time `json:"decidedAt,omitempty"`
}

// PlanSubmission is a plan to store and who sent it.
type PlanSubmission struct {
	GoalID      int64
	Plan        goal.Plan
	SubmittedBy string
	RunID       string
	TaskID      int64
}

// PlanOutcome is what submitting a plan did.
type PlanOutcome struct {
	Plan GoalPlan `json:"plan"`
	// Decision is the plan_approval decision the plan waits on, if any.
	Decision *GoalDecision `json:"decision,omitempty"`
}

// planAutoApprover names the level when a plan is approved without the Human.
const planAutoApprover = "autonomy L3"

const goalPlanColumns = `id, goal_id, plan_json, state, submitted_by, run_id, task_id, decision_id, decided_by, created_at, decided_at`

func scanGoalPlan(r rowScanner) (GoalPlan, error) {
	var (
		p         GoalPlan
		raw       string
		task, dec sql.NullInt64
		decided   sql.NullTime
	)
	if err := r.Scan(&p.ID, &p.GoalID, &raw, &p.State, &p.SubmittedBy, &p.RunID, &task, &dec, &p.DecidedBy, &p.CreatedAt, &decided); err != nil {
		return GoalPlan{}, err
	}
	if err := json.Unmarshal([]byte(raw), &p.Plan); err != nil {
		return GoalPlan{}, fmt.Errorf("goal plan %d: %w", p.ID, err)
	}
	if p.Plan.Items == nil {
		p.Plan.Items = []goal.PlanItem{}
	}
	if task.Valid {
		v := task.Int64
		p.TaskID = &v
	}
	if dec.Valid {
		v := dec.Int64
		p.DecisionID = &v
	}
	p.CreatedAt = p.CreatedAt.UTC()
	if decided.Valid {
		t := decided.Time.UTC()
		p.DecidedAt = &t
	}
	return p, nil
}

func getGoalPlan(q goalQuerier, id int64) (GoalPlan, error) {
	return scanGoalPlan(q.QueryRow(`SELECT `+goalPlanColumns+` FROM goal_plans WHERE id = ?`, id))
}

// SubmitGoalPlan checks and stores a plan in one transaction. The goal must
// be active, the plan valid, and no earlier plan may still wait for the
// Human. goal.PlanGate decides the rest: refuse, wait (a plan_approval
// decision) or approve.
func (s *Store) SubmitGoalPlan(sub PlanSubmission) (PlanOutcome, error) {
	plan := sub.Plan.Normalize()
	if err := plan.Validate(); err != nil {
		return PlanOutcome{}, err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return PlanOutcome{}, err
	}
	defer tx.Rollback()
	g, err := getGoal(tx, sub.GoalID)
	if err != nil {
		return PlanOutcome{}, err
	}
	if g.State != goal.StateActive {
		return PlanOutcome{}, fmt.Errorf("%w: goal %d is %s; plans are for active goals", goal.ErrInvalid, g.ID, g.State)
	}
	var earlier, waiting int
	if err := tx.QueryRow(`SELECT COUNT(*), COALESCE(SUM(state = ?), 0) FROM goal_plans WHERE goal_id = ?`, goal.PlanWaiting, g.ID).Scan(&earlier, &waiting); err != nil {
		return PlanOutcome{}, err
	}
	if waiting > 0 {
		return PlanOutcome{}, fmt.Errorf("%w: goal %d already has a plan waiting for the Human", goal.ErrInvalid, g.ID)
	}
	gate := goal.PlanGate(g.Autonomy, earlier == 0)
	if gate == goal.GateRefuse {
		return PlanOutcome{}, fmt.Errorf("%w: goal %d is at autonomy %s, where agents do not plan; the Human assigns its work", goal.ErrInvalid, g.ID, g.Autonomy)
	}
	raw, err := json.Marshal(plan)
	if err != nil {
		return PlanOutcome{}, err
	}
	now := time.Now().UTC()
	var task any
	if sub.TaskID > 0 {
		task = sub.TaskID
	}
	state, decidedBy := goal.PlanWaiting, ""
	var decidedAt any
	if gate == goal.GateAllow {
		state, decidedBy, decidedAt = goal.PlanApproved, planAutoApprover, now
	}
	res, err := tx.Exec(`INSERT INTO goal_plans (goal_id, plan_json, state, submitted_by, run_id, task_id, decided_by, created_at, decided_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		g.ID, string(raw), state, sub.SubmittedBy, sub.RunID, task, decidedBy, now, decidedAt)
	if err != nil {
		return PlanOutcome{}, fmt.Errorf("submit goal plan: %w", err)
	}
	planID, err := res.LastInsertId()
	if err != nil {
		return PlanOutcome{}, err
	}
	var out PlanOutcome
	if gate == goal.GateAsk {
		ins, err := tx.Exec(`INSERT INTO goal_decisions (goal_id, kind, question, raised_by, state, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
			g.ID, string(goal.DecisionPlanApproval), planQuestion(g.Title, plan, earlier == 0), sub.SubmittedBy, goal.DecisionOpen, now)
		if err != nil {
			return PlanOutcome{}, fmt.Errorf("raise plan decision: %w", err)
		}
		decID, err := ins.LastInsertId()
		if err != nil {
			return PlanOutcome{}, err
		}
		if _, err := tx.Exec(`UPDATE goal_plans SET decision_id = ? WHERE id = ?`, decID, planID); err != nil {
			return PlanOutcome{}, err
		}
		d, err := getGoalDecision(tx, decID)
		if err != nil {
			return PlanOutcome{}, err
		}
		out.Decision = &d
	}
	if out.Plan, err = getGoalPlan(tx, planID); err != nil {
		return PlanOutcome{}, err
	}
	return out, tx.Commit()
}

// planQuestion is the plan_approval question, within the question limit.
func planQuestion(title string, p goal.Plan, first bool) string {
	which := "a plan"
	if first {
		which = "its first plan"
	}
	q := fmt.Sprintf("Approve %s for goal %q? %d items, size %d of %d points.", which, title, len(p.Items), p.Points(), goal.MaxPlanPoints)
	if len(q) > goal.QuestionMaxBytes {
		q = fmt.Sprintf("Approve %s for this goal? %d items, size %d of %d points.", which, len(p.Items), p.Points(), goal.MaxPlanPoints)
	}
	return q
}

// answerGoalPlanTx applies the Human's plan_approval answer to the plan that
// waits on decisionID: approve approves it, reject rejects it. A decision no
// plan waits on (raised by hand) changes no plan.
func answerGoalPlanTx(tx *sql.Tx, decisionID int64, option, actor string, now time.Time) error {
	state := goal.PlanRejected
	if option == "approve" {
		state = goal.PlanApproved
	}
	_, err := tx.Exec(`UPDATE goal_plans SET state = ?, decided_by = ?, decided_at = ? WHERE decision_id = ? AND state = ?`,
		state, actor, now, decisionID, goal.PlanWaiting)
	if err != nil {
		return fmt.Errorf("answer goal plan: %w", err)
	}
	return nil
}

// ListGoalPlans lists a goal's plans, newest first.
func (s *Store) ListGoalPlans(goalID int64) ([]GoalPlan, error) {
	rows, err := s.db.Query(`SELECT `+goalPlanColumns+` FROM goal_plans WHERE goal_id = ? ORDER BY id DESC`, goalID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []GoalPlan{}
	for rows.Next() {
		p, err := scanGoalPlan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}
