package wsapi

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/spacingmind/smind/internal/goal"
	"github.com/spacingmind/smind/internal/store"
)

// criteriaEnv is a goal with criteria "script:<name>" and a checkout whose
// .smind/criteria holds the script.
type criteriaEnv struct {
	*goalDecisionWiring
	root string
	c    *criteriaRunner
	hs   map[string]handlerFunc
}

func newCriteriaEnv(t *testing.T) *criteriaEnv {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("criteria scripts run with sh")
	}
	w := newGoalDecisionWiring(t)
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".smind", "criteria"), 0o755); err != nil {
		t.Fatal(err)
	}
	c := &criteriaRunner{db: w.db, checkout: func(int64) (string, error) { return root, nil }, run: runCriteriaScript, busy: map[int64]bool{}}
	return &criteriaEnv{goalDecisionWiring: w, root: root, c: c, hs: goalCriteriaHandlers(c)}
}

func (e *criteriaEnv) script(t *testing.T, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(e.root, ".smind", "criteria", name), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func (e *criteriaEnv) criteriaGoal(t *testing.T, name string) goal.Goal {
	t.Helper()
	g, err := e.db.CreateGoal(nil, goal.Fields{Title: "Reach 100 signups", Criteria: "script:" + name})
	if err != nil {
		t.Fatal(err)
	}
	if g, _, err = e.db.SetGoalState(g.ID, goal.StateActive); err != nil {
		t.Fatal(err)
	}
	return g
}

func (e *criteriaEnv) runCriteria(t *testing.T, rc *requestContext, id int64) (store.CriteriaOutcome, error) {
	t.Helper()
	raw, _ := json.Marshal(map[string]any{"id": id})
	res, err := e.hs["goal.runCriteria"](context.Background(), rc, raw)
	if err != nil {
		return store.CriteriaOutcome{}, err
	}
	return res.(store.CriteriaOutcome), nil
}

func (e *criteriaEnv) results(t *testing.T, id int64) []store.CriteriaResult {
	t.Helper()
	raw, _ := json.Marshal(map[string]any{"id": id})
	res, err := e.hs["goal.criteriaResults"](context.Background(), goalDecisionHuman(), raw)
	if err != nil {
		t.Fatalf("goal.criteriaResults: %v", err)
	}
	return res.(map[string]any)["results"].([]store.CriteriaResult)
}

// The script runs from the Human's checkout, with the gate's scrubbed HOME,
// and its result is stored with its value; a pass marks the goal met.
func TestCriteria_RunsFromHumanCheckout(t *testing.T) {
	e := newCriteriaEnv(t)
	e.script(t, "signups.sh", "pwd\nprintf 'home=%s\\n' \"$HOME\"\necho 120\n")
	g := e.criteriaGoal(t, "signups.sh")
	out, err := e.runCriteria(t, goalDecisionHuman(), g.ID)
	if err != nil {
		t.Fatalf("goal.runCriteria: %v", err)
	}
	if out.Result.State != goal.CriteriaPass || out.Result.Value == nil || *out.Result.Value != 120 || !out.Met || out.Goal.State != goal.StateMet {
		t.Fatalf("outcome = %+v, want a pass with value 120 that marks the goal met", out)
	}
	realRoot, _ := filepath.EvalSymlinks(e.root)
	lines := strings.Split(out.Result.OutputTail, "\n")
	if len(lines) < 3 || (lines[0] != e.root && lines[0] != realRoot) {
		t.Fatalf("output = %q, want the script run from the checkout %s", out.Result.OutputTail, e.root)
	}
	if home := strings.TrimPrefix(lines[1], "home="); home == "" || home == os.Getenv("HOME") || strings.HasPrefix(home, e.root) {
		t.Fatalf("script HOME = %q, want a scratch home outside the checkout", home)
	}
	rs := e.results(t, g.ID)
	if len(rs) != 1 || rs[0].Trigger != store.CriteriaTriggerHuman || rs[0].Script != ".smind/criteria/signups.sh" || rs[0].RanAt.IsZero() {
		t.Fatalf("results = %+v, want one stored human run", rs)
	}
	// Exit 2 is inconclusive and changes nothing.
	e.script(t, "signups.sh", "exit 2\n")
	if out, err = e.runCriteria(t, goalDecisionHuman(), g.ID); err != nil || out.Result.State != goal.CriteriaInconclusive || out.Regressed != nil {
		t.Fatalf("inconclusive run = %+v, %v", out, err)
	}
}

// An agent cannot start a measure, a criteria name cannot leave
// .smind/criteria, and a script or directory reached through a link is
// refused, so only the file in the Human's checkout can mark a goal met.
func TestCriteria_AgentEditBlocked(t *testing.T) {
	e := newCriteriaEnv(t)
	e.script(t, "ok.sh", "echo 1\n")
	g := e.criteriaGoal(t, "ok.sh")
	agent := &requestContext{local: true, runScoped: true, ident: runIdentity{taskID: 1, runID: "r1"}}
	if _, err := e.runCriteria(t, agent, g.ID); err == nil {
		t.Fatal("an agent started a criteria measure")
	}
	if _, err := e.db.CreateGoal(nil, goal.Fields{Title: "Escape", Criteria: "script:../../run.sh"}); err == nil {
		t.Fatal("a criteria script outside .smind/criteria was accepted")
	}
	// A script that is a link to a file elsewhere (an agent's worktree).
	outside := filepath.Join(t.TempDir(), "agent.sh")
	if err := os.WriteFile(outside, []byte("echo 999\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(e.root, ".smind", "criteria", "linked.sh")); err != nil {
		t.Fatal(err)
	}
	linked := e.criteriaGoal(t, "linked.sh")
	if _, err := e.runCriteria(t, goalDecisionHuman(), linked.ID); err == nil {
		t.Fatal("a linked criteria script ran")
	}
	// A criteria directory that is a link.
	root2 := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root2, ".smind"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Dir(outside), filepath.Join(root2, ".smind", "criteria")); err != nil {
		t.Fatal(err)
	}
	e.c.checkout = func(int64) (string, error) { return root2, nil }
	viaDir := e.criteriaGoal(t, "agent.sh")
	if _, err := e.runCriteria(t, goalDecisionHuman(), viaDir.ID); err == nil {
		t.Fatal("a script in a linked criteria directory ran")
	}
	for _, id := range []int64{g.ID, linked.ID, viaDir.ID} {
		if rs := e.results(t, id); len(rs) != 0 {
			t.Fatalf("goal %d results = %+v, want none", id, rs)
		}
		if got, _ := e.db.GetGoal(id); got.State != goal.StateActive {
			t.Fatalf("goal %d state = %s, want active", id, got.State)
		}
	}
}

// A failure after met raises one regressed Inbox item; reopening it makes
// the goal active again, and only the daemon can raise one.
func TestCriteria_RegressionRaisesInbox(t *testing.T) {
	e := newCriteriaEnv(t)
	e.script(t, "check.sh", "echo 120\n")
	g := e.criteriaGoal(t, "check.sh")
	if out, err := e.runCriteria(t, goalDecisionHuman(), g.ID); err != nil || !out.Met {
		t.Fatalf("first run = %+v, %v; want met", out, err)
	}
	e.script(t, "check.sh", "echo 80\nexit 1\n")
	out, err := e.runCriteria(t, goalDecisionHuman(), g.ID)
	if err != nil || out.Result.State != goal.CriteriaFail || out.Regressed == nil || out.Regressed.Kind != goal.DecisionRegressed {
		t.Fatalf("regressed run = %+v, %v; want a fail that raises a regressed decision", out, err)
	}
	if out.Goal.State != goal.StateMet {
		t.Fatalf("goal state = %s, want met until the Human answers", out.Goal.State)
	}
	if out, err = e.runCriteria(t, goalDecisionHuman(), g.ID); err != nil || out.Regressed != nil {
		t.Fatalf("second failure = %+v, %v; want no second decision", out, err)
	}
	items := e.items(t)
	if len(items) != 1 || goal.DecisionKind(items[0].SubKind) != goal.DecisionRegressed || items[0].Links.GoalID != g.ID || len(items[0].Options) != 2 {
		t.Fatalf("inbox items = %+v, want one regressed item for the goal", items)
	}
	if _, err := e.db.RaiseGoalDecision(g.ID, goal.NewDecision{Kind: goal.DecisionRegressed, Question: "Reopen?"}, "agent"); err == nil {
		t.Fatal("a regressed decision was raised outside the criteria runner")
	}
	ans, err := e.act(t, goalDecisionHuman(), items[0].Key, "reopen")
	if err != nil || ans.Goal.State != goal.StateActive {
		t.Fatalf("reopen = %+v, %v; want the goal active", ans, err)
	}
	if items := e.items(t); len(items) != 0 {
		t.Fatalf("inbox after reopen = %+v, want empty", items)
	}
	if rs := e.results(t, g.ID); len(rs) != 3 || rs[0].State != goal.CriteriaFail {
		t.Fatalf("results = %+v, want three runs, newest first", rs)
	}
}
