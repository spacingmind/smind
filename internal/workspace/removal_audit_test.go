package workspace

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// Each removal function must be classified explicitly. Counts also catch a
// new removal call added to an already classified function. Function literals
// are attributed to the named function containing them, including cleanups.
func Test_every_removal_call_site_is_classified(t *testing.T) {
	type classification struct {
		count  int
		reason string
	}
	allowed := map[string]classification{
		"archive_branch.go:removeLeftoverWorktree": {count: 2, reason: "guarded by assertRemovable before git and directory cleanup"},
		"delete.go:checkpointAndRemoveWorktree":    {count: 1, reason: "guarded by assertRemovable and the InPlace early return"},
		"git.go:gitWorktreeRemove":                 {count: 1, reason: "guarded by the assertRemovable callback before worktree remove"},
		"worktree_root.go:worktreePathFor":         {count: 1, reason: "removes only the write-probe file this function just created with os.CreateTemp"},
		"git.go:snapshotIndex":                     {count: 1, reason: "cleanup of the temp index path returned by snapshotIndexCtx, created with os.CreateTemp"},
		"git.go:snapshotIndexCtx":                  {count: 3, reason: "temporary index file created by this function with os.CreateTemp, removed on its own error paths"},
		"snapshot.go:drop":                         {count: 1, reason: "shared snapshot's temp index (os.CreateTemp in buildSnapshot), removed only when refs == 0"},
		"pr.go:pushCleanBranch":                    {count: 2, reason: "guarded by assertRemovable for the temporary worktree and its container"},
		"task.go:CreateTask":                       {count: 2, reason: "undo paths guarded by assertRemovable through gitWorktreeRemove"},
		"task.go:discardTask":                      {count: 1, reason: "guarded by assertRemovable through gitWorktreeRemove and skips InPlace tasks"},
		"turntree.go:CaptureWorktreeTree":          {count: 1, reason: "removes only the temporary index file this function created with os.CreateTemp"},
		"turntree.go:removeFinal":                  {count: 1, reason: "removes a final undo entry after Lstat refuses ordinary directories; callers guard parent paths against links and worktree escape"},
	}
	found := map[string][]string{}
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		osAliases := map[string]bool{}
		for _, imp := range file.Imports {
			path, err := strconv.Unquote(imp.Path.Value)
			if err != nil {
				t.Fatal(err)
			}
			if path != "os" {
				continue
			}
			alias := "os"
			if imp.Name != nil {
				alias = imp.Name.Name
			}
			osAliases[alias] = true
		}
		for _, decl := range file.Decls {
			enclosing := "<package>"
			if fn, ok := decl.(*ast.FuncDecl); ok {
				enclosing = fn.Name.Name
			}
			ast.Inspect(decl, func(node ast.Node) bool {
				call, ok := node.(*ast.CallExpr)
				if !ok || !isRemovalAuditCall(call, osAliases) {
					return true
				}
				key := filepath.Base(name) + ":" + enclosing
				found[key] = append(found[key], fset.Position(call.Pos()).String())
				return true
			})
		}
	}
	keys := make([]string, 0, len(found))
	for key := range found {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		sites := found[key]
		entry, ok := allowed[key]
		if !ok {
			t.Errorf("unclassified removal at %s; classify and add this exact map entry:\n%q: {count: %d, reason: %q},", strings.Join(sites, ", "), key, len(sites), "TODO: explain removal safety")
			continue
		}
		if strings.TrimSpace(entry.reason) == "" {
			t.Errorf("%s: missing removal safety reason", key)
		}
		if entry.count != len(sites) {
			t.Errorf("%s: removal count changed from %d to %d (%s); review every site before updating the allow-list", key, entry.count, len(sites), strings.Join(sites, ", "))
		}
	}
	for key := range allowed {
		if _, ok := found[key]; !ok {
			t.Errorf("stale removal allow-list entry: %q; delete it", key)
		}
	}
}

func isRemovalAuditCall(call *ast.CallExpr, osAliases map[string]bool) bool {
	name := ""
	switch fn := call.Fun.(type) {
	case *ast.Ident:
		name = fn.Name
		if osAliases["."] && (name == "Remove" || name == "RemoveAll") {
			return true
		}
	case *ast.SelectorExpr:
		name = fn.Sel.Name
		if pkg, ok := fn.X.(*ast.Ident); ok && osAliases[pkg.Name] && (name == "Remove" || name == "RemoveAll") {
			return true
		}
	}
	if name == "gitWorktreeRemove" {
		return true
	}
	if name != "runGit" && name != "runWorktreeGit" && name != "runGitOutput" {
		return false
	}
	worktree, remove := false, false
	for _, arg := range call.Args {
		ast.Inspect(arg, func(node ast.Node) bool {
			literal, ok := node.(*ast.BasicLit)
			if !ok || literal.Kind != token.STRING {
				return true
			}
			value, err := strconv.Unquote(literal.Value)
			if err != nil {
				return true // ParseFile already rejects invalid Go string literals.
			}
			worktree = worktree || value == "worktree"
			remove = remove || value == "remove"
			return true
		})
	}
	return worktree && remove
}
