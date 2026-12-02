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
      tests: [TestGrokNativeResume, TestGrokNativeUsage, TestGrokNativeRunUsageCell]
      mutations: [cache]
  - id: AC4
    text: Existing ACP dispatch remains intact and living provider docs describe limitations.
    covers:
      commands: [packages]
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
commands:
  - id: packages
    run: TMPDIR=/Volumes/SN7100/Coding/.local/tmp GOMAXPROCS=2 go test -p 1 ./internal/providers ./internal/taskrunner ./cmd/smind
    timeoutSec: 1800
writeScope:
  paths: [internal/taskrunner/grok.go]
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
