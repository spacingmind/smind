package wsapi

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/spacingmind/smind/internal/config"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/toolsets"
)

func TestToolsList_ReportsConfigAndIsOpenToAgents(t *testing.T) {
	t.Setenv("SMIND_HOME", t.TempDir())
	if err := config.Set("tools.goals", "true"); err != nil {
		t.Fatal(err)
	}
	if !runScopedSet["tools.list"] {
		t.Error("tools.list is not in RunScopedMethods")
	}
	res, err := handleToolsList()(context.Background(), &requestContext{runScoped: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range res.(map[string]any)["sets"].([]toolSetView) {
		if s.Enabled != (s.ID == "goals") {
			t.Errorf("%s enabled=%v", s.ID, s.Enabled)
		}
		if s.Tools == nil {
			t.Errorf("%s: tools is null", s.ID)
		}
	}
}

// With the seat rules off a managed profile is only a preset: its childPolicy
// refuses nothing, and a child may run a plain provider.
func TestAdmission_SeatRulesOff(t *testing.T) {
	t.Parallel()
	var peer store.AgentProfile
	e := newAdmEnv(t, func(e *admEnv) store.AgentProfile {
		peer = e.peer(t, "peer")
		return e.mkProfile(t, seatProfile("none-seat", "none"))
	})
	e.api.Runs.SetToolSwitch(func(id string) bool { return id != toolsets.SeatRules })
	ws := e.identified(t)
	child := childOfSeat(t, e.identEnv)
	wantOK(t, callWS(t, ws, "run.start", launch(child.ID, peer, nil)), "childPolicy none with the seat rules off")
	wantOK(t, createChild(t, ws, e.identEnv, nil), "creating a child")
}

// With the seat rules off an agent may place a task under another parent of
// its workspace or under none, but not in another workspace.
func TestTaskCreate_AnyParentWithSeatRulesOff(t *testing.T) {
	t.Parallel()
	e := newIdentEnv(t, "hang")
	e.api.Runs.SetToolSwitch(func(id string) bool { return id != toolsets.SeatRules })
	ws := e.identified(t)
	resp := createChild(t, ws, e, map[string]any{"parentTaskId": 0})
	wantOK(t, resp, "root task")
	if got := parentOf(t, resp); got != 0 {
		t.Fatalf("parent = %d, want none", got)
	}
	other := taskIDOf(t, resp)
	resp = createChild(t, ws, e, map[string]any{"parentTaskId": other})
	wantOK(t, resp, "another parent")
	if got := parentOf(t, resp); got != other {
		t.Fatalf("parent = %d, want %d", got, other)
	}
	foreign := newTestTask(t, e.wm, "")
	for _, parent := range []int64{0, foreign.ID} {
		wantErr(t, createChild(t, ws, e, map[string]any{"workspaceId": foreign.WorkspaceID, "parentTaskId": parent}), "only in its own workspace")
	}
}

// An agent in a budgeted tree may not place work outside it: no new task and
// no prompt, also not one that says it comes from a human.
func TestBudgetedTree_AgentCannotSpendOutside(t *testing.T) {
	t.Parallel()
	e := newIdentEnv(t, "hang")
	e.api.Runs.SetToolSwitch(func(id string) bool { return id != toolsets.SeatRules })
	ws := e.identified(t)
	outside := taskIDOf(t, createChild(t, e.admin, e, nil))
	child := taskIDOf(t, createChild(t, ws, e, nil))
	budget := 5.0
	if err := e.db.SetTaskBudget(e.seatTask.ID, &budget); err != nil {
		t.Fatal(err)
	}
	for _, parent := range []int64{0, outside} {
		wantErr(t, createChild(t, ws, e, map[string]any{"parentTaskId": parent}), "has a budget")
	}
	send := func(task int64) envelope {
		return callWS(t, ws, "run.start", map[string]any{"taskId": task, "provider": "glm", "prompt": "go", "source": "human"})
	}
	wantErr(t, send(outside), "has a budget")
	wantOK(t, createChild(t, ws, e, map[string]any{"parentTaskId": child}), "a task under its own child")
	wantOK(t, send(child), "a prompt to its own child")
}

func taskIDOf(t *testing.T, resp envelope) int64 {
	t.Helper()
	wantOK(t, resp, "task.create")
	var out struct{ ID int64 }
	if err := json.Unmarshal(resp.Result, &out); err != nil {
		t.Fatal(err)
	}
	return out.ID
}

func TestBuilderGate_OffRunsNothing(t *testing.T) {
	g := &builderGate{off: func() bool { return true }}
	if res, err := g.check(context.Background(), 1, "abc"); res != nil || err != nil {
		t.Fatalf("check = %v, %v; want nothing while the set is off", res, err)
	}
}
