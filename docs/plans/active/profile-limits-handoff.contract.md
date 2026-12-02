---
v: 1
milestone: "Per-profile limits and structured handoff (#1068, ADR-0027 R5/R6/R8)"
base: origin/develop
planRef: docs/plans/active/profile-limits-handoff.md
acs:
  - id: AC1
    text: "A profile max_turns reaches Claude as WithMaxTurns and GLM as the per-run --max-turns command flag (replacing a daemon-wide flag in place); Codex gets no cap and none is faked. A profile with the limit fields unset behaves exactly as today."
    covers: { tests: [TestRun_MaxTurnsPassedToClaudeAndGLM], mutations: [M1] }
  - id: AC2
    text: "A profile budget_usd goes to Claude as WithMaxBudgetUSD; on GLM the daemon stops the run at the next usage event whose reported cost exceeds it: stop reason budget_exceeded, status done, disposition needs-continue. A usage event with no reported cost never stops the run; unreported usage is never estimated. The budget has no default."
    covers: { tests: [TestRun_BudgetStopsRunAtUsageEvent], mutations: [M2] }
  - id: AC3
    text: "Not-enforced is a readable field: the run payload's limits.notEnforced carries budget_usd for a finished non-Claude run with a budget that never reported a cost, and max_turns for a codex-native run whose profile capped turns. Additive JSON, no log-only reporting."
    covers: { tests: [TestRun_UnreportedUsageShownAsNotEnforced] }
  - id: AC4
    text: "A caller profile's max_concurrent_runs admits exactly N running runs in the caller's task subtree, checked inside the tree guard's own reg.mu critical section, rejecting with TreeBusyError; unset adds no check and no second lock exists."
    covers: { tests: [TestConcurrency_CallerSubtreeLimitAtomic], mutations: [M4] }
  - id: AC5
    text: "handoff_submit requires outcome (delivered|reopen_request|dependency_request|blocked), summary, residualRisk and ownership; delivered also requires candidate and verification; the three signal outcomes also require evidence, consequence and decisionNeeded."
    covers: { tests: [TestHandoff_RequiredFieldsPerOutcome] }
  - id: AC6
    text: "handoff_submit refuses a commit or base that is not a 40-character SHA before git runs, a SHA missing from the task worktree, or changedPaths that do not match git diff --name-only base commit. A valid submit is stored in run_handoffs."
    covers: { tests: [TestHandoff_CommitMustExistInWorktree, TestHandoff_ChangedPathsCheckedAgainstGit], mutations: [M3] }
  - id: AC7
    text: "A contract run (orchestration_tools not null or any limit field set) that ends done with no handoff row has disposition unreported; a legacy profile keeps today's dispositions."
    covers: { tests: [TestDisposition_ContractRunWithoutHandoffIsUnreported] }
  - id: AC8
    text: "A turn-limit stop keeps disposition needs-continue even when a handoff row claims delivered."
    covers: { tests: [TestDisposition_TurnLimitOverridesDeliveredClaim] }
  - id: AC9
    text: "handoff_review records accepted|rejected plus a reason per run, visible on the run payload, with no permission effect; both handoff tools sit in the smind MCP catalog and neither name matches approve, deny or respond."
    covers: { tests: [TestHandoffReview_RecordedAndVisible, TestMCPCatalog_HandoffToolsAreNotApprovalTools] }
  - id: AC10
    text: "SizeClassFromPoints maps the protocol's points to S (0-2), M (3-5), L (6-8), XL (9-10) and anything else to empty; tasks.size is optional and never gates a run."
    covers: { tests: [TestSize_ClassFromPoints] }
  - id: AC11
    text: "task_send renders an optional brief into the prompt in a fixed template; two live runs in one tree whose write scopes overlap produce an advisory warning on the start result, non-overlapping scopes do not, and a warning is never a rejection."
    covers: { tests: [TestBrief_OverlappingWriteScopeWarns] }
