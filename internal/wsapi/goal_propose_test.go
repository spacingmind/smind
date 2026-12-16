package wsapi

import (
	"context"
	"encoding/json"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/goal"
	"github.com/spacingmind/smind/internal/permpolicy"
	"github.com/spacingmind/smind/internal/store"
)

// chiefEnv is a store with one task and two runs on it: one of the
// chief-of-staff profile and one of another profile.
type chiefEnv struct {
	db     *store.Store
	hs     map[string]handlerFunc
	goals  map[string]handlerFunc
	chief  *requestContext
	other  *requestContext
	pokes  int
	goalID int64
}

func newChiefEnv(t *testing.T) *chiefEnv {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "smind.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	ws, err := db.CreateWorkspace(store.Workspace{Title: "repo", Path: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	task, err := db.CreateTask(store.Task{WorkspaceID: ws.ID, Title: "weigh the goals"})
	if err != nil {
		t.Fatal(err)
	}
	run := func(id, profile string) *requestContext {
		p, err := db.CreateAgentProfile(store.AgentProfile{Name: profile, Provider: "claude-native", Model: "claude-sonnet-5-5", PermissionMode: "default"})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.CreateRun(store.Run{ID: id, TaskID: task.ID, Provider: "claude-native", Prompt: "weigh", Status: "running", StartedAt: time.Now(), PermissionMode: "default", ProfileID: p.ID}); err != nil {
			t.Fatal(err)
		}
		return &requestContext{local: true, runScoped: true, ident: runIdentity{taskID: task.ID, runID: id}}
	}
	e := &chiefEnv{db: db, goals: goalHandlers(db), chief: run("cos-run", goal.ChiefOfStaffSeat), other: run("lead-run", "lead")}
	e.hs = goalSeatHandlers(db, func() { e.pokes++ })
	g, err := db.CreateGoal(nil, goal.Fields{Title: "Grow the newsletter"})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := db.SetGoalState(g.ID, goal.StateActive); err != nil {
		t.Fatal(err)
	}
	e.goalID = g.ID
	return e
}

func (e *chiefEnv) call(rc *requestContext, hs map[string]handlerFunc, method string, params any) (any, error) {
	raw, _ := json.Marshal(params)
	return hs[method](context.Background(), rc, raw)
}

// TestChiefOfStaff_ProposesPriority: the seat's run raises a priority and a
// quota decision that wait in the Inbox; a quota answer sets the budget, and
// no other caller may propose.
func TestChiefOfStaff_ProposesPriority(t *testing.T) {
	t.Parallel()
	e := newChiefEnv(t)
	res, err := e.call(e.chief, e.hs, "goal.propose", map[string]any{"goalId": e.goalID, "kind": "priority", "question": "Put Grow the newsletter first? It has the nearest deadline."})
	if err != nil {
		t.Fatalf("priority proposal: %v", err)
	}
	pd := res.(map[string]any)["decision"].(store.GoalDecision)
	if pd.Kind != goal.DecisionPriority || pd.State != goal.DecisionOpen || pd.RaisedBy != "chief of staff run cos-run" {
		t.Fatalf("priority decision = %+v", pd)
	}
	budget := 40.0
	res, err = e.call(e.chief, e.hs, "goal.propose", map[string]any{"goalId": e.goalID, "kind": "quota", "question": "Give Grow the newsletter $40 of this week's quota?", "budgetUsd": budget})
	if err != nil {
		t.Fatalf("quota proposal: %v", err)
	}
	qd := res.(map[string]any)["decision"].(store.GoalDecision)
	if e.pokes != 2 {
		t.Errorf("inbox pokes = %d, want 2", e.pokes)
	}
	open, err := e.db.ListOpenGoalDecisions()
	if err != nil || len(open) != 2 {
		t.Fatalf("open decisions = %+v (%v), want the two proposals", open, err)
	}
	// The proposal changed nothing: the budget is still unset.
	if g, _ := e.db.GetGoal(e.goalID); g.BudgetUSD != nil {
		t.Fatalf("budget after the proposal = %v, want unset until the Human answers", *g.BudgetUSD)
	}
	ans, err := e.db.AnswerGoalDecision(qd.ID, "accept", "human")
	if err != nil || ans.Goal.BudgetUSD == nil || *ans.Goal.BudgetUSD != budget {
		t.Fatalf("accepting the quota = %+v (%v), want budget %v", ans.Goal, err, budget)
	}

	for name, tc := range map[string]struct {
		rc     *requestContext
		params map[string]any
		code   string
	}{
		"another profile's run":  {e.other, map[string]any{"goalId": e.goalID, "kind": "priority", "question": "Me first?"}, codeForbidden},
		"the Human":              {&requestContext{local: true}, map[string]any{"goalId": e.goalID, "kind": "priority", "question": "First?"}, codeForbidden},
		"no request context":     {nil, map[string]any{"goalId": e.goalID, "kind": "priority", "question": "First?"}, codeForbidden},
		"a budget decision":      {e.chief, map[string]any{"goalId": e.goalID, "kind": "budget", "question": "Raise it?", "budgetUsd": 99}, codeInvalid},
		"a stalled decision":     {e.chief, map[string]any{"goalId": e.goalID, "kind": "stalled", "question": "Stop it?"}, codeInvalid},
		"a quota with no budget": {e.chief, map[string]any{"goalId": e.goalID, "kind": "quota", "question": "More?"}, codeInvalid},
	} {
		if _, err := e.call(tc.rc, e.hs, "goal.propose", tc.params); goalErrCode(err) != tc.code {
			t.Errorf("%s: %v, want %s", name, err, tc.code)
		}
	}
	if open, _ := e.db.ListOpenGoalDecisions(); len(open) != 1 {
		t.Fatalf("open decisions after the refused calls = %d, want only the priority proposal", len(open))
	}
}

