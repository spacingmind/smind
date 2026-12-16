package runs

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/forge"
	"github.com/spacingmind/smind/internal/goal"
	"github.com/spacingmind/smind/internal/store"
)

// goalSearchForge serves goal-label searches from goalItems and every other
// search from items, counting each kind.
func (e *capacityNudgeEnv) goalSearchForge(goalItems, items []forge.Item) (goalCalls, issueCalls *int) {
	goalCalls, issueCalls = new(int), new(int)
	e.fakeForge.search = func(query string, _ int) (forge.SearchResult, error) {
		if strings.Contains(query, `label:"goal:`) {
			*goalCalls++
			return forge.SearchResult{Repo: "o/r", Items: goalItems}, nil
		}
		*issueCalls++
		return forge.SearchResult{Repo: "o/r", Items: items}, nil
	}
	return goalCalls, issueCalls
}

// addGoal creates a goal in state, linked to a task of its own in the
// workspace (a task has one goal link, so goals cannot share one).
func (e *capacityNudgeEnv) addGoal(t *testing.T, f goal.Fields, state goal.State) goal.Goal {
	t.Helper()
	g, err := e.st.CreateGoal(nil, f)
	if err != nil {
		t.Fatalf("CreateGoal: %v", err)
	}
	task, err := e.st.CreateTask(store.Task{WorkspaceID: e.ws.ID, Title: "Work for " + f.Title})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	if _, err := e.st.LinkGoalTask(g.ID, task.ID, "test"); err != nil {
		t.Fatalf("LinkGoalTask: %v", err)
	}
	for _, to := range []goal.State{goal.StateActive, state} {
		if to == goal.StateDraft || to == g.State {
			continue
		}
		if g, _, err = e.st.SetGoalState(g.ID, to); err != nil {
			t.Fatalf("SetGoalState(%s): %v", to, err)
		}
	}
	return g
}

func (e *capacityNudgeEnv) nudger() *CapacityNudger {
	now := time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)
	return NewCapacityNudger(CapacityNudgerConfig{
		Registry: e.reg,
		Forge:    func() forge.Provider { return e.fakeForge },
		Gate:     func() bool { return true },
		Now:      func() time.Time { return now },
	})
}

func TestCapacityNudge_PrefersGoalBacklog(t *testing.T) {
	t.Parallel()
	e := newCapacityNudgeEnv(t, int64Ptr(2))
	soon := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	later := e.addGoal(t, goal.Fields{Title: "Later goal"}, goal.StateActive)
	first := e.addGoal(t, goal.Fields{Title: "Ship v2", Deadline: &soon}, goal.StateActive)
	goalItems := []forge.Item{
		{Number: 40, Title: "Later work", State: "open", Labels: []string{capacityGoalLabel(later.ID)}},
		{Number: 42, Title: "Plain step", State: "open", Labels: []string{capacityGoalLabel(first.ID)}},
		{Number: 41, Title: "Urgent step", State: "open", Labels: []string{capacityGoalLabel(first.ID), "priority: P1"}},
		{Number: 43, Title: "Blocked step", State: "open", Labels: []string{capacityGoalLabel(first.ID), "blocked"}},
	}
	issues := []forge.Item{{Number: 101, Title: "Plain P1", State: "open", Labels: []string{"priority: P1"}}}
	goalCalls, issueCalls := e.goalSearchForge(goalItems, issues)

	n := e.nudger()
	if got := n.Evaluate(context.Background()); got != 1 {
		t.Fatalf("Evaluate() = %d, want 1", got)
	}
	queued := e.queuedChildEvents(t)
	if len(queued) != 1 {
		t.Fatalf("queued nudges = %d, want 1", len(queued))
	}
	msg := queued[0].Prompt
	order := []string{"#41 [goal #", "#42 [goal #", "#40 [goal #", "#101 [P1]"}
	last := -1
	for _, want := range order {
		i := strings.Index(msg, want)
		if i < 0 || i < last {
			t.Fatalf("nudge order wrong at %q (want goal items by deadline and priority, then P1):\n%s", want, msg)
		}
		last = i
	}
	if !strings.Contains(msg, "Ship v2]") || strings.Contains(msg, "#43") {
		t.Fatalf("goal title missing or blocked goal item offered:\n%s", msg)
	}
	if !strings.Contains(msg, "[P1] Urgent step") || strings.Contains(msg, "[P0]") {
		t.Fatalf("goal item priority rendered wrong:\n%s", msg)
	}
	if n.Evaluate(context.Background()); *goalCalls != 1 || *issueCalls != 2 {
		t.Fatalf("searches = %d goal, %d issue; want 1 and 2 (cached)", *goalCalls, *issueCalls)
	}
}

