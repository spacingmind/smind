package wsapi

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/spacingmind/smind/internal/goal"
	"github.com/spacingmind/smind/internal/inbox"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/workspace"
)

// planEnv is the inbox host over a real database, a task, and a planner run
// on that task.
type planEnv struct {
	*goalDecisionWiring
	plans   map[string]handlerFunc
	task    store.Task
	planner *requestContext
	wm      *workspace.Manager
}

func newPlanEnv(t *testing.T) *planEnv {
	t.Helper()
	e := newIdentEnv(t, "hang")
	h := newInboxHost(e.db, newEventBus(), e.api.Runs, newValidationService(e.db, nil), &stalledSource{}, nil, nil, nil, func() bool { return false }, func() {})
	t.Cleanup(h.stop)
	w := &goalDecisionWiring{db: e.db, hs: inboxHandlers(h), goals: goalHandlers(e.db)}
	return &planEnv{goalDecisionWiring: w, plans: goalPlanHandlers(e.db, nil, h.Poke), task: e.seatTask, wm: e.wm,
		planner: &requestContext{local: true, runScoped: true, ident: runIdentity{taskID: e.seatTask.ID, runID: e.runID}}}
}

// seated makes an active goal at level a and links the planner's task to it.
func (e *planEnv) seated(t *testing.T, title string, a goal.Autonomy) goal.Goal {
	t.Helper()
	g, err := e.db.CreateGoal(nil, goal.Fields{Title: title, Autonomy: a})
	if err != nil {
		t.Fatal(err)
	}
	if g, _, err = e.db.SetGoalState(g.ID, goal.StateActive); err != nil {
		t.Fatal(err)
	}
	if _, err := e.db.LinkGoalTask(g.ID, e.task.ID, "test"); err != nil {
		t.Fatal(err)
	}
	return g
}

func (e *planEnv) submit(t *testing.T, rc *requestContext, goalID int64, plan any) (store.PlanOutcome, error) {
	t.Helper()
	raw, _ := json.Marshal(map[string]any{"goalId": goalID, "plan": plan})
	res, err := e.plans["goal.submitPlan"](context.Background(), rc, raw)
	if err != nil {
		return store.PlanOutcome{}, err
	}
	return res.(store.PlanOutcome), nil
}

func planItems(n int, size string) map[string]any {
	items := make([]map[string]any, n)
	for i := range items {
		items[i] = map[string]any{"title": "Item", "scope": "One landing page", "effect": "signups +5/week", "size": size}
	}
	return map[string]any{"summary": "Landing pages first", "items": items}
}

// A plan over the item, size or field limits is refused and stores nothing,
// and so is a plan from a caller that is not seated on the goal.
func TestPlanSubmit_RejectsOverLimit(t *testing.T) {
	e := newPlanEnv(t)
	g := e.seated(t, "Reach 100 signups", goal.AutonomyL1)
	for name, plan := range map[string]any{
		"11 items":   planItems(goal.MaxPlanItems+1, "S"),
		"too large":  planItems(goal.MaxPlanItems, "L"), // 50 points
		"no items":   map[string]any{"items": []any{}},
		"bad size":   planItems(1, "XL"),
		"no effect":  map[string]any{"items": []map[string]any{{"title": "A", "scope": "B", "size": "S"}}},
		"long title": map[string]any{"items": []map[string]any{{"title": strings.Repeat("x", goal.TitleMaxBytes+1), "scope": "B", "effect": "C", "size": "S"}}},
	} {
		if _, err := e.submit(t, e.planner, g.ID, plan); goalErrCode(err) != codeInvalid {
			t.Errorf("%s: err = %v, want invalid", name, err)
		}
	}
	if _, err := e.submit(t, e.planner, g.ID, planItems(goal.MaxPlanItems, "M")); err != nil {
		t.Fatalf("a plan at the limits (10 items, 30 points): %v", err)
	}
	// Not seated: the Human's connection, a run on an unlinked goal, and a
	// goal at L0 where agents do not plan.
	other, err := e.db.CreateGoal(nil, goal.Fields{Title: "Other", Autonomy: goal.AutonomyL1})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.db.SetGoalState(other.ID, goal.StateActive); err != nil {
		t.Fatal(err)
	}
	if _, err := e.submit(t, e.planner, other.ID, planItems(1, "S")); goalErrCode(err) != codeForbidden {
		t.Errorf("plan for a goal the task is not linked to: %v, want forbidden", err)
	}
	if _, err := e.submit(t, goalDecisionHuman(), g.ID, planItems(1, "S")); goalErrCode(err) != codeForbidden {
		t.Errorf("plan from a connection with no run: %v, want forbidden", err)
	}
	plans, err := e.db.ListGoalPlans(other.ID)
	if err != nil || len(plans) != 0 {
		t.Fatalf("plans on the unlinked goal = %+v, %v; want none", plans, err)
	}
	l0 := e.seated(t, "Assigned only", goal.AutonomyL0)
	if _, err := e.submit(t, e.planner, l0.ID, planItems(1, "S")); goalErrCode(err) != codeInvalid {
		t.Errorf("plan at L0: %v, want invalid", err)
	}
	if plans, _ := e.db.ListGoalPlans(g.ID); len(plans) != 1 {
		t.Fatalf("plans on the goal = %d, want only the one at the limits", len(plans))
	}
}

