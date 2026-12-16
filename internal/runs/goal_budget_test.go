package runs

import (
	"errors"
	"testing"

	"github.com/spacingmind/smind/internal/goal"
	"github.com/spacingmind/smind/internal/store"
)

// goalFor creates a goal with budget and links the env's root task to it.
func (e *treeGuardEnv) goalFor(t *testing.T, budget float64) goal.Goal {
	t.Helper()
	g, err := e.st.CreateGoal(nil, goal.Fields{Title: "Ship v2", BudgetUSD: &budget})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.st.LinkGoalTask(g.ID, e.root.ID, "local"); err != nil {
		t.Fatal(err)
	}
	return g
}

// goalSpend records a finished run on taskID reporting cost, for g.
func (e *treeGuardEnv) goalSpend(t *testing.T, g goal.Goal, taskID int64, runID string, cost float64) {
	t.Helper()
	e.spend(t, taskID, runID, cost)
	if err := e.st.RecordGoalRun(runID, g.ID, taskID); err != nil {
		t.Fatal(err)
	}
}

func openBudgetDecisions(t *testing.T, st *store.Store, goalID int64) []store.GoalDecision {
	t.Helper()
	all, err := st.ListGoalDecisions(goalID)
	if err != nil {
		t.Fatal(err)
	}
	var out []store.GoalDecision
	for _, d := range all {
		if d.Kind == goal.DecisionBudget && d.State == goal.DecisionOpen {
			out = append(out, d)
		}
	}
	return out
}

// A run started on a task under a linked task is recorded for the goal; at
// 100% of the goal's budget an agent's run is refused and the Human's is not.
func TestGoalBudget_HardStopAt100(t *testing.T) {
	t.Parallel()
	e := newTreeGuardEnv(t, 3, false)
	g := e.goalFor(t, 5)

	out, err := e.send(t, e.tasks[0].ID, store.ChatQueueSourceAgent)
	if err != nil {
		t.Fatalf("agent send under the goal budget: %v", err)
	}
	if gid, ok, err := e.st.GoalForRun(out.RunID); err != nil || !ok || gid != g.ID {
		t.Fatalf("run %s recorded for goal %d (ok=%v err=%v), want %d", out.RunID, gid, ok, err, g.ID)
	}

	e.goalSpend(t, g, e.root.ID, "spent", 5)
	_, err = e.send(t, e.tasks[1].ID, store.ChatQueueSourceAgent)
	var gbe *GoalBudgetExceededError
	if !errors.As(err, &gbe) || gbe.GoalID != g.ID || gbe.CountedUSD != 5 || gbe.BudgetUSD != 5 {
		t.Fatalf("agent send at the goal budget: err = %v, want *GoalBudgetExceededError for goal %d at $5 of $5", err, g.ID)
	}
	if gbe.RPCCode() != "budget_exceeded" {
		t.Fatalf("RPCCode = %q", gbe.RPCCode())
	}
	for _, src := range []string{store.ChatQueueSourceAutomation, store.ChatQueueSourceOrchestrator} {
		if _, err := e.send(t, e.tasks[1].ID, src); !errors.As(err, &gbe) {
			t.Fatalf("%s send at the goal budget: err = %v, want refused", src, err)
		}
	}
	if _, err := e.send(t, e.tasks[2].ID, store.ChatQueueSourceHuman); err != nil {
		t.Fatalf("Human send at the goal budget: %v, want allowed", err)
	}
	if ds := openBudgetDecisions(t, e.st, g.ID); len(ds) != 1 {
		t.Fatalf("budget decisions after refusals = %d, want 1 (one per crossing)", len(ds))
	}
}

// The first finished run that takes a goal to 80% of its budget raises one
// budget decision; more runs at the same level raise none, a new budget
// arms it again.
func TestGoalBudget_WarnAt80(t *testing.T) {
	t.Parallel()
	e := newTreeGuardEnv(t, 1, false)
	g := e.goalFor(t, 10)

	e.goalSpend(t, g, e.root.ID, "r1", 7)
	e.reg.goalSpendAfterRun(&run{id: "r1"})
	if ds := openBudgetDecisions(t, e.st, g.ID); len(ds) != 0 {
		t.Fatalf("at 70%%: %d budget decisions, want 0", len(ds))
	}

	e.goalSpend(t, g, e.root.ID, "r2", 1)
	e.reg.goalSpendAfterRun(&run{id: "r2"})
	ds := openBudgetDecisions(t, e.st, g.ID)
	if len(ds) != 1 || ds[0].BudgetUSD == nil || *ds[0].BudgetUSD != 15 || ds[0].RaisedBy != "daemon" {
		t.Fatalf("at 80%%: decisions = %+v, want one proposing $15", ds)
	}

	e.goalSpend(t, g, e.root.ID, "r3", 0.5)
	e.reg.goalSpendAfterRun(&run{id: "r3"})
	if ds := openBudgetDecisions(t, e.st, g.ID); len(ds) != 1 {
		t.Fatalf("still at 85%%: %d decisions, want 1", len(ds))
	}

	// A run not recorded for a goal raises nothing.
	e.spend(t, e.root.ID, "other", 100)
	e.reg.goalSpendAfterRun(&run{id: "other"})
	if ds := openBudgetDecisions(t, e.st, g.ID); len(ds) != 1 {
		t.Fatalf("after an unrecorded run: %d decisions, want 1", len(ds))
	}
}
