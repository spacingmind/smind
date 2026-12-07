---
v: 1
milestone: E6 progress and liveness from the journal
base: origin/develop
planRef: https://github.com/spacingmind/smind/issues/1275
acs:
  - id: DIGEST
    text: A run appends compact run.progress summaries to the journal, at most one per progressDigestSeconds (default 30), and each stays inside the 2 KB payload bound.
    covers:
      tests: [TestProgress_DigestRateLimited, TestProgress_DigestPayloadIsBounded]
      mutations: [digest-not-rate-limited]
  - id: CONSUMER
    text: The progress consumer derives liveness and stall from the journal; internal/stall keeps only the absence timer. A busy-wait loop is not live, real work is.
    covers:
      tests: [TestProgress_BusyWaitLoop_FlagsStalled, TestProgress_RealWork_NotFlagged, TestRunningChildWithNoProgressStalls, TestProgress_LiveStallWakesFollower]
      mutations: [real-work-counts-stalled, repeat-counts-as-progress]
  - id: STUCK-AFTER
    text: Stuck-after is resolved per seat kind (lead, peer, validator, supervisor, steward) from the profile, with a per-profile override stored on agent_profiles.
    covers:
      tests: [TestSeatKindOf_RolePackNames, TestStuckAfter_ProfileOverrideBeatsSeatDefault, TestStallSnapshotOwnFacts]
  - id: WAKE
    text: A stall episode wakes the follower once through the E3 notice queue; progress itself never wakes anyone and goes to the digest.
    covers:
      tests: [TestProgress_StallWakesFollowerOnce, TestProgress_LiveStallWakesFollower]
      mutations: [stall-wakes-twice]
  - id: FLAGS
    text: >-
      The #1210 flags keep their JSON field names (noProgress, waitingDecision,
      wakeNoDispatch) and come from the progress consumer.
    covers:
      tests: [TestProgress_FlagsEquivalentToHeuristic]
      mutations: [flag-field-renamed]
  - id: CONFIG
    text: orchestration.progressDigestSeconds is a documented config key registered in the reload registry and applied live by config.reload.
    covers:
      tests: [TestProgressDigestSecondsDefaultAndValidation]
  - id: KINDS
    text: The journal kinds are registered with their wake policy - run.progress is digest, task.stalled wakes the follower - and task.stalled keeps its bus topic.
    covers:
      tests: [TestKinds_RegistryDrift]
  - id: DIFF-REVIEW
    text: >-
      Read all 36 files (1573+/139-) line by line. Verdict needs one finding per file,
      every file in the body list (none skipped or grouped), each saying what the
      lines do and the defect or "no defect". Omitting a file or unread lines means
      blocked, not pass. diff-scope output must equal the list; docs/orchestration.md matches code.
    covers:
      commands: [diff-scope]
tests:
  - name: TestProgress_DigestRateLimited
    run: go test ./internal/runs -run '^TestProgress_DigestRateLimited$' -count=1
    timeoutSec: 300
  - name: TestProgress_DigestPayloadIsBounded
    run: go test ./internal/runs -run '^TestProgress_DigestPayloadIsBounded$' -count=1
    timeoutSec: 300
  - name: TestProgress_BusyWaitLoop_FlagsStalled
    run: go test ./internal/runs -run '^TestProgress_BusyWaitLoop_FlagsStalled$' -count=1
    timeoutSec: 300
  - name: TestProgress_RealWork_NotFlagged
    run: go test ./internal/runs -run '^TestProgress_RealWork_NotFlagged$' -count=1
    timeoutSec: 300
  - name: TestProgress_FlagsEquivalentToHeuristic
    run: go test ./internal/runs -run '^TestProgress_FlagsEquivalentToHeuristic$' -count=1
    timeoutSec: 300
  - name: TestProgress_StallWakesFollowerOnce
    run: go test ./internal/runs -run '^TestProgress_StallWakesFollowerOnce$' -count=1
    timeoutSec: 300
  - name: TestProgress_LiveStallWakesFollower
    run: go test ./internal/runs -run '^TestProgress_LiveStallWakesFollower$' -count=1
    timeoutSec: 300
  - name: TestRunningChildWithNoProgressStalls
    run: go test ./internal/stall -run '^TestRunningChildWithNoProgressStalls$' -count=1
    timeoutSec: 300
  - name: TestSeatKindOf_RolePackNames
    run: go test ./internal/profiles -run '^TestSeatKindOf_RolePackNames$' -count=1
    timeoutSec: 120
  - name: TestStuckAfter_ProfileOverrideBeatsSeatDefault
    run: go test ./internal/profiles -run '^TestStuckAfter_ProfileOverrideBeatsSeatDefault$' -count=1
    timeoutSec: 120
  - name: TestStallSnapshotOwnFacts
    run: go test ./internal/store -run '^TestStallSnapshotOwnFacts$' -count=1
    timeoutSec: 300
  - name: TestKinds_RegistryDrift
    run: go test ./internal/events -run '^TestKinds_RegistryDrift$' -count=1
    timeoutSec: 120
  - name: TestProgressDigestSecondsDefaultAndValidation
    run: go test ./internal/config -run '^TestProgressDigestSecondsDefaultAndValidation$' -count=1
    timeoutSec: 120
