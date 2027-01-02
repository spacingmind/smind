package wsapi

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/config"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner"
	"github.com/spacingmind/smind/internal/testutil"
	"github.com/spacingmind/smind/internal/toolsets"
)

// onlySets is a switch with just these sets on.
func onlySets(ids ...string) func(string) bool {
	return func(id string) bool { return slices.Contains(ids, id) }
}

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
		if want := slices.Contains([]string{toolsets.FullAuto, toolsets.AnyWorkspace, toolsets.AutoContinue, toolsets.PermissionAnswers, toolsets.Workspaces, toolsets.Terminals}, s.ID); s.Loosens != want || (want && s.Confirm == "") {
			t.Errorf("%s: loosens=%v confirm=%q, want loosens=%v and a sentence to confirm", s.ID, s.Loosens, s.Confirm, want)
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
	e.api.Runs.SetToolSwitch(onlySets())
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

// With any-workspace on an agent creates tasks in another workspace: a root task
// unless it names a parent there.
func TestTaskCreate_AnyWorkspace(t *testing.T) {
	testutil.Integration(t)
	t.Parallel()
	e := newIdentEnv(t, "hang")
	e.api.Runs.SetToolSwitch(onlySets(toolsets.AnyWorkspace))
	ws := e.identified(t)
	foreign := newTestTask(t, e.wm, "")
	create := func(extra map[string]any) envelope {
		params := map[string]any{"workspaceId": foreign.WorkspaceID}
		for k, v := range extra {
			params[k] = v
		}
		return createChild(t, ws, e, params)
	}
	for name, c := range map[string]struct {
		extra  map[string]any
		parent int64
	}{
		"no parent named": {nil, 0},
		"parent 0":        {map[string]any{"parentTaskId": 0}, 0},
		"a parent there":  {map[string]any{"parentTaskId": foreign.ID}, foreign.ID},
	} {
		resp := create(c.extra)
		task, err := e.db.GetTask(taskIDOf(t, resp))
		if err != nil {
			t.Fatal(err)
		}
		if got := parentOf(t, resp); got != c.parent || task.WorkspaceID != foreign.WorkspaceID {
			t.Errorf("%s: parent = %d in workspace %d, want %d in %d", name, got, task.WorkspaceID, c.parent, foreign.WorkspaceID)
		}
	}
	// In its own workspace the default parent is still its own task.
	if got := parentOf(t, createChild(t, ws, e, nil)); got != e.seatTask.ID {
		t.Errorf("own workspace: parent = %d, want %d", got, e.seatTask.ID)
	}

	// The seat rules keep a task under its creator, so none elsewhere.
	e.api.Runs.SetToolSwitch(onlySets(toolsets.AnyWorkspace, toolsets.SeatRules))
	wantErr(t, create(nil), "must be your own task")
	wantErr(t, create(map[string]any{"parentTaskId": foreign.ID}), "must be your own task")

	// A budget holds its tree's work in the tree.
	e.api.Runs.SetToolSwitch(onlySets(toolsets.AnyWorkspace))
	budget := 5.0
	if err := e.db.SetTaskBudget(e.seatTask.ID, &budget); err != nil {
		t.Fatal(err)
	}
	wantErr(t, create(nil), "has a budget")
	wantErr(t, create(map[string]any{"parentTaskId": foreign.ID}), "has a budget")
}

// With any-workspace on an agent reads archived history outside its own tasks.
func TestAdmission_ArchivedReadsWithAnyWorkspace(t *testing.T) {
	testutil.Integration(t)
	t.Parallel()
	e := newIdentEnv(t, "hang")
	ws := e.identified(t)
	foreign := newTestTask(t, e.wm, "")
	seedArchivedRun(t, e.db, "r-foreign", foreign.ID, 0)
	if _, err := e.wm.ArchiveTask(foreign.ID); err != nil {
		t.Fatal(err)
	}
	reads := map[string]map[string]any{
		"task.list": {"workspaceId": foreign.WorkspaceID, "archived": true},
		"task.tree": {"workspaceId": foreign.WorkspaceID, "includeArchived": true},
		"run.list":  {"taskId": foreign.ID},
		"run.logs":  {"runId": "r-foreign"},
	}
	for method, params := range reads {
		wantForbidden(t, callWS(t, ws, method, params), "outside your own task subtree")
	}
	e.api.Runs.SetToolSwitch(onlySets(toolsets.AnyWorkspace))
	for method, params := range reads {
		wantOK(t, callWS(t, ws, method, params), method)
	}
}

// With full-auto on an agent may switch a live run to an auto-approving mode
// and turn auto-accept on; off, the refusal says how a person allows it.
func TestRunSetPermissionMode_FullAuto(t *testing.T) {
	testutil.Integration(t)
	t.Parallel()
	for _, source := range []string{store.ChatQueueSourceAgent, store.ChatQueueSourceOrchestrator} {
		t.Run(source, func(t *testing.T) {
			t.Parallel()
			wm, db := newTestWorkspaceManager(t)
			task := newTestTask(t, wm, "hang")
			runner := taskrunner.New(wm, taskrunner.WithACPCommand(taskrunner.ProviderGLM, []string{fakeACPAgentPath, "modes:session"}))
			api, err := New(wm, newTestAccountsRegistry(t), runner, db, "tok")
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(api.Close)
			srv := httptest.NewServer(api.Handler)
			t.Cleanup(srv.Close)
			ws := dialWS(t, srv, "tok")
			runID := startRun(t, ws, map[string]any{"taskId": task.ID, "provider": "glm", "prompt": "hi"}).RunID

			mode := map[string]any{"runId": runID, "modeId": "bypass_permissions", "source": source}
			accept := map[string]any{"runId": runID, "autoAccept": true, "source": source}
			for _, params := range []map[string]any{mode, accept} {
				wantErr(t, callWS(t, ws, "run.setPermissionMode", params), "smind tools enable full-auto")
			}
			api.Runs.SetToolSwitch(onlySets(toolsets.FullAuto))
			wantOK(t, callWS(t, ws, "run.setPermissionMode", accept), "autoAccept with full-auto on")
			// The session comes up shortly after run.start returns.
			resp := callWS(t, ws, "run.setPermissionMode", mode)
			for end := time.Now().Add(5 * time.Second); resp.Error != nil && time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
				resp = callWS(t, ws, "run.setPermissionMode", mode)
			}
			wantOK(t, resp, "auto-approving mode with full-auto on")
		})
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
