package wsapi

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/spacingmind/smind/internal/goal"
	"github.com/spacingmind/smind/internal/permpolicy"
	"github.com/spacingmind/smind/internal/store"
)

type goalEnv struct {
	db    *store.Store
	hs    map[string]handlerFunc
	human *requestContext
	agent *requestContext
}

func newGoalEnv(t *testing.T) *goalEnv {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "smind.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return &goalEnv{db: db, hs: goalHandlers(db),
		human: &requestContext{local: true},
		agent: &requestContext{local: true, runScoped: true, ident: runIdentity{taskID: 1, runID: "r1"}}}
}

// call runs a goal RPC and decodes its result into out (when non-nil).
func (e *goalEnv) call(t *testing.T, rc *requestContext, method string, params any, out any) error {
	t.Helper()
	raw, _ := json.Marshal(params)
	res, err := e.hs[method](context.Background(), rc, raw)
	if err != nil {
		return err
	}
	if out != nil {
		b, _ := json.Marshal(res)
		if err := json.Unmarshal(b, out); err != nil {
			t.Fatal(err)
		}
	}
	return nil
}

func (e *goalEnv) create(t *testing.T, parent *int64, title string) goal.Goal {
	t.Helper()
	params := map[string]any{"goal": map[string]any{"title": title}}
	if parent != nil {
		params["parentId"] = *parent
	}
	var out struct{ Goal goal.Goal }
	if err := e.call(t, e.human, "goal.create", params, &out); err != nil {
		t.Fatalf("create %q: %v", title, err)
	}
	return out.Goal
}

func (e *goalEnv) setState(t *testing.T, id int64, s goal.State) error {
	t.Helper()
	return e.call(t, e.human, "goal.setState", map[string]any{"id": id, "state": s}, nil)
}

func goalErrCode(err error) string {
	var rc *rpcCodeError
	if errors.As(err, &rc) {
		return rc.code
	}
	return ""
}

// The Human creates a goal over the API: it starts as a draft with autonomy
// L0, and every goal write is on the human-only list and off the agents' list.
func TestGoalCreate_HumanOnly(t *testing.T) {
	t.Parallel()
	e := newGoalEnv(t)
	for _, m := range goalWriteMethods {
		if !slices.Contains(permpolicy.HumanOnlyRPCs, m) {
			t.Errorf("%s is not on permpolicy.HumanOnlyRPCs", m)
		}
		if slices.Contains(RunScopedMethods, m) {
			t.Errorf("%s is on RunScopedMethods", m)
		}
		if _, ok := e.hs[m]; !ok {
			t.Errorf("%s has no handler", m)
		}
	}
	budget := 200.0
	var out struct{ Goal goal.Goal }
	err := e.call(t, e.human, "goal.create", map[string]any{"goal": map[string]any{
		"title": "  Reach 50 paying customers ", "pack": "sales", "criteria": "metric:paying_customers >= 50",
		"deadline": "2027-03-31T00:00:00Z", "budgetUsd": budget, "connections": []string{"stripe", "stripe", " gmail "},
	}}, &out)
	if err != nil {
		t.Fatal(err)
	}
	g := out.Goal
	if g.ID == 0 || g.Title != "Reach 50 paying customers" || g.State != goal.StateDraft || g.Autonomy != goal.AutonomyL0 {
		t.Fatalf("created goal = %+v", g)
	}
	if g.BudgetUSD == nil || *g.BudgetUSD != budget || g.Deadline == nil || g.Deadline.Format("2006-01-02") != "2027-03-31" {
		t.Fatalf("budget/deadline = %v/%v", g.BudgetUSD, g.Deadline)
	}
	if !slices.Equal(g.Connections, []string{"stripe", "gmail"}) {
		t.Fatalf("connections = %v", g.Connections)
	}

	var edited struct{ Goal goal.Goal }
	if err := e.call(t, e.human, "goal.edit", map[string]any{"id": g.ID, "edit": map[string]any{"autonomy": "l2", "clearBudget": true}}, &edited); err != nil {
		t.Fatal(err)
	}
	if edited.Goal.Autonomy != goal.AutonomyL2 || edited.Goal.BudgetUSD != nil || edited.Goal.Title != g.Title {
		t.Fatalf("edited = %+v", edited.Goal)
	}
	if err := e.call(t, e.human, "goal.create", map[string]any{"goal": map[string]any{"title": ""}}, nil); goalErrCode(err) != codeInvalid {
		t.Fatalf("create with no title: %v, want invalid_params", err)
	}
	if err := e.call(t, e.human, "goal.create", map[string]any{"goal": map[string]any{"title": "x", "autonomy": "L9"}}, nil); goalErrCode(err) != codeInvalid {
		t.Fatalf("create with autonomy L9: %v, want invalid_params", err)
	}
	if err := e.call(t, e.human, "goal.get", map[string]any{"id": 999}, nil); goalErrCode(err) != codeNotFound {
		t.Fatalf("get of a missing goal: %v, want not_found", err)
	}
}

