// Package validation: contract-driven mutation runner (#1248, hardened in #1254).
//
// A validation contract declares mutations (file, change, expectFail). The
// runner is the only sanctioned way to apply them: it applies one change to
// one clean, tracked file inside the worktree, runs exactly the declared test
// commands (argv, never a shell), and writes the file's original bytes back
// even on timeout or panic. It never runs `git checkout -- .` or `git clean`.
package validation

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// MutateOptions configures a run of the mutation runner.
type MutateOptions struct {
	// Workdir is the task worktree root. Defaults to the process cwd.
	Workdir string
	// Timeout bounds each test command. Defaults to 5 minutes.
	Timeout time.Duration
	// Runner executes one validated test command. Nil means execRunner.
	// Tests inject a fake to exercise timeout and panic without real waits.
	Runner TestRunner
}

// TestCommand is one validated test invocation: argv (no shell), the
// directory to run in and the environment to run with.
type TestCommand struct {
	Argv []string
	Dir  string
	Env  []string
}

// TestRunner runs a TestCommand and returns its exit code and combined output.
// A timeout or cancelled ctx must return a non-nil error.
type TestRunner func(ctx context.Context, cmd TestCommand) (int, string, error)

// MutationTestResult is one declared test's outcome.
type MutationTestResult struct {
	Name     string `json:"name"`
	Run      string `json:"run"`
	ExitCode int    `json:"exitCode"`
	Output   string `json:"output,omitempty"`
}

// MutationResult is one JSON line printed per mutation.
type MutationResult struct {
	ID           string               `json:"id"`
	File         string               `json:"file"`
	Status       string               `json:"status"` // pass (killed) | fail (survived) | error | rejected
	Killed       bool                 `json:"killed"`
	Survived     bool                 `json:"survived"`
	Restored     bool                 `json:"restored"`
	ChangedFiles []string             `json:"changedFiles,omitempty"`
	Tests        []MutationTestResult `json:"tests,omitempty"`
	Error        string               `json:"error,omitempty"`
	DurationMs   int64                `json:"durationMs"`
}

// RunMutations runs the named mutations (or all of them when ids is empty)
// of contract against workdir.
func RunMutations(ctx context.Context, workdir string, contract Contract, ids []string) []MutationResult {
	return RunMutationsWithOptions(ctx, contract, ids, MutateOptions{Workdir: workdir})
}

// RunMutationsWithOptions is RunMutations with explicit options.
func RunMutationsWithOptions(ctx context.Context, contract Contract, ids []string, opts MutateOptions) []MutationResult {
	if strings.TrimSpace(opts.Workdir) == "" {
		if wd, err := os.Getwd(); err == nil {
			opts.Workdir = wd
		}
	}
	if opts.Timeout <= 0 {
		opts.Timeout = 5 * time.Minute
	}
	if opts.Runner == nil {
		opts.Runner = execRunner
	}
	muts := contract.Mutations
	if len(ids) > 0 {
		byID := map[string]Mutation{}
		for _, m := range muts {
			byID[m.ID] = m
		}
		muts = nil
		for _, id := range ids {
			if m, ok := byID[id]; ok {
				muts = append(muts, m)
			} else {
				muts = append(muts, Mutation{ID: id})
			}
		}
	}
	out := make([]MutationResult, 0, len(muts))
	for _, m := range muts {
		out = append(out, runOneMutation(ctx, opts, contract, m))
	}
	return out
}

func reject(res *MutationResult, format string, a ...any) {
	res.Status = "rejected"
	res.Error = fmt.Sprintf(format, a...)
	res.Restored = true // nothing was touched
}

