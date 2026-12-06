---
v: 1
milestone: "E4 quota stops classified, failures reach the follower (#1208)"
base: origin/develop
planRef: "#1208"
acs:
  - id: AC1
    text: "AGY's notice text 'Individual quota reached ... Resets in 75h54m55s' classifies as plan_window_exhausted with resetAt about now+75h55m: a finished antigravity run whose trailing message is that notice becomes an error run (kind and stored reset), and an ordinary antigravity answer stays done."
    covers: { tests: [TestAgyQuotaText_ClassifiedWithReset, TestAgyQuotaText_OrdinaryRunStaysDone, TestClassify_AgyQuotaText] }
  - id: AC2
    text: "A reset more than 8 days out is dropped (the kind stays, resetAt is unset), from text and from a structured signal alike; a reset inside the cap is kept."
    covers: { tests: [TestClassify_ResetBeyondHorizonDropped] }
  - id: AC3
    text: "A reset is read from 'resets in <duration>' and 'resets at <RFC 3339>' only (never a zone-less clock, never a past time), and an ACP session_info_update retry meta is a stop only when it names a provider rate limit with a positive retryAfterMs of 10 minutes or more."
    covers: { tests: [TestParseResetText, TestParseRetryMeta, TestACPRetryStop_Threshold] }
  - id: AC4
    text: "A CLI-sent (human) run in a child task that fails notifies the parent task's live chat exactly once, with the run id, the failure kind and the reset."
    covers: { tests: [TestChildFailure_NotifiesParent_WhenHumanSent] }
  - id: AC5
    text: "A root task's limit-kind failure (plan_window_exhausted) is exactly one inbox run_failed item keyed runfail:<runId>, and reading the inbox again adds no second item."
    covers: { tests: [TestRootFailure_LimitKind_ReachesInbox] }
  - id: AC6
    text: "With onRateLimit: wait, a reset beyond the 24 hour threshold does not hold a retry: the run stays error/plan_window_exhausted, no retry item is queued, and the parent is notified; a reset inside the threshold still re-queues."
    covers: { tests: [TestRateLimitWait_LongReset_FailsAndNotifies, TestRateLimitWait_ShortReset_StillRequeues] }
  - id: AC7
    text: "Diff review: scope is docs/orchestration.md, internal/runs/{failover.go,registry.go,quota_stop_test.go}, internal/runs/failure/{classify.go,resettext.go,resettext_test.go}, internal/taskrunner/{runner.go,acp_retry_stop_test.go}, internal/wsapi/run_failure_root_test.go and this contract; nothing under internal/runs/reconcile*.go or cmd/smind/wake_wiring.go changes; the antigravity change is provider-scoped (providers.IDAntigravity), the horizon cap is the only new gate on a classified reset, and the existing claude-native refusal path is unchanged."
    covers: { tests: [TestAgyQuotaText_OrdinaryRunStaysDone, TestClassify_ResetBeyondHorizonDropped] }
