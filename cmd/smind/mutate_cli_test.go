package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spacingmind/smind/internal/permpolicy"
	"github.com/spacingmind/smind/internal/testutil"
)

// mutModule is a git repo holding a tiny Go module with one passing test.
func mutModule(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{
		"go.mod":          "module example.com/m\n\ngo 1.21\n",
		"x/add.go":        "package x\n\nfunc Add(a, b int) int { return a + b }\n",
		"x/add_test.go":   "package x\n\nimport \"testing\"\n\nfunc TestAdd(t *testing.T) {\n\tif Add(2, 3) != 5 {\n\t\tt.Fatal(\"bad\")\n\t}\n}\n",
		"x/other_test.go": "package x\n\nimport \"testing\"\n\nfunc TestNothing(t *testing.T) {}\n",
	}
	for n, body := range files {
		if err := os.MkdirAll(filepath.Join(dir, filepath.Dir(n)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, n), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range [][]string{{"init", "-q"}, {"add", "."}, {"-c", "user.name=t", "-c", "user.email=t@t", "commit", "-qm", "init"}} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	return dir
}

// pinGoCaches keeps the shared Go caches while HOME/SMIND_HOME are isolated.
func pinGoCaches(t *testing.T) {
	t.Helper()
	for _, k := range []string{"GOCACHE", "GOMODCACHE"} {
		out, err := exec.Command("go", "env", k).Output()
		if err != nil {
			t.Fatal(err)
		}
		t.Setenv(k, strings.TrimSpace(string(out)))
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("SMIND_HOME", home)
}

func TestMutate_ContractFromTaskStore(t *testing.T) {
	testutil.Integration(t)
	pinGoCaches(t)
	dir := mutModule(t)
	// A planted free contract must be ignored: the stored one is the source.
	planted := "---\nv: 1\nmilestone: x\nbase: origin/develop\nacs: []\ntests:\n  - {name: T, run: \"sh -c id\"}\nmutations:\n  - {id: M1, file: x/other_test.go, change: \"a => b\", expectFail: [T]}\n---\n"
	if err := os.WriteFile(filepath.Join(dir, "contract.md"), []byte(planted), 0o644); err != nil {
		t.Fatal(err)
	}
	f := &fakeValCaller{result: map[string]any{"id": 3, "taskId": 7, "version": 1, "contract": map[string]any{
		"tests":     []any{map[string]any{"name": "TestAdd", "run": "go test ./x -run '^TestAdd$' -count=1"}},
		"mutations": []any{map[string]any{"id": "M1", "file": "x/add.go", "find": "a + b", "replace": "a - b", "expectFail": []any{"TestAdd"}}},
	}}}
	code, out, errOut := runValCLI(t, f, nil, "mutate", "--task", "7", "--workdir", dir, "M1")
	if code != 0 || f.method != "validation.contract.get" || f.params["taskId"] != int64(7) {
		t.Fatalf("exit %d call %s %v err %q", code, f.method, f.params, errOut)
	}
	if !strings.Contains(out, `"id":"M1"`) || !strings.Contains(out, `"status":"pass"`) || !strings.Contains(out, `"restored":true`) {
		t.Fatalf("output %q", out)
	}
	if st, _ := exec.Command("git", "-C", dir, "status", "--porcelain").Output(); strings.Contains(string(st), "add.go") {
		t.Fatalf("add.go left modified: %s", st)
	}

	// No source (contract.md is never auto-discovered), or both sources: usage error.
	for _, args := range [][]string{{"mutate", "--workdir", dir}, {"mutate", "--task", "7", "--contract", "contract.md", "--workdir", dir}} {
		if code, _, _ := runValCLI(t, f, nil, args...); code != 2 {
			t.Errorf("%v: exit %d, want 2", args, code)
		}
	}
	// A --contract file must sit inside the worktree.
	outside := filepath.Join(t.TempDir(), "c.md")
	if err := os.WriteFile(outside, []byte(planted), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{outside, "../c.md"} {
		code, _, errOut := runValCLI(t, f, map[string]string{outside: planted}, "mutate", "--contract", p, "--workdir", dir)
		if code != 1 || !strings.Contains(errOut, "inside the worktree") {
			t.Errorf("--contract %s: exit %d err %q", p, code, errOut)
		}
	}
}

func TestPolicy_LvMutate_AllowsRunnerOnly_NotPerlSed(t *testing.T) {
	var b strings.Builder
	b.WriteString("version: 1\nrules:\n")
	for _, line := range strings.Split(permpolicy.Template, "\n") {
		if rest, ok := strings.CutPrefix(line, "#> "); ok {
			b.WriteString(rest + "\n")
		}
	}
	pol, err := permpolicy.Load([]byte(b.String()))
	if err != nil {
		t.Fatal(err)
	}
	decide := func(seat, cmd string) permpolicy.Decision {
		wt := t.TempDir()
		return permpolicy.Decide(permpolicy.Request{Tool: "Bash", Command: cmd, Worktree: wt, Cwd: wt, TaskBranch: "b",
			Seat: seat, Workspace: "smind", Home: t.TempDir(), SmindHome: t.TempDir()}, pol)
	}
	for _, seat := range []string{"lead", "validator"} {
		for _, cmd := range []string{"smind validation mutate --task 7", "smind validation mutate --task 7 M1 M2"} {
			if d := decide(seat, cmd); d.Action != permpolicy.ActionAllow || d.RuleID != "lv-mutate" {
				t.Errorf("%s %q: %s rule %q reasons %v", seat, cmd, d.Action, d.RuleID, d.Reasons)
			}
		}
	}
	for _, cmd := range []string{
		"smind validation mutate --contract c.md",
		"smind validation mutate --contract=c.md M1",
		"smind validation mutate --task 7 --workdir /tmp",
		"perl -0pi -e 's/a/b/' internal/x.go",
		"sed -i s/a/b/ internal/x.go",
		"smind validation mutate --task 7; perl -e 1",
		"smind validation mutate --task 7 && sh -c id",
		"smind validation mutate --task $(id)",
	} {
		if d := decide("lead", cmd); d.Action == permpolicy.ActionAllow {
			t.Errorf("%q was allowed by %q", cmd, d.RuleID)
		}
	}
	if d := decide("steward", "smind validation mutate --task 7"); d.Action == permpolicy.ActionAllow {
		t.Errorf("a steward seat was allowed")
	}
}
