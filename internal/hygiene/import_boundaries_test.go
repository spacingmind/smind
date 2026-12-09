package hygiene

import (
	"fmt"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

const importBoundariesModule = "github.com/spacingmind/smind"

type importBoundary struct {
	from   string
	to     string
	reason string
}

var importBoundaries = []importBoundary{
	{"internal/steward", "internal/wsapi",
		"steward is a judgement/policy layer: it must not depend on the WebSocket transport, so it stays usable from non-ws callers and tests."},
	{"internal/steward", "internal/server",
		"steward must not depend on the HTTP server or its embedded UI bundle."},
	{"internal/permpolicy", "internal/wsapi",
		"permpolicy decides permission outcomes; importing wsapi would let the transport layer approve itself."},
	{"internal/permpolicy", "internal/server",
		"permpolicy must stay free of the HTTP server so policy checks work without a daemon."},
	{"internal/validation", "internal/wsapi",
		"validation is a pure check; it must not pull in the WebSocket transport."},
	{"internal/validation", "internal/server",
		"validation must stay free of the HTTP server and its embedded assets."},
}

const importBoundariesBaselinePath = "internal/hygiene/testdata/import-boundaries-baseline.txt"

type importBoundaryFinding struct {
	from       string
	to         string
	file       string
	importPath string
}

func importBoundaryKey(f importBoundaryFinding) string {
	return fmt.Sprintf("%s -> %s: %s", f.from, f.to, f.file)
}

func scanImportBoundaries(root string, edges []importBoundary) ([]importBoundaryFinding, []string) {
	var findings []importBoundaryFinding
	var problems []string

	for _, e := range edges {
		if strings.TrimSpace(e.reason) == "" {
			problems = append(problems, fmt.Sprintf("%s -> %s: missing reason", e.from, e.to))
		}
		srcDir := filepath.Join(root, filepath.FromSlash(e.from))
		if _, err := os.Stat(srcDir); err != nil {
			problems = append(problems, fmt.Sprintf("%s: %v", e.from, err))
			continue
		}
		targetPrefix := importBoundariesModule + "/" + e.to
		err := filepath.WalkDir(srcDir, func(path string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				if d.Name() == "testdata" {
					return filepath.SkipDir
				}
				return nil
			}
			if filepath.Ext(path) != ".go" || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			rel, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			rel = filepath.ToSlash(rel)
			src, err := os.ReadFile(path)
			if err != nil {
				problems = append(problems, fmt.Sprintf("%s: %v", rel, err))
				return nil
			}
			fset := token.NewFileSet()
			f, err := parser.ParseFile(fset, path, src, parser.ImportsOnly)
			if err != nil {
				problems = append(problems, fmt.Sprintf("%s: %v", rel, err))
				return nil
			}
			for _, imp := range f.Imports {
				p := strings.Trim(imp.Path.Value, `"`)
				if p == targetPrefix || strings.HasPrefix(p, targetPrefix+"/") {
					findings = append(findings, importBoundaryFinding{
						from:       e.from,
						to:         e.to,
						file:       rel,
						importPath: p,
					})
				}
			}
			return nil
		})
		if err != nil {
			problems = append(problems, fmt.Sprintf("%s: %v", e.from, err))
		}
	}

	sort.Slice(findings, func(i, j int) bool {
		if findings[i].from != findings[j].from {
			return findings[i].from < findings[j].from
		}
		if findings[i].to != findings[j].to {
			return findings[i].to < findings[j].to
		}
		return findings[i].file < findings[j].file
	})
	return findings, problems
}

func parseImportBoundaryBaseline(text string) (map[string]bool, error) {
	out := map[string]bool{}
	for _, l := range strings.Split(text, "\n") {
		l = strings.TrimSpace(l)
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		out[l] = true
	}
	return out, nil
}

func compareImportBoundaryBaseline(found, baseline map[string]bool) []string {
	seen := map[string]bool{}
	var keys []string
	for k := range found {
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
		inFound := found[k]
		inBase := baseline[k]
		switch {
		case inFound && !inBase:
			bad = append(bad, fmt.Sprintf("forbidden import edge %s is new. Remove the import from the source package to restore the seam.", k))
		case !inFound && inBase:
			bad = append(bad, fmt.Sprintf("baseline line is fixed, delete it from %s: %s", importBoundariesBaselinePath, k))
		}
	}
	return bad
}

func TestImportBoundaries_current_tree_clean(t *testing.T) {
	root := repoRoot(t)
	raw, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(importBoundariesBaselinePath)))
	if err != nil {
		t.Fatal(err)
	}
	baseline, err := parseImportBoundaryBaseline(string(raw))
	if err != nil {
		t.Fatal(err)
	}
	findings, problems := scanImportBoundaries(root, importBoundaries)
	for _, p := range problems {
		t.Error(p)
	}
	found := map[string]bool{}
	for _, f := range findings {
		found[importBoundaryKey(f)] = true
	}
	for _, b := range compareImportBoundaryBaseline(found, baseline) {
		t.Error(b)
	}
}

func TestImportBoundaries_fixture_violation_reported(t *testing.T) {
	for _, e := range importBoundaries {
		e := e
		t.Run(e.from+"->"+e.to, func(t *testing.T) {
			root := t.TempDir()
			dir := filepath.Join(root, filepath.FromSlash(e.from))
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			body := "package x\n\nimport _ \"" + importBoundariesModule + "/" + e.to + "\"\n"
			if err := os.WriteFile(filepath.Join(dir, "x.go"), []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
			findings, problems := scanImportBoundaries(root, []importBoundary{e})
			if len(problems) != 0 {
				t.Fatalf("problems: %v", problems)
			}
			if len(findings) != 1 {
				t.Fatalf("expected one reported violation for %s -> %s, got %d: %+v", e.from, e.to, len(findings), findings)
			}
			if findings[0].from != e.from || findings[0].to != e.to {
				t.Fatalf("wrong edge reported: %+v", findings[0])
			}
			if findings[0].importPath != importBoundariesModule+"/"+e.to {
				t.Fatalf("wrong import path: %s", findings[0].importPath)
			}
		})
	}
}

func TestImportBoundaries_baseline_only_shrinks(t *testing.T) {
	key := "internal/steward -> internal/wsapi: internal/steward/x.go"
	base := map[string]bool{key: true}
	if got := compareImportBoundaryBaseline(map[string]bool{key: true}, map[string]bool{key: true}); len(got) != 0 {
		t.Fatalf("equal findings must pass: %v", got)
	}
	if got := compareImportBoundaryBaseline(map[string]bool{key: true, "internal/steward -> internal/wsapi: internal/steward/y.go": true}, base); len(got) != 1 {
		t.Fatalf("a new finding must fail: %v", got)
	}
	if got := compareImportBoundaryBaseline(map[string]bool{}, base); len(got) != 1 || !strings.Contains(got[0], "delete it") {
		t.Fatalf("a fixed finding must demand deletion: %v", got)
	}
	for _, e := range importBoundaries {
		if strings.TrimSpace(e.reason) == "" {
			t.Fatalf("edge %s -> %s has no reason", e.from, e.to)
		}
	}
}
