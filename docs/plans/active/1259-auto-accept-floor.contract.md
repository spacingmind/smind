---
v: 1
milestone: "Auto-accept never leaves the task worktree (#1259)"
base: origin/develop
planRef: "#1259"
acs:
  - id: AC1
    text: "One function (permpolicy.AutoAcceptFloor) decides outside-the-task for every auto-accept path; it is the engine's floor plus the host floor ids, pure, so it works with the engine off, and the engine enforces the same ids when on."
    covers: { tests: [TestAutoAcceptFloor_Table, TestAutoAcceptFloor_Files, TestAutoAccept_EngineOn_FloorHitIsDenied, TestAutoAccept_InWorktreeEdit_StillAuto], mutations: [M1, M8] }
  - id: AC2
    text: "Binary replacement, daemon stop/start/restart, writes outside the worktree and smind config changes ask the Human under auto-accept and bypass modes; the opencode build+auto-accept incident command asks, and every segment of a compound command is judged. claude-native bypass keeps the floor ask rules."
    covers: { tests: [TestAutoAccept_ReplaceInstalledBinary_Asks, TestAutoAccept_SmindStopServe_Asks, TestAutoAccept_WriteOutsideWorktree_Asks, TestAutoAccept_IncidentCommand_OpenCodeLead_Asks, TestBypassMode_LeadSeat_DaemonStop_Asks, TestClaudeSettings_BypassKeepsFloorAskRules], mutations: [M1, M2, M3, M5] }
  - id: AC3
    text: "A floor hit is written to the run log (detail.policy on the permission_request) and to policy_audit with seat, task and the command."
    covers: { tests: [TestAutoAccept_FloorHit_AuditedWithSeatTaskCommand, TestAutoAccept_ReplaceInstalledBinary_Asks], mutations: [M7] }
  - id: AC4
    text: "The managed daemon (this binary) refuses to open a database whose schema is newer than it knows, with a clear message, touching nothing. The desktop UI message is a linked follow-up (#1260)."
    covers: { tests: [TestManagedDaemon_NewerSchema_RefusesToStart, TestOpen_StampsSchemaVersion], mutations: [M6] }
  - id: AC5
    text: "docs/permissions-and-safety.md has the section Auto-accept never leaves the worktree; public-docs/permission-policy.md lists the new floor ids (checked by reading the diff)."
    covers: { commands: [C1] }
tests:
  - { name: TestAutoAccept_ReplaceInstalledBinary_Asks, run: "go test ./internal/runs -run '^TestAutoAccept_ReplaceInstalledBinary_Asks$' -count=1", timeoutSec: 300 }
  - { name: TestAutoAccept_SmindStopServe_Asks, run: "go test ./internal/runs -run '^TestAutoAccept_SmindStopServe_Asks$' -count=1", timeoutSec: 300 }
  - { name: TestAutoAccept_WriteOutsideWorktree_Asks, run: "go test ./internal/runs -run '^TestAutoAccept_WriteOutsideWorktree_Asks$' -count=1", timeoutSec: 300 }
  - { name: TestAutoAccept_InWorktreeEdit_StillAuto, run: "go test ./internal/runs -run '^TestAutoAccept_InWorktreeEdit_StillAuto$' -count=1", timeoutSec: 300 }
  - { name: TestAutoAccept_IncidentCommand_OpenCodeLead_Asks, run: "go test ./internal/runs -run '^TestAutoAccept_IncidentCommand_OpenCodeLead_Asks$' -count=1", timeoutSec: 300 }
  - { name: TestAutoAccept_FloorHit_AuditedWithSeatTaskCommand, run: "go test ./internal/runs -run '^TestAutoAccept_FloorHit_AuditedWithSeatTaskCommand$' -count=1", timeoutSec: 300 }
  - { name: TestAutoAccept_EngineOn_FloorHitIsDenied, run: "go test ./internal/runs -run '^TestAutoAccept_EngineOn_FloorHitIsDenied$' -count=1", timeoutSec: 300 }
  - { name: TestBypassMode_LeadSeat_DaemonStop_Asks, run: "go test ./internal/runs -run '^TestBypassMode_LeadSeat_DaemonStop_Asks$' -count=1", timeoutSec: 300 }
  - { name: TestAutoAcceptFloor_Table, run: "go test ./internal/permpolicy -run '^TestAutoAcceptFloor_Table$' -count=1", timeoutSec: 300 }
  - { name: TestAutoAcceptFloor_Files, run: "go test ./internal/permpolicy -run '^TestAutoAcceptFloor_Files$' -count=1", timeoutSec: 300 }
  - { name: TestClaudeSettings_BypassKeepsFloorAskRules, run: "go test ./internal/taskrunner -run '^TestClaudeSettings_BypassKeepsFloorAskRules$' -count=1", timeoutSec: 300 }
  - { name: TestManagedDaemon_NewerSchema_RefusesToStart, run: "go test ./internal/store -run '^TestManagedDaemon_NewerSchema_RefusesToStart$' -count=1", timeoutSec: 300 }
  - { name: TestOpen_StampsSchemaVersion, run: "go test ./internal/store -run '^TestOpen_StampsSchemaVersion$' -count=1", timeoutSec: 300 }
