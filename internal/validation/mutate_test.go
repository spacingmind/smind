package validation

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/testutil"
)

const mutSrc = "package x\n\nfunc Add(a, b int) int { return a + b }\n"

// mutRepo is a git repo with one tracked source file and one other tracked file.
func mutRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	git("init", "-q")
	for name, body := range map[string]string{"x/add.go": mutSrc, "x/other.go": "package x\n\nvar Other = 1\n"} {
		if err := os.MkdirAll(filepath.Join(dir, filepath.Dir(name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	git("add", ".")
	git("commit", "-qm", "init")
	return dir
}

func mutContract(change string) Contract {
	return Contract{
		Tests:     []Test{{Name: "TestAdd", Run: "go test ./x -run '^TestAdd$' -count=1"}},
		Mutations: []Mutation{{ID: "M1", File: "x/add.go", Change: change, ExpectFail: []string{"TestAdd"}}},
	}
}

func mutContractFR(find, replace string) Contract {
	return Contract{
		Tests:     []Test{{Name: "TestAdd", Run: "go test ./x -run '^TestAdd$' -count=1"}},
		Mutations: []Mutation{{ID: "M1", File: "x/add.go", Find: find, Replace: replace, ExpectFail: []string{"TestAdd"}}},
	}
}

func readFile(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func gitStatus(t *testing.T, dir string) string {
	t.Helper()
	out, err := exec.Command("git", "-C", dir, "status", "--porcelain").Output()
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(out))
}

// fakeRunner stands in for `go test`: it fails (exit 1) while the mutated
// text is present in the target file and records every call.
type fakeRunner struct {
	file  string
	bad   string
	calls []TestCommand
}

func (f *fakeRunner) run(_ context.Context, c TestCommand) (int, string, error) {
	f.calls = append(f.calls, c)
	b, _ := os.ReadFile(f.file)
	if strings.Contains(string(b), f.bad) {
		return 1, "FAIL", nil
	}
	return 0, "ok", nil
}

func runMut(t *testing.T, dir string, c Contract, r TestRunner) MutationResult {
	t.Helper()
	res := RunMutationsWithOptions(context.Background(), c, nil, MutateOptions{Workdir: dir, Runner: r})
	if len(res) != 1 {
		t.Fatalf("results = %d", len(res))
	}
	return res[0]
}

func TestMutate_LiteralFindReplace_KilledWhenTestFails(t *testing.T) {
	dir := mutRepo(t)
	f := &fakeRunner{file: filepath.Join(dir, "x/add.go"), bad: "a - b"}
	res := runMut(t, dir, mutContractFR("a + b", "a - b"), f.run)
	if res.Status != "pass" || !res.Killed || res.Survived || !res.Restored {
		t.Fatalf("result = %+v", res)
	}
	if len(f.calls) != 1 || strings.Join(f.calls[0].Argv, " ") != "go test ./x -run ^TestAdd$ -count=1" {
		t.Fatalf("calls = %+v", f.calls)
	}
	if got := readFile(t, f.file); got != mutSrc || gitStatus(t, dir) != "" {
		t.Fatalf("file not restored: %q status %q", got, gitStatus(t, dir))
	}
}

func TestMutate_SurvivingMutation_ReportedFail(t *testing.T) {
	dir := mutRepo(t)
	f := &fakeRunner{file: filepath.Join(dir, "x/add.go"), bad: "never-present"}
	res := runMut(t, dir, mutContractFR("a + b", "a - b"), f.run)
	if res.Status != "fail" || res.Killed || !res.Survived || !res.Restored {
		t.Fatalf("result = %+v", res)
	}
	if gitStatus(t, dir) != "" {
		t.Fatalf("status %q", gitStatus(t, dir))
	}
}

func TestMutate_AlwaysReverts_OnTimeoutAndPanic(t *testing.T) {
	for name, runner := range map[string]TestRunner{
		"timeout": func(ctx context.Context, _ TestCommand) (int, string, error) {
			<-ctx.Done() // returns when the deadline below fires; no sleep
			return -1, "", ctx.Err()
		},
		"panic": func(context.Context, TestCommand) (int, string, error) { panic("boom") },
	} {
		t.Run(name, func(t *testing.T) {
			dir := mutRepo(t)
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
			defer cancel()
			res := RunMutationsWithOptions(ctx, mutContractFR("a + b", "a - b"), nil, MutateOptions{Workdir: dir, Runner: runner})[0]
			if res.Status != "error" || res.Killed || res.Survived || !res.Restored {
				t.Fatalf("result = %+v", res)
			}
			if got := readFile(t, filepath.Join(dir, "x/add.go")); got != mutSrc || gitStatus(t, dir) != "" {
				t.Fatalf("file not restored: %q status %q", got, gitStatus(t, dir))
			}
		})
	}
}

func TestMutate_RejectsPathOutsideWorktree(t *testing.T) {
	dir := mutRepo(t)
	outside := filepath.Join(t.TempDir(), "secret.go")
	if err := os.WriteFile(outside, []byte(mutSrc), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "x/link.go")); err != nil {
		t.Skipf("no symlinks: %v", err)
	}
	for _, file := range []string{"../secret.go", "x/../../secret.go", outside, "x/link.go"} {
		f := &fakeRunner{file: outside, bad: "a - b"}
		c := mutContractFR("a + b", "a - b")
		c.Mutations[0].File = file
		res := runMut(t, dir, c, f.run)
		if res.Status != "rejected" || len(f.calls) != 0 {
			t.Errorf("%s: result = %+v calls %d", file, res, len(f.calls))
		}
		if readFile(t, outside) != mutSrc {
			t.Errorf("%s: outside file modified", file)
		}
	}
}

func TestMutate_RejectsMultiFileChange(t *testing.T) {
	dir := mutRepo(t)
	patch := "diff --git a/x/add.go b/x/add.go\n--- a/x/add.go\n+++ b/x/add.go\n@@ -3 +3 @@\n-func Add(a, b int) int { return a + b }\n+func Add(a, b int) int { return a - b }\n" +
		"diff --git a/x/other.go b/x/other.go\n--- a/x/other.go\n+++ b/x/other.go\n@@ -3 +3 @@\n-var Other = 1\n+var Other = 2\n"
	f := &fakeRunner{file: filepath.Join(dir, "x/add.go"), bad: "a - b"}
	c := mutContractFR("", "")
	c.Mutations[0].Patch = patch
	res := runMut(t, dir, c, f.run)
	if res.Status != "rejected" || !strings.Contains(res.Error, "exactly one file") || len(f.calls) != 0 {
		t.Fatalf("result = %+v", res)
	}
	if gitStatus(t, dir) != "" {
		t.Fatalf("worktree touched: %q", gitStatus(t, dir))
	}
	// A single-file hunk is accepted and reverted.
	one := "--- a/x/add.go\n+++ b/x/add.go\n@@ -3 +3 @@\n-func Add(a, b int) int { return a + b }\n+func Add(a, b int) int { return a - b }\n"
	c = mutContractFR("", "")
	c.Mutations[0].Patch = one
	res = runMut(t, dir, c, f.run)
	if res.Status != "pass" || !res.Restored || gitStatus(t, dir) != "" {
		t.Fatalf("single-file diff: %+v status %q", res, gitStatus(t, dir))
	}
}

func TestMutate_IsolatedHome_SharedGoCache(t *testing.T) {
	testutil.Integration(t)
	dir := mutRepo(t)
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	var env []string
	runner := func(_ context.Context, c TestCommand) (int, string, error) {
		env = c.Env
		return 1, "", nil
	}
	if res := runMut(t, dir, mutContractFR("a + b", "a - b"), runner); res.Status != "pass" {
		t.Fatalf("result = %+v", res)
	}
	get := func(k string) string {
		v := ""
		for _, e := range env {
			if after, ok := strings.CutPrefix(e, k+"="); ok {
				v = after // last wins, as in exec
			}
		}
		return v
	}
	home := get("HOME")
	if home == "" || home != get("SMIND_HOME") || home == os.Getenv("HOME") {
		t.Fatalf("HOME %q SMIND_HOME %q", home, get("SMIND_HOME"))
	}
	if !strings.HasPrefix(home, tmp) || strings.HasPrefix(home, dir) {
		t.Fatalf("scratch %q must be under TMPDIR %q and outside the worktree %q", home, tmp, dir)
	}
	if _, err := os.Stat(home); !os.IsNotExist(err) {
		t.Fatalf("scratch dir %q was not deleted (%v)", home, err)
	}
	for _, k := range []string{"GOCACHE", "GOMODCACHE"} {
		out, err := exec.Command("go", "env", k).Output()
		if err != nil {
			t.Fatal(err)
		}
		if want := strings.TrimSpace(string(out)); want == "" || get(k) != want || strings.HasPrefix(get(k), home) {
			t.Errorf("%s = %q, want shared %q", k, get(k), want)
		}
	}
}

func TestMutate_RejectsShellCommand(t *testing.T) {
	rejected := []string{
		"go test ./x; rm -rf /",
		"go test ./x && id",
		"go test ./x | cat",
		"go test ./x > out.txt",
		"go test ./x < in.txt",
		"go test $(id)",
		"go test `id`",
		"go test ./x &",
		"go test ./x\nid",
		`go test "./x"`,
		`go test ./x\ y`,
		"sh -c 'go test ./x'",
		"perl -e 1",
		"cd x && go test ./x",
		"FOO=1 go test ./x",
		"go build ./x",
		"go test -exec /bin/sh ./x",
		"go test -toolexec=/bin/sh ./x",
		"go test -o /tmp/bin ./x",
		"go test /abs/pkg",
		"bunx vitest run && id",
		"bunx vitest --config evil.ts run",
		"bunx vitest run --config=evil.ts",
		"bun run build",
		"bun x",
		"npx vitest run",
		"go test ./x -run 'unterminated",
	}
	for _, run := range rejected {
		dir := mutRepo(t)
		f := &fakeRunner{file: filepath.Join(dir, "x/add.go"), bad: "a - b"}
		c := mutContractFR("a + b", "a - b")
		c.Tests[0].Run = run
		res := runMut(t, dir, c, f.run)
		if res.Status != "rejected" || len(f.calls) != 0 || gitStatus(t, dir) != "" {
			t.Errorf("%q: result = %+v calls %d status %q", run, res, len(f.calls), gitStatus(t, dir))
		}
	}
	for run, want := range map[string]string{
		"go test ./x -run '^TestA$|^TestB$' -count=1":  "go test ./x -run ^TestA$|^TestB$ -count=1",
		"go test ./internal/validation -count=1":       "go test ./internal/validation -count=1",
		"bunx vitest run src/a.test.ts":                "bunx vitest run src/a.test.ts",
		"bun run test":                                 "bun run test",
		"bun run --filter @smind/ui test --shard 1/4":  "bun run --filter @smind/ui test --shard 1/4",
		"bun --cwd web/packages/ui run test a.test.ts": "bun run test a.test.ts",
	} {
		argv, _, err := ParseTestCommand(run)
		if err != nil || strings.Join(argv, " ") != want {
			t.Errorf("%q: argv %q err %v, want %q", run, argv, err, want)
		}
	}
}

func TestMutate_StructuredFindReplace_Applies(t *testing.T) {
	dir := mutRepo(t)
	f := &fakeRunner{file: filepath.Join(dir, "x/add.go"), bad: "a - b"}
	res := runMut(t, dir, mutContractFR("a + b", "a - b"), f.run)
	if res.Status != "pass" || !res.Killed || res.Survived || !res.Restored {
		t.Fatalf("result = %+v", res)
	}
}

func TestMutate_ChangeFieldIgnoredWhenFindPresent(t *testing.T) {
	dir := mutRepo(t)
	f := &fakeRunner{file: filepath.Join(dir, "x/add.go"), bad: "a - b"}
	c := mutContractFR("a + b", "a - b")
	c.Mutations[0].Change = "garbage => nonsense"
	res := runMut(t, dir, c, f.run)
	if res.Status != "pass" || !res.Killed || res.Survived || !res.Restored {
		t.Fatalf("result = %+v", res)
	}
}

func TestMutate_RejectsParentPackageWildcard(t *testing.T) {
	dir := mutRepo(t)
	f := &fakeRunner{file: filepath.Join(dir, "x/add.go"), bad: "a - b"}
	c := mutContractFR("a + b", "a - b")
	c.Tests[0].Run = "go test ../x/... -run '^TestAdd$' -count=1"
	res := runMut(t, dir, c, f.run)
	if res.Status != "rejected" || len(f.calls) != 0 {
		t.Fatalf("result = %+v calls %d", res, len(f.calls))
	}
}

func TestMutate_RejectsAbsolutePackageWildcard(t *testing.T) {
	dir := mutRepo(t)
	f := &fakeRunner{file: filepath.Join(dir, "x/add.go"), bad: "a - b"}
	c := mutContractFR("a + b", "a - b")
	c.Tests[0].Run = "go test /tmp/x/... -run '^TestAdd$' -count=1"
	res := runMut(t, dir, c, f.run)
	if res.Status != "rejected" || len(f.calls) != 0 {
		t.Fatalf("result = %+v calls %d", res, len(f.calls))
	}
}

func TestMutate_RejectsRegexLookingPath(t *testing.T) {
	dir := mutRepo(t)
	f := &fakeRunner{file: filepath.Join(dir, "x/add.go"), bad: "a - b"}
	c := mutContractFR("a + b", "a - b")
	c.Tests[0].Run = "go test ../x[0]/... -count=1"
	res := runMut(t, dir, c, f.run)
	if res.Status != "rejected" || len(f.calls) != 0 {
		t.Fatalf("result = %+v calls %d", res, len(f.calls))
	}
	// -run pattern still works
	argv, _, err := ParseTestCommand("go test ./x -run '^TestX$' -count=1")
	if err != nil {
		t.Fatalf("ParseTestCommand: %v", err)
	}
	if len(argv) == 0 {
		t.Fatal("expected argv")
	}
}

func TestMutate_AllowsLocalPackageWildcard(t *testing.T) {
	dir := mutRepo(t)
	f := &fakeRunner{file: filepath.Join(dir, "x/add.go"), bad: "a - b"}
	c := mutContractFR("a + b", "a - b")
	c.Tests[0].Run = "go test ./x/... -count=1"
	res := runMut(t, dir, c, f.run)
	if res.Status != "pass" || !res.Killed || res.Survived || !res.Restored {
		t.Fatalf("result = %+v", res)
	}
}

func TestMutate_RejectsDirtyTarget_KeepsEdits(t *testing.T) {
	dir := mutRepo(t)
	target := filepath.Join(dir, "x/add.go")
	edited := mutSrc + "\n// uncommitted lead edit\n"
	if err := os.WriteFile(target, []byte(edited), 0o644); err != nil {
		t.Fatal(err)
	}
	before := gitStatus(t, dir)
	f := &fakeRunner{file: target, bad: "a - b"}
	res := runMut(t, dir, mutContractFR("a + b", "a - b"), f.run)
	if res.Status != "rejected" || !strings.Contains(res.Error, "uncommitted") || len(f.calls) != 0 {
		t.Fatalf("result = %+v", res)
	}
	if got := readFile(t, target); got != edited {
		t.Fatalf("uncommitted edit changed: %q", got)
	}
	if gitStatus(t, dir) != before {
		t.Fatalf("status changed: %q -> %q", before, gitStatus(t, dir))
	}

	// An untracked target is refused too.
	if err := os.WriteFile(filepath.Join(dir, "x/new.go"), []byte(mutSrc), 0o644); err != nil {
		t.Fatal(err)
	}
	c := mutContractFR("a + b", "a - b")
	c.Mutations[0].File = "x/new.go"
	if res := runMut(t, dir, c, f.run); res.Status != "rejected" || !strings.Contains(res.Error, "not tracked") {
		t.Fatalf("untracked: %+v", res)
	}
	if readFile(t, filepath.Join(dir, "x/new.go")) != mutSrc {
		t.Fatal("untracked file changed")
	}
}
