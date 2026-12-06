package eval

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/spacingmind/smind/internal/testutil"
	"github.com/spacingmind/smind/internal/validation"
)

// tmpWorktrees hands out plain temp dirs (no git): the unit-tier fake.
type tmpWorktrees struct{ t *testing.T }

func (w tmpWorktrees) Open(_ context.Context, name, _ string) (Sandbox, error) {
	return Sandbox{Dir: w.t.TempDir()}, nil
}

// fakeAgent scripts one AgentRun per case id and records every call.
type fakeAgent struct {
	mu    sync.Mutex
	runs  map[string]AgentRun
	calls []string
	dirs  []string
	write map[string]string // case id -> file to create in the sandbox
}

func (a *fakeAgent) Run(_ context.Context, sb Sandbox, c Case, _ Target) (AgentRun, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.calls = append(a.calls, c.ID)
	a.dirs = append(a.dirs, sb.Dir)
	if f := a.write[c.ID]; f != "" {
		if err := os.WriteFile(filepath.Join(sb.Dir, f), []byte("ok"), 0o644); err != nil {
			return AgentRun{}, err
		}
	}
	return a.runs[c.ID], nil
}

// markerChecks passes when the sandbox holds the file named "marker".
func markerChecks(_ context.Context, c validation.TestCommand) (int, string, error) {
	if _, err := os.Stat(filepath.Join(c.Dir, "marker")); err != nil {
		return 1, "marker missing", nil
	}
	return 0, "ok", nil
}

func mkSet(ids ...string) Set {
	s := Set{Name: "demo"}
	for _, id := range ids {
		s.Cases = append(s.Cases, Case{ID: id, Prompt: "do " + id, Checks: []Check{{Name: "marker", Run: "go test ./x -run '^TestX$' -count=1"}}})
	}
	return s
}

func TestEvalRun_ExecutesAllCases(t *testing.T) {
	agent := &fakeAgent{
		runs:  map[string]AgentRun{"a": {RunID: "r-a", CostUSD: 0.5}, "b": {RunID: "r-b", CostUSD: 0.25}, "c": {RunID: "r-c"}},
		write: map[string]string{"a": "marker", "b": "marker", "c": "marker"},
	}
	h := &Harness{Worktrees: tmpWorktrees{t}, Agent: agent, Checks: markerChecks}
	res, err := h.Run(context.Background(), mkSet("a", "b", "c"), Target{Profile: "p1"})
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(agent.calls, ","); got != "a,b,c" {
		t.Fatalf("agent ran %q, want a,b,c", got)
	}
	if len(res.Cases) != 3 || res.Passed != 3 || res.Failed != 0 {
		t.Fatalf("result = %+v", res)
	}
	if res.CostUSD != 0.75 || res.Target.Profile != "p1" {
		t.Fatalf("cost/target = %v / %+v", res.CostUSD, res.Target)
	}
	for _, c := range res.Cases {
		if c.Status != StatusPass || c.RunID == "" {
			t.Fatalf("case %s = %+v", c.ID, c)
		}
	}
}

func TestEvalCase_RecordsFailureKind(t *testing.T) {
	agent := &fakeAgent{
		runs: map[string]AgentRun{
			"limited": {RunID: "r1", FailureKind: "rate_limited", Err: "429"},
			"broken":  {RunID: "r2", Err: "boom"},
			"nocheck": {RunID: "r3"}, // finishes, but writes no marker
		},
	}
	h := &Harness{Worktrees: tmpWorktrees{t}, Agent: agent, Checks: markerChecks}
	res, err := h.Run(context.Background(), mkSet("limited", "broken", "nocheck"), Target{})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"limited": "rate_limited", "broken": KindAgentError, "nocheck": KindCheckFailed}
	for _, c := range res.Cases {
		if c.Status != StatusFail || c.FailureKind != want[c.ID] {
			t.Fatalf("case %s: status %s kind %q, want kind %q", c.ID, c.Status, c.FailureKind, want[c.ID])
		}
	}
	if res.Failed != 3 {
		t.Fatalf("failed = %d", res.Failed)
	}
}

