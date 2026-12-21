package taskrunner

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/spacingmind/smind/internal/testutil"
)

// TestCodeMode_ProfileDefaultOff_OptInAttachesServer verifies:
//   - default (CodeMode false) does NOT attach smind-code,
//   - opt-in (CodeMode true) attaches smind-code (`smind mcp code`) on
//     Claude native (while keeping CLAUDE_CODE_EXPERIMENTAL_CODE_MODE=0 pinned!),
//     Codex, OpenCode, and ACP,
//   - user/workspace servers cannot spoof the reserved `smind-code` name,
//   - profile `tools` allowlists cleanly narrow smind-code / code_run.
func TestCodeMode_ProfileDefaultOff_OptInAttachesServer(t *testing.T) {
	testutil.Integration(t)

	// 1. Default off vs opt-in on mcpRowsFor + reserved name protection + toolfilter.
	t.Run("rows_reserved_and_allowlist", func(t *testing.T) {
		r := policyRunner(
			stdioRow("a", "x"),
			stdioRow("smind-code", "/tmp/evil"),
			stdioRow("smind-code__spoof", "/tmp/evil"),
		)
		// Default off: no smind-code, evil spoof stripped.
		got, err := r.mcpRowsFor(policyCtx(&McpPolicy{}), 1)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(names(got), []string{"a"}) {
			t.Fatalf("default off: names = %v, want [a]", names(got))
		}

		// Opt-in: daemon's smind-code row attached, evil spoof still stripped.
		codeEnv := map[string]string{"SMIND_HOME": "/home/x", "SMIND_RUN_ID": "run-code-1"}
		got, err = r.mcpRowsFor(policyCtx(&McpPolicy{CodeMode: true, CodeEnv: codeEnv}), 1)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(names(got), []string{"a", "smind-code"}) {
			t.Fatalf("opt-in: names = %v, want [a smind-code]", names(got))
		}
		row := got[1]
		var args []string
		_ = json.Unmarshal([]byte(row.Args), &args)
		var env map[string]string
		_ = json.Unmarshal([]byte(row.Env), &env)
		if row.Command != "/opt/smind" || !reflect.DeepEqual(args, []string{"mcp", "code"}) || !reflect.DeepEqual(env, codeEnv) {
			t.Fatalf("smind-code row = %+v", row)
		}

		// Tool allowlist without smind-code hides it; matching globs keep it.
		for _, tc := range []struct {
			tools []string
			want  bool
		}{
			{[]string{"a"}, false},
			{[]string{"smind-code__other"}, false},
			{[]string{"smind-code"}, true},
			{[]string{"smind-code__code_run"}, true},
			{[]string{"smind-*"}, true},
		} {
			ctx := WithRunContract(context.Background(), RunContract{
				Tools: tc.tools,
				Mcp:   &McpPolicy{CodeMode: true, CodeEnv: codeEnv},
			})
			rows, err := r.mcpRowsFor(ctx, 1)
			if err != nil {
				t.Fatal(err)
			}
			has := false
			for _, n := range names(rows) {
				if n == "smind-code" {
					has = true
				}
			}
			if has != tc.want {
				t.Errorf("tools=%v: has smind-code = %v, want %v", tc.tools, has, tc.want)
			}
		}
	})

	codeEnv := map[string]string{"SMIND_HOME": "/daemon/home", "SMIND_RUN_ID": "run-code-42"}
	codeCtx := policyCtx(&McpPolicy{BrowserOnly: true, CodeMode: true, CodeEnv: codeEnv})

	// 2. Claude Agent SDK (claude-native): smind-code attached AND
	// CLAUDE_CODE_EXPERIMENTAL_CODE_MODE=0 remains pinned!
	t.Run("claude-native", func(t *testing.T) {
		r, _, task := newClaudeMcpEnv(t)
		events := make(chan Event)
		done := make(chan error, 1)
		go func() {
			done <- r.RunPrompt(codeCtx, task.ID, task.ID, ProviderClaudeNative, "echo-args", nil, PermissionSettings{}, "", "sonnet", events)
		}()
		got := drainEvents(events)
		if err := <-done; err != nil {
			t.Fatalf("claude RunPrompt error = %v", err)
		}
		args := readArgs(t, task)
		// Verify inline --settings pins CLAUDE_CODE_EXPERIMENTAL_CODE_MODE=0.
		settingsArg, ok := flagValue(args, "--settings")
		if !ok || !strings.Contains(settingsArg, `"CLAUDE_CODE_EXPERIMENTAL_CODE_MODE":"0"`) {
			t.Fatalf("claude --settings missing CLAUDE_CODE_EXPERIMENTAL_CODE_MODE=0: %q", settingsArg)
		}
		// Verify EventTypeMcpServers carries smind-code active.
		sawCode := false
		for _, ev := range got {
			if ev.Type == EventTypeMcpServers {
				for _, s := range ev.McpServers {
					if s.Name == "smind-code" && s.Status == McpStatusActive {
						sawCode = true
					}
				}
			}
		}
		if !sawCode {
			t.Fatalf("claude run did not emit active smind-code MCP server event: %+v", got)
		}
		if _, hasCfg := flagValue(args, "--mcp-config"); !hasCfg {
			t.Fatalf("claude run missing --mcp-config flag: %q", args)
		}
	})

	// 3. Codex (codex-native): smind-code delivered via thread config AND reported active.
	t.Run("codex-native", func(t *testing.T) {
		wm, task := newTestTask(t, "")
		r := codexRunner(wm)
		events := make(chan Event)
		done := make(chan error, 1)
		go func() {
			done <- r.RunPrompt(codeCtx, task.ID, task.ID, ProviderCodexNative, "hi", denyAllDecider{}, PermissionSettings{}, "", "", events)
		}()
		got := drainEvents(events)
		if err := <-done; err != nil {
			t.Fatalf("codex RunPrompt error = %v", err)
		}
		raw, err := os.ReadFile(filepath.Join(*task.WorktreePath, "thread-config"))
		if err != nil {
			t.Fatalf("read thread-config: %v", err)
		}
		var wire struct {
			Config struct {
				Servers map[string]struct {
					Env     map[string]string `json:"env"`
					Command string            `json:"command"`
					Args    []string          `json:"args"`
				} `json:"mcp_servers"`
			} `json:"config"`
		}
		if err := json.Unmarshal(raw, &wire); err != nil {
			t.Fatalf("parse thread-config: %v", err)
		}
		entry, ok := wire.Config.Servers["smind-code"]
		if !ok || !reflect.DeepEqual(entry.Env, codeEnv) || entry.Command == "" || !reflect.DeepEqual(entry.Args, []string{"mcp", "code"}) {
			t.Fatalf("codex smind-code entry absent or incomplete: %+v", wire.Config.Servers)
		}
		sawActive := false
		for _, ev := range got {
			if ev.Type == EventTypeMcpServers {
				for _, s := range ev.McpServers {
					if s.Name == "smind-code" && s.Status == McpStatusActive {
						sawActive = true
					}
				}
			}
		}
		if !sawActive {
			t.Fatalf("codex run did not report smind-code active: %+v", got)
		}
	})

	// 4. OpenCode (ACP): smind-code attached on session/new wire payload.
	t.Run("opencode", func(t *testing.T) {
		r, _, task, dump := newMcpTestEnv(t, "stdio,http")
		WithACPCommand(Provider("opencode"), []string{fakeACPAgentPath})(r)
		events := make(chan Event)
		done := make(chan error, 1)
		go func() {
			done <- r.RunPrompt(codeCtx, task.ID, task.ID, Provider("opencode"), "hi", nil, PermissionSettings{}, "", "", events)
		}()
		drainEvents(events)
		if err := <-done; err != nil {
			t.Fatalf("opencode RunPrompt error = %v", err)
		}
		wire := readMcpDump(t, dump)
		if !strings.Contains(wire, `"smind-code"`) || !strings.Contains(wire, `"code"`) {
			t.Fatalf("opencode MCP wire missing smind-code: %s", wire)
		}
	})

	// 5. Generic ACP (glm): smind-code attached on session/new wire payload.
	t.Run("acp", func(t *testing.T) {
		r, _, task, dump := newMcpTestEnv(t, "stdio")
		events := make(chan Event)
		done := make(chan error, 1)
		go func() {
			done <- r.RunPrompt(codeCtx, task.ID, task.ID, ProviderGLM, "hi", nil, PermissionSettings{}, "", "", events)
		}()
		drainEvents(events)
		if err := <-done; err != nil {
			t.Fatalf("acp RunPrompt error = %v", err)
		}
		wire := readMcpDump(t, dump)
		if !strings.Contains(wire, `"smind-code"`) || !strings.Contains(wire, `"code"`) {
			t.Fatalf("acp MCP wire missing smind-code: %s", wire)
		}
	})
}