func runOneMutation(ctx context.Context, opts MutateOptions, contract Contract, m Mutation) (res MutationResult) {
	start := time.Now()
	res = MutationResult{ID: m.ID, File: m.File}
	var restore func() error
	defer func() {
		if r := recover(); r != nil {
			res.Status = "error"
			res.Killed, res.Survived = false, false
			res.Error = fmt.Sprintf("panic: %v", r)
		}
		if restore != nil {
			if err := restore(); err != nil {
				res.Status = "error"
				res.Error = "restore failed: " + err.Error()
				res.Restored = false
			} else {
				res.Restored = true
			}
		}
		res.DurationMs = time.Since(start).Milliseconds()
	}()

	if m.ID == "" {
		res.Status, res.Error = "error", "mutation has no id"
		return
	}
	if m.File == "" {
		reject(&res, "mutation has no file")
		return
	}
	if !SafeRelPath(m.File) {
		reject(&res, "file path must be relative without ..")
		return
	}
	full, err := resolveInsideMutate(opts.Workdir, m.File)
	if err != nil {
		reject(&res, "%s", err.Error())
		return
	}
	if st, err := os.Lstat(full); err != nil {
		reject(&res, "file does not exist")
		return
	} else if !st.Mode().IsRegular() {
		reject(&res, "file is not a regular file")
		return
	}

	// Validate every test command BEFORE touching anything: a rejected
	// command must leave the worktree untouched.
	cmds, err := mutationCommands(opts.Workdir, contract, m)
	if err != nil {
		reject(&res, "%s", err.Error())
		return
	}

	// The target must be tracked and clean: restoring the original bytes
	// then loses nothing, and a lead's uncommitted edits are never at risk.
	if err := requireCleanTracked(opts.Workdir, m.File); err != nil {
		reject(&res, "%s", err.Error())
		return
	}

	find, replace, isDiff, patch, err := parseMutationChange(m)
	if err != nil {
		reject(&res, "%s", err.Error())
		return
	}
	if isDiff {
		if err := patchTouchesOnly(patch, m.File); err != nil {
			reject(&res, "%s", err.Error())
			return
		}
	}

	original, err := os.ReadFile(full)
	if err != nil {
		reject(&res, "read file: %v", err)
		return
	}
	st, err := os.Stat(full)
	if err != nil {
		reject(&res, "stat file: %v", err)
		return
	}
	mode := st.Mode().Perm()
	restore = func() error { return writeBack(full, original, mode) }

	before, _ := gitChangedFiles(opts.Workdir)
	if isDiff {
		if err := applyPatch(opts.Workdir, m.File, patch); err != nil {
			res.Status, res.Error = "error", "apply patch: "+err.Error()
			return
		}
	} else if err := applyLiteral(full, find, replace); err != nil {
		reject(&res, "%s", err.Error())
		restore = nil // nothing was written
		return
	}
	after, _ := gitChangedFiles(opts.Workdir)
	changed := diffStrings(after, before)
	res.ChangedFiles = changed
	if len(changed) != 1 || changed[0] != m.File {
		res.Status = "rejected"
		res.Error = "mutation must change exactly one file"
		return
	}

	scratch, err := os.MkdirTemp("", "smind-mutate-")
	if err != nil {
		res.Status, res.Error = "error", "scratch dir: "+err.Error()
		return
	}
	defer os.RemoveAll(scratch)
	env := mutationEnv(scratch)

	survived := false
	for _, c := range cmds {
		timeout := opts.Timeout
		if c.timeoutSec > 0 {
			timeout = time.Duration(c.timeoutSec) * time.Second
		}
		tctx, cancel := context.WithTimeout(ctx, timeout)
		code, output, rerr := opts.Runner(tctx, TestCommand{Argv: c.argv, Dir: c.dir, Env: env})
		cancel()
		res.Tests = append(res.Tests, MutationTestResult{Name: c.name, Run: c.run, ExitCode: code, Output: truncateOutput(output, 2048)})
		if rerr != nil {
			res.Status = "error"
			res.Error = fmt.Sprintf("test %s did not finish: %v", c.name, rerr)
			return
		}
		if code == 0 {
			survived = true
		}
	}
	if len(res.Tests) == 0 {
		res.Status, res.Error = "error", "no test command to run"
		return
	}
	if survived {
		res.Status, res.Survived = "fail", true
	} else {
		res.Status, res.Killed = "pass", true
	}
	return
}

type mutationCmd struct {
	name       string
	run        string
	argv       []string
	dir        string
	timeoutSec int
}