func TestCapacityNudge_SkipsPausedGoal(t *testing.T) {
	t.Parallel()
	e := newCapacityNudgeEnv(t, int64Ptr(2))
	zero := 0.0
	paused := e.addGoal(t, goal.Fields{Title: "Paused"}, goal.StatePaused)
	met := e.addGoal(t, goal.Fields{Title: "Met"}, goal.StateMet)
	broke := e.addGoal(t, goal.Fields{Title: "Over budget", BudgetUSD: &zero}, goal.StateActive)
	goalItems := []forge.Item{
		{Number: 50, Title: "Paused work", State: "open", Labels: []string{capacityGoalLabel(paused.ID)}},
		{Number: 51, Title: "Met work", State: "open", Labels: []string{capacityGoalLabel(met.ID)}},
		{Number: 52, Title: "Broke work", State: "open", Labels: []string{capacityGoalLabel(broke.ID)}},
	}
	issues := []forge.Item{{Number: 101, Title: "Plain P1", State: "open", Labels: []string{"priority: P1"}}}
	goalCalls, _ := e.goalSearchForge(goalItems, issues)

	if got := e.nudger().Evaluate(context.Background()); got != 1 {
		t.Fatalf("Evaluate() = %d, want 1", got)
	}
	msg := e.queuedChildEvents(t)[0].Prompt
	for _, skipped := range []string{"#50", "#51", "#52", "goal work"} {
		if strings.Contains(msg, skipped) {
			t.Fatalf("nudge offers %q of a paused, met or over-budget goal:\n%s", skipped, msg)
		}
	}
	if !strings.Contains(msg, "#101 [P1]") {
		t.Fatalf("nudge lost the P1 fallback:\n%s", msg)
	}
	if *goalCalls != 0 {
		t.Fatalf("goal searches = %d, want 0 with no goal able to take work", *goalCalls)
	}
}

func TestCapacityNudge_NoGoalsUnchanged(t *testing.T) {
	t.Parallel()
	e := newCapacityNudgeEnv(t, int64Ptr(2))
	issues := []forge.Item{
		{Number: 102, Title: "P2 one", State: "open", Labels: []string{"priority: P2"}},
		{Number: 101, Title: "P1 one", State: "open", Labels: []string{"priority: P1"}},
	}
	goalCalls, issueCalls := e.goalSearchForge(nil, issues)
	if got := e.nudger().Evaluate(context.Background()); got != 1 {
		t.Fatalf("Evaluate() = %d, want 1", got)
	}
	msg := e.queuedChildEvents(t)[0].Prompt
	want := formatCapacityNudge(2, 0, 2, []capacityCandidate{
		{item: issues[1], priority: 1},
		{item: issues[0], priority: 2},
	})
	if !strings.Contains(msg, want) {
		t.Fatalf("nudge without goals changed:\n got: %q\nwant it to hold: %q", msg, want)
	}
	if *goalCalls != 0 || *issueCalls != 2 {
		t.Fatalf("searches = %d goal, %d issue; want 0 and 2", *goalCalls, *issueCalls)
	}
}
