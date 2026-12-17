package store

import (
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/goal"
)

// finishedRun records a finished run of status for taskID's goal.
func (e goalSpendEnv) finishedRun(t *testing.T, id string, taskID int64, status string, at time.Time) {
	t.Helper()
	if _, err := e.s.CreateRun(Run{ID: id, TaskID: taskID, Provider: "codex", Prompt: "p", Status: status, StartedAt: at.Add(-time.Minute), FinishedAt: &at}); err != nil {
		t.Fatal(err)
	}
	gid, ok, err := e.s.GoalForTask(taskID)
	if err != nil || !ok {
		t.Fatalf("goal for task %d: %v, %v", taskID, ok, err)
	}
	if err := e.s.RecordGoalRun(id, gid, taskID); err != nil {
		t.Fatal(err)
	}
}

func TestGoalPasses_RecordAndList(t *testing.T) {
	e := newGoalSpendEnv(t)
	g := e.goal(t, nil, "Grow signups", nil)
	v := 2.5
	for i, o := range []goal.PassOutcome{goal.PassProgress, goal.PassNoProgress} {
		if _, err := e.s.RecordGoalPass(GoalPass{GoalID: g.ID, Trigger: goal.PassTick, Outcome: o, Reason: "r", Mark: goal.Mark{LinkedTasks: i, CriteriaValue: &v}}); err != nil {
			t.Fatal(err)
		}
	}
	ps, err := e.s.ListGoalPasses(g.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(ps) != 2 || ps[0].Outcome != goal.PassNoProgress || ps[0].Mark.LinkedTasks != 1 || ps[0].Mark.CriteriaValue == nil || *ps[0].Mark.CriteriaValue != 2.5 {
		t.Fatalf("passes = %+v, want the newest first with its mark", ps)
	}
	if ps, err := e.s.ListGoalPasses(g.ID, 1); err != nil || len(ps) != 1 {
		t.Fatalf("limit 1: %d passes, %v", len(ps), err)
	}
}

func TestGoalMark_CountsWork(t *testing.T) {
	e := newGoalSpendEnv(t)
	g := e.goal(t, nil, "Grow signups", nil)
	m, err := e.s.GoalMark(g.ID)
	if err != nil || m != (goal.Mark{}) {
		t.Fatalf("new goal mark = %+v, %v; want zero", m, err)
	}
	task := e.task(t, nil)
	if _, err := e.s.LinkGoalTask(g.ID, task.ID, "test"); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	e.finishedRun(t, "r1", task.ID, "done", now)
	e.finishedRun(t, "r2", task.ID, "error", now)
	if m, err = e.s.GoalMark(g.ID); err != nil {
		t.Fatal(err)
	}
	if m.LinkedTasks != 1 || m.RunsDone != 1 || m.PlanItems != 0 {
		t.Fatalf("mark = %+v, want 1 task and 1 run done", m)
	}
}

func TestGoalFailedRuns_CountsFromNewest(t *testing.T) {
	e := newGoalSpendEnv(t)
	g := e.goal(t, nil, "Grow signups", nil)
	task := e.task(t, nil)
	if _, err := e.s.LinkGoalTask(g.ID, task.ID, "test"); err != nil {
		t.Fatal(err)
	}
	t0 := time.Now().UTC().Add(-time.Hour)
	e.finishedRun(t, "a", task.ID, "error", t0)
	e.finishedRun(t, "b", task.ID, "done", t0.Add(time.Minute))
	e.finishedRun(t, "c", task.ID, "error", t0.Add(2*time.Minute))
	e.finishedRun(t, "d", task.ID, "error", t0.Add(3*time.Minute))
	if n, err := e.s.GoalFailedRuns(g.ID, time.Time{}); err != nil || n != 2 {
		t.Fatalf("failed in a row = %d, %v; want 2 (a done run ends the count)", n, err)
	}
	if n, err := e.s.GoalFailedRuns(g.ID, t0.Add(150*time.Second)); err != nil || n != 1 {
		t.Fatalf("failed since = %d, %v; want 1", n, err)
	}
}

func TestAnswerGoalDecision_StalledContinueResumes(t *testing.T) {
	e := newGoalSpendEnv(t)
	g := e.goal(t, nil, "Grow signups", nil)
	if _, _, err := e.s.SetGoalState(g.ID, goal.StateActive); err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.s.SetGoalState(g.ID, goal.StatePaused); err != nil {
		t.Fatal(err)
	}
	d, err := e.s.RaiseGoalDecision(g.ID, goal.NewDecision{Kind: goal.DecisionStalled, Question: "Keep going?"}, "goal runner")
	if err != nil {
		t.Fatal(err)
	}
	ans, err := e.s.AnswerGoalDecision(d.ID, "continue", "human")
	if err != nil {
		t.Fatal(err)
	}
	if ans.Goal.State != goal.StateActive {
		t.Fatalf("state = %s, want active after keep going", ans.Goal.State)
	}
}
