---
v: 1
milestone: Grok native headless provider
base: origin/develop
planRef: '#1095'
acs:
  - id: AC1
    text: grok-native drives headless NDJSON, resumes per chat, and passes model and effort without ACP.
    covers:
      tests: [TestGrokNativeResume, TestGrokNativeFailures]
      mutations: [resume]
  - id: AC2
    text: Native permission modes pass through and auto-accept uses always-approve without silently elevating default.
    covers:
      tests: [TestGrokNativePermissions]
      mutations: [approve]
  - id: AC3
    text: Reported input, cached input and output reach task runs; absent usage stays unknown.
    covers:
      tests: [TestGrokNativeResume, TestGrokNativeUsage, TestGrokNativeRunUsageCell, TestGrokNativeTaskRuns]
      mutations: [cache, cli-cache]
  - id: AC4
    text: Existing ACP dispatch remains intact and living provider docs describe limitations.
    covers:
      tests: [TestGrokNativeKeepsACP]
      commands: [packages, catalog-rpcs]
tests:
  - name: TestGrokNativeResume
    run: TMPDIR=/Volumes/SN7100/Coding/.local/tmp GOMAXPROCS=2 go test -p 1 ./internal/taskrunner -run '^TestGrokNativeResume$' -count=1
  - name: TestGrokNativeFailures
    run: TMPDIR=/Volumes/SN7100/Coding/.local/tmp GOMAXPROCS=2 go test -p 1 ./internal/taskrunner -run '^TestGrokNativeFailures$' -count=1
  - name: TestGrokNativePermissions
    run: TMPDIR=/Volumes/SN7100/Coding/.local/tmp GOMAXPROCS=2 go test -p 1 ./internal/taskrunner -run '^TestGrokNativePermissions$' -count=1
  - name: TestGrokNativeUsage
    run: TMPDIR=/Volumes/SN7100/Coding/.local/tmp GOMAXPROCS=2 go test -p 1 ./internal/taskrunner -run '^TestGrokNativeUsage$' -count=1
  - name: TestGrokNativeRunUsageCell
    run: TMPDIR=/Volumes/SN7100/Coding/.local/tmp GOMAXPROCS=2 go test -p 1 ./cmd/smind -run '^TestGrokNativeRunUsageCell$' -count=1
  - name: TestGrokNativeTaskRuns
    run: TMPDIR=/Volumes/SN7100/Coding/.local/tmp GOMAXPROCS=2 go test -p 1 ./cmd/smind -run '^TestGrokNativeTaskRuns$' -count=1
  - name: TestGrokNativeKeepsACP
    run: TMPDIR=/Volumes/SN7100/Coding/.local/tmp GOMAXPROCS=2 go test -p 1 ./internal/taskrunner -run '^TestGrokNativeKeepsACP$' -count=1
mutations:
  - id: resume
    file: internal/taskrunner/grok.go
    change: Remove the append of --resume and the stored session ID.
    expectFail: [TestGrokNativeResume]
  - id: approve
    file: internal/taskrunner/grok.go
    change: Remove the append of --always-approve for AutoAccept.
    expectFail: [TestGrokNativePermissions]
  - id: cache
    file: internal/taskrunner/grok.go
    change: Set normalized Usage.CachedInput to nil instead of the reported cacheReadTokens.
    expectFail: [TestGrokNativeResume]
  - id: cli-cache
    file: cmd/smind/run_columns.go
    change: Replace the if u.CachedInputTokens != nil branch condition in runUsageCell with false so cached input is omitted from display.
    expectFail: [TestGrokNativeRunUsageCell, TestGrokNativeTaskRuns]
commands:
  - id: packages
    run: TMPDIR=/Volumes/SN7100/Coding/.local/tmp GOMAXPROCS=2 go test -p 1 ./internal/crash ./internal/providers ./internal/taskrunner ./cmd/smind -skip '^Test(OpenCodeChatOnly_Real_ToolStillAsksSmind|OpenCodeReal_PermissionRequestedAndAllowed)$'
    timeoutSec: 1800
  - id: catalog-rpcs
    run: TMPDIR=/Volumes/SN7100/Coding/.local/tmp GOMAXPROCS=2 go test -p 1 ./internal/wsapi -run '^Test(ProviderInstanceRPCs_RefuseAgentCallers|ProviderReload_AddsAndRemovesInstanceLive|ProviderList_ImagesField|Server_ProviderList_RoundTrip)$' -count=1
    timeoutSec: 300
writeScope:
  paths: [internal/taskrunner/grok.go, cmd/smind/run_columns.go]
limits:
  maxMinutes: 45
  budgetUsd: 3
---
Size: M (5): scope 1, PRs 1, risk 1, decisions 0, verify 2.

Spec: issue #1095. Fake binary only; never invoke live Grok or touch the relay or profiles.
Stream shapes: system/init with session_id and model; assistant message.content text blocks;
thinking/delta text; tool_call started/completed; terminal result with is_error and optional
usage (inputTokens uncached, cacheReadTokens, cacheWriteTokens, outputTokens, reasoningTokens).
Usage is per invocation, including resume; missing fields remain nil. Resume handle uses the
existing SessionHandle keyed by chat. Native permission values pass through; AutoAccept adds
--always-approve. The stream is read only, so native CLI policy handles approval and smind
cannot answer a headless permission prompt or switch a running mode. No MCP integration in scope.
Live compatibility check is reserved for the Human after 2026-12-04; PR uses Refs #1095.

Two OpenCode permission tests fail unchanged at develop b3d681b12 with the installed
OpenCode binary: TestOpenCodeChatOnly_Real_ToolStillAsksSmind and
TestOpenCodeReal_PermissionRequestedAndAllowed. The package command excludes exactly
these baseline failures, not new tests. Baseline log lives under
~/.smind/dogfood/grok-native/baseline-opencode.log. Full task test/lint are also attempted
and reported honestly; unrelated baseline failures are not within #1095's scope.
