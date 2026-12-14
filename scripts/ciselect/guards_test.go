package main

import (
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// notRepoWideScanners are test packages that find the repo root but do not
// read the source tree, so a change elsewhere cannot fail them. Each entry
// says what the package reads instead.
var notRepoWideScanners = map[string]string{
	"./internal/learning/probe/spike": "globs its own temp files and writes a research ledger; reads no source",
}

// dirReader matches the calls that list or walk directories.
var dirReader = regexp.MustCompile(`\b(os\.ReadDir|filepath\.WalkDir|filepath\.Walk|filepath\.Glob|fs\.WalkDir|fs\.Glob)\(`)

// rootFinder matches the helpers that return the module root.
var rootFinder = regexp.MustCompile(`\b(RepoRoot|repoRoot|ModuleRoot|moduleRoot)\(`)

// repoScanningTestPackages lists the Go packages (as "./dir" patterns) with a
// test file that both reaches the module root and lists or walks directories:
// a test that reads the whole tree, which a change in any package can fail.
func repoScanningTestPackages(t *testing.T, root string) []string {
	t.Helper()
	found := map[string]bool{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			switch {
			case rel == ".":
				return nil
			case strings.HasPrefix(d.Name(), "."), d.Name() == "node_modules", d.Name() == "testdata",
				rel == "web", rel == "mobile", rel == "desktop", rel == "docs-site", rel == "docs":
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(rel, "_test.go") {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		src := string(b)
		if !dirReader.MatchString(src) || !reachesRoot(src, path.Dir(rel)) {
			return nil
		}
		found[toPattern(path.Dir(rel))] = true
		return nil
	})
	if err != nil {
		t.Fatalf("walk %s: %v", root, err)
	}
	out := make([]string, 0, len(found))
	for p := range found {
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}

// reachesRoot reports whether src, a test file in package dir, names the
// module root itself: a root helper, or a relative path of exactly dir's
// depth ("../.." in internal/x, filepath.Join("..", "..")). A path below the
// root ("../../plugin-examples") reads one place, not the tree.
func reachesRoot(src, dir string) bool {
	if rootFinder.MatchString(src) {
		return true
	}
	if dir == "." {
		return false
	}
	depth := strings.Count(dir, "/") + 1
	ups := make([]string, depth)
	for i := range ups {
		ups[i] = ".."
	}
	slash := `"` + strings.Join(ups, "/") + `"`
	join := `filepath.Join("` + strings.Join(ups, `", "`) + `")`
	return strings.Contains(src, slash) || strings.Contains(src, join)
}

// TestSelect_EveryRepoScanningTestIsAGuard (#1519): a test that reads the
// whole tree (the crash.Go policy table, the gate construction check, ...)
// must run on every Go change, or the PR that breaks it merges green and
// develop turns red. Every package with such a test is on
// repoWideGuardPackages or on notRepoWideScanners with a reason.
func TestSelect_EveryRepoScanningTestIsAGuard(t *testing.T) {
	scanners := repoScanningTestPackages(t, filepath.Join("..", ".."))
	if len(scanners) == 0 {
		t.Fatal("found no repo-scanning test package; the scan is broken")
	}
	for _, p := range scanners {
		if containsStr(repoWideGuardPackages, p) {
			continue
		}
		if _, ok := notRepoWideScanners[p]; ok {
			continue
		}
		t.Errorf("%s has a test that reads the whole tree: add it to repoWideGuardPackages, or to notRepoWideScanners with what it reads instead", p)
	}
	for p := range notRepoWideScanners {
		if containsStr(repoWideGuardPackages, p) {
			t.Errorf("%s is on both lists", p)
		}
		if !containsStr(scanners, p) {
			t.Errorf("%s is on notRepoWideScanners but no longer has a repo-scanning test: drop it", p)
		}
	}
}

func TestSelect_RunsChange_IncludesCrashPolicyTable(t *testing.T) {
	s := Select([]string{"internal/runs/x.go"}, graph, true)
	if s.GoMode != "packages" || !containsStr(s.GoPackages, "./internal/crash") {
		t.Fatalf("a change in internal/runs must select ./internal/crash (the crash.Go policy table): %v", s.GoPackages)
	}
}
