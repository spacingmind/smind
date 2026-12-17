package fasttools

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func write(t *testing.T, root, rel, body string) string {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func newTools(t *testing.T, check func(string) error) (*Tools, string) {
	t.Helper()
	root := t.TempDir()
	write(t, root, "main.go", "package main\n\nfunc main() {\n\thello()\n}\n\nfunc hello() {}\n")
	write(t, root, "pkg/a.go", "package pkg\n\n// Needle here\ntype A struct{}\n\nfunc (a *A) Run() {}\n")
	write(t, root, "web/app.ts", "export function start() {}\nexport class App {}\nconst go = async () => 1\n")
	write(t, root, "node_modules/x/needle.js", "Needle\n")
	write(t, root, ".git/needle", "Needle\n")
	tl, err := New(root, check)
	if err != nil {
		t.Fatal(err)
	}
	return tl, root
}

// FastTools_BatchedSearch_ScopedToWorktree: several queries in one call, every
// path inside the root, and nothing outside it (a ../ path, an absolute path
// elsewhere, a symlink out).
func TestFastTools_BatchedSearch_ScopedToWorktree(t *testing.T) {
	tl, root := newTools(t, nil)
	outside := t.TempDir()
	write(t, outside, "secret.txt", "Needle outside\n")
	if err := os.Symlink(filepath.Join(outside, "secret.txt"), filepath.Join(root, "link.txt")); err != nil {
		t.Skip("symlinks unavailable:", err)
	}
	res, err := tl.Search(context.Background(), []Query{
		{Kind: "text", Pattern: "Needle"},
		{Kind: "regex", Pattern: `func \w+\(`, Glob: "*.go"},
		{Kind: "glob", Pattern: "**/*.go"},
		{Kind: "text", Pattern: "Needle", Path: "../"},
		{Kind: "text", Pattern: "Needle", Path: outside},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(res) != 5 {
		t.Fatalf("got %d results", len(res))
	}
	if got := res[0].Matches; len(got) != 1 || got[0].Path != "pkg/a.go" || got[0].Line != 3 {
		t.Fatalf("text matches = %+v (node_modules, .git and the symlink out must be skipped)", got)
	}
	if len(res[1].Matches) != 2 {
		t.Fatalf("regex matches = %+v", res[1].Matches)
	}
	if strings.Join(res[2].Files, ",") != "main.go,pkg/a.go" {
		t.Fatalf("glob files = %v", res[2].Files)
	}
	for _, i := range []int{3, 4} {
		if !strings.Contains(res[i].Error, ErrOutside.Error()) {
			t.Fatalf("query %d: error %q, want outside", i, res[i].Error)
		}
	}
	if _, err := tl.Search(context.Background(), make([]Query, MaxQueries+1)); err == nil {
		t.Fatal("more than MaxQueries queries must be refused")
	}
}

// FastTools_PolicyCheckedPerCall: the policy sees every file a call reads, and
// a refused path is skipped by a search and refused by an outline or slice.
func TestFastTools_PolicyCheckedPerCall(t *testing.T) {
	var seen []string
	deny := errors.New("denied by policy")
	tl, root := newTools(t, func(abs string) error {
		seen = append(seen, abs)
		if filepath.Base(abs) == "a.go" {
			return deny
		}
		return nil
	})
	res, err := tl.Search(context.Background(), []Query{{Kind: "text", Pattern: "Needle"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(res[0].Matches) != 0 || res[0].Skipped != 1 {
		t.Fatalf("search = %+v, want the refused file skipped", res[0])
	}
	outs, _ := tl.Outlines([]string{"pkg/a.go"})
	if outs[0].Error != deny.Error() {
		t.Fatalf("outline error = %q", outs[0].Error)
	}
	sl, _ := tl.Slices([]SliceRequest{{Path: "pkg/a.go"}})
	if sl[0].Error != deny.Error() {
		t.Fatalf("slice error = %q", sl[0].Error)
	}
	wantMain := filepath.Join(tl.Root(), "main.go")
	found := false
	for _, s := range seen {
		if s == wantMain {
			found = true
		}
	}
	if !found {
		t.Fatalf("policy never saw %s (saw %v, root %s)", wantMain, seen, root)
	}
}

// FastTools_OutputCapped: matches, lines and bytes stop at their caps and say so.
func TestFastTools_OutputCapped(t *testing.T) {
	tl, root := newTools(t, nil)
	var sb strings.Builder
	for i := 0; i < 1000; i++ {
		fmt.Fprintf(&sb, "hit %d %s\n", i, strings.Repeat("x", 400))
	}
	write(t, root, "big.txt", sb.String())
	res, err := tl.Search(context.Background(), []Query{{Kind: "text", Pattern: "hit"}})
	if err != nil {
		t.Fatal(err)
	}
	r := res[0]
	if !r.Truncated || len(r.Matches) > MaxMatchesPerQuery {
		t.Fatalf("got %d matches, truncated=%v", len(r.Matches), r.Truncated)
	}
	for _, m := range r.Matches {
		if len(m.Text) > MaxLineBytes+len("…") {
			t.Fatalf("line not cut: %d bytes", len(m.Text))
		}
	}
	sl, err := tl.Slices([]SliceRequest{{Path: "big.txt", Start: 1, End: 1000}})
	if err != nil {
		t.Fatal(err)
	}
	if !sl[0].Truncated || len(sl[0].Text) > MaxBytesPerQuery || sl[0].TotalLines != 1000 {
		t.Fatalf("slice: truncated=%v bytes=%d total=%d", sl[0].Truncated, len(sl[0].Text), sl[0].TotalLines)
	}
}

func TestFastTools_Outline(t *testing.T) {
	tl, _ := newTools(t, nil)
	outs, err := tl.Outlines([]string{"main.go", "pkg/a.go", "web/app.ts", "missing.go"})
	if err != nil {
		t.Fatal(err)
	}
	names := func(o Outline) string {
		var n []string
		for _, e := range o.Entries {
			n = append(n, e.Kind+":"+e.Name)
		}
		return strings.Join(n, ",")
	}
	if got := names(outs[0]); got != "func:main,func:hello" {
		t.Fatalf("main.go = %s", got)
	}
	if got := names(outs[1]); got != "struct:A,method:*A.Run" {
		t.Fatalf("a.go = %s", got)
	}
	if got := names(outs[2]); got != "function:start,class:App,function:go" {
		t.Fatalf("app.ts = %s", got)
	}
	if outs[3].Error == "" {
		t.Fatal("a missing file must carry an error")
	}
}

func TestFastTools_Slice(t *testing.T) {
	tl, _ := newTools(t, nil)
	sl, err := tl.Slices([]SliceRequest{{Path: "main.go", Start: 3, End: 5}})
	if err != nil {
		t.Fatal(err)
	}
	if sl[0].Text != "3  func main() {\n4  \thello()\n5  }\n" || sl[0].TotalLines != 7 {
		t.Fatalf("slice = %+v", sl[0])
	}
}

func TestFastTools_GitArgs(t *testing.T) {
	for _, ok := range [][]string{{"log", "--oneline", "-5"}, {"show", "HEAD:main.go"}, {"grep", "-n", "x"}} {
		if err := checkGitArgs(ok); err != nil {
			t.Fatalf("%v refused: %v", ok, err)
		}
	}
	for _, bad := range [][]string{{"commit"}, {"push"}, {"diff", "--output=/tmp/x"}, {"grep", "-Ovim", "x"}, {"log", "--exec=sh"}, {"blame", "--contents", "/etc/passwd", "f"}, {"diff", "--no-index", "/a", "/b"}, {"log", "-c", "x"}} {
		if err := checkGitArgs(bad); err == nil {
			t.Fatalf("%v must be refused", bad)
		}
	}
}

func TestFastTools_GitQuery(t *testing.T) {
	tl, _ := newTools(t, nil)
	var gotDir string
	var gotArgs []string
	tl.git = func(_ context.Context, dir string, args ...string) ([]byte, error) {
		gotDir, gotArgs = dir, args
		return []byte("abc123 first\n"), nil
	}
	res, err := tl.Search(context.Background(), []Query{{Kind: "git", Args: []string{"log", "--oneline"}}, {Kind: "git", Args: []string{"push"}}})
	if err != nil {
		t.Fatal(err)
	}
	if res[0].Output != "abc123 first\n" || gotDir != tl.Root() || strings.Join(gotArgs, " ") != "log --oneline" {
		t.Fatalf("git result = %+v dir=%s args=%v", res[0], gotDir, gotArgs)
	}
	if res[1].Error == "" {
		t.Fatal("git push must be refused")
	}
}

func TestGlobRegexp(t *testing.T) {
	cases := []struct {
		glob, path string
		want       bool
	}{
		{"*.go", "a/b/c.go", true},
		{"**/*.go", "c.go", true},
		{"**/*.go", "a/b/c.go", true},
		{"cmd/*.go", "cmd/x.go", true},
		{"cmd/*.go", "cmd/sub/x.go", false},
		{"*.{ts,tsx}", "web/a.tsx", true},
		{"*.{ts,tsx}", "web/a.js", false},
	}
	for _, c := range cases {
		re, err := globRegexp(c.glob)
		if err != nil {
			t.Fatal(err)
		}
		if got := globMatch(re, c.glob, c.path); got != c.want {
			t.Fatalf("%s vs %s = %v", c.glob, c.path, got)
		}
	}
}
