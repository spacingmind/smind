---
v: 1
milestone: Issue 1429 first-run task handoff seed
base: origin/develop
planRef: https://github.com/spacingmind/smind/issues/1429
acs:
  - id: AC1
    text: A new chat receives a bounded task header, current stored handoff note and earlier summary.
    covers:
      tests: [TestHandoffSeed_NewChatOnTask_HasHeaderNoteSummary, TestHandoffNote_UpdatedByHandoffSubmit]
  - id: AC2
    text: Historical text is fenced as untrusted and the omission marker always survives.
    covers:
      tests: [TestHandoffSeed_WithinBudget_OmissionMarkerAlways, TestHandoffSeed_RunOutputFencedUntrusted]
      mutations: [omit-marker]
  - id: AC3
    text: A task with no earlier chat runs receives no seed.
    covers:
      tests: [TestHandoffSeed_NoEarlierChat_NoSeed]
  - id: AC4
    text: CLI, MCP and RPC noSeed opt out.
    covers:
      tests: [TestHandoffSeed_NoSeedFlag, TestHandoffSeed_CLIAndMCPOptOut]
  - id: AC5
    text: The new chat receives its seed once, including across restarts and retries.
    covers:
      tests: [TestHandoffSeed_DeliveredOnce]
      mutations: [repeat-seed]
  - id: AC6
    text: Seed construction makes no provider or network call.
    covers:
      tests: [TestHandoffSeed_NoProviderCall]
      mutations: [no-git-callback]
  - id: AC7
    text: The same seed reaches Claude-native, Codex-native and OpenCode.
    covers:
      tests: [TestHandoffSeed_AllProviders]
tests:
  - name: TestHandoffSeed_NewChatOnTask_HasHeaderNoteSummary
    run: go test ./internal/runs -run ^TestHandoffSeed_NewChatOnTask_HasHeaderNoteSummary$ -count=1
  - name: TestHandoffNote_UpdatedByHandoffSubmit
    run: go test ./internal/wsapi -run ^TestHandoffNote_UpdatedByHandoffSubmit$ -count=1
  - name: TestHandoffSeed_WithinBudget_OmissionMarkerAlways
    run: go test ./internal/runs -run ^TestHandoffSeed_WithinBudget_OmissionMarkerAlways$ -count=1
  - name: TestHandoffSeed_RunOutputFencedUntrusted
    run: go test ./internal/runs -run ^TestHandoffSeed_RunOutputFencedUntrusted$ -count=1
  - name: TestHandoffSeed_NoEarlierChat_NoSeed
    run: go test ./internal/runs -run ^TestHandoffSeed_NoEarlierChat_NoSeed$ -count=1
  - name: TestHandoffSeed_NoSeedFlag
    run: go test ./internal/wsapi -run ^TestHandoffSeed_NoSeedFlag$ -count=1
  - name: TestHandoffSeed_DeliveredOnce
    run: go test ./internal/runs -run ^TestHandoffSeed_DeliveredOnce$ -count=1
  - name: TestHandoffSeed_NoProviderCall
    run: go test ./internal/runs -run ^TestHandoffSeed_NoProviderCall$ -count=1
  - name: TestHandoffSeed_AllProviders
    run: go test ./internal/runs -run ^TestHandoffSeed_AllProviders$ -count=1
  - name: TestHandoffSeed_CLIAndMCPOptOut
    run: go test ./cmd/smind -run ^TestHandoffSeed_CLIAndMCPOptOut$ -count=1
mutations:
  - id: repeat-seed
    file: internal/store/handoff_seeds.go
    find: AND used_at IS NULL RETURNING seed
    replace: RETURNING seed
    expectFail: [TestHandoffSeed_DeliveredOnce]
  - id: omit-marker
    file: internal/runs/handoff_seed.go
    find: marker := omissionMarker(om)
    replace: 'marker := ""'
    expectFail: [TestHandoffSeed_WithinBudget_OmissionMarkerAlways]
  - id: no-git-callback
    file: internal/runs/handoff_seed.go
    find: 'exec.CommandContext(ctx, "git", append([]string{"-c", "core.fsmonitor=false"}, args...)...)'
    replace: 'exec.CommandContext(ctx, "git", args...)'
    expectFail: [TestHandoffSeed_NoProviderCall]
commands: []
writeScope:
  paths:
    - internal/store/
    - internal/runs/
    - internal/workspace/chat.go
    - internal/wsapi/
    - cmd/smind/
    - docs/orchestration.md
    - public-docs/cli-reference.md
    - docs/plans/active/1429-handoff-seed.contract.md
---

Size: M (4): scope 2, PRs 1, risk 1, decisions 0, verification 0.

Spec: https://github.com/spacingmind/smind/issues/1429 including the Human's
2026-12-09 comment. Daemon note; default on; reuse chat.compactBudget. No
provider-backed summarisation, cross-task handoffs, dependencies, or UI changes.
Contract registration is deferred to the Supervisor if the registrar is absent.
Validation must wait for the Supervisor's go on the final PR head.

Run named commands from the checkout root. Use an isolated HOME and SMIND_HOME,
explicit Go cache paths, and TMPDIR under that checkout's .scratch/tmp (create it
before running tests). This avoids the repository TestMain guard snapshotting
unrelated active worktrees. Mutation commands run from the validator scratch
checkout root, as required by the registrar's argv-only go-test runner.
