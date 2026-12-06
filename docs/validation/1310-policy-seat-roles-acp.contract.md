---
v: 1
milestone: "policy-seat-roles-acp-1310"
base: "origin/develop"
planRef: "https://github.com/spacingmind/smind/issues/1310"
acs:
  - id: SEAT-ROLE
    text: "A seats: entry matches a profile role (lead, peer, validator, supervisor, steward) for any profile named <role> or <role>-*; an exact profile name still matches only itself; a role match never widens a floor."
    covers:
      tests: [TestPolicy_SeatRole_MatchesAnyLeadProfile, TestPolicy_SeatName_StillMatchesExact, TestPolicy_SeatRole_NeverWidensFloor]
      mutations: [M_ROLE_IGNORED, M_NAME_IGNORED]
  - id: AGY-EXTRACT
    text: "The antigravity ACP adapter fills the request command (rawInput.CommandLine, also with an empty kind) and write path (TargetFile) from the tool call, for a compound command."
    covers:
      tests: [TestACP_Antigravity_PermissionRequest_ExtractsCommand]
      mutations: [M_AGY_DROPPED]
  - id: OC-EXTRACT
    text: "The same extraction is checked for opencode (rawInput.command, filePath)."
    covers:
      tests: [TestACP_OpenCode_PermissionRequest_ExtractsCommand]
      mutations: [M_PATH_KEYS]
  - id: AUDIT-TARGET
    text: "Through the real decider and engine, an agy and an OpenCode lead run a compound read-only command, a seats:[lead] rule allows it, and the audit row has a TARGET with every segment."
    covers:
      tests: [TestPolicyAudit_ShowsTargetForACPShell]
      mutations: [M_ROLE_IGNORED, M_AGY_DROPPED]
  - id: FAIL-CLOSED
    text: "When nothing can be extracted the request asks (parks for the human), never allows, and the audit row says 'no command in the tool call'."
    covers:
      tests: [TestACP_ExecuteWithoutCommand_RecordsDoubt, TestACP_PermissionRequest_NoCommand_AsksWithReason]
      mutations: [M_DOUBT_DROPPED]
  - id: FLOOR-KEPT
    text: "An extracted compound command never bypasses the floor: 'git status; git stash' is denied by no-stash."
    covers:
      tests: [TestACP_ExtractedCommand_FloorStillDenies]
  - id: DIFF-REVIEW
    text: "Diff review: read every changed file line by line (seat.go, decide.go, template.go, permission_detail.go, decider_policy.go, the docs and 3 test files); no other file changed vs the merge base, no floor widened, no way for an agent to pick its own role."
    covers:
      commands: [C2]
tests:
  - name: TestPolicy_SeatRole_MatchesAnyLeadProfile
    run: "go test ./internal/permpolicy -run '^TestPolicy_SeatRole_MatchesAnyLeadProfile$' -count=1"
    timeoutSec: 300
  - name: TestPolicy_SeatName_StillMatchesExact
    run: "go test ./internal/permpolicy -run '^TestPolicy_SeatName_StillMatchesExact$' -count=1"
    timeoutSec: 300
  - name: TestPolicy_SeatRole_NeverWidensFloor
    run: "go test ./internal/permpolicy -run '^TestPolicy_SeatRole_NeverWidensFloor$' -count=1"
    timeoutSec: 300
  - name: TestACP_Antigravity_PermissionRequest_ExtractsCommand
    run: "go test ./internal/taskrunner -run '^TestACP_Antigravity_PermissionRequest_ExtractsCommand$' -count=1"
    timeoutSec: 600
  - name: TestACP_OpenCode_PermissionRequest_ExtractsCommand
    run: "go test ./internal/taskrunner -run '^TestACP_OpenCode_PermissionRequest_ExtractsCommand$' -count=1"
    timeoutSec: 600
  - name: TestACP_ExecuteWithoutCommand_RecordsDoubt
    run: "go test ./internal/taskrunner -run '^TestACP_ExecuteWithoutCommand_RecordsDoubt$' -count=1"
    timeoutSec: 600
  - name: TestPolicyAudit_ShowsTargetForACPShell
    run: "go test ./internal/runs -run '^TestPolicyAudit_ShowsTargetForACPShell$' -count=1"
    timeoutSec: 600
  - name: TestACP_PermissionRequest_NoCommand_AsksWithReason
    run: "go test ./internal/runs -run '^TestACP_PermissionRequest_NoCommand_AsksWithReason$' -count=1"
    timeoutSec: 600
  - name: TestACP_ExtractedCommand_FloorStillDenies
    run: "go test ./internal/runs -run '^TestACP_ExtractedCommand_FloorStillDenies$' -count=1"
    timeoutSec: 600
mutations:
  - id: M_ROLE_IGNORED
    file: internal/permpolicy/seat.go
    find: 'return role != "" && containsWord(seats, role)'
    replace: 'return role != "" && containsWord(seats, role) && false'
    expectFail: [TestPolicy_SeatRole_MatchesAnyLeadProfile, TestPolicyAudit_ShowsTargetForACPShell]
  - id: M_NAME_IGNORED
    file: internal/permpolicy/seat.go
    find: 'if containsWord(seats, name) {'
    replace: 'if false {'
    expectFail: [TestPolicy_SeatName_StillMatchesExact]
  - id: M_AGY_DROPPED
    file: internal/taskrunner/permission_detail.go
    find: 'var rawCommandKeys = []string{"command", "CommandLine", "commandLine", "cmd"}'
    replace: 'var rawCommandKeys = []string{"command"}'
    expectFail: [TestACP_Antigravity_PermissionRequest_ExtractsCommand]
  - id: M_PATH_KEYS
    file: internal/taskrunner/permission_detail.go
    find: 'var rawPathKeys = []string{"path", "filePath", "file_path", "TargetFile", "AbsolutePath"}'
    replace: 'var rawPathKeys = []string{"path"}'
    expectFail: [TestACP_OpenCode_PermissionRequest_ExtractsCommand, TestACP_Antigravity_PermissionRequest_ExtractsCommand]
  - id: M_DOUBT_DROPPED
    file: internal/runs/decider_policy.go
    find: 'req.Doubt = detail.PolicyDoubt'
    replace: 'req.Command = "git status"'
    expectFail: [TestACP_PermissionRequest_NoCommand_AsksWithReason]
commands:
  - id: C1
    run: "gofmt -l internal/permpolicy internal/taskrunner/permission_detail.go internal/runs/decider_policy.go"
    timeoutSec: 120
  - id: C2
    run: "git diff --name-only origin/develop...HEAD"
    timeoutSec: 60
writeScope:
  paths: []
limits: { budgetUsd: 2, maxMinutes: 45 }
---

Validation contract for #1310. Role is derived from the profile name (`<role>` or `<role>-*`), the existing seat naming convention; no schema change.
