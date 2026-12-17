package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spacingmind/smind/internal/fasttools"
)

// fastSession wires a fast-child MCP session over a worktree root with the
// real per-path policy check (floor only: the policy file is off).
func fastSession(t *testing.T, root string) *mcp.ClientSession {
	t.Helper()
	prev := fastPolicyEnabled
	fastPolicyEnabled = func() bool { return false }
	t.Cleanup(func() { fastPolicyEnabled = prev })
	tools, err := fasttools.New(root, fastPolicyCheck(root, t.TempDir(), "run-1"))
	if err != nil {
		t.Fatal(err)
	}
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

// The catalogue is pinned: exactly three tools, every one read-only.
func TestMcpFast_CatalogueIsThreeReadOnlyTools(t *testing.T) {
	cs := fastSession(t, fastWorktree(t))
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tool := range res.Tools {
		names = append(names, tool.Name)
		if tool.Annotations == nil || !tool.Annotations.ReadOnlyHint {
			t.Errorf("%s is not marked read-only", tool.Name)
		}
	}
	slices.Sort(names)
	if want := []string{"fast_outline", "fast_search", "fast_slice"}; !slices.Equal(names, want) {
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
