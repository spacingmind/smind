package store

import (
	"errors"
	"math"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/goal"
)

type goalSpendEnv struct {
	s  *Store
	ws Workspace
}

func newGoalSpendEnv(t *testing.T) goalSpendEnv {
	t.Helper()
	s := newTestStore(t)
	ws, err := s.CreateWorkspace(Workspace{Path: "/r", Title: "r", RoutingPolicy: "hard"})
	if err != nil {
		t.Fatal(err)
	}
	return goalSpendEnv{s: s, ws: ws}
}

func (e goalSpendEnv) task(t *testing.T, parent *int64) Task {
	t.Helper()
	task, err := e.s.CreateTask(Task{WorkspaceID: e.ws.ID, ParentTaskID: parent, Title: "t", Status: "created"})
	if err != nil {
		t.Fatal(err)
	}
	return task
}

func (e goalSpendEnv) goal(t *testing.T, parent *int64, title string, budget *float64) goal.Goal {
	t.Helper()
	g, err := e.s.CreateGoal(parent, goal.Fields{Title: title, BudgetUSD: budget})
	if err != nil {
		t.Fatal(err)
	}
	return g
}

// run records one finished user run on taskID for its linked goal, with the
// given usage (cost nil = not reported; usage false = no usage row).
func (e goalSpendEnv) run(t *testing.T, id string, taskID int64, model string, cost *float64, out *int64, usage bool) {
	t.Helper()
	if _, err := e.s.CreateRun(Run{ID: id, TaskID: taskID, Provider: "codex", Prompt: "p", Status: "done", StartedAt: time.Now().UTC(), Model: model}); err != nil {
		t.Fatal(err)
	}
	if usage {
		m := model
		if err := e.s.UpsertRunUsage(RunUsage{RunID: id, TaskID: taskID, Provider: "codex", Model: &m, CostUSD: cost, OutputTokens: out, Source: "test"}); err != nil {
			t.Fatal(err)
		}
	}
	gid, ok, err := e.s.GoalForTask(taskID)
	if err != nil {
		t.Fatal(err)
	}
	if ok {
		if err := e.s.RecordGoalRun(id, gid, taskID); err != nil {
			t.Fatal(err)
		}
	}
}

func f64(v float64) *float64 { return &v }
func n64(v int64) *int64     { return &v }

// A task under a linked task belongs to the nearest linked task's goal.
func TestGoalForTask_NearestLink(t *testing.T) {
	t.Parallel()
	e := newGoalSpendEnv(t)
	a := e.goal(t, nil, "A", nil)
	b := e.goal(t, nil, "B", nil)
	root := e.task(t, nil)
	mid := e.task(t, &root.ID)
	leaf := e.task(t, &mid.ID)
	if _, ok, err := e.s.GoalForTask(leaf.ID); err != nil || ok {
		t.Fatalf("unlinked leaf: ok=%v err=%v", ok, err)
	}
	if _, err := e.s.LinkGoalTask(a.ID, root.ID, "local"); err != nil {
		t.Fatal(err)
	}
	if gid, ok, _ := e.s.GoalForTask(leaf.ID); !ok || gid != a.ID {
		t.Fatalf("leaf under root linked to A: goal %d ok=%v", gid, ok)
	}
	if _, err := e.s.LinkGoalTask(b.ID, mid.ID, "local"); err != nil {
		t.Fatal(err)
	}
	if gid, _, _ := e.s.GoalForTask(leaf.ID); gid != b.ID {
		t.Fatalf("leaf under mid linked to B: goal %d", gid)
	}
	if removed, err := e.s.UnlinkGoalTask(mid.ID); err != nil || !removed {
		t.Fatalf("unlink mid: removed=%v err=%v", removed, err)
	}
	if gid, _, _ := e.s.GoalForTask(leaf.ID); gid != a.ID {
		t.Fatalf("after unlink, leaf goal %d, want A", gid)
	}
	links, err := e.s.ListGoalTaskLinks(a.ID)
	if err != nil || len(links) != 1 || links[0].TaskID != root.ID || links[0].Actor != "local" {
		t.Fatalf("links of A = %+v, %v", links, err)
	}
	if _, err := e.s.LinkGoalTask(a.ID, 9999, ""); !errors.Is(err, ErrGoalTaskNotFound) {
		t.Fatalf("link a missing task: err = %v", err)
	}
	if _, _, err := e.s.SetGoalState(b.ID, goal.StateStopped); err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.LinkGoalTask(b.ID, leaf.ID, ""); !errors.Is(err, goal.ErrInvalid) {
		t.Fatalf("link to a stopped goal: err = %v", err)
	}
}

