# #1259: auto-accept never leaves the task worktree

Issue: #1259 (Part of #1225). Size M. One PR, one commit per part.

## Root cause

`runPermissionDecider.decide` (internal/runs/registry.go) answers every request
with `allow_once` when auto-accept is active (the ACP `autoAccept` toggle, or a
synthetic auto-accept mode such as opencode `build+auto-accept`) BEFORE the
policy engine runs. The engine's floor (which already denies `cp` outside the
worktree) never saw the incident command. The floor also had no rule for
`smind stop|serve|restart` or for config/profile/policy changes.

## Design

1. `permpolicy.AutoAcceptFloor(Request) (FloorHit, bool)`: the ONE function that
   decides "outside the task" for every auto-accept path. It is pure and
   compiled in, so it works with the engine off; with the engine on it is the
   same `CheckFloor` / `CheckFloorPaths` the engine runs. It adds to the floor
   (so the engine enforces them too): `no-daemon-control`, `no-replace-binary`,
   `no-smind-config`; and fails closed on what it cannot judge under
   auto-accept (truncated, unparsed, a write tool with no path).
2. `decide` calls it before the auto-accept shortcut. A hit skips the shortcut:
   the request continues to the engine (floor deny when on) or the human (ask
   when off). The hit is written to the run log (policy footprint on the
   permission_request) and to `policy_audit` (seat, task, command) when the
   engine is off (the engine audits itself when on).
3. claude-native: `permissions.ask` floor rules are sent in EVERY mode,
   including `bypassPermissions`, so the CLI escalates to the decider.
4. Store: `PRAGMA user_version` stamp; `store.Open` refuses a database whose
   version is newer than the binary knows (`ErrSchemaTooNew`). The desktop's
   managed daemon is this binary, so it exits with that message in its log.
5. Docs: "Auto-accept never leaves the worktree" in permissions-and-safety.md.

## Decisions (recommendations taken, none architectural)

- No seat is exempt from the floor. A supervisor's documented rights are RPCs
  (chat-send grants, task_*), not shell; daemon stop/start and binary
  replacement have no exemption anyway.
- Daemon control that binds `SMIND_HOME=<path outside the real smind home>` in
  the same segment is a sandbox daemon and is not a hit (the guard rails tell
  Leads to run sandbox daemons that way).
- The OS temp zone stays writable (existing floor behaviour).
- Engine on: a floor hit is a deny (existing floor semantics, stricter than
  ask). Engine off: ask the Human.

## Acceptance criteria and tests

- AC1 one function: TestAutoAcceptFloor_* (permpolicy), decider tests below.
- AC2 floors ask: TestAutoAccept_ReplaceInstalledBinary_Asks,
  TestAutoAccept_SmindStopServe_Asks, TestAutoAccept_WriteOutsideWorktree_Asks,
  TestAutoAccept_InWorktreeEdit_StillAuto, TestAutoAccept_IncidentCommand_OpenCodeLead_Asks,
  TestBypassMode_LeadSeat_DaemonStop_Asks, TestClaudeSettings_BypassKeepsFloorAskRules.
- AC3 audit: TestAutoAccept_FloorHit_AuditedWithSeatTaskCommand.
- AC4 schema: TestManagedDaemon_NewerSchema_RefusesToStart (store).
- AC5 docs.

## Not covered (stated in the PR)

Codex `full-access` and any provider mode where the CLI never asks the daemon
cannot be gated here. The floor is a command parser, not a sandbox.
