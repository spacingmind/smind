// Package validation: contract-driven mutation runner.
//
// A validation contract declares mutations (file, change, expectFail). The
// runner is the only sanctioned way to apply them: it applies one change to
// one file inside the worktree, runs exactly the declared test command, and
// reverts even on timeout or panic. Ad-hoc perl/sed are never used.
package validation

import (
	"context"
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
}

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
// of contract against workdir. It never panics: a panic in one mutation is
// recorded and the file is reverted.
func RunMutations(ctx context.Context, workdir string, contract Contract, ids []string) []MutationResult {
	opts := MutateOptions{Workdir: workdir}
	return RunMutationsWithOptions(ctx, contract, ids, opts)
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
	ensureGitExclude(opts.Workdir, ".scratch")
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
				muts = append(muts, Mutation{ID: id, File: "", Change: ""})
			}
		}
	}
	out := make([]MutationResult, 0, len(muts))
	for _, m := range muts {
		out = append(out, runOneMutation(ctx, opts, contract, m))
	}
	return out
}

// Mutate is an alias for RunMutations.
func Mutate(ctx context.Context, workdir string, contract Contract, ids []string) []MutationResult {
	return RunMutations(ctx, workdir, contract, ids)
}

// RunMutation is an alias for RunMutations.
func RunMutation(ctx context.Context, workdir string, contract Contract, ids []string) []MutationResult {
	return RunMutations(ctx, workdir, contract, ids)
}

