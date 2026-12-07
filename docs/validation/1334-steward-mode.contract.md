---
v: 1
milestone: "supervised-steward-mode-1334"
base: "origin/develop"
planRef: "https://github.com/spacingmind/smind/issues/1334"
acs:
  - id: STORE
    text: "A workspace defaults to Supervised; the mode and preset round-trip through the store (internal/store/workspace_mode.go, schema.sql)."
    covers:
      tests: [TestWorkspaceMode_DefaultSupervisedAndRoundTrip]
  - id: SCOPE
    text: "StewardScope allows only requests whose effects stay inside the task worktree; paths outside, network, installs, host tools, dynamic words, env assignments, git remotes and MCP go to the Human, and a refusal always carries a reason."
    covers:
      tests: [TestStewardScope, TestStewardMode_OutsideWorktreeAsk_GoesToHuman]
      mutations: [M_SCOPE_PATH]
  - id: NOT-SANDBOX
    text: "Steward Mode is a policy boundary, not a sandbox: an in-worktree python3 heredoc passes the scope check, pinned by a test named so, and docs/modes.md states it and links #1338 (brief-aware judging)."
    covers:
      tests: [TestStewardMode_PythonHeredoc_InWorktreeAllowed_NotASandbox]
      commands: [C3]
  - id: APPROVER
    text: "The Steward answers in-worktree asks, audits each answer, and sends the ask to the Human when a rule asked, the cap is reached, the Human overrode the same request, or the Steward errors."
    covers:
      tests: [TestApprover_HumanFirstCases, TestApprover_RateCapSendsToHuman, TestApprover_OverrideMakesTheSameRequestAskTheHuman, TestStewardMode_InWorktreeAsk_AnsweredBySteward_Audited, TestSteward_Error_FallsBackToHuman]
      mutations: [M_RULE_ASK, M_RATE_CAP]
  - id: FLOORS
    text: "Floors still deny in Steward Mode and Supervised mode still parks the ask for the Human; switching the mode takes effect live."
    covers:
      tests: [TestStewardMode_FloorStillDenies, TestSupervised_AskWaitsForHuman, TestWorkspaceMode_SwitchLive_NoRestart]
  - id: HUMAN-ONLY
    text: "The workspace.mode RPCs refuse agents, relay sessions and proxied connections."
    covers:
      tests: [TestWorkspaceMode_RPC_HumanOnly]
      mutations: [M_HUMAN_ONLY]
  - id: PRESETS
    text: "Managed configures Supervisor, Sentinel and Steward Mode; a missing supervisor is reported, not invented; Solo and Team stay Supervised."
    covers:
      tests: [TestPreset_Managed_ConfiguresSupervisorSentinelSteward, TestPreset_MissingSupervisorIsReportedNotInvented, TestPreset_SoloAndTeam_StaySupervised]
  - id: CLI-INBOX-UI
    text: "The CLI shows/sets the mode and applies a preset, the Inbox digests Steward decisions, the Settings section registers and switches/overrides, and the run log labels a Steward answer."
    covers:
      tests: [TestWorkspaceModeCLI_ShowSetPreset, TestInboxList_StewardDecisionDigest]
  - id: DIFF-REVIEW
    text: "Whole-diff review: every changed file vs the merge base (cmd, docs, config, inbox, permpolicy, runs, store, taskrunner, wsapi, wsmode, web settings/inbox) is covered above; no floor widened; nothing lets an agent switch the mode or approve itself."
    covers:
      commands: [C1, C2]
