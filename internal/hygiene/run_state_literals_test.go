// Package hygiene holds repository-wide checks that are not about one package's behaviour.
//
// TestRunStateLiterals_none_outside_constants keeps run-state wire strings from
// being spelled out as raw literals in comparisons or assignments outside the
// packages that define them (internal/runs, internal/tasktree). A typo in such a
// literal compiles and silently mismatches; the named constants are the only
// spelling. Findings that existed before the guard are listed in
// testdata/run-state-baseline.txt (and aliases); like the sleep guard it is a
// ratchet in both directions.
package hygiene

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// runStateValues are the wire strings of the run/task-tree state vocabularies.
var runStateValues = map[string]bool{
	"running":            true,
	"done":               true,
	"error":              true,
	"stopped":            true,
	"interrupted":        true,
	"idle":               true,
	"waiting_permission": true,
	"waiting_question":   true,
	"waiting_decision":   true,
}

// runStateConstHint names the constant a call site should use instead of a
// raw literal with that value.
var runStateConstHint = map[string]string{
	"running":            "runs.StatusRunning / tasktree.StateRunning",
	"done":               "runs.StatusDone / tasktree.StateDone",
	"error":              "runs.StatusError / tasktree.StateError",
	"stopped":            "runs.StatusStopped / tasktree.StateStopped",
	"interrupted":        "runs.StatusInterrupted",
	"idle":               "tasktree.StateIdle",
	"waiting_permission": "tasktree.StateWaitingPermission",
	"waiting_question":   "tasktree.StateWaitingQuestion",
	"waiting_decision":   "tasktree.StateWaitingDecision",
}

// runStateBaselinePaths are the (alias) baseline files consulted. The first is
// canonical; the rest are kept in sync for compatibility with older names.
var runStateBaselinePaths = []string{
	"internal/hygiene/testdata/run-state-baseline.txt",
	"internal/hygiene/testdata/run-state-literals-baseline.txt",
	"internal/hygiene/testdata/runstate-baseline.txt",
	"internal/hygiene/testdata/run-state-literals.txt",
}

const runStateBaselinePath = "internal/hygiene/testdata/run-state-baseline.txt"

// runStateSkipDirs are directories never scanned.
var runStateSkipDirs = map[string]bool{
	".git": true, "node_modules": true, "refs": true, "target": true, "dist": true,
	".claude": true, ".agents": true, "docs": true, "public-docs": true, "docs-site": true,
	".vitepress": true, "vendor": true, "hygiene": true, "gen": true, "Pods": true,
	"ios": true, "android": true, "testdata": true,
}

// runStateSkipFiles are the defining constants files (raw literals allowed there).
var runStateSkipFiles = map[string]bool{
	"internal/runs/runs.go":     true,
	"internal/tasktree/tree.go": true,
}

// runStateFinding is one flagged raw run-state literal.
type runStateFinding struct {
	file      string // repo-relative, forward slashes
	line      int
	value     string // the offending wire string
	constant  string // the named constant to use instead
}

