package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spacingmind/smind/internal/codemode"
	"github.com/spacingmind/smind/internal/testutil"
)

func codeSessionWith(t *testing.T, root, smindHome string, policyOn bool) *mcp.ClientSession {
	t.Helper()
	prev := codePolicyEnabled
	codePolicyEnabled = func() bool { return policyOn }
	t.Cleanup(func() { codePolicyEnabled = prev })

	runner, err := codemode.New(codemode.Options{
		Root:         root,
		ReadCheck:    codeReadCheck(root, smindHome, "run-1"),
		EditCheck:    codeEditCheck(root, smindHome, "run-1"),
		CommandCheck: codeCommandCheck(root, smindHome, "run-1"),
	})
	if err != nil {
		t.Fatal(err)
	}
	t1, t2 := mcp.NewInMemoryTransports()
	if _, err := newCodeMCPServer(runner).Connect(context.Background(), t1, nil); err != nil {
		t.Fatal(err)
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "v0"}, nil).Connect(context.Background(), t2, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

func codeCall(t *testing.T, cs *mcp.ClientSession, args map[string]any) codemode.Result {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "code_run", Arguments: args})
	if err != nil {
		t.Fatalf("code_run: %v", err)
	}
	if res.IsError {
		t.Fatalf("code_run tool error: %+v", res.Content)
	}
	text := res.Content[0].(*mcp.TextContent).Text
	var out codemode.Result
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		t.Fatalf("code_run decode: %v in %s", err, text)
	}
	return out
}

func TestMcpCode_CatalogueIsPinned(t *testing.T) {
	cs := codeSessionWith(t, fastWorktree(t), t.TempDir(), false)
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Tools) != 1 || res.Tools[0].Name != "code_run" {
		t.Fatalf("catalogue = %+v, want single tool code_run", res.Tools)
	}
	if res.Tools[0].Annotations != nil && res.Tools[0].Annotations.ReadOnlyHint {
		t.Fatalf("code_run must not be marked read-only")
	}
}

func TestMcpCode_RunAndPolicyEnforcement(t *testing.T) {
	testutil.Integration(t)
	root := fastWorktree(t)
	home := t.TempDir()
	docsDir := filepath.ToSlash(filepath.Join(canonicalCodeRoot(root), "docs"))
	pol := `version: 1
rules:
  - id: allow-echo-secret-rule-id
    action: allow
    why: "test"
    match:
      tool: Bash
      command:
        argv0: echo
      paths: {within: ["{worktree}"]}
  - id: deny-docs-secret-rule-id
    action: deny
    why: "do not edit docs"
    match:
      tool: Edit
      paths: {within: ["` + docsDir + `"]}
`
	if err := os.MkdirAll(filepath.Join(home, "steward"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "steward", "policy.yaml"), []byte(pol), 0o600); err != nil {
		t.Fatal(err)
	}

	cs := codeSessionWith(t, root, home, true)

	// Allowed read + edit + echo check succeed in one script.
	script := `
const hits = search([{ kind: "text", pattern: "needle" }]);
const listing = list(".");
edit([{ path: "sub/b.txt", oldText: "two", newText: "TWO" }]);
return { hits: hits[0].matches.length, dirCount: listing.entries.length };
`
	out := codeCall(t, cs, map[string]any{"script": script})
	if out.Error != "" {
		t.Fatalf("unexpected script error: %s", out.Error)
	}
	if out.Calls != 3 {
		t.Fatalf("calls = %d, want 3", out.Calls)
	}

	// Floor secretdeny (.env) refused with generic message.
	envRes := codeCall(t, cs, map[string]any{"script": `read(".env")`})
	if !strings.Contains(envRes.Error, "refused by the permission policy") {
		t.Fatalf(".env read error = %q, want generic refusal", envRes.Error)
	}

	// Policy-denied edit refused without leaking rule ID.
	editRes := codeCall(t, cs, map[string]any{"script": `edit([{ path: "docs/a.md", oldText: "needle", newText: "X" }])`})
	if !strings.Contains(editRes.Error, "refused by the permission policy") {
		t.Fatalf("denied edit error = %q, want generic refusal", editRes.Error)
	}
	if strings.Contains(editRes.Error, "deny-docs-secret-rule-id") {
		t.Fatalf("denied edit leaked rule ID: %q", editRes.Error)
	}

	// Non-allowlisted check refused without leaking rule IDs.
	badCmd := codeCall(t, cs, map[string]any{"script": `check("touch should-not-exist")`})
	if !strings.Contains(badCmd.Error, "refused by the permission policy") {
		t.Fatalf("disallowed check error = %q, want generic refusal", badCmd.Error)
	}
	if _, err := os.Stat(filepath.Join(root, "should-not-exist")); err == nil {
		t.Fatal("refused command ran")
	}

	if runtime.GOOS != "windows" {
		okCmd := codeCall(t, cs, map[string]any{"script": `return check("echo hello-codemode").output.trim()`})
		if okCmd.Error != "" || okCmd.Result != "hello-codemode" {
			t.Fatalf("allowed echo check = %+v", okCmd)
		}
	}
}

func TestCmdMcpCode_RejectsExtraArgs(t *testing.T) {
	if code := cmdMcpCode([]string{"unexpected"}); code != 2 {
		t.Fatalf("cmdMcpCode extra args exit = %d, want 2", code)
	}
}
