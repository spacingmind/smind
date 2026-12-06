---
v: 1
milestone: "E1 live bus fed from the journal (#1272)"
base: origin/develop
planRef: "#1272"
acs:
  - id: AC1
    text: "With events.busFromJournal on, journaled topics reach connections through a dispatcher consumer and carry the journal seq (increasing across topics), not a per-connection counter."
    covers: { tests: [TestBus_SeqMonotonicAcrossTopics] }
  - id: AC2
    text: "Topic order and payload bytes are identical on the notifier path and the journal path for run start, queue change, task done (permission pending direct on both)."
    covers: { tests: [TestBus_EquivalentToNotifierPath] }
  - id: AC3
    text: "A slow connection gets resync{seq} (the last journal seq written) instead of event.dropped; the web client treats resync like event.dropped."
    covers: { tests: [TestBus_OverflowSendsResyncWithSeq, ws-client-resync-as-dropped] }
  - id: AC4
    text: "No double delivery when the flag flips at runtime (including a row committed but undispatched at flip-off)."
    covers: { tests: [TestBus_FlagFlip_NoDoubleDelivery] }
  - id: AC5
    text: "Topics with no journal row keep publishing directly with seq 0 while the flag is on."
    covers: { tests: [TestBus_UnjournaledTopic_SeqZero] }
  - id: AC6
    text: "events.busFromJournal is off by default and a live key in the reload registry; AfterCommit runs only for committed batches."
    covers: { tests: [TestEventsBusFromJournal_OffByDefaultAndLive, TestConfigRegistry_EveryFieldHasReloadKind, TestDispatcher_AfterCommitSeesOnlyCommittedBatches] }
  - id: AC7
    text: "Diff review: scope is internal/events, wsapi bus, config flag, workspace learningMode default, serve.go wiring, web resync mapping, docs; flag off leaves the notifier path unchanged."
    covers: { tests: [TestBus_EquivalentToNotifierPath] }
tests:
  - { name: TestBus_EquivalentToNotifierPath, run: "go test ./internal/wsapi -run '^TestBus_EquivalentToNotifierPath$' -count=1", timeoutSec: 300 }
  - { name: TestBus_SeqMonotonicAcrossTopics, run: "go test ./internal/wsapi -run '^TestBus_SeqMonotonicAcrossTopics$' -count=1", timeoutSec: 300 }
  - { name: TestBus_OverflowSendsResyncWithSeq, run: "go test ./internal/wsapi -run '^TestBus_OverflowSendsResyncWithSeq$' -count=1", timeoutSec: 300 }
  - { name: TestBus_FlagFlip_NoDoubleDelivery, run: "go test ./internal/wsapi -run '^TestBus_FlagFlip_NoDoubleDelivery$' -count=1", timeoutSec: 300 }
  - { name: TestBus_UnjournaledTopic_SeqZero, run: "go test ./internal/wsapi -run '^TestBus_UnjournaledTopic_SeqZero$' -count=1", timeoutSec: 300 }
  - { name: TestEventsBusFromJournal_OffByDefaultAndLive, run: "go test ./internal/config -run '^TestEventsBusFromJournal_OffByDefaultAndLive$' -count=1", timeoutSec: 180 }
  - { name: TestConfigRegistry_EveryFieldHasReloadKind, run: "go test ./internal/config -run '^TestConfigRegistry_EveryFieldHasReloadKind$' -count=1", timeoutSec: 180 }
  - { name: TestDispatcher_AfterCommitSeesOnlyCommittedBatches, run: "go test ./internal/events -run '^TestDispatcher_AfterCommitSeesOnlyCommittedBatches$' -count=1", timeoutSec: 180 }
  - { name: ws-client-resync-as-dropped, run: "bun run --cwd web/packages/ui test src/lib/ws-client.test.ts -t 'handles resync like event.dropped'", timeoutSec: 180 }
mutations:
  - id: M1
    file: internal/wsapi/events.go
    change: "stamp a per-connection counter instead of the journal seq"
    find: "c.writeEventNotification(eventNotification{Topic: e.Topic, Seq: e.Seq, Payload: e.Payload})"
    replace: "c.writeEventNotification(eventNotification{Topic: e.Topic, Seq: func() int64 { seq++; return seq }(), Payload: e.Payload})"
    expectFail: [TestBus_SeqMonotonicAcrossTopics]
  - id: M2
    file: internal/wsapi/events.go
    change: "overflow sends event.dropped instead of resync"
    find: "if resync {"
    replace: "if resync && false {"
    expectFail: [TestBus_OverflowSendsResyncWithSeq]
  - id: M3
    file: internal/wsapi/events.go
    change: "notifier no longer skips journaled topics: delivery from both paths"
    find: "\tif b.journal.Load() && journaledTopics[e.Topic] {"
    replace: "\tif false && journaledTopics[e.Topic] {"
    expectFail: [TestBus_FlagFlip_NoDoubleDelivery, TestBus_EquivalentToNotifierPath]
  - id: M4
    file: internal/wsapi/events.go
    change: "an unjournaled (seq 0) event gets the per-connection counter"
    find: "\t\tif e.journalMode {"
    replace: "\t\tif e.journalMode && e.Seq > 0 {"
    expectFail: [TestBus_UnjournaledTopic_SeqZero]
  - id: M5
    file: internal/wsapi/journal_bus.go
    change: "task.status payload ignores the journal row"
    find: 'Status: rowString(row, "status")}, true'
    replace: 'Status: "x"}, true'
    expectFail: [TestBus_EquivalentToNotifierPath, TestBus_FlagFlip_NoDoubleDelivery]
limits:
  budgetUsd: 1.5
---

Perf (sandbox daemon, flag on, 100 events/s, 999 chat.updated events, journal created_at to client receive):
p50 0.21 ms, p95 0.35 ms, p99 0.91 ms, max 9.57 ms (/tmp/claude-501/e1/perf-summary.txt).

Live light/dark frames (permission and queue update without reload) are in /tmp/claude-501/e1/frames; they come from the author's sandbox daemon and are not part of the runnable contract.
