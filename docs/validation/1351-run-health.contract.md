---
v: 1
milestone: "run-health-1351"
base: "origin/develop"
planRef: "https://github.com/spacingmind/smind/issues/1351"
acs:
  - id: STALE
    text: "A running run with no event for the stale threshold (default 15m) gets STALE; one just under it does not; the threshold is a parameter."
    covers:
      tests: [TestRunHealth_StaleAfterNoEvents]
      mutations: [M_STALE]
  - id: OVERDUE
    text: "OVERDUE applies by size (S 2h, M 4h, L 8h, unscored M, XL L) and validator 45m, and the limits are configurable."
    covers:
      tests: [TestRunHealth_OverdueBySize, TestOrchestrationHealth_DefaultsOverrideAndValidation]
      mutations: [M_OVERDUE_S]
  - id: RATE-LIMIT
    text: "The rate-limit retry count comes from provider retry events in the run's stored events; only real rate-limit retry reports count; one or more gives RATE-LIMIT."
    covers:
      tests: [TestRunHealth_RateLimitCountsRetryEvents, TestRunHealth_RPCVerdictsFromStore]
      mutations: [M_RETRY_PARSE]
  - id: SCOPE
    text: "The MCP/agent path shows a seat only runs of its own task and descendants; the Human (CLI/RPC) sees all; a task-less agent is refused."
    covers:
      tests: [TestRunHealth_MCP_ScopedToOwnTree]
      mutations: [M_SCOPE]
  - id: SAME-ROWS-JSON
    text: "CLI --json is exactly the RPC report; the JSON row keys are stable and documented; empty is {\"runs\":[]}."
    covers:
      tests: [TestRunHealth_JSONShapeStable, TestRunHealth_CLIFlagsAndJSONShape, TestRunHealth_CLIUsageErrors]
  - id: LIVE-RELOAD
    text: "orchestration.health.* are in the config allowlist as live keys and config.reload applies them with no restart."
    covers:
      tests: [TestRunHealth_ThresholdsReloadLive, TestRunHealth_ValidatorAndLiveThresholds]
  - id: READ-ONLY
    text: "run.health writes nothing (row counts unchanged) and calls no provider."
    covers:
      tests: [TestRunHealth_RPCVerdictsFromStore]
  - id: DIFF-REVIEW
    text: "Review every changed file: cmd/smind/main.go, cmd/smind/mcp_instructions.go, cmd/smind/mcp_run_tools.go, cmd/smind/run_health.go, cmd/smind/run_health_test.go, docs/orchestration.md, docs/validation/1351-run-health.contract.md, internal/config/allowlist.go, internal/config/config.go, internal/config/config_test.go, internal/skills/bundle/smind/SKILL.md, internal/wsapi/config_reload_handler.go, internal/wsapi/config_reload_test.go, internal/wsapi/server.go, internal/wsapi/session.go, internal/wsapi/run_health.go, internal/wsapi/run_health_test.go, internal/runhealth/runhealth.go, internal/runhealth/runhealth_test.go, internal/store/run_health.go, public-docs/cli-reference.md, public-docs/configuration.md. Read-only, no new write path, run.health is the only method added to the run-scoped allowlist, docs/orchestration.md has a Run health section."
    covers:
      commands: [DIFF]
tests:
  - name: TestRunHealth_StaleAfterNoEvents
    run: "go test ./internal/runhealth -run '^TestRunHealth_StaleAfterNoEvents$' -count=1"
    timeoutSec: 120
  - name: TestRunHealth_OverdueBySize
    run: "go test ./internal/runhealth -run '^TestRunHealth_OverdueBySize$' -count=1"
    timeoutSec: 120
  - name: TestRunHealth_RateLimitCountsRetryEvents
    run: "go test ./internal/runhealth -run '^TestRunHealth_RateLimitCountsRetryEvents$' -count=1"
    timeoutSec: 120
  - name: TestRunHealth_JSONShapeStable
    run: "go test ./internal/runhealth -run '^TestRunHealth_JSONShapeStable$' -count=1"
    timeoutSec: 120
  - name: TestRunHealth_MCP_ScopedToOwnTree
    run: "go test ./internal/wsapi -run '^TestRunHealth_MCP_ScopedToOwnTree$' -count=1"
    timeoutSec: 300
  - name: TestRunHealth_RPCVerdictsFromStore
    run: "go test ./internal/wsapi -run '^TestRunHealth_RPCVerdictsFromStore$' -count=1"
    timeoutSec: 300
  - name: TestRunHealth_ValidatorAndLiveThresholds
    run: "go test ./internal/wsapi -run '^TestRunHealth_ValidatorAndLiveThresholds$' -count=1"
    timeoutSec: 300
  - name: TestRunHealth_ThresholdsReloadLive
    run: "go test ./internal/wsapi -run '^TestRunHealth_ThresholdsReloadLive$' -count=1"
    timeoutSec: 300
  - name: TestOrchestrationHealth_DefaultsOverrideAndValidation
    run: "go test ./internal/config -run '^TestOrchestrationHealth_DefaultsOverrideAndValidation$' -count=1"
    timeoutSec: 120
  - name: TestRunHealth_CLIFlagsAndJSONShape
    run: "go test ./cmd/smind -run '^TestRunHealth_CLIFlagsAndJSONShape$' -count=1"
    timeoutSec: 300
  - name: TestRunHealth_CLIUsageErrors
    run: "go test ./cmd/smind -run '^TestRunHealth_CLIUsageErrors$' -count=1"
    timeoutSec: 300
mutations:
  - id: M_STALE
    file: internal/runhealth/runhealth.go
    find: "if t.Stale > 0 && idle >= t.Stale {"
    replace: "if t.Stale < 0 && idle >= t.Stale {"
    expectFail: [TestRunHealth_StaleAfterNoEvents]
  - id: M_OVERDUE_S
    file: internal/runhealth/runhealth.go
    find: "\tcase \"S\":\n\t\treturn t.OverdueS"
    replace: "\tcase \"S\":\n\t\treturn t.OverdueM"
    expectFail: [TestRunHealth_OverdueBySize]
  - id: M_RETRY_PARSE
    file: internal/runhealth/runhealth.go
    find: "if _, ok := failure.ParseRetryMeta([]byte(data)); ok {"
    replace: "if _, ok := failure.ParseRetryMeta([]byte(data)); !ok || ok {"
    expectFail: [TestRunHealth_RateLimitCountsRetryEvents]
  - id: M_SCOPE
    file: internal/wsapi/run_health.go
    find: "\t\tif scoped {\n\t\t\tinScope"
    replace: "\t\tif false {\n\t\t\tinScope"
    expectFail: [TestRunHealth_MCP_ScopedToOwnTree]
commands:
  - id: DIFF
    run: "git diff origin/develop...HEAD --stat"
    timeoutSec: 60
---

# Run health (#1351)

Spec is the issue. `smind run health`, `run.health`, `run_health`; thresholds under
`orchestration.health`; scope is own task + descendants for agents.
