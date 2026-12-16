package wsapi

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/spacingmind/smind/internal/goal"
	"github.com/spacingmind/smind/internal/inbox"
	"github.com/spacingmind/smind/internal/store"
)

// goalDecisionWiring is the production inbox host over a real database, with
// goal decisions raised straight in the store (no producer exists yet).
type goalDecisionWiring struct {
	db    *store.Store
	hs    map[string]handlerFunc
	goals map[string]handlerFunc
}

func newGoalDecisionWiring(t *testing.T) *goalDecisionWiring {
	t.Helper()
	e := newIdentEnv(t, "hang")
	h := newInboxHost(e.db, newEventBus(), e.api.Runs, newValidationService(e.db, nil), &stalledSource{}, nil, nil, nil, func() bool { return false }, func() {})
	t.Cleanup(h.stop)
	return &goalDecisionWiring{db: e.db, hs: inboxHandlers(h), goals: goalHandlers(e.db)}
}

func (w *goalDecisionWiring) goal(t *testing.T, title string, budget *float64) goal.Goal {
	t.Helper()
	g, err := w.db.CreateGoal(nil, goal.Fields{Title: title, BudgetUSD: budget})
	if err != nil {
		t.Fatal(err)
	}
	if g, _, err = w.db.SetGoalState(g.ID, goal.StateActive); err != nil {
		t.Fatal(err)
	}
	return g
}

func (w *goalDecisionWiring) raise(t *testing.T, goalID int64, nd goal.NewDecision) store.GoalDecision {
	t.Helper()
	d, err := w.db.RaiseGoalDecision(goalID, nd, "test")
	if err != nil {
		t.Fatalf("raise: %v", err)
	}
	return d
}

func (w *goalDecisionWiring) items(t *testing.T) []inbox.Item {
	t.Helper()
	res, err := w.hs["inbox.list"](context.Background(), &requestContext{local: true}, json.RawMessage(`{}`))
	if err != nil {
		t.Fatalf("inbox.list: %v", err)
	}
	var out []inbox.Item
	for _, it := range res.(map[string]any)["items"].([]inbox.Item) {
		if it.Kind == inbox.KindGoalDecision {
			out = append(out, it)
		}
	}
	return out
}

func (w *goalDecisionWiring) act(t *testing.T, rc *requestContext, key, option string) (store.GoalDecisionAnswer, error) {
	t.Helper()
	raw, _ := json.Marshal(map[string]any{"key": key, "option": option})
	res, err := w.hs["inbox.act"](context.Background(), rc, raw)
	if err != nil {
		return store.GoalDecisionAnswer{}, err
	}
	ans, ok := res.(store.GoalDecisionAnswer)
	if !ok {
		t.Fatalf("inbox.act result = %T, want a goal decision answer", res)
	}
	return ans, nil
}

func goalDecisionHuman() *requestContext { return &requestContext{local: true} }

// Each sub-kind renders with the goal, the question and its options.
func TestInboxGoalDecision_RendersEachSubKind(t *testing.T) {
	w := newGoalDecisionWiring(t)
	g := w.goal(t, "Launch the shop", nil)
	raise := 50.0
	for _, nd := range []goal.NewDecision{
		{Kind: goal.DecisionPlanApproval, Question: "Approve the plan?"},
		{Kind: goal.DecisionBudget, Question: "Raise the budget to $50?", BudgetUSD: &raise},
		{Kind: goal.DecisionStalled, Question: "No progress in a day. Continue?"},
		{Kind: goal.DecisionDraftApproval, Question: "Send the draft?"},
	} {
		w.raise(t, g.ID, nd)
	}
	items := w.items(t)
	if len(items) != 4 {
		t.Fatalf("goal_decision items = %d, want 4: %+v", len(items), items)
	}
	for _, it := range items {
		if it.Title != "Launch the shop" || it.Question == "" || len(it.Options) < 2 || it.Links.GoalID != g.ID {
			t.Fatalf("item %+v lacks the goal, the question or the options", it)
		}
		want := goal.DecisionKind(it.SubKind).Options()
		if len(want) == 0 || len(it.Options) != len(want) {
			t.Fatalf("item %s options = %+v, want %+v", it.SubKind, it.Options, want)
		}
		if goal.DecisionKind(it.SubKind) == goal.DecisionBudget && (it.BudgetUSD == nil || *it.BudgetUSD != 50) {
			t.Fatalf("budget item budget = %v, want 50", it.BudgetUSD)
		}
	}
}