// mutationCommands resolves the tests a mutation must run (its expectFail
// list, or every contract test) and validates each into argv.
func mutationCommands(workdir string, contract Contract, m Mutation) ([]mutationCmd, error) {
	names := m.ExpectFail
	if len(names) == 0 {
		for _, t := range contract.Tests {
			names = append(names, t.Name)
		}
	}
	byName := map[string]Test{}
	for _, t := range contract.Tests {
		byName[t.Name] = t
	}
	var out []mutationCmd
	for _, n := range names {
		t, ok := byName[n]
		if !ok {
			return nil, fmt.Errorf("mutation %s expects test %q, which the contract does not declare", m.ID, n)
		}
		if strings.TrimSpace(t.Run) == "" {
			continue
		}
		argv, dir, err := ParseTestCommand(t.Run)
		if err != nil {
			return nil, fmt.Errorf("test %s: %v", n, err)
		}
		if dir != "" {
			d, derr := resolveInsideMutate(workdir, dir)
			if derr != nil {
				return nil, fmt.Errorf("test %s: %v", n, derr)
			}
			dir = d
		} else {
			dir = workdir
		}
		out = append(out, mutationCmd{name: n, run: t.Run, argv: argv, dir: dir, timeoutSec: t.TimeoutSec})
	}
	return out, nil
}

// ParseTestCommand turns a contract test command into argv without a shell
// and accepts only `go test`, `bunx vitest run` and the repo's `bun run test`
// entry. dir is a worktree-relative directory from `bun --cwd`, or "".
func ParseTestCommand(run string) (argv []string, dir string, err error) {
	argv, err = splitArgv(run)
	if err != nil {
		return nil, "", err
	}
	if len(argv) == 0 {
		return nil, "", errors.New("empty test command")
	}
	switch {
	case argv[0] == "go" && len(argv) >= 2 && argv[1] == "test":
		if err := checkFlags(argv[2:], goTestDenyFlags); err != nil {
			return nil, "", err
		}
	case argv[0] == "bunx" && len(argv) >= 3 && argv[1] == "vitest" && argv[2] == "run":
		if err := checkFlags(argv[3:], vitestDenyFlags); err != nil {
			return nil, "", err
		}
	case argv[0] == "bun":
		rest := argv[1:]
		if len(rest) >= 2 && rest[0] == "--cwd" {
			dir = rest[1]
			if !SafeRelPath(dir) {
				return nil, "", fmt.Errorf("bun --cwd %q must be a relative path without ..", dir)
			}
			rest = rest[2:]
			argv = append([]string{"bun"}, rest...)
		}
		switch {
		case len(rest) >= 2 && rest[0] == "run" && rest[1] == "test":
			rest = rest[2:]
		case len(rest) >= 4 && rest[0] == "run" && rest[1] == "--filter" && rest[3] == "test":
			rest = rest[4:]
		default:
			return nil, "", errors.New("only `bun run test` is allowed for bun")
		}
		if err := checkFlags(rest, vitestDenyFlags); err != nil {
			return nil, "", err
		}
	default:
		return nil, "", fmt.Errorf("command %q is not allowed: only `go test` and the repo's vitest entry (`bunx vitest run`, `bun run test`) are accepted", argv[0])
	}
	return argv, dir, nil
}

// Flags that run other programs or write outside the worktree's own build.
var goTestDenyFlags = []string{"-exec", "-toolexec", "-overlay", "-modfile", "-o", "-coverprofile", "-cpuprofile", "-memprofile", "-blockprofile", "-mutexprofile", "-trace", "-outputdir", "-C"}
var vitestDenyFlags = []string{"--config", "-c", "--root", "-r", "--dir", "--outputFile", "--reporter", "--coverage"}

func checkFlags(args, deny []string) error {
	for _, a := range args {
		if strings.HasPrefix(a, "-") {
			name := strings.TrimLeft(a, "-")
			name, _, _ = strings.Cut(name, "=")
			for _, d := range deny {
				if name == strings.TrimLeft(d, "-") {
					return fmt.Errorf("flag %s is not allowed", a)
				}
			}
			continue
		}
		if filepath.IsAbs(a) || strings.Contains(a, "..") {
			if !strings.ContainsAny(a, "^$*+?[]|") { // a -run style pattern, not a path
				return fmt.Errorf("argument %q must not be an absolute path or contain ..", a)
			}
		}
	}
	return nil
}

