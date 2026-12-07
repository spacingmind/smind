---
v: 1
milestone: "Fleet E8 — fleet links subscribe to the peer journal (#1277, #1225)"
base: origin/develop
planRef: docs/architecture.md
acs:
  - id: AC1
    text: "The fleet link subscribes to the peer's journal with afterSeq (same contract as E2) instead of the 500 ms poll, behind a protocol version bump with a fallback for older peers."
    covers: { tests: [TestFleetWatch_OldPeer_FallsBackToPoll, TestFleetWatch_ResumeFromJournalSeq], mutations: [M1] }
  - id: AC2
    text: "A remote run's finish reaches a local follower through the E3 follow consumer, once, with provenance (host)."
    covers: { tests: [TestFleetFollow_RemoteFinish_ReachesLocalFollower] }
  - id: AC3
    text: "After a link drop the watcher resumes from its last journal seq, or does an explicit resync below the floor."
    covers: { tests: [TestFleetWatch_ResumeFromJournalSeq], mutations: [M2] }
  - id: AC4
    text: "Living docs: the fleet section of docs/architecture.md describes the journal-backed run watch, afterSeq/resync, version bump and fallback."
    covers: { commands: [C1] }
  - id: AC5
    text: "Diff review (whole diff): docs/architecture.md; internal/fleet/client/client.go; internal/fleet/client/write.go; internal/fleet/hello/hello.go; internal/fleet/hello/hello_test.go; internal/fleet/link/handshake_test.go; internal/fleet/link/manager_test.go; internal/fleet/link/service_test.go; internal/fleet/serve/types.go; internal/fleet/serve/write.go; internal/fleet/watch/fleet_e8_test.go; internal/fleet/watch/watch.go; internal/fleet/watch/watch_test.go; internal/fleet/wire/write.go; internal/wsapi/fleet_host.go; docs/plans/active/1277-e8-fleet-journal-watch.contract.md. No unrelated behavior."
    covers: { commands: [C2] }
tests:
  - { name: TestFleetWatch_OldPeer_FallsBackToPoll, run: "go test ./internal/fleet/watch -run '^TestFleetWatch_OldPeer_FallsBackToPoll$' -count=1", timeoutSec: 120 }
  - { name: TestFleetWatch_ResumeFromJournalSeq, run: "go test ./internal/fleet/watch -run '^TestFleetWatch_ResumeFromJournalSeq$' -count=1", timeoutSec: 120 }
  - { name: TestFleetFollow_RemoteFinish_ReachesLocalFollower, run: "go test ./internal/fleet/watch -run '^TestFleetFollow_RemoteFinish_ReachesLocalFollower$' -count=1", timeoutSec: 120 }
commands:
  - { name: C1, run: "grep -n \"Run watch (E8, #1277)\" docs/architecture.md", timeoutSec: 30 }
  - { name: C2, run: "git diff --name-only origin/develop...HEAD", timeoutSec: 30 }
mutations:
  - id: M1
    file: internal/fleet/watch/watch.go
    find: "} else if client.IsMethodNotFound(err) {"
    replace: "} else if false && client.IsMethodNotFound(err) {"
    expectFail: [TestFleetWatch_OldPeer_FallsBackToPoll]
  - id: M2
    file: internal/fleet/watch/watch.go
    find: "cursor = jres.JournalSeq"
    replace: "cursor = cursor // mutated: do not advance"
    expectFail: [TestFleetWatch_ResumeFromJournalSeq]
writeScope:
  paths:
    - docs/architecture.md
    - internal/fleet
    - internal/wsapi/fleet_host.go
    - docs/plans/active
limits:
  budgetUsd: 2
  maxMinutes: 120
---

#1277 Fleet E8 — journal-backed run watch. No live two-daemon validation in the validator contract (sandbox pair evidence is in the PR body). The validator runs the named tests and the two mutations.
