package wsapi

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/goal"
	"github.com/spacingmind/smind/internal/store"
)

// runnerEnv is a store with one workspace and a goal runner over it.
type runnerEnv struct {
	db     *store.Store
	ws     store.Workspace
	r      *goalRunner
	kicked int
	poked  int
}

func newRunnerEnv(t *testing.T) *runnerEnv {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "smind.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	ws, err := db.CreateWorkspace(store.Workspace{Path: "/r", Title: "r", RoutingPolicy: "hard"})
	if err != nil {
		t.Fatal(err)
	}
	e := &runnerEnv{db: db, ws: ws}
	e.r = newGoalRunner(db, func() { e.kicked++ }, func() { e.poked++ })
	return e
}

// active makes an active goal with a task of the workspace linked to it.
func (e *runnerEnv) active(t *testing.T, f goal.Fields) (goal.Goal, store.Task) {
	t.Helper()
	g, err := e.db.CreateGoal(nil, f)
	if err != nil {
		t.Fatal(err)
	}
	if g, _, err = e.db.SetGoalState(g.ID, goal.StateActive); err != nil {
		t.Fatal(err)
	}
	task, err := e.db.CreateTask(store.Task{WorkspaceID: e.ws.ID, Title: "t", Status: "created"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.db.LinkGoalTask(g.ID, task.ID, "test"); err != nil {
		t.Fatal(err)
	}
	return g, task
}

func (e *runnerEnv) passes(t *testing.T, id int64) []store.GoalPass {
	t.Helper()
	ps, err := e.db.ListGoalPasses(id, 0)
	if err != nil {
		t.Fatal(err)
	}
	return ps
}

func (e *runnerEnv) state(t *testing.T, id int64) goal.State {
	t.Helper()
	g, err := e.db.GetGoal(id)
	if err != nil {
		t.Fatal(err)
	}
	return g.State
}

func (e *runnerEnv) openStalled(t *testing.T, id int64) int {
	t.Helper()
	decs, err := e.db.ListGoalDecisions(id)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, d := range decs {
		if d.Kind == goal.DecisionStalled && d.State == goal.DecisionOpen {
			n++
		}
	}
	return n
}

// run records a finished run on taskID for its goal, with a reported cost.
func (e *runnerEnv) run(t *testing.T, id string, taskID int64, status string, cost float64) {
	t.Helper()
	at := time.Now().UTC()
	if _, err := e.db.CreateRun(store.Run{ID: id, TaskID: taskID, Provider: "codex", Prompt: "p", Status: status, StartedAt: at.Add(-time.Minute), FinishedAt: &at}); err != nil {
		t.Fatal(err)
	}
	m := "gpt"
	if err := e.db.UpsertRunUsage(store.RunUsage{RunID: id, TaskID: taskID, Provider: "codex", Model: &m, CostUSD: &cost, Source: "test"}); err != nil {
		t.Fatal(err)
	}
	gid, ok, err := e.db.GoalForTask(taskID)
	if err != nil || !ok {
		t.Fatalf("goal for task: %v, %v", ok, err)
	}
	if err := e.db.RecordGoalRun(id, gid, taskID); err != nil {
		t.Fatal(err)
	}
}

func TestGoalRunner_StopsOnBudget(t *testing.T) {
	e := newRunnerEnv(t)
	budget := 1.0
	g, task := e.active(t, goal.Fields{Title: "Grow signups", BudgetUSD: &budget})
	e.run(t, "r1", task.ID, "done", 2)
	if n := e.r.passAll(context.Background(), goal.PassTick); n != 1 {
		t.Fatalf("recorded %d passes, want 1", n)
	}
	ps := e.passes(t, g.ID)
	if ps[0].Outcome != goal.PassBudget || ps[0].Reason == "" {
		t.Fatalf("pass = %+v, want a budget stop with a reason", ps[0])
	}
	if e.kicked != 0 {
		t.Fatal("a goal at its budget woke work")
	}
	// The goal stays active, so raising the budget lets the next pass go on.
	if e.state(t, g.ID) != goal.StateActive {
		t.Fatalf("state = %s, want active", e.state(t, g.ID))
	}
}

func TestGoalRunner_MissesAfterDeadline(t *testing.T) {
	e := newRunnerEnv(t)
	past := time.Now().Add(-time.Hour)
	g, _ := e.active(t, goal.Fields{Title: "Launch", Deadline: &past})
	e.r.passAll(context.Background(), goal.PassEvent)
	if s := e.state(t, g.ID); s != goal.StateMissed {
		t.Fatalf("state = %s, want missed", s)
	}
	if ps := e.passes(t, g.ID); len(ps) != 1 || ps[0].Outcome != goal.PassDeadline || ps[0].Reason == "" {
		t.Fatalf("passes = %+v, want one deadline pass with a reason", ps)
	}
}

func TestGoalRunner_RespectsLineStop(t *testing.T) {
	e := newRunnerEnv(t)
	past := time.Now().Add(-time.Hour)
	g, _ := e.active(t, goal.Fields{Title: "Launch", Deadline: &past})
	if _, _, err := e.db.PullLineStop(e.ws.ID, "human", "hold everything", time.Now()); err != nil {
		t.Fatal(err)
	}
	if n := e.r.passAll(context.Background(), goal.PassTick); n != 0 {
		t.Fatalf("recorded %d passes under a line stop, want 0", n)
	}
	if s := e.state(t, g.ID); s != goal.StateActive {
		t.Fatalf("state = %s, want active: the loop must not run while the line is stopped", s)
	}
	// A paused goal is never passed either.
	if err := e.db.ReleaseLineStop(e.ws.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.db.SetGoalState(g.ID, goal.StatePaused); err != nil {
		t.Fatal(err)
	}
	if n := e.r.passAll(context.Background(), goal.PassTick); n != 0 || len(e.passes(t, g.ID)) != 0 {
		t.Fatalf("a paused goal was passed")
	}
}

func TestGoalRunner_PausesWhenStalled(t *testing.T) {
	e := newRunnerEnv(t)
	g, _ := e.active(t, goal.Fields{Title: "Grow signups"})
	ctx := context.Background()
	// The first pass sees the linked task as progress; then N=3 quiet hourly
	// passes pause the goal. Quiet event passes in between do not count.
	e.r.passAll(ctx, goal.PassTick)
	for i := 0; i < 2; i++ {
		e.r.passAll(ctx, goal.PassTick)
		e.r.passAll(ctx, goal.PassEvent)
		if s := e.state(t, g.ID); s != goal.StateActive {
			t.Fatalf("after %d quiet passes state = %s, want active", i+1, s)
		}
	}
	e.r.passAll(ctx, goal.PassTick)
	if s := e.state(t, g.ID); s != goal.StatePaused {
		t.Fatalf("state = %s, want paused after 3 quiet passes", s)
	}
	ps := e.passes(t, g.ID)
	if ps[0].Outcome != goal.PassStalled || ps[0].Reason == "" || len(ps) != 4 {
		t.Fatalf("passes = %+v, want 4 tick passes ending in a stall", ps)
	}
	if e.openStalled(t, g.ID) != 1 || e.poked != 1 {
		t.Fatalf("stalled decisions = %d, inbox pokes = %d; want 1 and 1", e.openStalled(t, g.ID), e.poked)
	}
	// Keeping it going resumes the goal and starts a new count.
	decs, _ := e.db.ListGoalDecisions(g.ID)
	if _, err := e.db.AnswerGoalDecision(decs[0].ID, "continue", "human"); err != nil {
		t.Fatal(err)
	}
	e.r.passAll(ctx, goal.PassTick)
	if s := e.state(t, g.ID); s != goal.StateActive {
		t.Fatalf("state = %s after keep going and one pass, want active", s)
	}
}

func TestGoalRunner_PausesAfterFailedRuns(t *testing.T) {
	e := newRunnerEnv(t)
	g, task := e.active(t, goal.Fields{Title: "Grow signups"})
	for _, id := range []string{"a", "b", "c"} {
		e.run(t, id, task.ID, "error", 0.1)
	}
	e.r.passAll(context.Background(), goal.PassEvent)
	if s := e.state(t, g.ID); s != goal.StatePaused {
		t.Fatalf("state = %s, want paused after %d failed runs", s, goal.FailedRunsStop)
	}
	if ps := e.passes(t, g.ID); len(ps) != 1 || ps[0].Outcome != goal.PassFailures {
		t.Fatalf("passes = %+v, want one failures pass", ps)
	}
	if e.openStalled(t, g.ID) != 1 {
		t.Fatal("no stalled decision raised")
	}
}

func TestGoalRunner_SinglePassPerTick(t *testing.T) {
	e := newRunnerEnv(t)
	a, _ := e.active(t, goal.Fields{Title: "A"})
	b, _ := e.active(t, goal.Fields{Title: "B"})
	// Hold the pass inside its first goal, and pass again meanwhile: the
	// second call must return without passing.
	inside, release := make(chan struct{}), make(chan struct{})
	place := e.r.workspaces
	first := true
	e.r.workspaces = func(id int64) ([]int64, error) {
		if first {
			first = false
			close(inside)
			<-release
		}
		return place(id)
	}
	done := make(chan int)
	go func() { done <- e.r.passAll(context.Background(), goal.PassTick) }()
	<-inside
	if n := e.r.passAll(context.Background(), goal.PassTick); n != 0 {
		t.Fatalf("a pass during a pass recorded %d, want 0", n)
	}
	close(release)
	if n := <-done; n != 2 {
		t.Fatalf("the tick recorded %d passes, want one per goal", n)
	}
	if len(e.passes(t, a.ID)) != 1 || len(e.passes(t, b.ID)) != 1 {
		t.Fatal("want exactly one pass per goal")
	}
	// Kicks never block and fold into one.
	for i := 0; i < 5; i++ {
		e.r.Kick()
	}
	if len(e.r.kick) != 1 {
		t.Fatalf("pending kicks = %d, want 1", len(e.r.kick))
	}
}

func TestGoalRunner_WakesPlanApplier(t *testing.T) {
	e := newRunnerEnv(t)
	g, _ := e.active(t, goal.Fields{Title: "A"})
	e.r.planLeftFn = func(id int64) (bool, error) { return id == g.ID, nil }
	e.r.passAll(context.Background(), goal.PassTick)
	if e.kicked != 1 {
		t.Fatalf("plan applier kicked %d times, want 1", e.kicked)
	}
	if ps := e.passes(t, g.ID); ps[0].Next == "" {
		t.Fatalf("pass = %+v, want the woken work named", ps[0])
	}
}
