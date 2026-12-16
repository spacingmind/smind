package runs

import (
	"errors"
	"testing"

	"github.com/spacingmind/smind/internal/goal"
	"github.com/spacingmind/smind/internal/store"
)

// activeGoal creates an active goal with weight and links each task to it.
func (e *treeGuardEnv) activeGoal(t *testing.T, title string, weight int, tasks ...store.Task) goal.Goal {
	t.Helper()
	g, err := e.st.CreateGoal(nil, goal.Fields{Title: title, Weight: &weight})
	if err != nil {
		t.Fatal(err)
	}
	if g, _, err = e.st.SetGoalState(g.ID, goal.StateActive); err != nil {
		t.Fatal(err)
	}
	for _, task := range tasks {
		if _, err := e.st.LinkGoalTask(g.ID, task.ID, "local"); err != nil {
			t.Fatal(err)
		}
	}
	return g
}

func asGoalShareBusy(t *testing.T, err error, goalID int64) *GoalShareBusyError {
	t.Helper()
	var gse *GoalShareBusyError
	if !errors.As(err, &gse) || gse.GoalID != goalID {
		t.Fatalf("err = %v, want *GoalShareBusyError for goal %d", err, goalID)
	}
	return gse
}

// Two active goals weighted 3 and 1 share 4 run slots as 3 and 1: an agent
// run beyond a goal's share waits, the other goal keeps its own share, and
// the Human's run never waits.
func TestQuotaShare_WaitsBeyondShare(t *testing.T) {
	t.Parallel()
	e := newTreeGuardEnv(t, 6, false)
	e.reg.SetMaxConcurrentRunsPerTree(10)
	e.reg.SetGoalShare(4, 0)
	big := e.activeGoal(t, "Grow revenue", 3, e.tasks[0], e.tasks[1], e.tasks[2], e.tasks[3])
	small := e.activeGoal(t, "Tidy the docs", 1, e.tasks[4], e.tasks[5])

	for i := 0; i < 3; i++ {
		if _, err := e.send(t, e.tasks[i].ID, store.ChatQueueSourceAgent); err != nil {
			t.Fatalf("agent run %d within the big goal's share: %v", i+1, err)
		}
	}
	_, err := e.send(t, e.tasks[3].ID, store.ChatQueueSourceAgent)
	gse := asGoalShareBusy(t, err, big.ID)
	if gse.Running != 3 || gse.Slots != 3 || gse.Spend {
		t.Fatalf("refusal = %+v, want 3 of 3 run slots", gse)
	}
	if gse.RPCCode() != "goal_share_busy" {
		t.Fatalf("RPCCode = %q", gse.RPCCode())
	}

	if _, err := e.send(t, e.tasks[4].ID, store.ChatQueueSourceAutomation); err != nil {
		t.Fatalf("the small goal's first run: %v, want its own share", err)
	}
	asGoalShareBusy(t, mustErr(e.send(t, e.tasks[5].ID, store.ChatQueueSourceOrchestrator)), small.ID)

	if _, err := e.send(t, e.tasks[3].ID, store.ChatQueueSourceHuman); err != nil {
		t.Fatalf("Human run beyond the share: %v, want allowed", err)
	}

	// Off: no share is enforced.
	e.reg.SetGoalShare(0, 0)
	if _, err := e.send(t, e.tasks[5].ID, store.ChatQueueSourceAgent); err != nil {
		t.Fatalf("shares off: %v, want allowed", err)
	}
}

// Pausing a goal releases its share: the other active goal gets every slot.
func TestQuotaShare_PausedReleases(t *testing.T) {
	t.Parallel()
	e := newTreeGuardEnv(t, 3, false)
	e.reg.SetMaxConcurrentRunsPerTree(10)
	e.reg.SetGoalShare(2, 0)
	first := e.activeGoal(t, "Grow revenue", 1, e.tasks[0], e.tasks[1])
	second := e.activeGoal(t, "Tidy the docs", 1, e.tasks[2])

	if _, err := e.send(t, e.tasks[0].ID, store.ChatQueueSourceAgent); err != nil {
		t.Fatalf("first goal's run: %v", err)
	}
	asGoalShareBusy(t, mustErr(e.send(t, e.tasks[1].ID, store.ChatQueueSourceAgent)), first.ID)

	if _, _, err := e.st.SetGoalState(second.ID, goal.StatePaused); err != nil {
		t.Fatal(err)
	}
	if _, err := e.send(t, e.tasks[1].ID, store.ChatQueueSourceAgent); err != nil {
		t.Fatalf("after the other goal paused: %v, want its share released", err)
	}
	// A paused goal holds no share, so its own runs are not counted here.
	if _, err := e.send(t, e.tasks[2].ID, store.ChatQueueSourceAgent); err != nil {
		t.Fatalf("paused goal's run: %v, want no share check", err)
	}
}

// With a daily goal spend set, a goal that spent its part today waits; the
// other goal keeps its part.
func TestQuotaShare_DailySpend(t *testing.T) {
	t.Parallel()
	e := newTreeGuardEnv(t, 2, false)
	e.reg.SetMaxConcurrentRunsPerTree(10)
	e.reg.SetGoalShare(0, 10)
	first := e.activeGoal(t, "Grow revenue", 1, e.tasks[0])
	e.activeGoal(t, "Tidy the docs", 1, e.tasks[1])

	e.goalSpend(t, first, e.tasks[0].ID, "spent-today", 5)
	gse := asGoalShareBusy(t, mustErr(e.send(t, e.tasks[0].ID, store.ChatQueueSourceAgent)), first.ID)
	if !gse.Spend || gse.SpentUSD != 5 || gse.ShareUSD != 5 {
		t.Fatalf("refusal = %+v, want $5 of a $5 daily share", gse)
	}
	if _, err := e.send(t, e.tasks[1].ID, store.ChatQueueSourceAgent); err != nil {
		t.Fatalf("other goal under its daily share: %v", err)
	}
}

func mustErr(_ StartOutcome, err error) error { return err }
