---
v: 1
milestone: "Supervisor duties as code: archive guard, validated-head enqueue action, open-decision merge blocker (#1405)"
base: origin/develop
planRef: "#1405"
acs:
  - id: AC1
    text: "task_archive (MCP and CLI, via task.archive handler) refuses while the task has a running run, with an audit reason naming the run id."
    covers: { tests: [ArchiveGuard_LiveRunRefused_AuditNamesRun] }
  - id: AC2
    text: "task_archive refuses while the task worktree has commits not on its pushed branch or uncommitted tracked changes, with the same audit shape."
    covers: { tests: [ArchiveGuard_UnpushedCommitsRefused], mutations: [M1] }
  - id: AC3
    text: "An explicit force flag is Human-only and audited; run-scoped callers cannot force-archive, human force override is logged."
    covers: { tests: [ArchiveGuard_ForceFlagHumanOnly_Audited], mutations: [M2] }
  - id: AC4
    text: "When a validation passes at a PR head whose CI is green, the production inbox derives a high-attention merge_ready item with a one-click enqueue action carrying expectedHeadOid = that head, and the action consumer enqueues exactly that head into the merge queue. Auto-enqueue stays off by default."
    covers: { tests: [ValidatedHead_InboxActionEnqueuesWithExpectedHeadOid, ValidatedHead_ProductionSourceAndActionEnqueuesWithExpectedHeadOid], mutations: [M3, M4, M5] }
  - id: AC5
    text: "A PR whose body contains an OPEN DECISION marker cannot be enqueued (CLI or action): the refusal names the marker."
    covers: { tests: [OpenDecision_BlocksEnqueue_NamesMarker] }
  - id: AC6
    text: "Removing the marker or adding an explicit Human resolution note unblocks enqueue."
    covers: { tests: [OpenDecisionResolved_EnqueueAllowed] }
tests:
  - { name: ArchiveGuard_LiveRunRefused_AuditNamesRun, run: "go test ./internal/wsapi -run '^TestArchiveGuard_LiveRunRefused_AuditNamesRun$' -count=1", timeoutSec: 300 }
  - { name: ArchiveGuard_UnpushedCommitsRefused, run: "go test ./internal/workspace -run '^TestArchiveGuard_UnpushedCommitsRefused$' -count=1", timeoutSec: 300 }
  - { name: ArchiveGuard_ForceFlagHumanOnly_Audited, run: "go test ./internal/wsapi -run '^TestArchiveGuard_ForceFlagHumanOnly_Audited$' -count=1", timeoutSec: 300 }
  - { name: ValidatedHead_InboxActionEnqueuesWithExpectedHeadOid, run: "go test ./internal/inbox -run '^TestValidatedHead_InboxActionEnqueuesWithExpectedHeadOid$' -count=1", timeoutSec: 300 }
  - { name: ValidatedHead_ProductionSourceAndActionEnqueuesWithExpectedHeadOid, run: "go test ./internal/wsapi -run '^TestValidatedHead_ProductionSourceAndActionEnqueuesWithExpectedHeadOid$' -count=1", timeoutSec: 600 }
  - { name: OpenDecision_BlocksEnqueue_NamesMarker, run: "go test ./internal/mergegate -run '^TestOpenDecision_BlocksEnqueue_NamesMarker$' -count=1", timeoutSec: 300 }
  - { name: OpenDecisionResolved_EnqueueAllowed, run: "go test ./internal/mergegate -run '^TestOpenDecisionResolved_EnqueueAllowed$' -count=1", timeoutSec: 300 }
mutations:
  - { id: M1, file: "internal/workspace/archive_branch.go", find: "task %d has %d commit(s) not on its pushed branch; push the branch, or force-archive as a Human", replace: "task %d has %d commit(s) ahead locally", expectFail: [ArchiveGuard_UnpushedCommitsRefused] }
  - { id: M2, file: "internal/wsapi/handlers.go", find: "guardReason, gerr := wm.ArchiveGuard(p.ID)", replace: "guardReason, gerr := \"\", error(nil)", expectFail: [ArchiveGuard_ForceFlagHumanOnly_Audited] }
  - { id: M3, file: "internal/inbox/inbox.go", find: "ExpectedHeadOID: mr.ExpectedHeadOID,", replace: "ExpectedHeadOID: \"\",", expectFail: [ValidatedHead_InboxActionEnqueuesWithExpectedHeadOid] }
  - { id: M4, file: "internal/wsapi/inbox_merge.go", find: "snap, err := prov.Get(ctx, *t.WorktreePath, \"pr\", pr.Number, \"\")", replace: "snap, err := forge.Snapshot{}, error(nil)", expectFail: [ValidatedHead_ProductionSourceAndActionEnqueuesWithExpectedHeadOid] }
  - { id: M5, file: "internal/wsapi/inbox_merge.go", find: "prov.EnqueuePR(ctx, *t.WorktreePath, pr.Number, expected)", replace: "prov.EnqueuePR(ctx, *t.WorktreePath, pr.Number, \"\")", expectFail: [ValidatedHead_ProductionSourceAndActionEnqueuesWithExpectedHeadOid] }
writeScope:
  paths:
    - internal/workspace/archive_branch.go
    - internal/workspace/archive_guard_test.go
    - internal/wsapi/handlers.go
    - internal/wsapi/task_archive_guard_test.go
    - internal/inbox/inbox.go
    - internal/inbox/merge_ready_test.go
    - internal/runs/failure/action.go
    - internal/mergegate/opendecision.go
    - internal/mergegate/opendecision_test.go
    - internal/wsapi/inbox.go
    - internal/wsapi/inbox_merge.go
    - internal/wsapi/inbox_merge_ready_test.go
    - internal/wsapi/server.go
    - internal/wsapi/humanonly_table_test.go
    - internal/forge/types.go
    - internal/ghctx/merge.go
    - internal/ghctx/merge_test.go
    - internal/permpolicy/humanonly.go
    - docs/WORKSPACE_PROTOCOL.md
    - docs/orchestration.md
limits:
  budgetUsd: 2
  maxMinutes: 120
---

#1405. No frames: no UI changes. CI covers broad suites.