// splitArgv splits s on spaces. A single-quoted span is one literal token
// (no expansion exists without a shell, so `$` and `|` inside it are inert);
// everywhere else a shell metacharacter, a double quote, a backslash or a
// newline is rejected.
func splitArgv(s string) ([]string, error) {
	var out []string
	var cur strings.Builder
	has := false
	inQuote := false
	for _, r := range s {
		if inQuote {
			switch r {
			case '\'':
				inQuote = false
			case '\n', '\r', '`', 0:
				return nil, fmt.Errorf("character %q is not allowed in a test command", r)
			default:
				cur.WriteRune(r)
			}
			continue
		}
		switch {
		case r == '\'':
			inQuote, has = true, true
		case r == ' ' || r == '\t':
			if has {
				out = append(out, cur.String())
				cur.Reset()
				has = false
			}
		case strings.ContainsRune(";|&$`><()\\\"\n\r\x00", r):
			return nil, fmt.Errorf("shell metacharacter %q is not allowed in a test command", r)
		default:
			cur.WriteRune(r)
			has = true
		}
	}
	if inQuote {
		return nil, errors.New("unterminated single quote in test command")
	}
	if has {
		out = append(out, cur.String())
	}
	return out, nil
}

// mutationEnv is the child environment: shared Go caches resolved through
// `go env` (so nothing lands in the scratch dir), and HOME/SMIND_HOME isolated.
func mutationEnv(scratch string) []string {
	env := os.Environ()
	for _, k := range []string{"GOCACHE", "GOMODCACHE"} {
		if v := goEnv(k); v != "" {
			env = append(env, k+"="+v)
		}
	}
	return append(env, "HOME="+scratch, "SMIND_HOME="+scratch)
}

func goEnv(key string) string {
	out, err := exec.Command("go", "env", key).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func execRunner(ctx context.Context, c TestCommand) (int, string, error) {
	cmd := exec.CommandContext(ctx, c.Argv[0], c.Argv[1:]...)
	cmd.Dir = c.Dir
	cmd.Env = c.Env
	out, err := cmd.CombinedOutput()
	if cerr := ctx.Err(); cerr != nil {
		return -1, string(out), cerr
	}
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			return ee.ExitCode(), string(out), nil
		}
		return -1, string(out), err
	}
	return 0, string(out), nil
}

// requireCleanTracked refuses a target that is untracked or has any
// uncommitted change.
func requireCleanTracked(workdir, file string) error {
	ctx := context.Background()
	cmd := gitCmd(ctx, workdir, "ls-files", "--error-unmatch", "--", file)
	if err := cmd.Run(); err != nil {
		return errors.New("target file is not tracked by git")
	}
	out, err := gitCmd(ctx, workdir, "status", "--porcelain", "--", file).Output()
	if err != nil {
		return fmt.Errorf("git status: %v", err)
	}
	if strings.TrimSpace(string(out)) != "" {
		return errors.New("target file has uncommitted changes; commit or stash them first (nothing was touched)")
	}
	return nil
}

func writeBack(full string, data []byte, mode os.FileMode) error {
	if err := os.WriteFile(full, data, mode); err != nil {
		return err
	}
	return os.Chmod(full, mode)
}

// patchTouchesOnly rejects a diff that names any file other than file, or
// that renames, copies, creates or deletes files.
func patchTouchesOnly(patch, file string) error {
	for _, ln := range strings.Split(patch, "\n") {
		switch {
		case strings.HasPrefix(ln, "rename "), strings.HasPrefix(ln, "copy "),
			strings.HasPrefix(ln, "new file"), strings.HasPrefix(ln, "deleted file"):
			return errors.New("mutation must change exactly one file (no rename, copy, create or delete)")
		case strings.HasPrefix(ln, "diff --git "):
			f := strings.Fields(ln)
			if len(f) != 4 || strings.TrimPrefix(f[2], "a/") != file || strings.TrimPrefix(f[3], "b/") != file {
				return errors.New("mutation must change exactly one file")
			}
		case strings.HasPrefix(ln, "--- "), strings.HasPrefix(ln, "+++ "):
			f := strings.Fields(ln[4:])
			if len(f) == 0 {
				return errors.New("malformed diff header")
			}
			p := strings.TrimPrefix(strings.TrimPrefix(f[0], "a/"), "b/")
			if p != file {
				return errors.New("mutation must change exactly one file (no create or delete)")
			}
		}
	}
	return nil
}

