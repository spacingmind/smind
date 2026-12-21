package codemode

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func codeWorktree(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	files := map[string]string{
		"main.go":    "package main\n\nfunc main() {}\n\nfunc answer() int { return 41 }\n",
		"docs/a.md":  "# Guide\n\nneedle target line\n",
		".env":       "API_KEY=ghp_1234567890abcdef1234567890abcd\n",
		"sub/b.txt":  "alpha\nbeta\ngamma\n",
		"sub/secret": "TOKEN=sk-ant-1234567890abcdef1234567890abcd\n",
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

// TestCodeMode_MultiToolScript_ReturnsDistilledOutput runs a single JS script
// exercising search, read, outline, list, edit, and check, verifying only the
// distilled output and final value are returned and no Node/OS globals exist.
func TestCodeMode_MultiToolScript_ReturnsDistilledOutput(t *testing.T) {
	t.Parallel()
	root := codeWorktree(t)

	runner, err := New(Options{
		Root: root,
		ReadCheck: func(abs string) error {
			if filepath.Base(abs) == ".env" {
				return errors.New("refused by the permission policy")
			}
			return nil
		},
		EditCheck: func(abs string) error {
			if filepath.Base(abs) == ".env" {
				return errors.New("refused by the permission policy")
			}
			return nil
		},
		CommandCheck: func(command string) error {
			if strings.HasPrefix(command, "echo ") {
				return nil
			}
			return errors.New("refused by the permission policy")
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	checkSnippet := ""
	wantCalls := 5
	if runtime.GOOS != "windows" {
		checkSnippet = `
const chk = check("echo ok-check");
if (chk.status !== "passed" || chk.output.indexOf("ok-check") === -1) {
	throw new Error("unexpected check: " + JSON.stringify(chk));
}
`
		wantCalls = 6
	}

	script := `
// Sandbox check: no Node/OS/network globals.
if (typeof require !== "undefined" || typeof process !== "undefined" || typeof fs !== "undefined" || typeof fetch !== "undefined") {
	throw new Error("sandbox globals leaked");
}

const found = search([{ kind: "text", pattern: "needle" }]);
const slice = read("sub/b.txt", { offset: 2, limit: 2 });
const out = outline("main.go");
const dir = list(".");
const ed = edit([{ path: "main.go", oldText: "return 41", newText: "return 42" }]);
` + checkSnippet + `
print("matches:", found[0].matches.length);
console.log("slice:", slice.text.trim().split("\n").length, "lines");

const symbols = out.entries.map(function(e) { return e.name; });
const names = dir.entries.map(function(e) { return e.name; });
({
	matchPath: found[0].matches[0].path,
	symbols: symbols,
	hasEnvInList: names.indexOf(".env") !== -1,
	edited: ed.applied,
});
`

	res, err := runner.Run(context.Background(), RunRequest{Script: script})
	if err != nil {
		t.Fatalf("Run error: %v", err)
	}
	if res.Error != "" {
		t.Fatalf("script error: %s (output: %q)", res.Error, res.Output)
	}
	if res.Calls != wantCalls {
		t.Fatalf("calls = %d, want %d", res.Calls, wantCalls)
	}
	if res.Truncated {
		t.Fatalf("unexpected truncation")
	}
	if !strings.Contains(res.Output, "matches: 1") || !strings.Contains(res.Output, "slice: 2 lines") {
		t.Fatalf("unexpected stdout: %q", res.Output)
	}
	m, ok := res.Result.(map[string]any)
	if !ok {
		t.Fatalf("result = %#v, want object", res.Result)
	}
	if m["matchPath"] != "docs/a.md" || m["edited"] != true || m["hasEnvInList"] != false {
		t.Fatalf("distilled result = %#v", m)
	}
	// Verify edit actually wrote to disk.
	gotMain, err := os.ReadFile(filepath.Join(root, "main.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(gotMain), "return 42") {
		t.Fatalf("main.go was not edited: %s", gotMain)
	}
}

// TestCodeMode_SecretDenyAndPathEscape_Refused verifies path traversal (../),
// symlinks pointing outside the worktree, and secretdeny files (.env) are
// refused across read, list, and edit, and secrets printed/returned are scrubbed.
func TestCodeMode_SecretDenyAndPathEscape_Refused(t *testing.T) {
	t.Parallel()
	outsideDir := t.TempDir()
	outsideFile := filepath.Join(outsideDir, "outside.txt")
	if err := os.WriteFile(outsideFile, []byte("top-secret-outside\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	root := codeWorktree(t)
	if err := os.Symlink(outsideFile, filepath.Join(root, "escape-link.txt")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if err := os.Symlink(outsideDir, filepath.Join(root, "escape-dir")); err != nil {
		t.Skipf("dir symlink unavailable: %v", err)
	}

	denySecret := func(abs string) error {
		if filepath.Base(abs) == ".env" {
			return errors.New("refused by the permission policy")
		}
		return nil
	}
	runner, err := New(Options{
		Root:      root,
		ReadCheck: denySecret,
		EditCheck: denySecret,
	})
	if err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name    string
		script  string
		wantErr string
	}{
		{"read traversal", `read("../outside.txt")`, "outside the worktree"},
		{"read symlink escape", `read("escape-link.txt")`, "outside the worktree"},
		{"list traversal", `list("..")`, "outside the worktree"},
		{"list symlink escape", `list("escape-dir")`, "outside the worktree"},
		{"read secretdeny .env", `read(".env")`, "refused by the permission policy"},
		{"edit secretdeny .env", `edit([{ path: ".env", oldText: "API_KEY", newText: "X" }])`, "refused by the permission policy"},
		{"edit symlink escape", `edit([{ path: "escape-link.txt", oldText: "top", newText: "X" }])`, "outside the worktree"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res, err := runner.Run(context.Background(), RunRequest{Script: tc.script})
			if err != nil {
				t.Fatalf("Run error: %v", err)
			}
			if !strings.Contains(res.Error, tc.wantErr) {
				t.Fatalf("Error = %q, want substring %q", res.Error, tc.wantErr)
			}
		})
	}

	// Secret scrubbing on stdout, return value, and error text.
	res, err := runner.Run(context.Background(), RunRequest{
		Script: `
print("token=ghp_1234567890abcdef1234567890abcd");
({ key: "AKIAIOSFODNN7EXAMPLE" });
`,
	})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(res.Output, "ghp_1234567890abcdef1234567890abcd") {
		t.Fatalf("stdout leaked GitHub token: %q", res.Output)
	}
	rawResult, _ := json.Marshal(res.Result)
	if strings.Contains(string(rawResult), "AKIAIOSFODNN7EXAMPLE") {
		t.Fatalf("result leaked AWS key: %s", rawResult)
	}
}

// TestCodeMode_PolicyCheckedPerInnerCall verifies disallowed edit and
// non-allowlisted check calls inside a script are refused with a generic
// policy error without leaking rule IDs.
func TestCodeMode_PolicyCheckedPerInnerCall(t *testing.T) {
	t.Parallel()
	root := codeWorktree(t)

	runner, err := New(Options{
		Root: root,
		EditCheck: func(abs string) error {
			if strings.HasSuffix(abs, "main.go") {
				return errors.New("refused by the permission policy")
			}
			return nil
		},
		CommandCheck: func(command string) error {
			if command == "echo allowed" {
				return nil
			}
			return errors.New("refused by the permission policy")
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	resEdit, err := runner.Run(context.Background(), RunRequest{
		Script: `edit([{ path: "main.go", oldText: "return 41", newText: "return 99" }])`,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(resEdit.Error, "refused by the permission policy") {
		t.Fatalf("disallowed edit error = %q, want generic policy refusal", resEdit.Error)
	}
	if b, _ := os.ReadFile(filepath.Join(root, "main.go")); !strings.Contains(string(b), "return 41") {
		t.Fatalf("disallowed edit modified main.go: %s", b)
	}

	resCheck, err := runner.Run(context.Background(), RunRequest{
		Script: `check("rm -rf /tmp/should-not-run")`,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(resCheck.Error, "refused by the permission policy") {
		t.Fatalf("disallowed check error = %q, want generic policy refusal", resCheck.Error)
	}
}

// TestCodeMode_TimeoutAndCancel_InterruptsVM verifies infinite loops stop
// cleanly at timeoutMs and on context cancellation via vm.Interrupt.
func TestCodeMode_TimeoutAndCancel_InterruptsVM(t *testing.T) {
	t.Parallel()
	root := codeWorktree(t)
	runner, err := New(Options{Root: root})
	if err != nil {
		t.Fatal(err)
	}

	t.Run("timeout", func(t *testing.T) {
		start := time.Now()
		res, err := runner.Run(context.Background(), RunRequest{
			Script:    `while (true) {}`,
			TimeoutMs: 150,
		})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(res.Error, "timeout") {
			t.Fatalf("Error = %q, want timeout", res.Error)
		}
		if elapsed := time.Since(start); elapsed > 3*time.Second {
			t.Fatalf("timeout took %s, expected prompt interrupt", elapsed)
		}
	})

	t.Run("cancel", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		time.AfterFunc(120*time.Millisecond, cancel)
		start := time.Now()
		res, err := runner.Run(ctx, RunRequest{
			Script:    `while (true) {}`,
			TimeoutMs: 10000,
		})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(res.Error, "cancelled") {
			t.Fatalf("Error = %q, want cancelled", res.Error)
		}
		if elapsed := time.Since(start); elapsed > 3*time.Second {
			t.Fatalf("cancel took %s, expected prompt interrupt", elapsed)
		}
	})
}

// TestCodeMode_OutputAndCallCap_Enforced verifies stdout/result output > 64 KiB
// is truncated cleanly with a marker and > 100 host tool calls are rejected.
func TestCodeMode_OutputAndCallCap_Enforced(t *testing.T) {
	t.Parallel()
	root := codeWorktree(t)
	runner, err := New(Options{Root: root})
	if err != nil {
		t.Fatal(err)
	}

	t.Run("output cap", func(t *testing.T) {
		res, err := runner.Run(context.Background(), RunRequest{
			Script: `
const chunk = "a".repeat(1024);
for (let i = 0; i < 100; i++) {
	print(chunk);
}
"done";
`,
		})
		if err != nil {
			t.Fatal(err)
		}
		if res.Error != "" {
			t.Fatalf("unexpected error: %s", res.Error)
		}
		if !res.Truncated {
			t.Fatalf("expected Truncated = true")
		}
		if len(res.Output) > MaxOutputBytes {
			t.Fatalf("len(Output) = %d, exceeds MaxOutputBytes %d", len(res.Output), MaxOutputBytes)
		}
		if !strings.Contains(res.Output, "[truncated]") {
			t.Fatalf("expected truncation marker in output")
		}
	})

	t.Run("call cap", func(t *testing.T) {
		res, err := runner.Run(context.Background(), RunRequest{
			Script: `
for (let i = 0; i < 105; i++) {
	list(".");
}
`,
		})
		if err != nil {
			t.Fatal(err)
		}
		if res.Calls != MaxCalls {
			t.Fatalf("Calls = %d, want %d", res.Calls, MaxCalls)
		}
		if !strings.Contains(res.Error, "call limit exceeded") {
			t.Fatalf("Error = %q, want call limit exceeded", res.Error)
		}
	})
}