func TestEvalResults_ComparableAcrossRuns(t *testing.T) {
	good := map[string]string{"a": "marker", "b": "marker"}
	h := &Harness{Worktrees: tmpWorktrees{t}, Checks: markerChecks}

	h.Agent = &fakeAgent{runs: map[string]AgentRun{"a": {RunID: "r1", CostUSD: 1}, "b": {RunID: "r2", CostUSD: 1}}, write: good}
	base, err := h.Run(context.Background(), mkSet("a", "b"), Target{Profile: "p"})
	if err != nil {
		t.Fatal(err)
	}
	// Second run: b regresses (no marker), c is new.
	h.Agent = &fakeAgent{runs: map[string]AgentRun{"a": {RunID: "r3", CostUSD: 2}, "b": {RunID: "r4", CostUSD: 1}, "c": {RunID: "r5"}}, write: map[string]string{"a": "marker", "c": "marker"}}
	cur, err := h.Run(context.Background(), mkSet("a", "b", "c"), Target{Profile: "p"})
	if err != nil {
		t.Fatal(err)
	}

	store := Store{Dir: t.TempDir()}
	for _, r := range []Result{base, cur} {
		if err := store.Save(r); err != nil {
			t.Fatal(err)
		}
	}
	ids, err := store.List("demo")
	if err != nil || len(ids) != 2 {
		t.Fatalf("List = %v, %v", ids, err)
	}
	lb, err := store.Load("demo", base.ID)
	if err != nil {
		t.Fatal(err)
	}
	lc, err := store.Load("demo", cur.ID)
	if err != nil {
		t.Fatal(err)
	}
	d := Compare(lb, lc)
	changes := map[string]string{}
	for _, c := range d.Cases {
		changes[c.ID] = c.Change
	}
	if changes["a"] != ChangeSame || changes["b"] != ChangeRegressed || changes["c"] != ChangeNew || d.Regressed != 1 {
		t.Fatalf("delta = %+v", d)
	}
	if d.CostUSD != 1 {
		t.Fatalf("cost delta = %v, want 1", d.CostUSD)
	}
	b, err := lc.JSON()
	if err != nil {
		t.Fatal(err)
	}
	var round Result
	if err := json.Unmarshal(b, &round); err != nil || round.ID != cur.ID || len(round.Cases) != 3 {
		t.Fatalf("export does not round-trip: %v %+v", err, round)
	}
}

func TestEvalRuns_IsolatedWorktrees(t *testing.T) {
	testutil.Integration(t)
	repo := t.TempDir()
	for _, args := range [][]string{
		{"init", "-q", "-b", "main"},
		{"-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "--allow-empty", "-m", "init"},
	} {
		cmd := exec.Command("git", append([]string{"-C", repo}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	root := filepath.Join(t.TempDir(), "eval-worktrees")
	agent := &fakeAgent{runs: map[string]AgentRun{}, write: map[string]string{"a": "marker", "b": "marker"}}
	h := &Harness{Worktrees: GitWorktrees{Repo: repo, Root: root}, Agent: agent, Checks: markerChecks}
	res, err := h.Run(context.Background(), mkSet("a", "b"), Target{})
	if err != nil {
		t.Fatal(err)
	}
	if res.Passed != 2 {
		t.Fatalf("result = %+v", res)
	}
	realRepo, _ := filepath.EvalSymlinks(repo)
	realRoot, _ := filepath.EvalSymlinks(root)
	if len(agent.dirs) != 2 || agent.dirs[0] == agent.dirs[1] {
		t.Fatalf("cases shared a directory: %v", agent.dirs)
	}
	for _, d := range agent.dirs {
		if d == realRepo || !strings.HasPrefix(d, realRoot+string(os.PathSeparator)) {
			t.Fatalf("case ran in %q, want a worktree under %q (not the repo %q)", d, realRoot, realRepo)
		}
	}
	// The normal checkout never saw the agent's file and the worktrees are gone.
	if _, err := os.Stat(filepath.Join(repo, "marker")); err == nil {
		t.Fatal("agent wrote into the normal checkout")
	}
	for _, d := range agent.dirs {
		if _, err := os.Stat(d); err == nil {
			t.Fatalf("worktree %s was not removed", d)
		}
	}
}

func TestEvalFailingCase_LinksToRun(t *testing.T) {
	agent := &fakeAgent{
		runs:  map[string]AgentRun{"bad": {RunID: "run-bad", Err: "x"}, "good": {RunID: "run-good"}},
		write: map[string]string{"good": "marker"},
	}
	h := &Harness{Worktrees: tmpWorktrees{t}, Agent: agent, Checks: markerChecks}
	res, err := h.Run(context.Background(), mkSet("bad", "good"), Target{})
	if err != nil {
		t.Fatal(err)
	}
	bad, good := res.Cases[0], res.Cases[1]
	if bad.RunID != "run-bad" || !strings.Contains(bad.RunLink, "run-bad") {
		t.Fatalf("failing case does not link to its run: %+v", bad)
	}
	if good.RunLink != "" {
		t.Fatalf("passing case has a link: %+v", good)
	}
	d := Compare(Result{Cases: []CaseResult{{ID: "bad", Status: StatusPass}}}, res)
	for _, c := range d.Cases {
		if c.ID == "bad" && c.RunID != "run-bad" {
			t.Fatalf("delta lost the run id: %+v", c)
		}
	}
}

func TestParseSet_RejectsUnrunnableChecks(t *testing.T) {
	_, err := ParseSet([]byte("name: s\ncases:\n  - id: a\n    prompt: p\n    checks:\n      - name: sh\n        run: sh -c 'rm -rf /'\n"))
	if err == nil {
		t.Fatal("a non-test command was accepted")
	}
	if _, err := ParseSet([]byte("name: s\ncases:\n  - id: a\n    prompt: p\n    checks:\n      - name: t\n        run: go test ./x -count=1\n")); err != nil {
		t.Fatal(err)
	}
}
