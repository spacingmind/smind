---
v: 1
milestone: "supervisor-orchestration-1493"
base: "origin/develop"
planRef: "https://github.com/spacingmind/smind/issues/1493"
acs:
  - id: AC1
    text: "Supervisor orchestration stays within its own workspace and task tree, with unknown ownership refused."
    covers:
      tests: [TestSteward_SupervisorOrchestrationCommands_Allowed, TestSteward_SupervisorForbiddenSmindCommands_Skipped, TestSteward_SupervisorUnknownOwnership_Skipped, TestSupervisorOrchestrationOwnership]
      mutations: [DROP_OWNERSHIP, DROP_ANCESTRY]
  - id: AC2
    text: "Other seats, host commands, permission edits and shell bypasses do not gain the Supervisor allowance."
    covers:
      tests: [TestSteward_NonSupervisorSeat_NotAllowed, TestSteward_SupervisorForbiddenSmindCommands_Skipped]
      mutations: [DROP_SEAT]
  - id: AC3
    text: "Read-only gh filters are text rather than file paths; write operations remain Human-only."
    covers:
      tests: [TestSteward_GhJqFilterNotAPath]
      mutations: [DROP_FILTER_TEXT]
tests:
  - name: TestSteward_SupervisorOrchestrationCommands_Allowed
    run: 'cd "$(git rev-parse --show-toplevel)" && mkdir -p tmp && TMPDIR="$PWD/tmp" go test ./internal/permpolicy -run "^TestSteward_SupervisorOrchestrationCommands_Allowed$" -count=1'
    timeoutSec: 120
  - name: TestSteward_SupervisorForbiddenSmindCommands_Skipped
    run: 'cd "$(git rev-parse --show-toplevel)" && mkdir -p tmp && TMPDIR="$PWD/tmp" go test ./internal/permpolicy -run "^TestSteward_SupervisorForbiddenSmindCommands_Skipped$" -count=1'
    timeoutSec: 120
  - name: TestSteward_SupervisorUnknownOwnership_Skipped
    run: 'cd "$(git rev-parse --show-toplevel)" && mkdir -p tmp && TMPDIR="$PWD/tmp" go test ./internal/permpolicy -run "^TestSteward_SupervisorUnknownOwnership_Skipped$" -count=1'
    timeoutSec: 120
  - name: TestSupervisorOrchestrationOwnership
    run: 'cd "$(git rev-parse --show-toplevel)" && mkdir -p tmp && TMPDIR="$PWD/tmp" go test ./internal/runs -run "^TestSupervisorOrchestrationOwnership$" -count=1'
    timeoutSec: 120
  - name: TestSteward_NonSupervisorSeat_NotAllowed
    run: 'cd "$(git rev-parse --show-toplevel)" && mkdir -p tmp && TMPDIR="$PWD/tmp" go test ./internal/permpolicy -run "^TestSteward_NonSupervisorSeat_NotAllowed$" -count=1'
    timeoutSec: 120
  - name: TestSteward_GhJqFilterNotAPath
    run: 'cd "$(git rev-parse --show-toplevel)" && mkdir -p tmp && TMPDIR="$PWD/tmp" go test ./internal/permpolicy -run "^TestSteward_GhJqFilterNotAPath$" -count=1'
    timeoutSec: 120
mutations:
  - id: DROP_ANCESTRY
    file: internal/runs/decider_policy.go
    find: 'if task.ID == own.ID {'
    replace: 'if true {'
    expectFail: [TestSupervisorOrchestrationOwnership]
  - id: DROP_OWNERSHIP
    file: internal/permpolicy/steward_orchestration.go
    find: 'return req.OrchestrationScope != nil && req.OrchestrationScope(kind, id)'
    replace: 'return true'
    expectFail: [TestSteward_SupervisorForbiddenSmindCommands_Skipped, TestSteward_SupervisorUnknownOwnership_Skipped]
  - id: DROP_SEAT
    file: internal/permpolicy/steward_orchestration.go
    find: 'SeatRole(req.Seat) != "supervisor" || '
    replace: ''
    expectFail: [TestSteward_NonSupervisorSeat_NotAllowed]
  - id: DROP_FILTER_TEXT
    file: internal/permpolicy/globs.go
    find: 'case "gh":'
    replace: 'case "disabled-gh":'
    expectFail: [TestSteward_GhJqFilterNotAPath]
writeScope:
  paths: []
limits: { budgetUsd: 1.5, maxMinutes: 20 }
---

Size M: scope 1, PRs 1, risk 2, decisions 0, verification 0 (4 points).
Issue #1493 is the specification. This contract was added on resume after the
inherited implementation; the resume also closes its unverified target-ID scope.
No UI or live provider behavior changes are intended.