mutations:
  - id: digest-not-rate-limited
    file: internal/runs/progress_digest.go
    find: |
      if interval := time.Duration(reg.progressDigest.Load()); interval > 0 && now.Sub(r.lastProgressSummaryAt) < interval {
    replace: |
      if interval := time.Duration(reg.progressDigest.Load()); interval < 0 && now.Sub(r.lastProgressSummaryAt) < interval {
    expectFail: [TestProgress_DigestRateLimited]
  - id: real-work-counts-stalled
    file: internal/runs/progress_consumer.go
    change: progressWindowAdvanced never reports a new tool target, so real work stops being live and the absence timer would count it as stalled.
    find: |
      return true
    replace: |
      return false
    expectFail: [TestProgress_RealWork_NotFlagged]
  - id: flag-field-renamed
    file: internal/tasktree/tree.go
    find: |
      NoProgress bool `json:"noProgress,omitempty"`
    replace: |
      NoProgress bool `json:"busyLoop,omitempty"`
    expectFail: [TestProgress_FlagsEquivalentToHeuristic]
  - id: stall-wakes-twice
    file: internal/runs/follow.go
    find: |
      Notices: []string{store.StallNoticeID(e.TaskID, since)}, NoticeRunIDs: []string{""},
    replace: |
      Notices: nil, NoticeRunIDs: nil,
    expectFail: [TestProgress_StallWakesFollowerOnce]
  - id: repeat-counts-as-progress
    file: internal/runs/progress_consumer.go
    find: |
      if progressWindowAdvanced(st.calls, calls) && s.At.After(st.lastProgress) {
    replace: |
      if s.At.After(st.lastProgress) {
    expectFail: [TestProgress_BusyWaitLoop_FlagsStalled]
frames: []
commands:
  - id: diff-scope
    run: git diff --name-only origin/develop...HEAD
    timeoutSec: 60
writeScope:
  paths: [internal/runs/progress_digest.go, internal/runs/progress_consumer.go, internal/runs/follow.go, internal/tasktree/tree.go]
limits:
  budgetUsd: 1.5
  maxMinutes: 30
---
Size: L (7): scope 2, PRs 1, risk 1, decisions 1, verification 2.
Spec: issue #1275 (E6 of Discussion #1229, option A). No UI component change: the
task.tree JSON keeps its #1210 fields, so no frames are needed.
Schema: one additive agent_profiles column, in its own commit; lands after E5
#1302 and #1151 per the schema queue.

## Changed files (diff review: 36 files, 1573+/139-; one line-by-line finding required per file)

- cmd/smind/serve.go, cmd/smind/stall.go
- docs/orchestration.md, docs/validation/1275-e6-progress.contract.md
- internal/config/allowlist.go, internal/config/config.go, internal/config/config_test.go
- internal/events/events_test.go, internal/events/kinds.go
- internal/profiles/registry.go, internal/profiles/stuckafter.go, internal/profiles/stuckafter_test.go
- internal/runs/follow.go, internal/runs/limits.go, internal/runs/parentnotify.go
- internal/runs/progress_consumer.go, internal/runs/progress_consumer_test.go
- internal/runs/progress_digest.go, internal/runs/progress_digest_test.go
- internal/runs/progress_stall_test.go, internal/runs/queue.go, internal/runs/registry.go
- internal/runs/tree_view.go
- internal/stall/detector.go, internal/stall/detector_test.go
- internal/store/agent_profiles.go, internal/store/follows.go, internal/store/journal.go
- internal/store/migrate.go, internal/store/stall.go, internal/store/stall_test.go, internal/store/types.go
- internal/wsapi/config_reload_handler.go, internal/wsapi/handlers.go
- internal/wsapi/journal_bus.go, internal/wsapi/task_tree.go

## What to look for

- A busy-wait loop that keeps emitting summaries must not advance liveness
  (`progressWindowAdvanced`), and a repeated window must not count as progress.
- The digest rate limit is per run (`lastProgressSummaryAt`), and the closing
  summary is exempt exactly once.
- `run.progress` is WakeDigest (never wakes a follower); `task.stalled` is
  WakeNow and is claimed once per episode by `StallNoticeID`.
- internal/stall reads no run start/finish time; its only activity input is the
  progress consumer's `Liveness`.
- The migration is additive and idempotent; a NULL stuck_after_minutes keeps the
  seat-kind default (`internal/profiles/stuckafter.go`).
