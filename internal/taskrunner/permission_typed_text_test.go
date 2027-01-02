package taskrunner

import (
	"context"
	"testing"

	claudecode "github.com/spacingmind/claude-agent-sdk-go"
	"github.com/spacingmind/smind/internal/codex"
)

// The person must see what an agent is about to type, not only the tool name.
func TestPermission_TerminalSendShowsTypedText(t *testing.T) {
	input := map[string]any{"terminalId": "t1", "text": "rm -rf build", "keys": []any{"enter"}}
	check := func(provider string, d *PermissionDetail) {
		t.Helper()
		if d == nil || d.Kind != "mcp" || d.PolicyTool != "mcp__smind__terminal_send" || d.Command != "rm -rf build <enter>" {
			t.Errorf("%s: detail = %+v, want the typed text", provider, d)
		}
	}
	claude := &detailRecordingDecider{}
	if _, _, _, _, _, err := (claudeDeciderAdapter{decider: claude}).Decide(context.Background(), claudecode.CanUseToolRequest{ToolName: "mcp__smind__terminal_send", Input: input}); err != nil {
		t.Fatal(err)
	}
	check("claude", claude.gotDetail)
	cdx := &detailRecordingDecider{}
	if _, err := (codexDeciderAdapter{decider: cdx}).DecideMcpToolCall(context.Background(), codex.McpToolCallApprovalRequest{Server: "smind", Tool: "terminal_send", Input: input}); err != nil {
		t.Fatal(err)
	}
	check("codex", cdx.gotDetail)
}