// Only the Human answers; an agent is refused and the decision stays open.
// Agents read decisions through goal.get.
func TestInboxGoalDecision_HumanOnly(t *testing.T) {
	w := newGoalDecisionWiring(t)
	g := w.goal(t, "Grow the list", nil)
	d := w.raise(t, g.ID, goal.NewDecision{Kind: goal.DecisionStalled, Question: "Stuck. Continue?"})
	agent := &requestContext{local: true, runScoped: true, ident: runIdentity{taskID: 1, runID: "r1"}}
	if _, err := w.act(t, agent, inbox.GoalDecisionKey(d.ID), "stop"); err == nil {
		t.Fatal("an agent answered a goal decision")
	}
	got, err := w.db.GetGoalDecision(d.ID)
	if err != nil || got.State != goal.DecisionOpen {
		t.Fatalf("decision after the agent's try = %+v, %v; want open", got, err)
	}
	raw, _ := json.Marshal(map[string]any{"id": g.ID})
	res, err := w.goals["goal.get"](context.Background(), agent, raw)
	if err != nil {
		t.Fatalf("agent goal.get: %v", err)
	}
	if decs := res.(map[string]any)["decisions"].([]store.GoalDecision); len(decs) != 1 || decs[0].ID != d.ID {
		t.Fatalf("goal.get decisions = %+v, want the open decision", decs)
	}
}

// Approving a plan records the answer on the goal and clears the item.
func TestInboxGoalDecision_PlanApprovalApplies(t *testing.T) {
	w := newGoalDecisionWiring(t)
	g := w.goal(t, "Ship v2", nil)
	d := w.raise(t, g.ID, goal.NewDecision{Kind: goal.DecisionPlanApproval, Question: "Approve the plan?"})
	ans, err := w.act(t, goalDecisionHuman(), inbox.GoalDecisionKey(d.ID), "approve")
	if err != nil {
		t.Fatalf("act: %v", err)
	}
	if ans.Decision.State != goal.DecisionAnswered || ans.Decision.Answer != "approve" || ans.Goal.State != goal.StateActive {
		t.Fatalf("answer = %+v", ans)
	}
	decs, err := w.db.ListGoalDecisions(g.ID)
	if err != nil || len(decs) != 1 || decs[0].Answer != "approve" || decs[0].AnsweredAt == nil {
		t.Fatalf("goal decisions = %+v, %v; want the recorded approval", decs, err)
	}
	if items := w.items(t); len(items) != 0 {
		t.Fatalf("answered decision still in the inbox: %+v", items)
	}
	if _, err := w.act(t, goalDecisionHuman(), inbox.GoalDecisionKey(d.ID), "reject"); goalErrCode(err) != codeNotFound {
		t.Fatalf("second answer err = %v, want not found", err)
	}
}

// The budget and stalled answers change the goal: raise sets the proposed
// budget, pause pauses it, stop stops it. An unknown option is refused.
func TestInboxGoalDecision_EffectsUpdateTheGoal(t *testing.T) {
	w := newGoalDecisionWiring(t)
	old := 10.0
	g := w.goal(t, "Run ads", &old)
	proposed := 25.0
	budget := w.raise(t, g.ID, goal.NewDecision{Kind: goal.DecisionBudget, Question: "Raise to $25?", BudgetUSD: &proposed})
	if _, err := w.act(t, goalDecisionHuman(), inbox.GoalDecisionKey(budget.ID), "double"); goalErrCode(err) != codeInvalid {
		t.Fatalf("unknown option err = %v, want invalid", err)
	}
	if _, err := w.act(t, goalDecisionHuman(), inbox.GoalDecisionKey(budget.ID), ""); goalErrCode(err) != codeInvalid {
		t.Fatalf("missing option err = %v, want invalid", err)
	}
	ans, err := w.act(t, goalDecisionHuman(), inbox.GoalDecisionKey(budget.ID), "raise")
	if err != nil {
		t.Fatalf("raise: %v", err)
	}
	if ans.Goal.BudgetUSD == nil || *ans.Goal.BudgetUSD != 25 {
		t.Fatalf("budget after raise = %v, want 25", ans.Goal.BudgetUSD)
	}
	stalled := w.raise(t, g.ID, goal.NewDecision{Kind: goal.DecisionStalled, Question: "Stuck. Continue?"})
	if ans, err = w.act(t, goalDecisionHuman(), inbox.GoalDecisionKey(stalled.ID), "pause"); err != nil || ans.Goal.State != goal.StatePaused {
		t.Fatalf("pause = %+v, %v; want a paused goal", ans.Goal, err)
	}
	again := w.raise(t, g.ID, goal.NewDecision{Kind: goal.DecisionStalled, Question: "Still stuck. Continue?"})
	if ans, err = w.act(t, goalDecisionHuman(), inbox.GoalDecisionKey(again.ID), "stop"); err != nil || ans.Goal.State != goal.StateStopped {
		t.Fatalf("stop = %+v, %v; want a stopped goal", ans.Goal, err)
	}
	if _, err := w.db.RaiseGoalDecision(g.ID, goal.NewDecision{Kind: goal.DecisionStalled, Question: "Again?"}, "test"); err == nil {
		t.Fatal("a stopped goal took a new decision")
	}
}