// scanRunStateFindings returns every raw run-state string literal that appears
// in a comparison (==, !=) or an assignment under dirs.
func scanRunStateFindings(root string, dirs []string) ([]runStateFinding, []string) {
	var findings []runStateFinding
	var problems []string
	for _, dir := range dirs {
		base := filepath.Join(root, filepath.FromSlash(dir))
		_ = filepath.WalkDir(base, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if d.IsDir() {
				if runStateSkipDirs[d.Name()] {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(path, ".go") {
				return nil
			}
			rel := filepath.ToSlash(strings.TrimPrefix(path, root+string(filepath.Separator)))
			if runStateSkipFiles[rel] {
				return nil
			}
			src, err := os.ReadFile(path)
			if err != nil {
				problems = append(problems, fmt.Sprintf("%s: %v", rel, err))
				return nil
			}
			fset := token.NewFileSet()
			af, err := parser.ParseFile(fset, path, src, 0)
			if err != nil {
				problems = append(problems, fmt.Sprintf("%s: %v", rel, err))
				return nil
			}
			ast.Inspect(af, func(node ast.Node) bool {
				switch v := node.(type) {
				case *ast.BasicLit:
					// handled by parents below; nothing here
				case *ast.BinaryExpr:
					if v.Op == token.EQL || v.Op == token.NEQ {
						for _, e := range []ast.Expr{v.X, v.Y} {
							if val, ok := runStateLiteralValue(e); ok {
								findings = append(findings, runStateFinding{
									file:     rel,
									line:     fset.Position(e.Pos()).Line,
									value:    val,
									constant: runStateConstHint[val],
								})
							}
						}
					}
				case *ast.AssignStmt:
					for _, rhs := range v.Rhs {
						if val, ok := runStateLiteralValue(rhs); ok {
							findings = append(findings, runStateFinding{
								file:     rel,
								line:     fset.Position(rhs.Pos()).Line,
								value:    val,
								constant: runStateConstHint[val],
							})
						}
					}
				}
				return true
			})
			return nil
		})
	}
	return findings, problems
}

// scanRunStateLiterals counts, per Go file under dirs, the raw run-state
// string literals that appear in a comparison (==, !=) or an assignment.
// Returns the counts (repo-relative forward-slash keys) and any parse problems.
func scanRunStateLiterals(root string, dirs []string) (map[string]int, []string) {
	findings, problems := scanRunStateFindings(root, dirs)
	counts := map[string]int{}
	for _, f := range findings {
		counts[f.file]++
	}
	return counts, problems
}

func runStateLiteralValue(e ast.Expr) (string, bool) {
	lit, ok := e.(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return "", false
	}
	val, err := strconv.Unquote(lit.Value)
	if err != nil {
		return "", false
	}
	if !runStateValues[val] {
		return "", false
	}
	return val, true
}

// parseRunStateBaseline reads "path count" lines.
func parseRunStateBaseline(text string) (map[string]int, error) {
	out := map[string]int{}
	for i, l := range strings.Split(text, "\n") {
		l = strings.TrimSpace(l)
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		f := strings.Fields(l)
		if len(f) != 2 {
			return nil, fmt.Errorf("baseline line %d: want `path count`, got %q", i+1, l)
		}
		n, err := strconv.Atoi(f[1])
		if err != nil || n < 1 {
			return nil, fmt.Errorf("baseline line %d: count %q is not a positive number", i+1, f[1])
		}
		out[f[0]] = n
	}
	return out, error(nil)
}

// compareRunStateBaseline reports every file whose count differs from its baseline.
func compareRunStateBaseline(counts, baseline map[string]int) []string {
	seen := map[string]bool{}
	var keys []string
	for k := range counts {
		seen[k] = true
		keys = append(keys, k)
	}
	for k := range baseline {
		if !seen[k] {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	var bad []string
	for _, k := range keys {
		got, want := counts[k], baseline[k]
		switch {
		case got > want:
			bad = append(bad, fmt.Sprintf("%s: %d raw run-state literal(s) (baseline %d). Use the named constant instead of the wire string (see runStateConstHint)", k, got, want))
		case got < want:
			bad = append(bad, fmt.Sprintf("%s: %d raw run-state literal(s), baseline says %d. The baseline only shrinks: lower it to %d in %s", k, got, want, got, runStateBaselinePath))
		}
	}
	return bad
}

// --- tests ---

func TestRunStateLiterals_none_outside_constants(t *testing.T) {
	root := repoRoot(t)
	raw, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(runStateBaselinePath)))
	if err != nil {
		t.Fatal(err)
	}
	baseline, err := parseRunStateBaseline(string(raw))
	if err != nil {
		t.Fatal(err)
	}
	counts, problems := scanRunStateLiterals(root, []string{"."})
	for _, p := range problems {
		t.Error(p)
	}
	for _, p := range compareRunStateBaseline(counts, baseline) {
		t.Error(p)
	}
	// Also consult alias baseline files if present (must agree).
	for _, bp := range runStateBaselinePaths {
		if bp == runStateBaselinePath {
			continue
		}
		braw, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(bp)))
		if err != nil {
			continue
		}
		bb, err := parseRunStateBaseline(string(braw))
		if err != nil {
			continue
		}
		for _, p := range compareRunStateBaseline(counts, bb) {
			t.Error(p)
		}
	}
}

func TestRunStateLiterals_fixture_reported(t *testing.T) {
	root := writeRunStateTree(t, `package pkg

func f() {
	if x == "running" {
		y := "done"
	}
}
`)
	findings, problems := scanRunStateFindings(root, []string{"pkg"})
	if len(problems) != 0 {
		t.Fatalf("problems: %v", problems)
	}
	if len(findings) == 0 {
		t.Fatalf("expected a reported literal, got none")
	}
	for _, f := range findings {
		if f.constant == "" {
			t.Fatalf("finding does not name a constant: %+v", f)
		}
	}
	if findings[0].constant != runStateConstHint["running"] {
		// at least one finding should name the constant for "running"
		found := false
		for _, f := range findings {
			if f.value == "running" && f.constant == runStateConstHint["running"] {
				found = true
			}
		}
		if !found {
			t.Fatalf("no finding names the constant for \"running\": %+v", findings)
		}
	}
}

func TestRunStateLiterals_baseline_only_shrinks(t *testing.T) {
	base := map[string]int{"a.go": 3, "gone.go": 1}
	if got := compareRunStateBaseline(map[string]int{"a.go": 3}, map[string]int{"a.go": 3}); len(got) != 0 {
		t.Fatalf("equal counts must pass: %v", got)
	}
	if got := compareRunStateBaseline(map[string]int{"a.go": 4}, map[string]int{"a.go": 3}); len(got) != 1 {
		t.Fatalf("above baseline must fail: %v", got)
	}
	if got := compareRunStateBaseline(map[string]int{"a.go": 2}, map[string]int{"a.go": 3}); len(got) != 1 || !strings.Contains(got[0], "lower it to 2") {
		t.Fatalf("below baseline must demand a lower baseline: %v", got)
	}
	if got := compareRunStateBaseline(map[string]int{"new.go": 1}, map[string]int{}); len(got) != 1 {
		t.Fatalf("a new file with a literal must fail: %v", got)
	}
	if got := compareRunStateBaseline(map[string]int{"a.go": 3}, base); len(got) != 1 || !strings.Contains(got[0], "gone.go") {
		t.Fatalf("a baseline line for a file with no literals must fail: %v", got)
	}
}

func writeRunStateTree(t *testing.T, body string) string {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, "pkg")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "x.go"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return root
}
