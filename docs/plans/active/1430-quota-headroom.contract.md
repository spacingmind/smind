---
v: 1
milestone: "Per-seat quota headroom and task_new profile auto (#1430)"
base: origin/develop
planRef: "#1430"
acs:
  - id: AC1
    text: "A Supervisor wake-up carries one cached-only headroom block for its child profiles (and task_new/task_send results include it for Supervisor callers), built with zero usage-endpoint calls; non-Supervisor seats do not receive the block by default."
    covers: { tests: [TestHeadroom_WakeUp_NoUsageCalls, TestHeadroom_DispatchResults] }
  - id: AC2
    text: "A cached plan-window value older than the 15-minute staleness threshold reads \"stale, \". A missing value reads \"unknown\", never 0%."
    covers: { tests: [TestHeadroom_StaleAndUnknownLabels], mutations: [M1] }
  - id: AC3
    text: "task_new with profile: auto and a seat class (lead, peer, validator) picks the eligible child profile with the most headroom within preference order, skips profiles in cooldown, with an exhausted window, or at their per-profile live limit, and writes the chosen profile and reason to task_audit."
    covers: { tests: [TestAutoPick_SkipsCooldownExhaustedAtLimit, TestAutoPick_AuditRecordsReason], mutations: [M2] }
  - id: AC4
    text: "Auto pick with no eligible profile refuses before creating a task and names each candidate profile's skip reason."
    covers: { tests: [TestAutoPick_NoEligible_NamesReasons], mutations: [M2] }
  - id: AC5
    text: "A model with no plan quota shows \"rate-limit only\" and is ranked by the preference order alone."
    covers: { tests: [TestHeadroom_FreeModelRateLimitOnly], mutations: [M3] }
  - id: AC6
    text: "The headroom block stays within a fixed size (one short line per profile, capped count) and docs/orchestration.md is updated in the same PR with no scope creep."
    covers: { tests: [TestHeadroom_BlockCappedSize], commands: [C1] }
tests:
  - { name: TestHeadroom_WakeUp_NoUsageCalls, run: "go test ./internal/runs -run '^TestHeadroom_WakeUp_NoUsageCalls$' -count=1", timeoutSec: 300 }
  - { name: TestHeadroom_StaleAndUnknownLabels, run: "go test ./internal/runs -run '^TestHeadroom_StaleAndUnknownLabels$' -count=1", timeoutSec: 300 }
  - { name: TestHeadroom_FreeModelRateLimitOnly, run: "go test ./internal/runs -run '^TestHeadroom_FreeModelRateLimitOnly$' -count=1", timeoutSec: 300 }
  - { name: TestHeadroom_BlockCappedSize, run: "go test ./internal/runs -run '^TestHeadroom_BlockCappedSize$' -count=1", timeoutSec: 300 }
  - { name: TestAutoPick_SkipsCooldownExhaustedAtLimit, run: "go test ./internal/runs -run '^TestAutoPick_SkipsCooldownExhaustedAtLimit$' -count=1", timeoutSec: 300 }
  - { name: TestAutoPick_NoEligible_NamesReasons, run: "go test ./internal/runs -run '^TestAutoPick_NoEligible_NamesReasons$' -count=1", timeoutSec: 300 }
  - { name: TestAutoPick_AuditRecordsReason, run: "go test ./internal/wsapi -run '^TestAutoPick_AuditRecordsReason$' -count=1", timeoutSec: 300 }
  - { name: TestHeadroom_DispatchResults, run: "go test ./internal/wsapi -run '^TestHeadroom_DispatchResults$' -count=1", timeoutSec: 300 }
mutations:
  - id: M1
    file: internal/runs/headroom.go
    change: "Render missing plan-window usage as 0% used instead of unknown."
    find: "func formatHeadroomUsage(e HeadroomEntry, now time.Time) string {\n\tif e.RateLimitOnly {\n\t\treturn \"rate-limit only\"\n\t}\n\tif e.UsedPct == nil {\n\t\treturn \"unknown\"\n\t}"
    replace: "func formatHeadroomUsage(e HeadroomEntry, now time.Time) string {\n\tif e.RateLimitOnly {\n\t\treturn \"rate-limit only\"\n\t}\n\tif e.UsedPct == nil {\n\t\treturn \"0% used\"\n\t}"
    expectFail: [TestHeadroom_StaleAndUnknownLabels]
  - id: M2
    file: internal/runs/headroom.go
    change: "Do not skip profiles in active cooldown during auto pick."
    find: "\t\tif e.CooldownUntil != nil && e.CooldownUntil.After(now) {\n\t\t\trejected = append(rejected, AutoPickRejected{\n\t\t\t\tProfileID:   p.ID,\n\t\t\t\tProfileName: p.Name,\n\t\t\t\tReason:      fmt.Sprintf(\"in cooldown until %s\", e.CooldownUntil.In(now.Location()).Format(\"15:04\")),\n\t\t\t})\n\t\t\tcontinue\n\t\t}"
    replace: "\t\tif false && e.CooldownUntil != nil && e.CooldownUntil.After(now) {\n\t\t\trejected = append(rejected, AutoPickRejected{\n\t\t\t\tProfileID:   p.ID,\n\t\t\t\tProfileName: p.Name,\n\t\t\t\tReason:      fmt.Sprintf(\"in cooldown until %s\", e.CooldownUntil.In(now.Location()).Format(\"15:04\")),\n\t\t\t})\n\t\t\tcontinue\n\t\t}"
    expectFail: [TestAutoPick_SkipsCooldownExhaustedAtLimit, TestAutoPick_NoEligible_NamesReasons]
  - id: M3
    file: internal/runs/headroom.go
    change: "Render rate-limit-only models as unknown instead of rate-limit only."
    find: "\tif e.RateLimitOnly {\n\t\treturn \"rate-limit only\"\n\t}"
    replace: "\tif e.RateLimitOnly {\n\t\treturn \"unknown\"\n\t}"
    expectFail: [TestHeadroom_FreeModelRateLimitOnly]
commands:
  - { id: C1, run: "git diff --stat origin/develop...HEAD", timeoutSec: 60 }
writeScope:
  paths:
    - internal/runs
    - internal/store
    - internal/config
    - internal/wsapi
    - cmd/smind
    - docs
limits:
  budgetUsd: 1.5
  maxMinutes: 45
---

#1430. No frames: no UI change. Recorded Human decisions (2026-12-09):
- Headroom block enabled for the Supervisor seat only by default (opt-in scope "all" via config).
- Auto-pick ranking: most headroom first within preference order; models with no plan quota show "rate-limit only" and rank by preference order alone.
- Staleness threshold: 15 minutes (labels cached values older than 15m with "stale, "; missing values read "unknown", never 0%).
- Shared dispatch helper in internal/wsapi/dispatch.go factored cleanly so #1423 seat preflight can slot in without duplication.
Broad suites are covered by CI.