// At L1 every plan waits for the Human as a plan_approval Inbox item, and no
// second plan is taken while one waits; the answer approves or rejects it.
func TestPlanSubmit_L1WaitsForHuman(t *testing.T) {
	e := newPlanEnv(t)
	g := e.seated(t, "Reach 100 signups", goal.AutonomyL1)
	for round, option := range []string{"approve", "reject"} {
		out, err := e.submit(t, e.planner, g.ID, planItems(3, "S"))
		if err != nil {
			t.Fatalf("round %d submit: %v", round, err)
		}
		if out.Plan.State != goal.PlanWaiting || out.Decision == nil || out.Decision.Kind != goal.DecisionPlanApproval {
			t.Fatalf("round %d outcome = %+v, want a waiting plan with a plan_approval decision", round, out)
		}
		if _, err := e.submit(t, e.planner, g.ID, planItems(1, "S")); goalErrCode(err) != codeInvalid {
			t.Fatalf("round %d: a second plan while one waits: %v, want invalid", round, err)
		}
		items := e.items(t)
		if len(items) != 1 || items[0].Links.GoalID != g.ID || goal.DecisionKind(items[0].SubKind) != goal.DecisionPlanApproval {
			t.Fatalf("round %d inbox = %+v, want the plan's decision", round, items)
		}
		if _, err := e.act(t, goalDecisionHuman(), inbox.GoalDecisionKey(out.Decision.ID), option); err != nil {
			t.Fatalf("round %d %s: %v", round, option, err)
		}
		plans, err := e.db.ListGoalPlans(g.ID)
		want := goal.PlanApproved
		if option == "reject" {
			want = goal.PlanRejected
		}
		if err != nil || plans[0].ID != out.Plan.ID || plans[0].State != want || plans[0].DecidedBy == "" || plans[0].DecidedAt == nil {
			t.Fatalf("round %d plan after %s = %+v, %v; want %s", round, option, plans, err, want)
		}
	}
	// goal.get shows the plans to agents.
	raw, _ := json.Marshal(map[string]any{"id": g.ID})
	res, err := e.goals["goal.get"](context.Background(), e.planner, raw)
	if err != nil {
		t.Fatalf("goal.get: %v", err)
	}
	if plans := res.(map[string]any)["plans"].([]store.GoalPlan); len(plans) != 2 || len(plans[0].Plan.Items) != 3 {
		t.Fatalf("goal.get plans = %+v, want both plans", plans)
	}
}

// The first plan of a goal waits for the Human even at L3; once one plan
// exists, L3 approves the next on its own and raises no decision.
func TestPlanSubmit_FirstPlanAlwaysGated(t *testing.T) {
	e := newPlanEnv(t)
	g := e.seated(t, "Run the shop", goal.AutonomyL3)
	first, err := e.submit(t, e.planner, g.ID, planItems(2, "M"))
	if err != nil || first.Plan.State != goal.PlanWaiting || first.Decision == nil {
		t.Fatalf("first plan at L3 = %+v, %v; want it waiting for the Human", first, err)
	}
	if _, err := e.act(t, goalDecisionHuman(), inbox.GoalDecisionKey(first.Decision.ID), "approve"); err != nil {
		t.Fatal(err)
	}
	next, err := e.submit(t, e.planner, g.ID, planItems(2, "M"))
	if err != nil || next.Plan.State != goal.PlanApproved || next.Decision != nil || next.Plan.DecidedBy == "" {
		t.Fatalf("second plan at L3 = %+v, %v; want approved by the level", next, err)
	}
	if items := e.items(t); len(items) != 0 {
		t.Fatalf("inbox after the L3 plan = %+v, want empty", items)
	}
	for _, c := range []struct {
		a     goal.Autonomy
		first bool
		want  goal.Gate
	}{
		{goal.AutonomyL0, true, goal.GateRefuse}, {goal.AutonomyL0, false, goal.GateRefuse},
		{goal.AutonomyL1, true, goal.GateAsk}, {goal.AutonomyL1, false, goal.GateAsk},
		{goal.AutonomyL2, true, goal.GateAsk}, {goal.AutonomyL2, false, goal.GateAsk},
		{goal.AutonomyL3, true, goal.GateAsk}, {goal.AutonomyL3, false, goal.GateAllow},
		{goal.Autonomy("L9"), true, goal.GateRefuse},
	} {
		if got := goal.PlanGate(c.a, c.first); got != c.want {
			t.Errorf("PlanGate(%s, first=%v) = %s, want %s", c.a, c.first, got, c.want)
		}
	}
}
