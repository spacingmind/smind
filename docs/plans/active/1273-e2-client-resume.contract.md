---
v: 1
milestone: "E2 client resume from the journal with afterSeq (#1273)"
base: origin/develop
planRef: "#1273"
acs:
  - id: AC1
    text: "events.subscribe {topics, afterSeq} answers {journal, seq}; at or above the retention floor the daemon queues ONE resume notification naming, by id, the journal rows after afterSeq (and nothing from before it)."
    covers: { tests: [TestSubscribe_AfterSeq_ReplaysMissed] }
  - id: AC2
    text: "afterSeq below the floor or above the head gets resync{seq: head, reason: floor}; with the journal bus off the answer says journal false and nothing is sent."
    covers: { tests: [TestSubscribe_BelowFloor_Resync, TestSubscribe_NoJournal_NoResume] }
  - id: AC3
    text: "On a gap the client refetches only the query keys the changed ids touch (plus the keys of live-only topics), never everything."
    covers: { tests: [EventBridge_GapTriggersTargetedRefetch] }
  - id: AC4
    text: "A same-daemon reconnect sends afterSeq (the last applied journal seq) and does not call invalidateQueries() without a key; a daemon without the journal bus still falls back to the full invalidate."
    covers: { tests: [EventBridge_NoFullInvalidateOnResume] }
  - id: AC5
    text: "The relay passes afterSeq through and forwards resume/resync: RelayConnection resubscribes with afterSeq, RelaySocket forwards them to the UI client."
    covers: { tests: [relay-resubscribe-afterSeq, relay-socket-forwards-resume] }
  - id: AC6
    text: "Diff review: scope is internal/events (Head, ReadRange), wsapi subscribe/resume, the web bridge + reconnect hook + ws-client resync meta + query key, relay-client/relay-web forwarding, docs/architecture.md. Flag off leaves behaviour unchanged."
    covers: { tests: [TestSubscribe_NoJournal_NoResume, EventBridge_NoFullInvalidateOnResume] }
tests:
  - { name: TestSubscribe_AfterSeq_ReplaysMissed, run: "go test ./internal/wsapi -run '^TestSubscribe_AfterSeq_ReplaysMissed$' -count=1", timeoutSec: 400 }
  - { name: TestSubscribe_BelowFloor_Resync, run: "go test ./internal/wsapi -run '^TestSubscribe_BelowFloor_Resync$' -count=1", timeoutSec: 400 }
  - { name: TestSubscribe_NoJournal_NoResume, run: "go test ./internal/wsapi -run '^TestSubscribe_NoJournal_NoResume$' -count=1", timeoutSec: 400 }
  - { name: EventBridge_GapTriggersTargetedRefetch, run: "bun --cwd web/packages/ui run test src/lib/query/event-bridge.test.ts -t 'EventBridge_GapTriggersTargetedRefetch'", timeoutSec: 180 }
  - { name: EventBridge_NoFullInvalidateOnResume, run: "bun --cwd web/packages/ui run test src/hooks/use-daemon-events.query.test.tsx -t 'EventBridge_NoFullInvalidateOnResume'", timeoutSec: 180 }
  - { name: relay-resubscribe-afterSeq, run: "bun --cwd web/packages/relay-client run test src/__tests__/RelayConnection.test.ts -t 'resubscribe after a reconnect carries afterSeq'", timeoutSec: 180 }
  - { name: relay-socket-forwards-resume, run: "bun --cwd web/packages/relay-web run test src/__tests__/relay-socket.test.ts -t 'relay_socket_forwards_resume_and_resync_for_client_resume'", timeoutSec: 180 }
mutations:
  - id: M1
    file: internal/wsapi/resume.go
    change: "replay ignores afterSeq: lists every journal row"
    find: "rows, err := events.ReadRange(ctx, db, *after, head, resumeMaxRows+1)"
    replace: "rows, err := events.ReadRange(ctx, db, 0, head, resumeMaxRows+1)"
    expectFail: [TestSubscribe_AfterSeq_ReplaysMissed]
  - id: M2
    file: web/packages/ui/src/hooks/use-daemon-events.ts
    change: "full invalidate on resume"
    find: "if (afterSeq === undefined || answer?.journal !== true) void queryClient.invalidateQueries();"
    replace: "void queryClient.invalidateQueries();"
    expectFail: [EventBridge_NoFullInvalidateOnResume]
  - id: M3
    file: internal/wsapi/resume.go
    change: "no resync below the floor"
    find: "if *after < floor || *after > head {"
    replace: "if false && (*after < floor || *after > head) {"
    expectFail: [TestSubscribe_BelowFloor_Resync]
  - id: M4
    file: web/packages/ui/src/lib/query/resume.ts
    change: "a resume also re-reads the workspace tree (untargeted)"
    find: "invalidateDistinct(queryClient, [...changes.flatMap(keysOfChange), ...liveOnlyKeys()]);"
    replace: "invalidateDistinct(queryClient, [...changes.flatMap(keysOfChange), ...liveOnlyKeys(), queryKeys.workspaceTree()]);"
    expectFail: [EventBridge_GapTriggersTargetedRefetch]
limits:
  budgetUsd: 2
---

Live (sandbox daemon on its own SMIND_HOME and port, fake agent, direct connection through a cut-able TCP proxy; not part of the runnable contract):
the browser is disconnected while a run is held, the run is released while it is away, then the proxy reopens. The client resubscribes with afterSeq, the daemon answers one `resume`, and the run shows done with no reload.
Frames and network logs: /tmp/claude-501/e2/out-e2 (harness /tmp/claude-501/e2/live.mjs).
Perf, reconnect RPC count (develop at f9ada3bf4 vs this branch, 4 theme/width runs each): 62-68 vs 43-48.