tests:
  - { name: TestRun_MaxTurnsPassedToClaudeAndGLM, run: "go test ./internal/taskrunner -run '^TestRun_MaxTurnsPassedToClaudeAndGLM$' -count=1", timeoutSec: 300 }
  - { name: TestRun_BudgetStopsRunAtUsageEvent, run: "go test ./internal/runs -run '^TestRun_BudgetStopsRunAtUsageEvent$' -count=1", timeoutSec: 300 }
  - { name: TestRun_UnreportedUsageShownAsNotEnforced, run: "go test ./internal/runs -run '^TestRun_UnreportedUsageShownAsNotEnforced$' -count=1", timeoutSec: 300 }
  - { name: TestConcurrency_CallerSubtreeLimitAtomic, run: "go test ./internal/runs -race -run '^TestConcurrency_CallerSubtreeLimitAtomic$' -count=1", timeoutSec: 300 }
  - { name: TestHandoff_RequiredFieldsPerOutcome, run: "go test ./internal/wsapi -run '^TestHandoff_RequiredFieldsPerOutcome$' -count=1", timeoutSec: 300 }
  - { name: TestHandoff_CommitMustExistInWorktree, run: "go test ./internal/wsapi -run '^TestHandoff_CommitMustExistInWorktree$' -count=1", timeoutSec: 300 }
  - { name: TestHandoff_ChangedPathsCheckedAgainstGit, run: "go test ./internal/wsapi -run '^TestHandoff_ChangedPathsCheckedAgainstGit$' -count=1", timeoutSec: 300 }
  - { name: TestDisposition_ContractRunWithoutHandoffIsUnreported, run: "go test ./internal/runs -run '^TestDisposition_ContractRunWithoutHandoffIsUnreported$' -count=1", timeoutSec: 300 }
  - { name: TestHandoffReview_RecordedAndVisible, run: "go test ./internal/wsapi -run '^TestHandoffReview_RecordedAndVisible$' -count=1", timeoutSec: 300 }
  - { name: TestMCPCatalog_HandoffToolsAreNotApprovalTools, run: "go test ./cmd/smind -run '^TestMCPCatalog_HandoffToolsAreNotApprovalTools$' -count=1", timeoutSec: 300 }
  - { name: TestSize_ClassFromPoints, run: "go test ./internal/store -run '^TestSize_ClassFromPoints$' -count=1", timeoutSec: 300 }
  - { name: TestBrief_OverlappingWriteScopeWarns, run: "go test ./internal/wsapi -run '^TestBrief_OverlappingWriteScopeWarns$' -count=1", timeoutSec: 300 }
  - { name: TestDisposition_TurnLimitOverridesDeliveredClaim, run: "go test ./internal/runs -run '^TestDisposition_TurnLimitOverridesDeliveredClaim$' -count=1", timeoutSec: 300 }
mutations:
  - { id: M1, file: internal/taskrunner/runner.go, change: "In runClaudeNative skip the RunContract MaxTurns option, and in runACP skip the per-run --max-turns command flag, so a profile turn cap never reaches either provider.", expectFail: [TestRun_MaxTurnsPassedToClaudeAndGLM] }
  - { id: M2, file: internal/runs/registry.go, change: "In the event forwarder's usage branch, skip the run-budget check so a reported cost over the budget never stops the run.", expectFail: [TestRun_BudgetStopsRunAtUsageEvent] }
  - { id: M3, file: internal/wsapi/handoff.go, change: "Skip the worktree commit-existence check, accepting a handoff whose candidate commit is not in the task worktree.", expectFail: [TestHandoff_CommitMustExistInWorktree] }
  - { id: M4, file: internal/runs/tree_guard.go, change: "In runningInSubtreeLocked return 0 without counting, so a caller-subtree limit never rejects a start.", expectFail: [TestConcurrency_CallerSubtreeLimitAtomic] }
writeScope:
  paths:
    - internal/store
    - internal/profiles
    - internal/runs
    - internal/taskrunner
    - internal/wsapi
    - cmd/smind
    - docs/plans/active
limits:
  budgetUsd: 1
  maxMinutes: 90
---

#1068 per-profile limits, structured handoff, brief sizing. Frames are omitted:
this session has no browser, and every check above is a daemon test (fake
agents and fake CLIs, no live provider, no credits). The web/mobile surfaces
that would show the new fields are R7 and stay out of scope; the wire fields
this change adds are additive JSON, so nothing existing breaks.
