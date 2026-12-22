package wsapi

// goal_plans.go -- goal.submitPlan (#1577), the planner's one goal write. A
// planner agent submits a plan for the goal its task is linked to (#1574):
// the caller must be a run whose task, or an ancestor task, is linked to that
// goal. The store checks the plan's limits and the goal's autonomy level, and
// a plan that waits shows in the Inbox as a plan_approval goal decision.
// approved is called when a plan is approved on submit (L3), so the daemon
// applies it soon (#1578); poke invalidates the inbox cache when a waiting
// plan raises a plan_approval decision; nil does nothing.
//
//	goal.submitPlan {goalId, plan{summary?, items[{title, function?, scope, effect, size}]}} -> {plan, decision?}

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/spacingmind/smind/internal/goal"
	"github.com/spacingmind/smind/internal/store"
)

func goalPlanHandlers(db *store.Store, approved, poke func()) map[string]handlerFunc {
	return map[string]handlerFunc{
		"goal.submitPlan": func(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
			const m = "goal.submitPlan"
			var p struct {
				GoalID int64     `json:"goalId"`
				Plan   goal.Plan `json:"plan"`
			}
			if err := goalParams(m, raw, &p); err != nil {
				return nil, err
			}
			if err := goalNeedID(m, p.GoalID); err != nil {
				return nil, err
			}
			if rc == nil || !rc.runScoped || rc.ident.taskID <= 0 {
				return nil, forbidden(m + " is the planner's tool: call it from an agent run whose task is linked to the goal")
			}
			if _, err := db.GetGoal(p.GoalID); err != nil {
				return nil, goalErr(m, err)
			}
			seat, ok, err := db.GoalForTask(rc.ident.taskID)
			if err != nil {
				return nil, goalErr(m, err)
			}
			if !ok || seat != p.GoalID {
				return nil, forbidden(fmt.Sprintf("%s: task %d is not linked to goal %d, so this run cannot plan for it", m, rc.ident.taskID, p.GoalID))
			}
			out, err := db.SubmitGoalPlan(store.PlanSubmission{
				GoalID: p.GoalID, Plan: p.Plan, SubmittedBy: "run " + rc.ident.runID,
				RunID: rc.ident.runID, TaskID: rc.ident.taskID,
			})
			if err != nil {
				return nil, goalErr(m, err)
			}
			if out.Plan.State == goal.PlanApproved && approved != nil {
				approved()
			}
			if out.Decision != nil && poke != nil {
				poke()
			}
			return out, nil
		},
	}
}