// An agent caller is refused by every goal write and changes nothing, while
// it can still read goals (goal.get, goal.list are run-scoped).
func TestGoalCreate_AgentRejected(t *testing.T) {
	t.Parallel()
	e := newGoalEnv(t)
	g := e.create(t, nil, "Launch the newsletter")
	writes := map[string]any{
		"goal.create":   map[string]any{"goal": map[string]any{"title": "agent goal"}},
		"goal.edit":     map[string]any{"id": g.ID, "edit": map[string]any{"autonomy": "L3"}},
		"goal.setState": map[string]any{"id": g.ID, "state": "active"},
		"goal.import":   map[string]any{"yaml": "goals:\n  - title: agent goal\n"},
	}
	for m, params := range writes {
		if err := e.call(t, e.agent, m, params, nil); goalErrCode(err) != codeForbidden {
			t.Errorf("%s by an agent: %v, want forbidden", m, err)
		}
		if err := e.call(t, nil, m, params, nil); goalErrCode(err) != codeForbidden {
			t.Errorf("%s with no request context: %v, want forbidden", m, err)
		}
	}
	gs, err := e.db.ListGoals(store.GoalFilter{})
	if err != nil || len(gs) != 1 || gs[0].State != goal.StateDraft || gs[0].Autonomy != goal.AutonomyL0 {
		t.Fatalf("after the agent's refused writes: %+v (%v)", gs, err)
	}
	for _, m := range []string{"goal.get", "goal.list"} {
		if !slices.Contains(RunScopedMethods, m) {
			t.Errorf("%s is not run-scoped: agents cannot read goals", m)
		}
	}
	var read struct {
		Goal     goal.Goal
		Children []goal.Goal
	}
	if err := e.call(t, e.agent, "goal.get", map[string]any{"id": g.ID}, &read); err != nil || read.Goal.ID != g.ID {
		t.Fatalf("agent goal.get = %+v (%v)", read, err)
	}
	var list struct{ Goals []goal.Goal }
	if err := e.call(t, e.agent, "goal.list", map[string]any{"roots": true}, &list); err != nil || len(list.Goals) != 1 {
		t.Fatalf("agent goal.list = %+v (%v)", list, err)
	}
}

// Stopping a parent stops its unfinished descendants in the same call; a
// finished child keeps its state, a child under a stopped parent cannot be
// resumed, and a stopped goal takes no new children.
func TestGoalChildStoppedWithParent(t *testing.T) {
	t.Parallel()
	e := newGoalEnv(t)
	root := e.create(t, nil, "Grow revenue")
	child := e.create(t, &root.ID, "Publish the pricing page")
	grandchild := e.create(t, &child.ID, "Write the FAQ")
	done := e.create(t, &root.ID, "Set up billing")
	for _, id := range []int64{root.ID, child.ID, grandchild.ID, done.ID} {
		if err := e.setState(t, id, goal.StateActive); err != nil {
			t.Fatalf("activate %d: %v", id, err)
		}
	}
	if err := e.setState(t, done.ID, goal.StateMet); err != nil {
		t.Fatal(err)
	}
	if err := e.setState(t, child.ID, goal.StatePaused); err != nil {
		t.Fatal(err)
	}

	var out struct {
		Goal    goal.Goal
		Stopped []goal.Goal
	}
	if err := e.call(t, e.human, "goal.setState", map[string]any{"id": root.ID, "state": "stopped"}, &out); err != nil {
		t.Fatal(err)
	}
	if out.Goal.State != goal.StateStopped || len(out.Stopped) != 2 || out.Stopped[0].ID != child.ID || out.Stopped[1].ID != grandchild.ID {
		t.Fatalf("stop root = %+v", out)
	}
	for id, want := range map[int64]goal.State{child.ID: goal.StateStopped, grandchild.ID: goal.StateStopped, done.ID: goal.StateMet} {
		g, err := e.db.GetGoal(id)
		if err != nil || g.State != want {
			t.Fatalf("goal %d = %s (%v), want %s", id, g.State, err, want)
		}
	}
	if err := e.setState(t, child.ID, goal.StateActive); goalErrCode(err) != codeInvalid {
		t.Fatalf("resume a stopped child: %v, want invalid_params", err)
	}
	if err := e.call(t, e.human, "goal.create", map[string]any{"parentId": root.ID, "goal": map[string]any{"title": "late child"}}, nil); goalErrCode(err) != codeInvalid {
		t.Fatalf("create under a stopped parent: %v, want invalid_params", err)
	}
	if err := e.call(t, e.human, "goal.import", map[string]any{"parentId": root.ID, "yaml": "goals:\n  - title: late\n"}, nil); goalErrCode(err) != codeInvalid {
		t.Fatalf("import under a stopped parent: %v, want invalid_params", err)
	}
}

