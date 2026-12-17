package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spacingmind/smind/internal/fasttools"
	"github.com/spacingmind/smind/internal/testutil"
)

// fastSession wires a fast-child MCP session over a worktree root with the
// real per-path policy check (floor only: the policy file is off).
func fastSession(t *testing.T, root string) *mcp.ClientSession {
	t.Helper()
	return fastSessionWith(t, root, t.TempDir(), false)
}

// fastSessionWith is fastSession with a chosen smind home (where the policy
// file lives) and the policy switch.
func fastSessionWith(t *testing.T, root, smindHome string, policyOn bool) *mcp.ClientSession {
	t.Helper()
	prev := fastPolicyEnabled
	fastPolicyEnabled = func() bool { return policyOn }
	t.Cleanup(func() { fastPolicyEnabled = prev })
	tools, err := fasttools.New(root, fastPolicyCheck(root, smindHome, "run-1"))
	if err != nil {
		t.Fatal(err)
	}
	tools.SetCommandCheck(fastCommandCheck(tools.Root(), smindHome, "run-1"))
	tools.SetEditCheck(fastEditCheck(tools.Root(), smindHome, "run-1"))
	t1, t2 := mcp.NewInMemoryTransports()
	if _, err := newFastMCPServer(tools).Connect(context.Background(), t1, nil); err != nil {
		t.Fatal(err)
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "v0"}, nil).Connect(context.Background(), t2, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

func fastWorktree(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	files := map[string]string{
		"main.go":     "package main\n\nfunc main() {}\n\nfunc helper() int { return 1 }\n",
		"docs/a.md":   "# Title\n\nneedle here\n",
		".env":        "TOKEN=needle-secret\n",
		"sub/b.txt":   "one\ntwo\nneedle three\n",
		"sub/c.go.md": "## heading\n",
	}
	for name, body := range files {
		p := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func fastCall(t *testing.T, cs *mcp.ClientSession, tool string, args map[string]any, out any) {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		t.Fatalf("%s: %v", tool, err)
	}
	if res.IsError {
		t.Fatalf("%s: tool error: %+v", tool, res.Content)
	}
	text := res.Content[0].(*mcp.TextContent).Text
	if err := json.Unmarshal([]byte(text), out); err != nil {
		t.Fatalf("%s: %v in %s", tool, err, text)
	}
}

// The catalogue is pinned: three read-only tools, fast_check (#1653) and
// fast_edit (#1654), which change things and so are not marked read-only.
func TestMcpFast_CatalogueIsPinned(t *testing.T) {
	cs := fastSession(t, fastWorktree(t))
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tool := range res.Tools {
		names = append(names, tool.Name)
		readOnly := tool.Annotations != nil && tool.Annotations.ReadOnlyHint
		if readOnly != (tool.Name != "fast_check" && tool.Name != "fast_edit") {
			t.Errorf("%s read-only = %v", tool.Name, readOnly)
		}
	}
	slices.Sort(names)
	if want := []string{"fast_check", "fast_edit", "fast_outline", "fast_search", "fast_slice"}; !slices.Equal(names, want) {
		t.Fatalf("catalogue = %v, want %v", names, want)
	}
}

// One fast_search call answers several queries, and the floor keeps a
// secret file out of every result.
func TestMcpFast_BatchedSearchSkipsFloorFiles(t *testing.T) {
	cs := fastSession(t, fastWorktree(t))
	var out []fasttools.Result
	fastCall(t, cs, "fast_search", map[string]any{"queries": []any{
		map[string]any{"kind": "text", "pattern": "needle"},
		map[string]any{"kind": "glob", "pattern": "*.go"},
	}}, &out)
	if len(out) != 2 {
		t.Fatalf("results = %d, want 2", len(out))
	}
	var paths []string
	for _, m := range out[0].Matches {
		paths = append(paths, m.Path)
		if strings.Contains(m.Text, "secret") {
			t.Fatalf("a floor-refused file leaked into the matches: %+v", m)
		}
	}
	slices.Sort(paths)
	if want := []string{"docs/a.md", "sub/b.txt"}; !slices.Equal(paths, want) {
		t.Fatalf("text matches in %v, want %v", paths, want)
	}
	if out[0].Skipped < 1 {
		t.Fatalf("skipped = %d, want the refused .env counted", out[0].Skipped)
	}
	if !slices.Equal(out[1].Files, []string{"main.go"}) {
		t.Fatalf("glob files = %v, want [main.go]", out[1].Files)
	}
}

// fast_slice reads ranges with line numbers and refuses a floor path per
// range, not for the whole call.
func TestMcpFast_SliceRefusesFloorPathPerRange(t *testing.T) {
	cs := fastSession(t, fastWorktree(t))
	var out []fasttools.Slice
	fastCall(t, cs, "fast_slice", map[string]any{"ranges": []any{
		map[string]any{"path": "sub/b.txt", "start": 2, "end": 3},
		map[string]any{"path": ".env"},
	}}, &out)
	if len(out) != 2 {
		t.Fatalf("slices = %d, want 2", len(out))
	}
	if !strings.Contains(out[0].Text, "needle three") || strings.Contains(out[0].Text, "one") {
		t.Fatalf("slice text = %q", out[0].Text)
	}
	if out[1].Error == "" || out[1].Text != "" {
		t.Fatalf("the .env range was not refused: %+v", out[1])
	}
}

// fast_outline lists a Go file's functions with their lines.
func TestMcpFast_Outline(t *testing.T) {
	cs := fastSession(t, fastWorktree(t))
	var out []fasttools.Outline
	fastCall(t, cs, "fast_outline", map[string]any{"paths": []any{"main.go"}}, &out)
	if len(out) != 1 {
		t.Fatalf("outlines = %d, want 1", len(out))
	}
	var names []string
	for _, e := range out[0].Entries {
		names = append(names, e.Name)
	}
	if !slices.Contains(names, "main") || !slices.Contains(names, "helper") {
		t.Fatalf("outline names = %v", names)
	}
}

// A path outside the worktree is refused whatever the policy says.
func TestMcpFast_OutsideRootRefused(t *testing.T) {
	cs := fastSession(t, fastWorktree(t))
	var out []fasttools.Slice
	fastCall(t, cs, "fast_slice", map[string]any{"ranges": []any{
		map[string]any{"path": "../outside.txt"},
	}}, &out)
	if len(out) != 1 || out[0].Error == "" {
		t.Fatalf("an outside path was not refused: %+v", out)
	}
}

// fast_check runs a command only when the policy allows it as Bash: with the
// policy off nothing allows a command, so it is refused and not run.
func TestMcpFast_Check_PolicyOff_Refused(t *testing.T) {
	testutil.Integration(t)
	root := fastWorktree(t)
	cs := fastSessionWith(t, root, t.TempDir(), false)
	var out []fasttools.CheckResult
	fastCall(t, cs, "fast_check", map[string]any{"commands": []any{
		map[string]any{"command": "touch made-by-check"},
	}}, &out)
	if len(out) != 1 || out[0].Status != fasttools.CheckRefused {
		t.Fatalf("got %+v", out)
	}
	if _, err := os.Stat(filepath.Join(root, "made-by-check")); err == nil {
		t.Fatal("a refused command ran")
	}
}

// With the policy on, an allowed command runs and one nothing allows is
// refused, in the same call.
func TestMcpFast_Check_PolicyAllowRuns(t *testing.T) {
	testutil.Integration(t)
	if runtime.GOOS == "windows" {
		t.Skip("check commands run with sh")
	}
	root := fastWorktree(t)
	home := t.TempDir()
	pol := `version: 1
rules:
  - id: echo
    action: allow
    why: "test"
    match:
      tool: Bash
      command:
        argv0: echo
      paths: {within: ["{worktree}"]}
`
	if err := os.MkdirAll(filepath.Join(home, "steward"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "steward", "policy.yaml"), []byte(pol), 0o600); err != nil {
		t.Fatal(err)
	}
	cs := fastSessionWith(t, root, home, true)
	var out []fasttools.CheckResult
	fastCall(t, cs, "fast_check", map[string]any{"commands": []any{
		map[string]any{"command": "echo allowed-output"},
		map[string]any{"command": "touch made-by-check"},
	}}, &out)
	if len(out) != 2 || out[0].Status != fasttools.CheckPassed || !strings.Contains(out[0].Output, "allowed-output") {
		t.Fatalf("allowed = %+v", out)
	}
	if out[1].Status != fasttools.CheckRefused {
		t.Fatalf("not allowed = %+v", out[1])
	}
}

// fast_edit writes ordinary worktree files and refuses a floor path such as
// .env, leaving every file as it was.
func TestMcpFast_Edit_FloorPathRefusesCall(t *testing.T) {
	root := fastWorktree(t)
	cs := fastSession(t, root)
	var out fasttools.EditResult
	fastCall(t, cs, "fast_edit", map[string]any{"edits": []any{
		map[string]any{"path": "sub/b.txt", "oldText": "two", "newText": "TWO"},
		map[string]any{"path": ".env", "oldText": "TOKEN", "newText": "X"},
	}}, &out)
	if out.Applied || out.Error == "" {
		t.Fatalf("got %+v", out)
	}
	if b, _ := os.ReadFile(filepath.Join(root, "sub/b.txt")); string(b) != "one\ntwo\nneedle three\n" {
		t.Fatalf("b.txt changed: %q", b)
	}
	fastCall(t, cs, "fast_edit", map[string]any{"edits": []any{
		map[string]any{"path": "sub/b.txt", "oldText": "two", "newText": "TWO"},
		map[string]any{"path": "docs/a.md", "oldText": "needle here", "newText": "found"},
	}}, &out)
	if !out.Applied || len(out.Files) != 2 {
		t.Fatalf("got %+v", out)
	}
	if b, _ := os.ReadFile(filepath.Join(root, "docs/a.md")); !strings.Contains(string(b), "found") {
		t.Fatalf("a.md = %q", b)
	}
}