mutations:
  - { id: M1, file: internal/runs/registry.go, change: "Bypass the floor for auto-accept: a hit no longer cancels the auto-accept shortcut (covers the opencode/ACP build+auto-accept path).", find: "autoAccept, floorHit = false, &hit", replace: "floorHit = &hit", expectFail: [TestAutoAccept_IncidentCommand_OpenCodeLead_Asks, TestAutoAccept_ReplaceInstalledBinary_Asks] }
  - { id: M2, file: internal/permpolicy/floor_smind.go, change: "Drop smind stop from the daemon floor.", find: "\"stop\": daemonControlID, \"serve\": daemonControlID,", replace: "\"serve\": daemonControlID,", expectFail: [TestBypassMode_LeadSeat_DaemonStop_Asks] }
  - { id: M3, file: internal/permpolicy/floor_paths.go, change: "Allow writes outside the worktree.", find: "return !pl.within(resolved, tempRoots(pl))", replace: "return false", expectFail: [TestAutoAccept_WriteOutsideWorktree_Asks] }
  - { id: M5, file: internal/taskrunner/claude_git_settings.go, change: "Drop the host floor ask rules (bypass mode).", find: "perms[\"ask\"] = append(ask, ClaudeHostFloorAskRules()...)", replace: "perms[\"ask\"] = ask", expectFail: [TestClaudeSettings_BypassKeepsFloorAskRules] }
  - { id: M6, file: internal/store/store.go, change: "Never refuse a newer schema.", find: "if have > SchemaVersion {", replace: "if false && have > SchemaVersion {", expectFail: [TestManagedDaemon_NewerSchema_RefusesToStart] }
  - { id: M7, file: internal/runs/autoaccept_floor.go, change: "Do not audit the floor hit when the engine is off.", find: "if engine == nil || !engine.Status().Enabled {", replace: "if false {", expectFail: [TestAutoAccept_FloorHit_AuditedWithSeatTaskCommand] }
  - { id: M8, file: internal/permpolicy/floor_smind.go, change: "Make every file write a floor hit (in-worktree edits must stay automatic).", find: "if len(req.Paths) == 0 {\n\t\t\treturn unjudged(\"the file to write is not named\")", replace: "if true {\n\t\t\treturn unjudged(\"the file to write is not named\")", expectFail: [TestAutoAccept_InWorktreeEdit_StillAuto] }
commands:
  - { id: C1, run: "grep -n 'Auto-accept never leaves the worktree' docs/permissions-and-safety.md", timeoutSec: 30 }
writeScope:
  paths:
    - internal/permpolicy
    - internal/runs
    - internal/taskrunner
    - internal/store
    - docs
    - public-docs
limits:
  budgetUsd: 1
  maxMinutes: 60
---

#1259. No frames: no UI changes. Decisions: no seat is exempt from the floor; a daemon command binding SMIND_HOME to a path outside the real smind home (sandbox daemon) is not a hit; the OS temp dir stays writable; with the engine on a floor hit is a deny. Broad suites are covered by CI.
