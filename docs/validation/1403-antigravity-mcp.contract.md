---
{
  "v": 1,
  "milestone": "Antigravity MCP names reach policy (#1403)",
  "base": "c093ceb80db6b55150dbdfaf4ea304183386f9bd",
  "planRef": "#1403",
  "acs": [
    {"id":"AC1","text":"ACP preserves the MCP name, with shell input taking precedence and malformed names failing closed","covers":{"tests":["ACP_Antigravity_MCPToolName_ReachesPolicy"],"mutations":["mapping"]}},
    {"id":"AC2","text":"Exact read-only MCP rules allow only the named seat; other seats and mutation tools ask","covers":{"tests":["Policy_MCPReadOnly_AllowablePerSeat"]}},
    {"id":"AC3","text":"Audit rows retain the real MCP tool and a clean rule reason, never Bash without a command","covers":{"tests":["PolicyAudit_MCPCall_NeverBashWithoutCommand"],"mutations":["policy"]}},
    {"id":"AC4","text":"Diff review covers every changed file: docs/validation/1403-antigravity-mcp.contract.md, docs/permissions.md, internal/taskrunner/permission_detail.go, internal/taskrunner/permission_mcp_test.go, internal/runs/decider_policy.go, internal/runs/acp_mcp_policy_test.go, internal/permpolicy/mcp_test.go. No default grants, permission-mode changes, daemon operations or unrelated changes.","covers":{"commands":["DIFF"]}}
  ],
  "tests": [
    {"name":"ACP_Antigravity_MCPToolName_ReachesPolicy","run":"go test ./internal/taskrunner -run '^TestACP_Antigravity_MCPToolName_ReachesPolicy$' -count=1 -v","timeoutSec":240},
    {"name":"Policy_MCPReadOnly_AllowablePerSeat","run":"go test ./internal/permpolicy -run '^TestPolicy_MCPReadOnly_AllowablePerSeat$' -count=1 -v","timeoutSec":240},
    {"name":"PolicyAudit_MCPCall_NeverBashWithoutCommand","run":"go test ./internal/runs -run '^TestPolicyAudit_MCPCall_NeverBashWithoutCommand$' -count=1 -v","timeoutSec":240}
  ],
  "commands": [{"id":"DIFF","run":"git diff c093ceb80db6b55150dbdfaf4ea304183386f9bd...HEAD --check","timeoutSec":60}],
  "mutations": [
    {"id":"mapping","file":"internal/taskrunner/permission_detail.go","find":"PolicyTool: name","replace":"PolicyTool: \"Bash\"","expectFail":["ACP_Antigravity_MCPToolName_ReachesPolicy"]},
    {"id":"policy","file":"internal/runs/decider_policy.go","find":"req.Tool = detail.PolicyTool","replace":"req.Tool = \"Bash\"","expectFail":["PolicyAudit_MCPCall_NeverBashWithoutCommand"]}
  ],
  "writeScope":{"paths":["internal/taskrunner/permission_detail.go","internal/taskrunner/permission_mcp_test.go","internal/runs/decider_policy.go","internal/runs/acp_mcp_policy_test.go","internal/permpolicy/mcp_test.go","docs/permissions.md","docs/validation/1403-antigravity-mcp.contract.md"]},
  "limits":{"budgetUsd":1.5,"maxMinutes":20}
}
---
Size: M; permission engine. Spec: #1403, part of #1225.

Run commands from the task worktree root. Validation is scheduled by the Human
on the final head after CI is green. The Lead does not request it.

The caller must provide an isolated test HOME/USERPROFILE and SMIND_HOME, plus
TMPDIR under its scratch directory, preserving the Go cache. This prevents the
existing TestMain home guard from snapshotting other tasks' live worktrees;
the commands do not require the shared worktrees root to be quiet.

Antigravity's `MCP Tool <name>` title supplies the exact tool name, not a server
identity. Preserve it literally; no inferred `mcp:smind` namespace or built-in
read-only grants. Existing per-seat exact-name rules remain the authority.