func parseMutationChange(m Mutation) (find, replace string, isDiff bool, patch string, err error) {
	if strings.TrimSpace(m.Find) != "" || strings.TrimSpace(m.Replace) != "" {
		return m.Find, m.Replace, false, "", nil
	}
	c := strings.TrimSpace(m.Change)
	if c == "" {
		return "", "", false, "", fmt.Errorf("mutation has no change")
	}
	if strings.Contains(c, "@@") || strings.HasPrefix(c, "---") || strings.HasPrefix(c, "diff --git") || strings.HasPrefix(c, "+++ ") {
		return "", "", true, c, nil
	}
	for _, sep := range []string{" => ", " -> ", " → ", " =>", "=> ", "=>", " ->", "-> ", "->", " →"} {
		if i := strings.Index(c, sep); i >= 0 {
			left := strings.TrimSpace(c[:i])
			right := strings.TrimSpace(c[i+len(sep):])
			if left != "" {
				return left, right, false, "", nil
			}
		}
	}
	if idx := strings.Index(c, "\n---\n"); idx >= 0 {
		return strings.TrimSpace(c[:idx]), strings.TrimSpace(c[idx+5:]), false, "", nil
	}
	bts := extractBackticks(c)
	if len(bts) >= 2 {
		return bts[0], bts[1], false, "", nil
	}
	return "", "", false, "", fmt.Errorf("change is not a literal find/replace or unified diff hunk")
}

func extractBackticks(s string) []string {
	var out []string
	for {
		i := strings.Index(s, "`")
		if i < 0 {
			break
		}
		s = s[i+1:]
		j := strings.Index(s, "`")
		if j < 0 {
			break
		}
		out = append(out, s[:j])
		s = s[j+1:]
	}
	return out
}

func applyLiteral(full, find, replace string) error {
	data, err := os.ReadFile(full)
	if err != nil {
		return err
	}
	s := string(data)
	if find == "" {
		return fmt.Errorf("find string is empty")
	}
	if !strings.Contains(s, find) {
		return fmt.Errorf("find string not found in file")
	}
	st, err := os.Stat(full)
	if err != nil {
		return err
	}
	return os.WriteFile(full, []byte(strings.ReplaceAll(s, find, replace)), st.Mode().Perm())
}

func applyPatch(workdir, file, patch string) error {
	ctx := context.Background()
	lines := strings.Split(patch, "\n")
	for i, ln := range lines {
		if strings.TrimSpace(ln) == "" {
			lines[i] = " " // unified diffs need a single space on blank context lines
		}
	}
	patchText := strings.Join(lines, "\n")
	if !strings.HasSuffix(patchText, "\n") {
		patchText += "\n"
	}
	if !strings.Contains(patchText, "---") {
		patchText = fmt.Sprintf("--- a/%s\n+++ b/%s\n%s", file, file, patchText)
	}
	cmd := gitCmd(ctx, workdir, "apply", "--whitespace=nowarn", "-")
	cmd.Stdin = bytes.NewReader([]byte(patchText))
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%v: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func gitChangedFiles(dir string) ([]string, error) {
	ctx := context.Background()
	out, err := gitCmd(ctx, dir, "status", "--porcelain").Output()
	if err != nil {
		return nil, err
	}
	var files []string
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimRight(line, "\r")
		if len(line) < 4 {
			continue
		}
		p := strings.TrimSpace(line[2:])
		if idx := strings.Index(p, " -> "); idx >= 0 {
			p = p[idx+4:]
		}
		files = append(files, p)
	}
	return files, nil
}

func diffStrings(after, before []string) []string {
	set := map[string]bool{}
	for _, b := range before {
		set[b] = true
	}
	var out []string
	seen := map[string]bool{}
	for _, a := range after {
		if !set[a] && !seen[a] {
			out = append(out, a)
			seen[a] = true
		}
	}
	return out
}

// ResolveInsideWorktree resolves rel (symlinks included) and reports an
// error when it leaves root.
func ResolveInsideWorktree(root, rel string) (string, error) { return resolveInsideMutate(root, rel) }

func resolveInsideMutate(root, rel string) (string, error) {
	rootReal, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", fmt.Errorf("directory is not available")
	}
	joined := filepath.Join(rootReal, filepath.FromSlash(strings.ReplaceAll(rel, "\\", "/")))
	full, err := filepath.EvalSymlinks(joined)
	if err != nil {
		full = joined
	}
	r, err := filepath.Rel(rootReal, full)
	if err != nil || r == ".." || strings.HasPrefix(r, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("%q leaves the directory", rel)
	}
	return full, nil
}

func truncateOutput(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "\n... (truncated)"
}
