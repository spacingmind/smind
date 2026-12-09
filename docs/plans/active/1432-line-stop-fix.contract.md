---
v: 1
milestone: "Line stop: fix CI invariant failures on PR #1443 (#1432)"
base: origin/develop
planRef: "#1432"
acs:
  - id: AC1
    text: "MCP instructions name line_stop_pull and line_stop_status tools."
    covers: { tests: [TestMCPServer_InstructionsNameEveryTool] }
  - id: AC2
    text: "MCP tools/list + instructions payload stays within 58500 byte budget."
    covers: { tests: [TestMCPCatalog_InstructionsCarryHostOnce] }
  - id: AC3
    text: "Skill bundle tool names match MCP catalog (includes line_stop tools)."
    covers: { tests: [TestSkillBundle_ToolNamesMatchCatalog] }
  - id: AC4
    text: "CLI docs/help mention smind line command."
    covers: { tests: [TestDocsCommandsExist] }
  - id: AC5
    text: "WSAPI method map golden includes line.stop.pull/release/status."
    covers: { tests: [TestWsapiMethodMapGoldenFleetOff] }
  - id: AC6
    text: "No raw run-state literals outside constants (real test name: TestRunStateLiterals_none_outside_constants in internal/hygiene)."
    covers: { tests: [TestRunStateLiterals_none_outside_constants] }
tests:
  - { name: TestMCPServer_InstructionsNameEveryTool, run: "go test ./cmd/smind -run '^TestMCPServer_InstructionsNameEveryTool$' -count=1 -timeout 900s", timeoutSec: 900 }
  - { name: TestMCPCatalog_InstructionsCarryHostOnce, run: "go test ./cmd/smind -run '^TestMCPCatalog_InstructionsCarryHostOnce$' -count=1 -timeout 900s", timeoutSec: 900 }
  - { name: TestSkillBundle_ToolNamesMatchCatalog, run: "go test ./cmd/smind -run '^TestSkillBundle_ToolNamesMatchCatalog$' -count=1 -timeout 900s", timeoutSec: 900 }
  - { name: TestDocsCommandsExist, run: "go test ./cmd/smind -run '^TestDocsCommandsExist$' -count=1 -timeout 900s", timeoutSec: 900 }
  - { name: TestWsapiMethodMapGoldenFleetOff, run: "go test ./internal/wsapi -run '^TestWsapiMethodMapGoldenFleetOff$' -count=1 -timeout 300s", timeoutSec: 400 }
  - { name: TestRunStateLiterals_none_outside_constants, run: "go test ./internal/hygiene -run '^TestRunStateLiterals_none_outside_constants$' -count=1 -timeout 300s", timeoutSec: 400 }
mutations:
  - id: M1
    file: cmd/smind/mcp_instructions.go
    change: "remove line_stop tool names from instructions"
    find: "line_stop_pull/line_stop_status"
    replace: "line stop"
    expectFail: [TestMCPServer_InstructionsNameEveryTool]
  - id: M2
    file: cmd/smind/mcp_run_tools.go
    change: "add verbose description to bloat payload over budget"
    find: 'mcp.AddTool(srv, &mcp.Tool{Name: "line_stop_pull", Description: ""}, mcpLineStopPull(client))'
    replace: 'mcp.AddTool(srv, &mcp.Tool{Name: "line_stop_pull", Description: "Pull the workspace line stop (stops new runs from starting in the workspace). Requires a reason. Rate-limited to one pull per agent per hour. Release is Human-only."}, mcpLineStopPull(client))'
    expectFail: [TestMCPCatalog_InstructionsCarryHostOnce]
  - id: M3
    file: internal/skills/bundle/smind/SKILL.md
    change: "remove line_stop tool names from skill bundle"
    find: "Line stop: `line_stop_pull` (human releases), `line_stop_status`."
    replace: "Line stop: see MCP tools."
    expectFail: [TestSkillBundle_ToolNamesMatchCatalog]
  - id: M4
    file: cmd/smind/main.go
    change: "remove smind line command from help"
    find: '  smind line status|stop|release --workspace <id>          workspace line stop (pull/refuse new runs; release is human-only)'
    replace: '  smind task line status|stop|release --workspace <id>    workspace line stop (pull/refuse new runs; release is human-only)'
    expectFail: [TestDocsCommandsExist]
  - id: M5
    file: internal/wsapi/testdata/methods.golden
    change: "remove line.stop methods from golden"
    find: "line.stop.pull\nline.stop.release\nline.stop.status\n"
    replace: ""
    expectFail: [TestWsapiMethodMapGoldenFleetOff]
  - id: M6
    file: internal/wsapi/line_stop_test.go
    change: "reintroduce raw run-state literal"
    find: "if in.Key == \"\" || in.Title == \"\" || in.Kind != push.KindError {"
    replace: "if in.Key == \"\" || in.Title == \"\" || in.Kind != \"error\" {"
    expectFail: [TestRunStateLiterals_none_outside_constants]
limits:
  budgetUsd: 2
---

Covers the six CI invariant failures reported for PR #1443 head 5c9d955. The run-state literal invariant's real test is TestRunStateLiterals_none_outside_constants in internal/hygiene/run_state_literals_test.go (present on origin/develop; CI runs it). No UI changes; no validation request in this run.