func TestGoalLedger_RollUpToParent(t *testing.T) {
	t.Parallel()
	e := newGoalSpendEnv(t)
	parent := e.goal(t, nil, "Parent", f64(10))
	child := e.goal(t, &parent.ID, "Child", nil)
	grand := e.goal(t, &child.ID, "Grandchild", nil)
	for _, c := range []struct {
		g    goal.Goal
		cost float64
	}{{parent, 1}, {child, 2}, {grand, 4}} {
		task := e.task(t, nil)
		if _, err := e.s.LinkGoalTask(c.g.ID, task.ID, ""); err != nil {
			t.Fatal(err)
		}
		e.run(t, "r-"+c.g.Title, task.ID, "m", f64(c.cost), nil, true)
	}
	l, err := e.s.GoalLedger(parent.ID)
	if err != nil {
		t.Fatal(err)
	}
	if l.Own.ReportedUSD != 1 || l.Own.Runs != 1 {
		t.Fatalf("own = %+v, want $1 in one run", l.Own)
	}
	if l.Total.ReportedUSD != 7 || l.Total.Runs != 3 {
		t.Fatalf("total = %+v, want $7 in three runs", l.Total)
	}
	if len(l.Children) != 1 || l.Children[0].GoalID != child.ID || l.Children[0].Total.ReportedUSD != 6 {
		t.Fatalf("children = %+v, want the child with $6 (its own and the grandchild's)", l.Children)
	}
	if l.UsedPct == nil || math.Abs(*l.UsedPct-70) > 1e-9 || l.Level != "under" {
		t.Fatalf("usedPct = %v level = %q, want 70%% under", l.UsedPct, l.Level)
	}
	if l.Total.PlanWindowPct != nil {
		t.Fatalf("planWindowPct = %v, want nil (not measured)", *l.Total.PlanWindowPct)
	}
	// The child's budget chain reaches the parent's budget.
	chain, err := e.s.GoalBudgetChain(grand.ID)
	if err != nil || len(chain) != 1 || chain[0].GoalID != parent.ID || chain[0].CountedUSD != 7 {
		t.Fatalf("chain from the grandchild = %+v, %v", chain, err)
	}
}

func TestGoalLedger_EstimateWhenCostMissing(t *testing.T) {
	t.Parallel()
	e := newGoalSpendEnv(t)
	g := e.goal(t, nil, "G", f64(10))
	task := e.task(t, nil)
	if _, err := e.s.LinkGoalTask(g.ID, task.ID, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.SetGoalPrices([]goal.Price{{Model: "acme", OutputPerMTok: 20}}); err != nil {
		t.Fatal(err)
	}
	e.run(t, "reported", task.ID, "acme-1", f64(1.5), n64(1_000_000), true) // reported wins over an estimate
	e.run(t, "estimated", task.ID, "acme-1", nil, n64(200_000), true)       // 0.2M x $20 = $4
	e.run(t, "no-price", task.ID, "other", nil, n64(200_000), true)
	e.run(t, "no-usage", task.ID, "acme-1", nil, nil, false)
	l, err := e.s.GoalLedger(g.ID)
	if err != nil {
		t.Fatal(err)
	}
	o := l.Own
	if o.Runs != 4 || o.ReportedUSD != 1.5 || math.Abs(o.EstimatedUSD-4) > 1e-9 || o.EstimatedRuns != 1 || o.UnpricedRuns != 2 {
		t.Fatalf("own = %+v, want 4 runs, $1.50 reported, $4 estimated in 1 run, 2 unpriced", o)
	}
	if l.Level != "warn" {
		t.Fatalf("level = %q, want warn at $5.50 counted of $10", l.Level)
	}
	ps, err := e.s.GoalPrices()
	if err != nil || len(ps) != 1 || ps[0].Model != "acme" {
		t.Fatalf("prices = %+v, %v", ps, err)
	}
	if _, err := e.s.SetGoalPrices([]goal.Price{{Model: "a"}, {Model: "a"}}); !errors.Is(err, goal.ErrInvalid) {
		t.Fatalf("duplicate prices: err = %v", err)
	}
}

func TestGoalBudget_ReachedCountsEstimates(t *testing.T) {
	t.Parallel()
	e := newGoalSpendEnv(t)
	g := e.goal(t, nil, "G", f64(5))
	task := e.task(t, nil)
	if _, err := e.s.LinkGoalTask(g.ID, task.ID, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.SetGoalPrices([]goal.Price{{Model: "acme", OutputPerMTok: 10}}); err != nil {
		t.Fatal(err)
	}
	e.run(t, "r1", task.ID, "acme", f64(2), nil, true)
	if _, reached, err := e.s.GoalBudgetReached(g.ID); err != nil || reached {
		t.Fatalf("at $2 of $5: reached=%v err=%v", reached, err)
	}
	e.run(t, "r2", task.ID, "acme", nil, n64(300_000), true) // $3 estimated
	st, reached, err := e.s.GoalBudgetReached(g.ID)
	if err != nil || !reached || st.GoalID != g.ID || st.CountedUSD != 5 || st.BudgetUSD != 5 {
		t.Fatalf("at $2 reported + $3 estimated of $5: %+v reached=%v err=%v", st, reached, err)
	}
	first, err := e.s.NoteGoalBudgetAlert(g.ID, goal.BudgetStop, 5)
	if err != nil || !first {
		t.Fatalf("first alert: %v %v", first, err)
	}
	if again, _ := e.s.NoteGoalBudgetAlert(g.ID, goal.BudgetStop, 5); again {
		t.Fatal("a second alert at the same budget was new")
	}
	if raised, _ := e.s.NoteGoalBudgetAlert(g.ID, goal.BudgetStop, 8); !raised {
		t.Fatal("an alert at a new budget was not new")
	}
}