// The state table refuses every move it does not list, and finished goals
// refuse edits.
func TestGoalStateTransitions_Invalid(t *testing.T) {
	t.Parallel()
	e := newGoalEnv(t)
	g := e.create(t, nil, "Ship the beta")
	for _, bad := range []goal.State{goal.StatePaused, goal.StateMet, goal.StateMissed, goal.StateDraft, "done"} {
		if err := e.setState(t, g.ID, bad); goalErrCode(err) != codeInvalid {
			t.Errorf("draft -> %s: %v, want invalid_params", bad, err)
		}
	}
	for _, step := range []goal.State{goal.StateActive, goal.StatePaused, goal.StateActive, goal.StateMissed} {
		if err := e.setState(t, g.ID, step); err != nil {
			t.Fatalf("-> %s: %v", step, err)
		}
	}
	for _, s := range goal.States {
		if err := e.setState(t, g.ID, s); goalErrCode(err) != codeInvalid {
			t.Errorf("missed -> %s: %v, want invalid_params", s, err)
		}
	}
	err := e.call(t, e.human, "goal.edit", map[string]any{"id": g.ID, "edit": map[string]any{"title": "new"}}, nil)
	if goalErrCode(err) != codeInvalid || !strings.Contains(err.Error(), "final") {
		t.Fatalf("edit a missed goal: %v, want invalid_params naming it final", err)
	}
	if err := goal.CheckTransition(goal.StatePaused, goal.StateMet); err == nil {
		t.Error("paused -> met was allowed")
	}
}

// Goals go out to YAML and back in: the import creates new drafts in the same
// tree, whatever state the file says.
func TestGoalExportImport_YAMLRoundTrip(t *testing.T) {
	t.Parallel()
	e := newGoalEnv(t)
	root := e.create(t, nil, "Grow revenue")
	child := e.create(t, &root.ID, "Publish the pricing page")
	if err := e.call(t, e.human, "goal.edit", map[string]any{"id": child.ID, "edit": map[string]any{"deadline": "2027-01-15T00:00:00Z", "budgetUsd": 50}}, nil); err != nil {
		t.Fatal(err)
	}
	if err := e.setState(t, root.ID, goal.StateActive); err != nil {
		t.Fatal(err)
	}
	var exp struct {
		YAML  string
		Count int
	}
	if err := e.call(t, e.human, "goal.export", map[string]any{"id": root.ID}, &exp); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"title: Grow revenue", "state: active", "children:", "2027-01-15", "budgetUsd: 50"} {
		if !strings.Contains(exp.YAML, want) {
			t.Errorf("export lacks %q:\n%s", want, exp.YAML)
		}
	}
	if exp.Count != 2 {
		t.Fatalf("export count = %d, want 2", exp.Count)
	}
	var imp struct{ Goals []goal.Goal }
	if err := e.call(t, e.human, "goal.import", map[string]any{"yaml": exp.YAML}, &imp); err != nil {
		t.Fatal(err)
	}
	if len(imp.Goals) != 2 || imp.Goals[0].ParentID != nil || imp.Goals[1].ParentID == nil || *imp.Goals[1].ParentID != imp.Goals[0].ID {
		t.Fatalf("imported tree = %+v", imp.Goals)
	}
	for _, g := range imp.Goals {
		if g.State != goal.StateDraft || g.ID == root.ID || g.ID == child.ID {
			t.Fatalf("imported goal %+v: want a new draft", g)
		}
	}
	if d := imp.Goals[1].Deadline; d == nil || d.Format("2006-01-02") != "2027-01-15" {
		t.Fatalf("imported deadline = %v", d)
	}
	if err := e.call(t, e.human, "goal.import", map[string]any{"yaml": "goals:\n  - title: x\n    owner: me\n"}, nil); goalErrCode(err) != codeInvalid {
		t.Fatalf("import with an unknown key: %v, want invalid_params", err)
	}
	if n, _ := e.db.ListGoals(store.GoalFilter{}); len(n) != 4 {
		t.Fatalf("goals after a refused import = %d, want 4 (nothing half-imported)", len(n))
	}
}

