package store

import (
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/spacingmind/smind/internal/goal"
)

// Applied plan items (#1578). The daemon turns each item of an approved plan
// into a GitHub issue or an smind task and records what it made here, one row
// per item, so a plan is applied once even across restarts.

// Plan item kinds.
const (
	PlanItemIssue = "issue" // a GitHub issue (opened, or an open one linked)
	PlanItemTask  = "task"  // an smind task linked to the goal
)

// GoalPlanItem is what one item of an approved plan became.
type GoalPlanItem struct {
	PlanID      int64  `json:"planId"`
	ItemIndex   int    `json:"itemIndex"`
	GoalID      int64  `json:"goalId"`
	Kind        string `json:"kind"`
	IssueNumber *int   `json:"issueNumber,omitempty"`
	IssueURL    string `json:"issueUrl,omitempty"`
	TaskID      *int64 `json:"taskId,omitempty"`
	// Linked is true when an open issue with the same title was linked
	// instead of a new one being opened.
	Linked    bool      `json:"linked"`
	CreatedAt time.Time `json:"createdAt"`
}

// ErrPlanItemRecorded is returned when an item already has a record.
var ErrPlanItemRecorded = errors.New("plan item already applied")

const goalPlanItemColumns = `plan_id, item_index, goal_id, kind, issue_number, issue_url, task_id, linked, created_at`

func scanGoalPlanItem(r rowScanner) (GoalPlanItem, error) {
	var (
		it    GoalPlanItem
		issue sql.NullInt64
		task  sql.NullInt64
	)
	if err := r.Scan(&it.PlanID, &it.ItemIndex, &it.GoalID, &it.Kind, &issue, &it.IssueURL, &task, &it.Linked, &it.CreatedAt); err != nil {
		return GoalPlanItem{}, err
	}
	if issue.Valid {
		v := int(issue.Int64)
		it.IssueNumber = &v
	}
	if task.Valid {
		v := task.Int64
		it.TaskID = &v
	}
	it.CreatedAt = it.CreatedAt.UTC()
	return it, nil
}

// RecordGoalPlanItem stores what an item of an approved plan became. The
// plan must be approved, the index inside the plan, and the item not yet
// recorded (ErrPlanItemRecorded).
func (s *Store) RecordGoalPlanItem(it GoalPlanItem) (GoalPlanItem, error) {
	p, err := getGoalPlan(s.db, it.PlanID)
	if err != nil {
		return GoalPlanItem{}, err
	}
	if p.State != goal.PlanApproved {
		return GoalPlanItem{}, fmt.Errorf("%w: plan %d is %s, only an approved plan is applied", goal.ErrInvalid, p.ID, p.State)
	}
	if it.ItemIndex < 0 || it.ItemIndex >= len(p.Plan.Items) {
		return GoalPlanItem{}, fmt.Errorf("%w: plan %d has no item %d", goal.ErrInvalid, p.ID, it.ItemIndex)
	}
	switch it.Kind {
	case PlanItemIssue:
		if it.IssueNumber == nil || *it.IssueNumber <= 0 {
			return GoalPlanItem{}, fmt.Errorf("%w: an issue item needs its issue number", goal.ErrInvalid)
		}
		it.TaskID = nil
	case PlanItemTask:
		if it.TaskID == nil || *it.TaskID <= 0 {
			return GoalPlanItem{}, fmt.Errorf("%w: a task item needs its task", goal.ErrInvalid)
		}
		it.IssueNumber, it.IssueURL, it.Linked = nil, "", false
	default:
		return GoalPlanItem{}, fmt.Errorf("%w: unknown plan item kind %q", goal.ErrInvalid, it.Kind)
	}
	it.GoalID = p.GoalID
	it.CreatedAt = time.Now().UTC()
	var issue any
	if it.IssueNumber != nil {
		issue = int64(*it.IssueNumber)
	}
	res, err := s.db.Exec(`INSERT INTO goal_plan_items (`+goalPlanItemColumns+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (plan_id, item_index) DO NOTHING`,
		it.PlanID, it.ItemIndex, it.GoalID, it.Kind, issue, it.IssueURL, nullInt64Ptr(it.TaskID), it.Linked, it.CreatedAt)
	if err != nil {
		return GoalPlanItem{}, fmt.Errorf("record goal plan item: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return GoalPlanItem{}, fmt.Errorf("%w: plan %d item %d", ErrPlanItemRecorded, it.PlanID, it.ItemIndex)
	}
	return it, nil
}

// ListGoalPlanItems lists what a goal's approved plans became, by plan and
// item order.
func (s *Store) ListGoalPlanItems(goalID int64) ([]GoalPlanItem, error) {
	return s.queryGoalPlanItems(`SELECT `+goalPlanItemColumns+` FROM goal_plan_items WHERE goal_id = ? ORDER BY plan_id, item_index`, goalID)
}

// ListPlanItemRecords lists what one plan's items became.
func (s *Store) ListPlanItemRecords(planID int64) ([]GoalPlanItem, error) {
	return s.queryGoalPlanItems(`SELECT `+goalPlanItemColumns+` FROM goal_plan_items WHERE plan_id = ? ORDER BY item_index`, planID)
}

func (s *Store) queryGoalPlanItems(q string, arg int64) ([]GoalPlanItem, error) {
	rows, err := s.db.Query(q, arg)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []GoalPlanItem{}
	for rows.Next() {
		it, err := scanGoalPlanItem(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// ListPlansToApply lists the approved plans of active goals that still have
// an item with no record, oldest first.
func (s *Store) ListPlansToApply() ([]GoalPlan, error) {
	rows, err := s.db.Query(`SELECT `+prefixedGoalPlanColumns+` FROM goal_plans p JOIN goals g ON g.id = p.goal_id
		WHERE p.state = ? AND g.state = ?
		  AND (SELECT COUNT(*) FROM goal_plan_items i WHERE i.plan_id = p.id) < json_array_length(p.plan_json, '$.items')
		ORDER BY p.id`, goal.PlanApproved, goal.StateActive)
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

// prefixedGoalPlanColumns is goalPlanColumns for a query that aliases
// goal_plans as p.
const prefixedGoalPlanColumns = `p.id, p.goal_id, p.plan_json, p.state, p.submitted_by, p.run_id, p.task_id, p.decision_id, p.decided_by, p.created_at, p.decided_at`
