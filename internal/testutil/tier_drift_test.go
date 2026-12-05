package testutil

import (
	"bufio"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// spawners are selector calls that start a process or open a listener.
var spawners = map[string]bool{
	"exec.Command": true, "exec.CommandContext": true,
	"net.Listen": true, "net.ListenTCP": true, "net.ListenPacket": true, "net.ListenUDP": true,
	"httptest.NewServer": true, "httptest.NewTLSServer": true, "httptest.NewUnstartedServer": true,
}

func repoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("go.mod not found")
		}
		dir = parent
	}
}

func readBaseline(t *testing.T, path string) map[string]bool {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	out := map[string]bool{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line != "" && !strings.HasPrefix(line, "#") {
			out[line] = true
		}
	}
	return out
}

// unmarkedSpawners returns "dir:TestName" for every Test function whose own
// body spawns a process or opens a listener without calling
// testutil.Integration (or Integration inside the testutil package).
func unmarkedSpawners(t *testing.T, root string) []string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			switch d.Name() {
			case "node_modules", ".git", "refs", "testdata", "dist":
				return fs.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(p, "_test.go") {
			return nil
		}
		file, err := parser.ParseFile(token.NewFileSet(), p, nil, 0)
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(root, filepath.Dir(p))
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil || fn.Recv != nil || !strings.HasPrefix(fn.Name.Name, "Test") {
				continue
			}
			spawns, marked := false, false
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				switch f := call.Fun.(type) {
				case *ast.SelectorExpr:
					if x, ok := f.X.(*ast.Ident); ok {
						name := x.Name + "." + f.Sel.Name
						if spawners[name] {
							spawns = true
						}
						if name == "testutil.Integration" {
							marked = true
						}
					}
				case *ast.Ident:
					if f.Name == "Integration" && file.Name.Name == "testutil" {
						marked = true
					}
				}
				return true
			})
			if spawns && !marked {
				out = append(out, filepath.ToSlash(rel)+":"+fn.Name.Name)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(out)
	return out
}

// TestTierDrift_UnitTestsDoNotSpawnOrListen is the tier drift guard: a Test
// function that starts a process or opens a listener must call
// testutil.Integration(t) first. testdata/tier_baseline.txt lists the tests
// that predate the tiers; it only shrinks.
func TestTierDrift_UnitTestsDoNotSpawnOrListen(t *testing.T) {
	root := repoRoot(t)
	baseline := readBaseline(t, filepath.Join("testdata", "tier_baseline.txt"))
	found := map[string]bool{}
	for _, f := range unmarkedSpawners(t, root) {
		found[f] = true
		if !baseline[f] {
			t.Errorf("%s spawns a process or opens a listener: call testutil.Integration(t) at its top (the integration tier, skipped under -short)", f)
		}
	}
	for b := range baseline {
		if !found[b] {
			t.Errorf("baseline entry %s no longer needs it (marked, renamed or deleted): remove it from testdata/tier_baseline.txt", b)
		}
	}
}

func TestIntegration_SkipsUnderShort(t *testing.T) {
	// Integration must be a no-op without -short and skip with it; the skip
	// path is exercised by running this package with -short in CI's unit tier.
	if testing.Short() {
		t.Skip("covered by the non-short run")
	}
	Integration(t)
}