// TestAutonomy_ChangeHumanOnly (#1587): only the Human changes a goal's
// level, and every change is recorded with who made it; agents read the
// record through goal.get.
func TestAutonomy_ChangeHumanOnly(t *testing.T) {
	e := newGoalEnv(t)
	g := e.create(t, nil, "Grow the newsletter")
	if err := e.call(t, e.agent, "goal.edit", map[string]any{"id": g.ID, "edit": map[string]any{"autonomy": "L3"}}, nil); goalErrCode(err) != codeForbidden {
		t.Fatalf("agent autonomy change err = %v, want forbidden", err)
	}
	for _, level := range []string{"L1", "L2"} {
		if err := e.call(t, e.human, "goal.edit", map[string]any{"id": g.ID, "edit": map[string]any{"autonomy": level}}, nil); err != nil {
			t.Fatalf("human sets %s: %v", level, err)
		}
	}
	// An edit that leaves the level as it is records nothing.
	if err := e.call(t, e.human, "goal.edit", map[string]any{"id": g.ID, "edit": map[string]any{"title": "Grow the list", "autonomy": "L2"}}, nil); err != nil {
		t.Fatal(err)
	}
	var out struct {
		Goal            goal.Goal
		AutonomyChanges []store.GoalAutonomyChange
	}
	if err := e.call(t, e.agent, "goal.get", map[string]any{"id": g.ID}, &out); err != nil {
		t.Fatalf("agent goal.get: %v", err)
	}
	if out.Goal.Autonomy != goal.AutonomyL2 {
		t.Fatalf("autonomy = %s, want L2", out.Goal.Autonomy)
	}
	c := out.AutonomyChanges
	if len(c) != 2 || c[0].From != goal.AutonomyL1 || c[0].To != goal.AutonomyL2 || c[1].From != goal.AutonomyL0 || c[1].To != goal.AutonomyL1 {
		t.Fatalf("autonomy changes = %+v, want L1->L2 then L0->L1 (newest first)", c)
	}
	if c[0].Actor == "" || c[0].ChangedAt.IsZero() {
		t.Fatalf("change %+v lacks who or when", c[0])
	}
}

