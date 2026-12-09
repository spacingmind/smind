---
v: 1
milestone: '#1413 follow property test (size M)'
base: origin/develop
planRef: https://github.com/spacingmind/smind/issues/1413
acs:
  - id: AC1
    text: Seeded stdlib generator covers settle, supersede, cancel, archive, replay, restart and journal gaps; failures print the seed and operation prefix.
    covers: {tests: [TestFollowProperty_legal_terminal_states]}
  - id: AC2
    text: Legal follow transitions, no lost eligible notices, exactly one queue block per noticed run, and unchanged replay snapshots.
    covers: {tests: [TestFollowProperty_legal_terminal_states, TestFollowProperty_notice_at_most_once, TestFollowProperty_replay_enqueues_nothing], mutations: [claim, archive]}
  - id: AC3
    text: Removing the transaction claim fails the at-most-once property.
    covers: {tests: [TestFollowProperty_notice_at_most_once], mutations: [claim]}
  - id: AC4
    text: Default unit-tier property scenarios complete under five seconds each.
    covers: {commands: [timing]}
  - id: SCOPE
    text: Review every changed file; only internal/runs/follow_property_test.go, docs/testing.md and docs/testing-follow.contract.md may change; no production behavior or dependencies change.
    covers: {commands: [diff]}
tests:
  - name: TestFollowProperty_legal_terminal_states
    run: mkdir -p .scratch/tmp .scratch/home .scratch/smind && env GOCACHE="$HOME/Library/Caches/go-build" GOMODCACHE="$HOME/go/pkg/mod" TMPDIR="$PWD/.scratch/tmp" HOME="$PWD/.scratch/home" SMIND_HOME="$PWD/.scratch/smind" go test ./internal/runs -run '^TestFollowProperty_legal_terminal_states$' -count=1
  - name: TestFollowProperty_notice_at_most_once
    run: mkdir -p .scratch/tmp .scratch/home .scratch/smind && env GOCACHE="$HOME/Library/Caches/go-build" GOMODCACHE="$HOME/go/pkg/mod" TMPDIR="$PWD/.scratch/tmp" HOME="$PWD/.scratch/home" SMIND_HOME="$PWD/.scratch/smind" go test ./internal/runs -run '^TestFollowProperty_notice_at_most_once$' -count=1
  - name: TestFollowProperty_replay_enqueues_nothing
    run: mkdir -p .scratch/tmp .scratch/home .scratch/smind && env GOCACHE="$HOME/Library/Caches/go-build" GOMODCACHE="$HOME/go/pkg/mod" TMPDIR="$PWD/.scratch/tmp" HOME="$PWD/.scratch/home" SMIND_HOME="$PWD/.scratch/smind" go test ./internal/runs -run '^TestFollowProperty_replay_enqueues_nothing$' -count=1
mutations:
  - id: claim
    file: internal/store/child_event.go
    find: 'claimed, err := ClaimFollowNoticesTx(tx, in.FollowID, in.Notices, in.NoticeRunIDs, NoticeQueued, now)'
    replace: 'claimed, err := 1, error(nil)'
    expectFail: [TestFollowProperty_notice_at_most_once]
  - id: archive
    file: internal/store/follows.go
    find: 'FollowCancelled, now, taskID, taskID, FollowActive, FollowPending, FollowSuperseded)'
    replace: 'FollowActive, now, taskID, taskID, FollowActive, FollowPending, FollowSuperseded)'
    expectFail: [TestFollowProperty_legal_terminal_states]
commands:
  - id: timing
    run: mkdir -p .scratch/tmp .scratch/home .scratch/smind && env GOCACHE="$HOME/Library/Caches/go-build" GOMODCACHE="$HOME/go/pkg/mod" TMPDIR="$PWD/.scratch/tmp" HOME="$PWD/.scratch/home" SMIND_HOME="$PWD/.scratch/smind" go test ./internal/runs -run '^TestFollowProperty_' -count=1 -v
  - id: diff
    run: git diff origin/develop -- internal/runs/follow_property_test.go docs/testing.md docs/testing-follow.contract.md
writeScope:
  paths: [internal/runs/follow_property_test.go, docs/testing.md, docs/testing-follow.contract.md]
limits: {budgetUsd: 5, maxMinutes: 20}
---

Size M. Spec: #1413, part of #1225. This contract precedes implementation.
Validation is scheduled by the Human on the final head; the Lead does not request it.
The test uses an in-memory SQLite store and synchronous consumer processing,
without providers, subprocesses, timers or sleeps in the property harness.
Restart replaces the registry over the retained database and runs its recovery sweep;
gap recovery sweeps durable tables after omitted events, without an async dispatcher.
