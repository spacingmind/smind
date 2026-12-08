package runs

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/taskrunner"
)

func TestPolicyAudit_MCPCall_NeverBashWithoutCommand(t *testing.T) {
	for _, tool := range []string{"task_wait", "task_status", "task_logs", "validation_get", "validation_request"} {
		t.Run(tool, func(t *testing.T) {
			policy := fmt.Sprintf("version: 1\nrules:\n  - id: mcp-rule\n    action: allow\n    why: exact MCP tool\n    match:\n      seats: [lead-agy]\n      tool: %s\n", tool)
			reg, r, d := leadSeatRun(t, "lead-agy", "antigravity", policy)
			raw, _ := json.Marshal(map[string]any{"toolCallId": "mcp-1", "title": "MCP Tool " + tool, "kind": "execute", "rawInput": map[string]any{"taskId": 123}})
			detail := taskrunner.BuildPermissionDetail(*taskWorktree(t, reg, r), raw)
			req := d.policyRequest("mcp-request", "MCP Tool "+tool, detail)
			if req.Tool != tool || req.Command != "" || req.Doubt != "" {
				t.Fatalf("MCP reached policy as shell: %+v", req)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			option, err := d.DecideDetailed(ctx, "MCP Tool "+tool, detail, allowDenyOptions)
			rows := policyAudit(t, reg)
			if err != nil || option != "allow-1" || pendingCount(r) != 0 || len(rows) != 1 {
				t.Fatalf("policy did not allow: option=%s err=%v, rows=%+v", option, err, rows)
			}
			row := rows[0]
			if row.Tool != tool || row.Reasons != "allowed by rule mcp-rule" || row.RuleID != "mcp-rule" || row.Seat != "lead-agy" || row.Target != tool+" " {
				t.Fatalf("audit lost MCP identity/reason: %+v", row)
			}
		})
	}
}