tests:
  - { name: TestAgyQuotaText_ClassifiedWithReset, run: "go test ./internal/runs -run '^TestAgyQuotaText_ClassifiedWithReset$' -count=1", timeoutSec: 400 }
  - { name: TestAgyQuotaText_OrdinaryRunStaysDone, run: "go test ./internal/runs -run '^TestAgyQuotaText_OrdinaryRunStaysDone$' -count=1", timeoutSec: 400 }
  - { name: TestChildFailure_NotifiesParent_WhenHumanSent, run: "go test ./internal/runs -run '^TestChildFailure_NotifiesParent_WhenHumanSent$' -count=1", timeoutSec: 400 }
  - { name: TestRateLimitWait_LongReset_FailsAndNotifies, run: "go test ./internal/runs -run '^TestRateLimitWait_LongReset_FailsAndNotifies$' -count=1", timeoutSec: 400 }
  - { name: TestRateLimitWait_ShortReset_StillRequeues, run: "go test ./internal/runs -run '^TestRateLimitWait_ShortReset_StillRequeues$' -count=1", timeoutSec: 400 }
  - { name: TestClassify_AgyQuotaText, run: "go test ./internal/runs/failure -run '^TestClassify_AgyQuotaText$' -count=1", timeoutSec: 180 }
  - { name: TestClassify_ResetBeyondHorizonDropped, run: "go test ./internal/runs/failure -run '^TestClassify_ResetBeyondHorizonDropped$' -count=1", timeoutSec: 180 }
  - { name: TestParseResetText, run: "go test ./internal/runs/failure -run '^TestParseResetText$' -count=1", timeoutSec: 180 }
  - { name: TestParseRetryMeta, run: "go test ./internal/runs/failure -run '^TestParseRetryMeta$' -count=1", timeoutSec: 180 }
  - { name: TestACPRetryStop_Threshold, run: "go test ./internal/taskrunner -run '^TestACPRetryStop_Threshold$' -count=1", timeoutSec: 400 }
  - { name: TestRootFailure_LimitKind_ReachesInbox, run: "go test ./internal/wsapi -run '^TestRootFailure_LimitKind_ReachesInbox$' -count=1", timeoutSec: 400 }
mutations:
  - id: M1
    file: internal/runs/failure/resettext.go
    change: "a 'd' duration part counts as one hour, not a day"
    find: "total += time.Duration(n) * 24 * time.Hour"
    replace: "total += time.Duration(n) * time.Hour"
    expectFail: [TestParseResetText]
  - id: M2
    file: internal/runs/failure/classify.go
    change: "no sanity cap: a reset 400h (or 30d on a signal) out is trusted"
    find: "if res.ResetAt != nil && res.ResetAt.Sub(now) > MaxResetHorizon {"
    replace: "if false && res.ResetAt != nil && res.ResetAt.Sub(now) > MaxResetHorizon {"
    expectFail: [TestClassify_ResetBeyondHorizonDropped]
  - id: M3
    file: internal/runs/registry.go
    change: "the antigravity quota notice is never turned into an error run (it stays done)"
    find: "if string(r.provider) == providers.IDAntigravity {"
    replace: "if false && string(r.provider) == providers.IDAntigravity {"
    expectFail: [TestAgyQuotaText_ClassifiedWithReset]
  - id: M4
    file: internal/runs/failover.go
    change: "onRateLimit: wait holds a retry for a reset 75h away"
    find: "if fail.ResetAt.Sub(now) > wait {"
    replace: "if false && fail.ResetAt.Sub(now) > wait {"
    expectFail: [TestRateLimitWait_LongReset_FailsAndNotifies]
  - id: M5
    file: internal/taskrunner/runner.go
    change: "any retry meta stops the turn, even a 1 minute one"
    find: "if !ok || m.RetryAfter < failure.StopRetryAfter {"
    replace: "if !ok {"
    expectFail: [TestACPRetryStop_Threshold]
  - id: M6
    file: internal/runs/failure/resettext.go
    change: "retryAfterMs without a rate-limit marker still matches"
    find: "if !w.rateLimited || w.retryMs <= 0 {"
    replace: "if w.retryMs <= 0 {"
    expectFail: [TestParseRetryMeta]
  - id: M7
    file: internal/runs/failure/classify.go
    change: "the AGY quota notice is not classified from text"
    find: "if reQuotaNotice.MatchString(s) || reGenericUL.MatchString(s) {"
    replace: "if reGenericUL.MatchString(s) {"
    expectFail: [TestClassify_AgyQuotaText]
limits:
  budgetUsd: 3
---

Local package runs on the shared worktree root can end with the testutil home guard's
"protected worktree root changed" (other agents' worktrees change during the run); the named
test still reports its own PASS/FAIL first. CI runs the same packages in a clean checkout and
is the full-suite evidence.
