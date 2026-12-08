package taskrunner

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/spacingmind/smind/internal/acp"
)

func TestACP_Antigravity_MCPToolName_ReachesPolicy(t *testing.T) {
	for _, name := range []string{"task_wait", "task_status", "task_logs", "validation_get", "validation_request", "mcp__smind__task_wait", "mcp:smind.task_wait"} {
		for _, kind := range []string{"execute", "other", ""} {
			t.Run(name+"/"+kind, func(t *testing.T) {
				raw, _ := json.Marshal(map[string]any{"toolCallId": "mcp-1", "title": "MCP Tool " + name, "kind": kind, "rawInput": map[string]any{"taskId": 123}})
				d := &detailRecordingDecider{}
				_, err := (acpDeciderAdapter{decider: d, cwd: t.TempDir()}).Decide(context.Background(), acp.RequestPermissionParams{ToolCall: raw})
				if err != nil || d.gotDetail == nil {
					t.Fatalf("missing MCP detail: %+v, %v", d.gotDetail, err)
				}
				// JSON detail is the handoff boundary to the policy decider.
				b, _ := json.Marshal(d.gotDetail)
				var fields map[string]any
				_ = json.Unmarshal(b, &fields)
				if fields["tool"] != name || d.gotDetail.Kind != "mcp" || d.gotDetail.PolicyDoubt != "" || d.gotDetail.PolicyCommand != "" {
					t.Fatalf("MCP mapped as shell or name lost: %s (%+v)", b, d.gotDetail)
				}
			})
		}
	}
	for _, title := range []string{"MCP Tool ", "MCP Tool task_wait extra", "MCP Tool task_wait\n", "MCP Tool Bash", "MCP Tool task_wait…", "run task_wait", "MCP Tool task_wait;rm"} {
		raw, _ := json.Marshal(map[string]any{"title": title, "kind": "execute", "rawInput": map[string]any{}})
		d := BuildPermissionDetail(t.TempDir(), raw)
		if d == nil || d.Kind != "execute" || d.PolicyDoubt == "" {
			t.Fatalf("malformed title %q did not fail closed: %+v", title, d)
		}
	}
	for _, key := range rawCommandKeys {
		raw, _ := json.Marshal(map[string]any{"title": "MCP Tool task_wait", "kind": "execute", "rawInput": map[string]any{key: "git stash"}})
		d := BuildPermissionDetail(t.TempDir(), raw)
		if d.Kind != "execute" || d.PolicyCommand != "git stash" {
			t.Fatalf("shell input %s hidden by title: %+v", key, d)
		}
	}
}
