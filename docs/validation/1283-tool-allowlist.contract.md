---
v: 1
milestone: per-profile MCP tool allowlist and tool-selection errors
base: origin/develop
planRef: https://github.com/spacingmind/smind/issues/1283
acs:
  - id: ALLOWLIST
    text: A profile `tools` list drops every MCP server no pattern can match, on the legacy and the managed path, and leaves rows untouched when unset.
    covers:
      tests: [TestProfile_ToolAllowlist_HidesOthers, TestToolAllowlist_UnsetChangesNothing, TestToolVisibleAndServerVisible]
      mutations: [server-filter-off, server-match-inverted]
  - id: BUILTIN
    text: The built-in smind server hides and refuses the tools the list does not allow, and a broken list fails closed.
    covers:
      tests: [TestProfile_ToolAllowlist_HidesOthers_Builtin, TestAllowlistFromEnv]
      mutations: [builtin-call-not-refused]
  - id: CONTRACT
    text: The profile list reaches the run contract, and a validator seat keeps its fixed catalogue.
    covers:
      tests: [TestRunContract_CarriesProfileTools, TestRunContract_ValidatorIgnoresProfileTools]
      mutations: [contract-drops-tools]
  - id: STORAGE
    text: The list round-trips through the store and is validated by the registry.
    covers:
      tests: [TestStore_AgentProfileToolsRoundTrip, TestTools_Validation]
  - id: ERRORS
    text: runstats counts failed calls once each and a re-run of a named tool right after a failure as a retry.
    covers:
      tests: [TestRunStats_ToolSelectionErrors_Counted]
      mutations: [retry-not-tracked]
  - id: SCOPE
    text: The diff touches no permission policy, merge rule or floor; docs/orchestration.md describes the field. Lazy mode is out of scope (reported on the PR).
    covers:
      commands: [diff-scope]
tests:
  - name: TestProfile_ToolAllowlist_HidesOthers
    run: go test ./internal/taskrunner -run ^TestProfile_ToolAllowlist_HidesOthers$ -count=1
    timeoutSec: 300
  - name: TestToolAllowlist_UnsetChangesNothing
    run: go test ./internal/taskrunner -run ^TestToolAllowlist_UnsetChangesNothing$ -count=1
    timeoutSec: 300
  - name: TestToolVisibleAndServerVisible
    run: go test ./internal/toolfilter -run ^TestToolVisibleAndServerVisible$ -count=1
    timeoutSec: 120
  - name: TestProfile_ToolAllowlist_HidesOthers_Builtin
    run: go test ./cmd/smind -run ^TestProfile_ToolAllowlist_HidesOthers_Builtin$ -count=1
    timeoutSec: 300
  - name: TestAllowlistFromEnv
    run: go test ./cmd/smind -run ^TestAllowlistFromEnv$ -count=1
    timeoutSec: 300
  - name: TestRunContract_CarriesProfileTools
    run: go test ./internal/runs -run ^TestRunContract_CarriesProfileTools$ -count=1
    timeoutSec: 300
  - name: TestRunContract_ValidatorIgnoresProfileTools
    run: go test ./internal/runs -run ^TestRunContract_ValidatorIgnoresProfileTools$ -count=1
    timeoutSec: 300
  - name: TestStore_AgentProfileToolsRoundTrip
    run: go test ./internal/store -run ^TestStore_AgentProfileToolsRoundTrip$ -count=1
    timeoutSec: 300
  - name: TestTools_Validation
    run: go test ./internal/profiles -run ^TestTools_Validation$ -count=1
    timeoutSec: 120
  - name: TestRunStats_ToolSelectionErrors_Counted
    run: go test ./internal/runstats -run ^TestRunStats_ToolSelectionErrors_Counted$ -count=1
    timeoutSec: 120
mutations:
  - id: server-filter-off
    file: internal/taskrunner/mcp.go
    find: if !toolfilter.ServerVisible(tools, row.Name) {
    replace: if false {
    expectFail: [TestProfile_ToolAllowlist_HidesOthers]
  - id: server-match-inverted
    file: internal/toolfilter/toolfilter.go
    find: if globMatch(sp, server) {
    replace: if !globMatch(sp, server) {
    expectFail: [TestToolVisibleAndServerVisible]
  - id: builtin-call-not-refused
    file: cmd/smind/mcp_toolfilter.go
    find: '!toolfilter.ToolVisible(patterns, builtinMcpName, cr.Params.Name)'
    replace: 'false'
    expectFail: [TestProfile_ToolAllowlist_HidesOthers_Builtin]
  - id: contract-drops-tools
    file: internal/runs/contract.go
    find: c.Tools = append([]string(nil), p.Tools...)
    replace: c.Tools = nil
    expectFail: [TestRunContract_CarriesProfileTools]
  - id: retry-not-tracked
    file: internal/runstats/stats.go
    find: ra.failedTool[name] = true
    replace: ra.failedTool[name] = false
    expectFail: [TestRunStats_ToolSelectionErrors_Counted]
frames: []
commands:
  - id: diff-scope
    run: git diff --name-only origin/develop...HEAD
    timeoutSec: 60
writeScope:
  paths: [internal/toolfilter/toolfilter.go, internal/taskrunner/mcp.go, internal/runs/contract.go, internal/runstats/stats.go, cmd/smind/mcp_toolfilter.go]
limits:
  budgetUsd: 1.5
  maxMinutes: 30
---
Size: M. Spec: issue #1283. No UI change, so no frames.

Not built, by decision: lazy plugin-MCP mode (needs an architecture choice, see the PR).

## What to look for

- The list only removes servers and tools; nothing adds a row or touches permission
  policy, modes or merge rules (`git diff` must show none of internal/permpolicy,
  internal/mergegate, internal/steward changed).
- Validator and daemon-owned seat runs return in `withRunContract` before `c.Tools`
  is set (internal/runs/contract.go).
- `SMIND_MCP_TOOLS` reaches only the built-in smind row, and a broken value stops
  the server from starting.
- Tool-level narrowing is built-in only; docs/orchestration.md says so.

## Changed files

- cmd/smind/mcp.go, cmd/smind/mcp_toolfilter.go, cmd/smind/mcp_toolfilter_test.go
- docs/orchestration.md, docs/validation/1283-tool-allowlist.contract.md
- internal/profiles/registry.go, internal/profiles/stuckafter_test.go
- internal/runs/contract.go, internal/runs/contract_tools_test.go
- internal/runstats/render.go, internal/runstats/stats.go, internal/runstats/tool_errors_test.go
- internal/store/agent_profiles.go, internal/store/agent_profiles_test.go, internal/store/migrate.go, internal/store/types.go
- internal/taskrunner/mcp.go, internal/taskrunner/mcp_toolallow_test.go, internal/taskrunner/run_contract.go
- internal/toolfilter/toolfilter.go, internal/toolfilter/toolfilter_test.go
- internal/wsapi/handlers.go
