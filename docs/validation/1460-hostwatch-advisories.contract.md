---
v: 1
milestone: "hostwatch advisories over the notice path, phase 2 (#1460)"
base: origin/develop
planRef: "#1460"
acs:
  - id: AC1
    text: "Threshold evaluation consumes live samples from #1458's Source: a Sample maps onto the evaluator's Reading (load1 + logical CPU, worst free space and disk tps over volumes/disks) and a field the platform could not measure stays unknown, so it never trips a threshold."
    covers: { tests: [TestHostAdvisory_ConsumesSampledPressure, TestHostAdvisory_SampleReadingMapsWorstValue], mutations: [M2] }
  - id: AC2
    text: "Rate limited per chat: one advisory per chat in 5 minutes; a severity increase (warn -> red) bypasses the limit."
    covers: { tests: [TestHostAdvisory_RateLimitedPerChat], mutations: [M1] }
  - id: AC3
    text: "Advisory only: crossing a threshold injects a host_pressure inbox item for each live chat of a running task and changes no run state (never blocks a tool call, never kills a run, never starts one). The supervisor AUTO-HOLD policy is documented in docs/orchestration.md, not enforced in code."
    covers: { tests: [TestHostAdvisory_NeverBlocksOrStarts], mutations: [M3], commands: [C5] }
  - id: AC4
    text: "The daemon's advisory loop consumes the orchestration.hostWatch thresholds and sampling cadence from config."
    covers: { tests: [TestHostAdvisory_WiringUsesConfigThresholds], mutations: [M4] }
tests:
  - { name: TestHostAdvisory_RateLimitedPerChat, run: "go test ./internal/hostwatch -run '^TestHostAdvisory_RateLimitedPerChat$' -count=1", timeoutSec: 120 }
  - { name: TestHostAdvisory_ConsumesSampledPressure, run: "go test ./internal/hostwatch -run '^TestHostAdvisory_ConsumesSampledPressure$' -count=1", timeoutSec: 120 }
  - { name: TestHostAdvisory_SampleReadingMapsWorstValue, run: "go test ./internal/hostwatch -run '^TestHostAdvisory_SampleReadingMapsWorstValue$' -count=1", timeoutSec: 120 }
  - { name: TestHostAdvisory_NeverBlocksOrStarts, run: "go test ./internal/wsapi -run '^TestHostAdvisory_NeverBlocksOrStarts$' -count=1", timeoutSec: 600 }
  - { name: TestHostAdvisory_WiringUsesConfigThresholds, run: "go test ./cmd/smind -run '^TestHostAdvisory_WiringUsesConfigThresholds$' -count=1", timeoutSec: 900 }
mutations:
  - id: M1
    file: internal/hostwatch/advisory.go
    change: "Drop the severity-increase bypass from the per-chat rate limit so a red advisory is suppressed inside the 5 minute window."
    find: "\t\tif prev, ok := a.last[c.ChatID]; ok && now.Sub(prev.At) < AdvisoryRepeat && level <= prev.Level {"
    replace: "\t\tif prev, ok := a.last[c.ChatID]; ok && now.Sub(prev.At) < AdvisoryRepeat {"
    expectFail: [TestHostAdvisory_RateLimitedPerChat]
  - id: M2
    file: internal/hostwatch/advisory_sample.go
    change: "Stop marking the load as known when the sample carries load1, so sampled load pressure is silently dropped."
    find: "\tif s.Load1 != nil {\n\t\tr.Load1 = *s.Load1\n\t\tr.LoadKnown = true\n\t}"
    replace: "\tif s.Load1 != nil {\n\t\tr.Load1 = *s.Load1\n\t}"
    expectFail: [TestHostAdvisory_ConsumesSampledPressure, TestHostAdvisory_SampleReadingMapsWorstValue]
  - id: M3
    file: internal/inbox/inbox.go
    change: "Never raise the host_pressure item's attention to high, even for a red advisory."
    find: "\t\t\tattention := \"normal\"\n\t\t\tif h.Level == \"red\" {\n\t\t\t\tattention = \"high\"\n\t\t\t}"
    replace: "\t\t\tattention := \"normal\""
    expectFail: [TestHostAdvisory_NeverBlocksOrStarts]
  - id: M4
    file: cmd/smind/hostwatch_wire.go
    change: "Ignore the configured load multiplier and hardcode the 2x default, so orchestration.hostWatch.load1Multiplier has no effect."
    find: "\t\tLoad1Multiplier:  hw.Load1Multiplier,"
    replace: "\t\tLoad1Multiplier:  2,"
    expectFail: [TestHostAdvisory_WiringUsesConfigThresholds]
commands:
  - { id: C1, run: "go build ./cmd/smind ./internal/hostwatch ./internal/wsapi", timeoutSec: 300 }
  - { id: C2, run: "go vet ./internal/hostwatch ./internal/wsapi ./cmd/smind", timeoutSec: 300 }
  - { id: C5, run: "grep -q 'AUTO-HOLD' docs/orchestration.md", timeoutSec: 30 }
writeScope:
  paths:
    - internal/hostwatch
    - internal/wsapi
    - internal/runs
    - internal/inbox
    - internal/crash
    - cmd/smind
    - docs
limits:
  budgetUsd: 1.5
  maxMinutes: 30
---

#1460 phase 2 (Part of #1451). Supersedes #1464 (phase 1). No frames: no UI change.

Recorded context:
- #1458 (#1465) merged the sampler, `Source` contract and `orchestration.hostWatch` config into develop; phase 2 maps its live `Sample` onto the advisory evaluator and wires the daemon loop.
- The phase-1 home of the notice-path wiring in `internal/wsapi` (+ `internal/inbox`) was accepted as the notice path's natural home; it deviates from the issue's declared `internal/runs` scope and is carried in the successor PR body.
- Supervisor AUTO-HOLD (hold new leads while red, resume after 2 consecutive green samples) is a documented supervisor policy, not daemon enforcement (Human decision recorded on #1451).

Note on the wsapi command: that package's `TestMain` home guard compares the real shared worktrees root before/after the run. If another session writes there concurrently, the package can exit non-zero on teardown drift even though the named test passed; the test's own PASS line is the evidence.

Broad suites are covered by CI.
