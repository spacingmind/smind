---
v: 1
milestone: "learning-budget-window-1308"
base: "origin/develop"
planRef: "https://github.com/spacingmind/smind/issues/1308"
acs:
  - id: UTC-WINDOW
    text: "The learning budget window is 24h of real time whatever the stored local offset and text format: a +07-stored run 25h old is outside, a 23h-old one inside (also with fractional seconds and a UTC-stored run). The same UTC comparison covers the tail-flush idle check, run ordering and the other learning time queries (prevalence, probe budget, probe source, probe purge)."
    covers:
      tests: [TestLearningBudget_LocalTimeStartedAt_WindowIs24h, TestListTailCandidates]
      mutations: [M_WINDOW_RAW]
  - id: CACHE-WEIGHT
    text: "The token budget counts cache reads at 10% (LearningCacheReadWeightPercent) and input, output and cache-write at full weight; the rule is documented on the config key, the store function and the public configuration docs."
    covers:
      tests: [TestLearningBudget_CacheReadsWeighted]
      mutations: [M_CACHE_FULL]
  - id: SEAT-PREFERENCE
    text: "Reflection skips supervisor and steward chats by default (learning.skipSeats), refuses an explicit Reflect on them with ErrSeatSkipped, and ranks lead/peer/validator chats first by failed-run, correction and rework evidence in the tail flush."
    covers:
      tests: [TestReflect_SkipsSupervisorChatsByDefault, TestSeatSkipped, TestLessCandidate_PrefersSeatsWithRework]
      mutations: [M_SEAT_NOT_SKIPPED]
  - id: STATUS-LINE
    text: "smind learn status prints, per workspace, the remaining USD and token budget of the rolling window and the last skip reason with its time."
    covers:
      tests: [TestLearnStatus_ShowsBudgetAndLastSkip]
      mutations: [M_STATUS_REASON]
  - id: DIFF-REVIEW
    text: "Diff review: read every changed file line by line (cmd/smind/learn.go, cmd/smind/learn_test.go, docs/orchestration.md, internal/config/learning.go, internal/config/learning_test.go, internal/learning/executor/executor_test.go, internal/learning/service/job.go, internal/learning/service/reflect_test.go, internal/learning/service/seat.go, internal/learning/service/seat_test.go, internal/learning/service/service.go, internal/learning/service/trigger.go, internal/store/learning_collect.go, internal/store/learning_collect_test.go, internal/store/learning_prevalence.go, internal/store/learning_probe.go, internal/store/learning_probe_source.go, internal/store/sql_time.go, internal/wsapi/learning.go, public-docs/configuration.md); no other file changed vs the merge base; the seat skip only narrows learning, it widens no permission and deletes no data."
    covers:
      commands: [C2]
tests:
  - name: TestLearningBudget_LocalTimeStartedAt_WindowIs24h
    run: "go test ./internal/store -run '^TestLearningBudget_LocalTimeStartedAt_WindowIs24h$' -count=1"
    timeoutSec: 600
  - name: TestLearningBudget_CacheReadsWeighted
    run: "go test ./internal/store -run '^TestLearningBudget_CacheReadsWeighted$' -count=1"
    timeoutSec: 600
  - name: TestListTailCandidates
    run: "go test ./internal/store -run '^TestListTailCandidates$' -count=1"
    timeoutSec: 600
  - name: TestReflect_SkipsSupervisorChatsByDefault
    run: "go test ./internal/learning/service -run '^TestReflect_SkipsSupervisorChatsByDefault$' -count=1"
    timeoutSec: 600
  - name: TestSeatSkipped
    run: "go test ./internal/learning/service -run '^TestSeatSkipped$' -count=1"
    timeoutSec: 600
  - name: TestLessCandidate_PrefersSeatsWithRework
    run: "go test ./internal/learning/service -run '^TestLessCandidate_PrefersSeatsWithRework$' -count=1"
    timeoutSec: 600
  - name: TestLearnStatus_ShowsBudgetAndLastSkip
    run: "go test ./cmd/smind -run '^TestLearnStatus_ShowsBudgetAndLastSkip$' -count=1"
    timeoutSec: 600
mutations:
  - id: M_WINDOW_RAW
    file: internal/store/learning_collect.go
    find: 'AND `+sqlUTC("r.started_at")+` >= ?'
    replace: 'AND r.started_at >= ?'
    expectFail: [TestLearningBudget_LocalTimeStartedAt_WindowIs24h]
  - id: M_CACHE_FULL
    file: internal/store/learning_collect.go
    find: '* ? / 100'
    replace: '* ? / 1'
    expectFail: [TestLearningBudget_CacheReadsWeighted]
  - id: M_SEAT_NOT_SKIPPED
    file: internal/learning/service/seat.go
    find: 'return true'
    replace: 'return false'
    expectFail: [TestReflect_SkipsSupervisorChatsByDefault]
  - id: M_STATUS_REASON
    file: cmd/smind/learn.go
    find: 'w.LastSkip.Reason'
    replace: '"none"'
    expectFail: [TestLearnStatus_ShowsBudgetAndLastSkip]
commands:
  - id: C1
    run: "gofmt -l cmd/smind/learn.go cmd/smind/learn_test.go internal/config/learning.go internal/config/learning_test.go internal/learning/executor/executor_test.go internal/learning/service internal/store internal/wsapi/learning.go"
    timeoutSec: 120
  - id: C2
    run: "git diff --name-only origin/develop...HEAD"
    timeoutSec: 60
limits: { budgetUsd: 2, maxMinutes: 45 }
---

Validation contract for #1308 (learning never proposes: budget window off by the UTC offset,
and cache reads exhaust the token budget). Part of #1225.

The daemon stores timestamps as Go's `time.Time.String()` text, so the stored offset is the
machine's local one; every learning time comparison goes through `store.sqlUTC`, which
rebuilds the offset as `±HH:MM` for SQLite's date functions (and passes ISO-8601 through).
Cache reads weigh 10% in the token budget because they cost about a tenth of fresh input;
cache writes keep full weight.

A local run on the shared worktrees root can end with the testutil home guard's
"protected worktree root changed" when other agents' worktrees change during the run; the
named test's own PASS line is the evidence, and CI runs in an isolated checkout.
