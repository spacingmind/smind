---
v: 1
milestone: "1153 on-demand evaluation harness across providers"
base: origin/develop
planRef: "https://github.com/spacingmind/smind/issues/1153"
acs:
  - id: AC1
    text: "A human defines an eval set (cases with prompts and validation-contract-style checks) and runs it against a chosen profile from the CLI; every case is executed."
    covers:
      tests: [TestEvalRun_ExecutesAllCases, TestEvalLive_MapsRunToCaseRecord, TestParseSet_RejectsUnrunnableChecks]
      mutations: [M1]
  - id: AC2
    text: "Each case records pass/fail, cost, duration and a failure kind (provider kind passed through, or agent_error / check_failed)."
    covers:
      tests: [TestEvalCase_RecordsFailureKind]
      mutations: [M2]
  - id: AC3
    text: "Results are stored, comparable with a baseline (regressed/fixed/new/removed, cost delta) and exportable as JSON."
    covers:
      tests: [TestEvalResults_ComparableAcrossRuns, TestEvalCLI_CompareAndShow]
  - id: AC4
    text: "Each case runs in its own worktree under an eval-owned root, never in the normal checkout, and the worktrees are removed."
    covers:
      tests: [TestEvalRuns_IsolatedWorktrees]
      mutations: [M3]
  - id: AC5
    text: "A failing case links to its run (runId plus runLink) and compare carries the run id."
    covers:
      tests: [TestEvalFailingCase_LinksToRun]
  - id: AC6
    text: "Diff review: `smind eval run` is human-only (spends quota); the change touches only internal/eval, cmd/smind eval wiring, the human-only table, and docs/validation + docs/orchestration.md; no scheduled CI job, no live provider call in tests."
    covers:
      tests: [TestHumanOnlyCommandsRefuseInAgentRun]
      commands: [C1]
tests:
  - name: TestEvalRun_ExecutesAllCases
    run: "go test ./internal/eval -run '^TestEvalRun_ExecutesAllCases$' -count=1"
    timeoutSec: 300
  - name: TestEvalCase_RecordsFailureKind
    run: "go test ./internal/eval -run '^TestEvalCase_RecordsFailureKind$' -count=1"
    timeoutSec: 300
  - name: TestEvalResults_ComparableAcrossRuns
    run: "go test ./internal/eval -run '^TestEvalResults_ComparableAcrossRuns$' -count=1"
    timeoutSec: 300
  - name: TestEvalRuns_IsolatedWorktrees
    run: "go test ./internal/eval -run '^TestEvalRuns_IsolatedWorktrees$' -count=1"
    timeoutSec: 300
  - name: TestEvalFailingCase_LinksToRun
    run: "go test ./internal/eval -run '^TestEvalFailingCase_LinksToRun$' -count=1"
    timeoutSec: 300
  - name: TestParseSet_RejectsUnrunnableChecks
    run: "go test ./internal/eval -run '^TestParseSet_RejectsUnrunnableChecks$' -count=1"
    timeoutSec: 300
  - name: TestEvalLive_MapsRunToCaseRecord
    run: "go test ./cmd/smind -run '^TestEvalLive_MapsRunToCaseRecord$' -count=1"
    timeoutSec: 600
  - name: TestEvalCLI_CompareAndShow
    run: "go test ./cmd/smind -run '^TestEvalCLI_CompareAndShow$' -count=1"
    timeoutSec: 600
  - name: TestHumanOnlyCommandsRefuseInAgentRun
    run: "go test ./cmd/smind -run '^TestHumanOnlyCommandsRefuseInAgentRun$' -count=1"
    timeoutSec: 600
mutations:
  - id: M1
    file: internal/eval/harness.go
    find: "for _, c := range set.Cases {"
    replace: "for _, c := range set.Cases[1:] {"
    expectFail: [TestEvalRun_ExecutesAllCases]
  - id: M2
    file: internal/eval/harness.go
    find: 'cr.FailureKind, cr.FailureDetail = KindCheckFailed, "check "+ck.Name+" failed"'
    replace: 'cr.FailureDetail = "check "+ck.Name+" failed"'
    expectFail: [TestEvalCase_RecordsFailureKind]
  - id: M3
    file: internal/eval/worktree.go
    find: "return Sandbox{Dir: abs, Close: func() {"
    replace: "return Sandbox{Dir: g.Repo, Close: func() {"
    expectFail: [TestEvalRuns_IsolatedWorktrees]
commands:
  - id: C1
    run: "go vet ./internal/eval ./cmd/smind ./internal/permpolicy"
    timeoutSec: 600
writeScope:
  paths: []
limits: { budgetUsd: 2, maxMinutes: 60 }
---
Validator note: the harness never calls a provider; a live eval is `smind eval run`, a human action, not run here.