tests:
  - name: TestWorkspaceMode_DefaultSupervisedAndRoundTrip
    run: "go test ./internal/store -run '^TestWorkspaceMode_DefaultSupervisedAndRoundTrip$' -count=1"
    timeoutSec: 600
  - name: TestStewardScope
    run: "go test ./internal/permpolicy -run '^TestStewardScope$' -count=1"
    timeoutSec: 300
  - name: TestStewardMode_PythonHeredoc_InWorktreeAllowed_NotASandbox
    run: "go test ./internal/permpolicy -run '^TestStewardMode_PythonHeredoc_InWorktreeAllowed_NotASandbox$' -count=1"
    timeoutSec: 300
  - name: TestApprover_HumanFirstCases
    run: "go test ./internal/wsmode -run '^TestApprover_HumanFirstCases$' -count=1"
    timeoutSec: 300
  - name: TestApprover_RateCapSendsToHuman
    run: "go test ./internal/wsmode -run '^TestApprover_RateCapSendsToHuman$' -count=1"
    timeoutSec: 300
  - name: TestApprover_OverrideMakesTheSameRequestAskTheHuman
    run: "go test ./internal/wsmode -run '^TestApprover_OverrideMakesTheSameRequestAskTheHuman$' -count=1"
    timeoutSec: 300
  - name: TestPreset_Managed_ConfiguresSupervisorSentinelSteward
    run: "go test ./internal/wsapi -run '^(TestPreset_Managed_ConfiguresSupervisorSentinelSteward|TestPreset_MissingSupervisorIsReportedNotInvented|TestPreset_SoloAndTeam_StaySupervised)$' -count=1"
    timeoutSec: 600
  - name: TestPreset_MissingSupervisorIsReportedNotInvented
    run: "go test ./internal/wsapi -run '^TestPreset_MissingSupervisorIsReportedNotInvented$' -count=1"
    timeoutSec: 600
  - name: TestPreset_SoloAndTeam_StaySupervised
    run: "go test ./internal/wsapi -run '^TestPreset_SoloAndTeam_StaySupervised$' -count=1"
    timeoutSec: 600
  - name: TestWorkspaceMode_RPC_HumanOnly
    run: "go test ./internal/wsapi -run '^TestWorkspaceMode_RPC_HumanOnly$' -count=1"
    timeoutSec: 600
  - name: TestStewardMode_OutsideWorktreeAsk_GoesToHuman
    run: "go test ./internal/runs -run '^TestStewardMode_OutsideWorktreeAsk_GoesToHuman$' -count=1"
    timeoutSec: 600
  - name: TestStewardMode_InWorktreeAsk_AnsweredBySteward_Audited
    run: "go test ./internal/runs -run '^(TestStewardMode_InWorktreeAsk_AnsweredBySteward_Audited|TestSteward_Error_FallsBackToHuman|TestStewardMode_FloorStillDenies|TestSupervised_AskWaitsForHuman|TestWorkspaceMode_SwitchLive_NoRestart)$' -count=1"
    timeoutSec: 600
  - name: TestSteward_Error_FallsBackToHuman
    run: "go test ./internal/runs -run '^TestSteward_Error_FallsBackToHuman$' -count=1"
    timeoutSec: 600
  - name: TestStewardMode_FloorStillDenies
    run: "go test ./internal/runs -run '^TestStewardMode_FloorStillDenies$' -count=1"
    timeoutSec: 600
  - name: TestSupervised_AskWaitsForHuman
    run: "go test ./internal/runs -run '^TestSupervised_AskWaitsForHuman$' -count=1"
    timeoutSec: 600
  - name: TestWorkspaceMode_SwitchLive_NoRestart
    run: "go test ./internal/runs -run '^TestWorkspaceMode_SwitchLive_NoRestart$' -count=1"
    timeoutSec: 600
  - name: TestWorkspaceModeCLI_ShowSetPreset
    run: "go test ./cmd/smind -run '^TestWorkspaceModeCLI_ShowSetPreset$' -count=1"
    timeoutSec: 600
  - name: TestInboxList_StewardDecisionDigest
    run: "go test ./internal/inbox -run '^TestInboxList_StewardDecisionDigest$' -count=1"
    timeoutSec: 300
mutations:
  - id: M_SCOPE_PATH
    file: internal/permpolicy/steward_scope.go
    find: 'if !inside(path) {'
    replace: 'if false {'
    expectFail: [TestStewardMode_OutsideWorktreeAsk_GoesToHuman]
  - id: M_RULE_ASK
    file: internal/wsmode/approver.go
    find: 'if askedByRule {'
    replace: 'if false {'
    expectFail: [TestApprover_HumanFirstCases]
  - id: M_RATE_CAP
    file: internal/wsmode/approver.go
    find: 'if len(kept) >= max {'
    replace: 'if len(kept) >= max+1000000 {'
    expectFail: [TestApprover_RateCapSendsToHuman]
  - id: M_HUMAN_ONLY
    file: internal/wsapi/workspace_mode.go
    find: 'case rc == nil || rc.runScoped:'
    replace: 'case false:'
    expectFail: [TestWorkspaceMode_RPC_HumanOnly]
commands:
  - id: C1
    run: "gofmt -l cmd/smind internal/permpolicy internal/wsmode internal/wsapi internal/runs internal/store internal/inbox"
    timeoutSec: 120
  - id: C2
    run: "git diff --name-only origin/develop...HEAD"
    timeoutSec: 60
  - id: C3
    run: "grep -n 'not a sandbox\\|issues/1338\\|NotASandbox' docs/modes.md"
    timeoutSec: 60
writeScope:
  paths: []
limits: { budgetUsd: 3, maxMinutes: 60 }
---

Whole-diff validation contract for #1334 (Supervised / Steward Mode). Light and dark frames of Settings > Workspace mode (1280 and 390) were captured by the Lead at /tmp/smind-1334-frames from a throwaway fixture harness (not committed); the committed UI proof is web/packages/ui src/components/settings/workspace-mode-settings.test.tsx and timeline/permission-reason.test.ts, run by CI (the contract runner cannot run them from the repo root). Brief-aware judging is a follow-up: #1338.