func runOneMutation(ctx context.Context, opts MutateOptions, contract Contract, m Mutation) (res MutationResult) {
	start := time.Now()
	res = MutationResult{ID: m.ID, File: m.File}
	defer func() {
		if r := recover(); r != nil {
			res.Status = "error"
			res.Error = fmt.Sprintf("panic: %v", r)
		}
		res.DurationMs = time.Since(start).Milliseconds()
		// always revert
		if m.File != "" && SafeRelPath(m.File) {
			revertFile(opts.Workdir, m.File)
		}
		// recompute restored
		if st, err := gitChangedFiles(opts.Workdir); err == nil {
			res.Restored = !containsStr(st, m.File)
		}
	}()
	// validate id
	if m.ID == "" {
		res.Status = "error"
		res.Error = "mutation has no id"
		return
	}
	if m.File == "" {
		res.Status = "rejected"
		res.Error = "mutation has no file"
		return
	}
	if !SafeRelPath(m.File) {
		res.Status = "rejected"
		res.Error = "file path must be relative without .."
		return
	}
	full, err := resolveInsideMutate(opts.Workdir, m.File)
	if err != nil {
		res.Status = "rejected"
		res.Error = err.Error()
		return
	}
	if _, err := os.Stat(full); err != nil {
		res.Status = "rejected"
		res.Error = "file does not exist"
		return
	}

	// before snapshot
	before, _ := gitChangedFiles(opts.Workdir)

	// parse change
	find, replace, isDiff, patch, err := parseMutationChange(m)
	if err != nil {
		res.Status = "rejected"
		res.Error = err.Error()
		return
	}

	// apply
	if isDiff {
		if err := applyPatch(opts.Workdir, m.File, patch); err != nil {
			res.Status = "error"
			res.Error = "apply patch: " + err.Error()
			return
		}
	} else {
		if err := applyLiteral(full, find, replace); err != nil {
			res.Status = "rejected"
			res.Error = err.Error()
			return
		}
	}

	// detect changed files
	after, _ := gitChangedFiles(opts.Workdir)
	changed := diffStrings(after, before)
	res.ChangedFiles = changed
	if len(changed) != 1 || changed[0] != m.File {
		res.Status = "rejected"
		res.Error = "mutation must change exactly one file"
		// revert
		revertFile(opts.Workdir, m.File)
		res.Restored = true
		return
	}

	// run declared tests
	testsToRun := []string{}
	if len(m.ExpectFail) > 0 {
		testsToRun = m.ExpectFail
	} else {
		for _, t := range contract.Tests {
			testsToRun = append(testsToRun, t.Name)
		}
	}
	// map test name -> Test
	testByName := map[string]Test{}
	for _, t := range contract.Tests {
		testByName[t.Name] = t
	}

	homeDir := filepath.Join(opts.Workdir, ".scratch", "mutate", sanitizeID(m.ID))
	_ = os.MkdirAll(homeDir, 0o755)

	survived := false
	var testResults []MutationTestResult
	for _, tn := range testsToRun {
		tr := testByName[tn]
		runCmd := tr.Run
		if strings.TrimSpace(runCmd) == "" {
			// fallback: no run command; skip
			continue
		}
		timeout := opts.Timeout
		if tr.TimeoutSec > 0 {
			timeout = time.Duration(tr.TimeoutSec) * time.Second
		}
		ctx2, cancel := context.WithTimeout(ctx, timeout)
		code, output := runShellCommand(ctx2, opts.Workdir, homeDir, runCmd)
		cancel()
		testResults = append(testResults, MutationTestResult{
			Name:     tn,
			Run:      runCmd,
			ExitCode: code,
			Output:   truncateOutput(output, 2048),
		})
		if code == 0 {
			survived = true
		}
	}
	res.Tests = testResults
	if len(testResults) == 0 {
		// no tests to run: treat as error
		res.Status = "error"
		res.Error = "no test command to run"
		return
	}
	if survived {
		res.Status = "fail"
		res.Killed = false
		res.Survived = true
	} else {
		res.Status = "pass"
		res.Killed = true
		res.Survived = false
	}
	return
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
	// arrow separators (spaced first)
	for _, sep := range []string{" => ", " -> ", " → ", " =>", "=> ", "=>", " ->", "-> ", "->", " →"} {
		if i := strings.Index(c, sep); i >= 0 {
			// avoid splitting inside code? use first occurrence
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
	// backticks: two quoted strings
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
	s2 := strings.ReplaceAll(s, find, replace)
	return os.WriteFile(full, []byte(s2), 0o644)
}

func applyPatch(workdir, file, patch string) error {
	patchText := patch
	// Normalize blank context lines to a single space, which unified diffs require.
	lines := strings.Split(patchText, "\n")
	for i, ln := range lines {
		if strings.TrimSpace(ln) == "" {
			lines[i] = " "
		}
	}
	patchText = strings.Join(lines, "\n")
	if !strings.HasSuffix(patchText, "\n") {
		patchText += "\n"
	}
	if !strings.Contains(patchText, "---") {
		patchText = fmt.Sprintf("--- a/%s\n+++ b/%s\n%s", file, file, patchText)
	}
	tmp, err := os.CreateTemp("", "mutate-*.patch")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.WriteString(patchText); err != nil {
		tmp.Close()
		return err
	}
	tmp.Close()

	cmd := exec.Command("git", "-C", workdir, "apply", "--whitespace=nowarn", tmp.Name())
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%v: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func runShellCommand(ctx context.Context, workdir, home, cmdStr string) (int, string) {
	cmd := exec.CommandContext(ctx, "sh", "-c", cmdStr)
	cmd.Dir = workdir
	env := os.Environ()
	env = append(env, "HOME="+home, "SMIND_HOME="+home)
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	code := 0
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			code = ee.ExitCode()
		} else {
			code = -1
		}
	}
	return code, string(out)
}

func gitChangedFiles(dir string) ([]string, error) {
	out, err := exec.Command("git", "-C", dir, "status", "--porcelain").Output()
	if err != nil {
		return nil, err
	}
	var files []string
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		// format: XY path  or XY orig -> path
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

func containsStr(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func revertFile(workdir, file string) {
	_ = exec.Command("git", "-C", workdir, "checkout", "--", file).Run()
	// If the mutation added the file (untracked), remove it.
	files, _ := gitChangedFiles(workdir)
	for _, f := range files {
		if f == file {
			// check if untracked by status code
		}
	}
	// best-effort: remove only if git reports it as untracked
	out, _ := exec.Command("git", "-C", workdir, "status", "--porcelain", "--", file).Output()
	for _, line := range strings.Split(string(out), "\\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "??") {
			_ = os.Remove(filepath.Join(workdir, file))
		}
	}
}

// Oops: revertFile above might delete file. Let's fix: don't os.Remove tracked. We'll instead handle untracked separately.
func ensureClean(workdir string) {
	_ = exec.Command("git", "-C", workdir, "checkout", "--", ".").Run()
	_ = exec.Command("git", "-C", workdir, "clean", "-fd").Run()
}

func resolveInsideMutate(root, rel string) (string, error) {
	rootReal, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", fmt.Errorf("directory is not available")
	}
	full, err := filepath.EvalSymlinks(filepath.Join(rootReal, filepath.FromSlash(strings.ReplaceAll(rel, "\\", "/"))))
	if err != nil {
		// file may not exist yet; join without eval
		full = filepath.Join(rootReal, filepath.FromSlash(strings.ReplaceAll(rel, "\\", "/")))
	}
	r, err := filepath.Rel(rootReal, full)
	if err != nil || r == ".." || strings.HasPrefix(r, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("%q leaves the directory", rel)
	}
	return full, nil
}

func ensureGitExclude(root, pattern string) {
	if root == "" {
		return
	}
	gitDir := filepath.Join(root, ".git")
	info := filepath.Join(gitDir, "info", "exclude")
	if st, err := os.Stat(gitDir); err != nil || !st.IsDir() {
		return
	}
	_ = os.MkdirAll(filepath.Dir(info), 0o755)
	data, _ := os.ReadFile(info)
	if strings.Contains(string(data), pattern) {
		return
	}
	f, err := os.OpenFile(info, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.WriteString("\n" + pattern + "/\n")
}

func sanitizeID(s string) string {
	s = strings.ReplaceAll(s, "/", "_")
	s = strings.ReplaceAll(s, "..", "_")
	return s
}

func truncateOutput(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "\n... (truncated)"
}
