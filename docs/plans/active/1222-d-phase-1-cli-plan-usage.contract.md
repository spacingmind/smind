---
v: 1
milestone: "Plan usage from provider CLIs without reading secrets (#1222 item D phase 1)"
base: origin/develop
planRef: "#1222"
acs:
  - id: AC1
    text: "Claude non-rejected rate_limit_event keeps window and reset."
    covers: { tests: [TestClaudeEvents_RateLimitNonRejectedYieldsSignal] }
  - id: AC2
    text: "Codex limits are read through the app-server rate-limit methods."
    covers: { commands: [C1] }
  - id: AC3
    text: "agy usage probe parses windows."
    covers: { commands: [C2] }
  - id: AC4
    text: "Usage view with CLI instances shows no empty state."
    covers: { commands: [C3] }
tests:
  - { name: TestClaudeEvents_RateLimitNonRejectedYieldsSignal, run: "go test ./internal/taskrunner -run '^TestClaudeEvents_RateLimitNonRejectedYieldsSignal$' -count=1", timeoutSec: 120 }
commands:
  - { id: C1, run: "go build ./internal/codex/...", timeoutSec: 120 }
  - { id: C2, run: "go build ./internal/quota/...", timeoutSec: 120 }
  - { id: C3, run: "cd web/packages/ui && bun run typecheck", timeoutSec: 180 }
---

# Contract notes

Phase 1 only; no secrets read.