// TestChiefOfStaff_CannotCreateGoal: the seat reads goals, ledgers and
// digests, and every goal, budget and grant write stays Human-only.
func TestChiefOfStaff_CannotCreateGoal(t *testing.T) {
	t.Parallel()
	e := newChiefEnv(t)
	writes := map[string]any{
		"goal.create":   map[string]any{"goal": map[string]any{"title": "seat goal"}},
		"goal.edit":     map[string]any{"id": e.goalID, "edit": map[string]any{"budgetUsd": 500}},
		"goal.setState": map[string]any{"id": e.goalID, "state": "paused"},
		"goal.import":   map[string]any{"yaml": "goals:\n  - title: seat goal\n"},
	}
	for m, params := range writes {
		if _, err := e.call(e.chief, e.goals, m, params); goalErrCode(err) != codeForbidden {
			t.Errorf("%s by the Chief of Staff: %v, want forbidden", m, err)
		}
	}
	for _, m := range []string{"goal.create", "goal.edit", "goal.setState", "goal.import", "goal.linkTask", "goal.unlinkTask", "goal.setPrices", "goal.runCriteria", "permission.grants.revoke", "chat.sendGrant.create"} {
		if slices.Contains(RunScopedMethods, m) {
			t.Errorf("%s is run-scoped: the seat could call it", m)
		}
	}
	for _, m := range []string{"goal.create", "goal.edit", "goal.setState", "goal.setPrices"} {
		if !slices.Contains(permpolicy.HumanOnlyRPCs, m) {
			t.Errorf("%s is not Human-only", m)
		}
	}
	gs, err := e.db.ListGoals(store.GoalFilter{})
	if err != nil || len(gs) != 1 || gs[0].BudgetUSD != nil || gs[0].State != goal.StateActive {
		t.Fatalf("goals after the refused writes = %+v (%v)", gs, err)
	}

	// It reads every goal with its ledger, and the digests.
	for _, m := range []string{"goal.get", "goal.list", "goal.digests"} {
		if !slices.Contains(RunScopedMethods, m) {
			t.Errorf("%s is not run-scoped: the seat cannot read it", m)
		}
	}
	res, err := e.call(e.chief, e.goals, "goal.get", map[string]any{"id": e.goalID})
	if err != nil {
		t.Fatalf("goal.get: %v", err)
	}
	b, _ := json.Marshal(res)
	var got struct {
		Spend struct {
			GoalID int64 `json:"goalId"`
		} `json:"spend"`
	}
	if err := json.Unmarshal(b, &got); err != nil || got.Spend.GoalID != e.goalID {
		t.Fatalf("goal.get = %s, want the goal's ledger", b)
	}
	if _, _, err := e.db.SaveGoalDigest(0, time.Now().Format("2006-01-02"), goal.Digest{Goals: []goal.DigestGoal{{GoalID: e.goalID, Title: "Grow the newsletter"}}}, time.Now()); err != nil {
		t.Fatal(err)
	}
	res, err = e.call(e.chief, e.hs, "goal.digests", map[string]any{})
	if err != nil {
		t.Fatalf("goal.digests: %v", err)
	}
	if ds := res.(map[string]any)["digests"].([]store.GoalDigest); len(ds) != 1 || ds[0].Body.Goals[0].GoalID != e.goalID {
		t.Fatalf("digests = %+v", ds)
	}
}
