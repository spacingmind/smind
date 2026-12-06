---
v: 1
milestone: "Wake-up resource meter (#1122)"
base: origin/develop
planRef: "#1122"
acs:
  - id: AC1
    text: "Every wake delivery carries exactly one meter line, outside the untrusted child output, and the original event and handoff stay intact (a batch of events gets one line, not one per event)."
    covers: { tests: [TestWakeMeter_BatchOneLine, TestWakeMeter_PreservesHandoffAndEventLimit], mutations: [M1] }
  - id: AC2
    text: "The line shows context used/limit (labelled last reported), turn input/output tokens, cached tokens and share, turn and chat cost, chat elapsed time and the tree budget remaining, with turn/chat/tree scope labels; it uses the receiving chat's facts (never the finished child's) and the existing tree cost rollup."
    covers: { tests: [TestWakeMeter_ChildEventReceiverScope, TestWakeMeter_TreeBudgetUnknownSpend], mutations: [M3] }
  - id: AC3
    text: "Missing context, cache, cost or budget reads unknown or not configured and never zero; a zero cache denominator prints no invalid percentage; unknown tree spend shows a bounded remaining amount (left ≤), never an exact one."
    covers: { tests: [TestWakeMeter_UnknownValuesAndNoBudget, TestWakeMeter_CachedShareZeroDenominator, TestWakeMeter_TreeBudgetUnknownSpend], mutations: [M2] }
  - id: AC4
    text: "Computing the meter makes no provider call, starts no run and adds no public API field or UI: it is store reads only, and a retried wake gets a fresh sample with exactly one line (the previous sample is stripped)."
    covers: { tests: [TestWakeMeter_RetryFreshSampleNoExtraLine], mutations: [M1] }
  - id: AC5
    text: "Diff review: every changed file is read line by line -- internal/runs/wakemeter.go, internal/runs/wakemeter_test.go, internal/runs/queue.go, internal/runs/failover.go, internal/runs/registry.go, internal/store/run_usage.go, docs/orchestration.md, docs/providers.md and this contract. No scope creep: no unrelated file changes, no new public API or web UI code."
    covers: { commands: [C1] }
tests:
  - { name: TestWakeMeter_ChildEventReceiverScope, run: "go test ./internal/runs -run '^TestWakeMeter_ChildEventReceiverScope$' -count=1", timeoutSec: 300 }
  - { name: TestWakeMeter_BatchOneLine, run: "go test ./internal/runs -run '^TestWakeMeter_BatchOneLine$' -count=1", timeoutSec: 300 }
  - { name: TestWakeMeter_UnknownValuesAndNoBudget, run: "go test ./internal/runs -run '^TestWakeMeter_UnknownValuesAndNoBudget$' -count=1", timeoutSec: 300 }
  - { name: TestWakeMeter_CachedShareZeroDenominator, run: "go test ./internal/runs -run '^TestWakeMeter_CachedShareZeroDenominator$' -count=1", timeoutSec: 300 }
  - { name: TestWakeMeter_TreeBudgetUnknownSpend, run: "go test ./internal/runs -run '^TestWakeMeter_TreeBudgetUnknownSpend$' -count=1", timeoutSec: 300 }
  - { name: TestWakeMeter_RetryFreshSampleNoExtraLine, run: "go test ./internal/runs -run '^TestWakeMeter_RetryFreshSampleNoExtraLine$' -count=1", timeoutSec: 300 }
  - { name: TestWakeMeter_PreservesHandoffAndEventLimit, run: "go test ./internal/runs -run '^TestWakeMeter_PreservesHandoffAndEventLimit$' -count=1", timeoutSec: 300 }
mutations:
  - { id: M1, file: internal/runs/queue.go, change: "Append the meter twice per delivered wake (a batch would then carry two lines).", find: "			prompt = appendWakeMeter(prompt, reg.wakeMeterLine(deliveryChatID))", replace: "			prompt = appendWakeMeter(appendWakeMeter(prompt, reg.wakeMeterLine(deliveryChatID)), reg.wakeMeterLine(deliveryChatID))", expectFail: [TestWakeMeter_BatchOneLine] }
  - { id: M2, file: internal/runs/wakemeter.go, change: "Render an unknown token count as 0.", find: "func fmtTokensPtr(p *int64) string {\n\tif p == nil {\n\t\treturn \"unknown\"\n\t}", replace: "func fmtTokensPtr(p *int64) string {\n\tif p == nil {\n\t\treturn \"0\"\n\t}", expectFail: [TestWakeMeter_UnknownValuesAndNoBudget] }
  - { id: M3, file: internal/store/run_usage.go, change: "Read the latest context from any chat instead of the receiving chat (the finished child's context wins).", find: "		 WHERE run_id IN (SELECT id FROM runs WHERE chat_id = ? AND purpose = 'user')\n		   AND context_used IS NOT NULL", replace: "		 WHERE run_id IN (SELECT id FROM runs WHERE purpose = 'user')\n		   AND context_used IS NOT NULL", expectFail: [TestWakeMeter_ChildEventReceiverScope] }
commands:
  - { id: C1, run: "git diff --stat origin/develop...HEAD", timeoutSec: 60 }
writeScope:
  paths:
    - internal/runs
    - internal/store
    - docs
limits:
  budgetUsd: 1.5
  maxMinutes: 45
---

#1122. No frames: no UI change. Decisions: the meter is appended at delivery
(not stored in the queued prompt), so a coalesced batch has one line and a
retry renders a fresh sample; context is the last reported value of the
receiving chat (a turn that reported none does not erase it), while turn
tokens and cost come from the latest reported turn; the cache share is cache
reads over prompt tokens (input + cache read + cache write); cost and budget
are reported values only, never estimated. Broad suites are covered by CI.