// Linking tasks and setting the price table are the Human's; the table is
// validated and read back as stored (#1574).
func TestGoalSpend_LinkAndPricesHumanOnly(t *testing.T) {
	t.Parallel()
	e := newGoalEnv(t)
	g := e.create(t, nil, "Ship v2")
	writes := map[string]any{
		"goal.linkTask":   map[string]any{"goalId": g.ID, "taskId": 1},
		"goal.unlinkTask": map[string]any{"taskId": 1},
		"goal.setPrices":  map[string]any{"prices": []map[string]any{{"model": "m", "outputPerMTok": 1}}},
	}
	for m, params := range writes {
		if err := e.call(t, e.agent, m, params, nil); goalErrCode(err) != codeForbidden {
			t.Errorf("%s by an agent: %v, want forbidden", m, err)
		}
	}
	if err := e.call(t, e.human, "goal.linkTask", map[string]any{"goalId": g.ID, "taskId": 999}, nil); goalErrCode(err) != codeNotFound {
		t.Errorf("link to a missing task: %v, want not found", err)
	}
	if err := e.call(t, e.human, "goal.linkTask", map[string]any{"goalId": g.ID}, nil); goalErrCode(err) != codeInvalid {
		t.Errorf("link with no task: %v, want invalid", err)
	}

	var empty struct{ Prices []goal.Price }
	if err := e.call(t, e.human, "goal.prices", nil, &empty); err != nil || empty.Prices == nil || len(empty.Prices) != 0 {
		t.Fatalf("goal.prices before any are set = %+v (%v), want []", empty.Prices, err)
	}
	bad := map[string]any{"prices": []map[string]any{{"model": "m", "outputPerMTok": -1}}}
	if err := e.call(t, e.human, "goal.setPrices", bad, nil); goalErrCode(err) != codeInvalid {
		t.Errorf("negative price: %v, want invalid", err)
	}
	var set struct{ Prices []goal.Price }
	if err := e.call(t, e.human, "goal.setPrices", writes["goal.setPrices"], &set); err != nil || len(set.Prices) != 1 {
		t.Fatalf("goal.setPrices = %+v (%v)", set.Prices, err)
	}
	var read struct{ Prices []goal.Price }
	if err := e.call(t, e.human, "goal.prices", nil, &read); err != nil || len(read.Prices) != 1 || read.Prices[0].OutputPerMTok != 1 {
		t.Fatalf("goal.prices after set = %+v (%v)", read.Prices, err)
	}

	var got struct {
		Spend store.GoalLedger
		Links []store.GoalTaskLink
	}
	if err := e.call(t, e.human, "goal.get", map[string]any{"id": g.ID}, &got); err != nil || got.Spend.GoalID != g.ID || got.Spend.Level != "under" {
		t.Fatalf("goal.get spend = %+v (%v)", got.Spend, err)
	}
}

// goal.list {summary: true} adds spend, the newest criteria result and the
// count of open decisions per goal (#1575); without it the answer is as before.
func TestGoalList_Summary(t *testing.T) {
	t.Parallel()
	e := newGoalEnv(t)
	g := e.create(t, nil, "Ship v2")
	other := e.create(t, nil, "Hire")
	if err := e.setState(t, g.ID, goal.StateActive); err != nil {
		t.Fatal(err)
	}
	if _, err := e.db.RaiseGoalDecision(g.ID, goal.NewDecision{Kind: goal.DecisionStalled, Question: "Resume?"}, "test"); err != nil {
		t.Fatal(err)
	}
	v := 42.0
	if _, err := e.db.RecordCriteriaResult(store.CriteriaResult{GoalID: g.ID, Trigger: "manual", Script: "check.sh", State: goal.CriteriaFail, Value: &v}); err != nil {
		t.Fatal(err)
	}

	var plain map[string]json.RawMessage
	if err := e.call(t, e.human, "goal.list", map[string]any{"roots": true}, &plain); err != nil {
		t.Fatal(err)
	}
	if _, ok := plain["summaries"]; ok {
		t.Fatalf("goal.list without summary returned summaries")
	}

	var got struct {
		Goals     []goal.Goal
		Summaries []GoalSummary
	}
	if err := e.call(t, e.agent, "goal.list", map[string]any{"roots": true, "summary": true}, &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Summaries) != 2 || got.Summaries[0].GoalID != g.ID || got.Summaries[1].GoalID != other.ID {
		t.Fatalf("summaries = %+v", got.Summaries)
	}
	s := got.Summaries[0]
	if s.OpenDecisions != 1 || s.Level != "under" || s.Criteria == nil || s.Criteria.State != goal.CriteriaFail || s.Criteria.Value == nil || *s.Criteria.Value != 42 {
		t.Fatalf("summary of %q = %+v", g.Title, s)
	}
	if o := got.Summaries[1]; o.OpenDecisions != 0 || o.Criteria != nil || o.SpendUSD != 0 {
		t.Fatalf("summary of %q = %+v", other.Title, o)
	}

	var detail struct {
		LatestCriteria *store.CriteriaResult
	}
	if err := e.call(t, e.human, "goal.get", map[string]any{"id": g.ID}, &detail); err != nil || detail.LatestCriteria == nil || detail.LatestCriteria.Script != "check.sh" {
		t.Fatalf("goal.get latestCriteria = %+v (%v)", detail.LatestCriteria, err)
	}
}
