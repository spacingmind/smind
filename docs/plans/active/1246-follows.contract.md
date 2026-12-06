---
v: 1
milestone: "#1246 event-driven E3 follows"
base: origin/develop
planRef: docs/orchestration.md
acs:
  - id: AC1
    text: "Parent-sent child run: the notice text equals today's child-event block and carries the dispatch run id; the run has no reply chat."
    covers: { tests: [TestFollow_ParentDispatch_EquivalentToChildEvent], frames: [] }
  - id: AC2
    text: "A human-sent child run (G5) and a peer run (#1209) notify the parent."
    covers: { tests: [TestFollow_Parent_HumanSentChildRun_Notifies, TestPeer_Handoff_ReachesLead], frames: [] }
  - id: AC3
    text: "A #1203 grant send notifies the supervisor on finish (G6), through a settled grant follow."
    covers: { tests: [TestFollow_GrantSend_NotifiesSupervisorOnFinish], frames: [] }
  - id: AC4
    text: "A replayed journal and the startup sweep enqueue no second notice."
    covers: { tests: [TestFollow_NoticeIdempotentAcrossRestart], frames: [] }
  - id: AC5
    text: "A newer send supersedes the older dispatch; its notice is stale and enqueues nothing."
    covers: { tests: [TestFollow_SupersededDispatch_StaleNotice], frames: [] }
  - id: AC6
    text: "A follow is pending and silent while the target has busy work, settles after, and goes loud after the pending limit."
    covers: { tests: [TestFollow_PendingWork_SilentUntilSettled, TestFollow_PendingLimit_NoticeGoesAnyway], frames: [] }
  - id: AC7
    text: "Standing follow created with the child, cancelled on archive, backfilled by the migration; onSend=false adds no per-send follow."
    covers: { tests: [TestFollow_StandingCreatedWithChild_CancelledOnArchive, TestFollow_BackfillMigration_StandingFollowAndCutoff, TestFollow_OnSendOff_NoPerSendFollow], frames: [] }
  - id: AC8
    text: "A root task's blocked handoff with no follower reaches the inbox."
    covers: { tests: [TestFollow_RootTaskBlocked_ReachesInboxSource, TestInboxList_RootTaskBlockedHandoff], frames: [] }
  - id: AC9
    text: "Live scenario (grant to a root lead, the supervisor sends, the lead finishes): exactly one notice lands, and replaying the journal adds none."
    covers: { tests: [TestFollow_RootLead_GrantSend_ExactlyOneNotice, TestFollow_RootLead_GrantSend_ReplayNoSecondNotice], frames: [] }
tests:
  - { name: TestFollow_RootLead_GrantSend_ExactlyOneNotice, run: "go test ./internal/runs -run '^TestFollow_RootLead_GrantSend_ExactlyOneNotice$' -count=1", timeoutSec: 600 }
  - { name: TestFollow_RootLead_GrantSend_ReplayNoSecondNotice, run: "go test ./internal/runs -run '^TestFollow_RootLead_GrantSend_ReplayNoSecondNotice$' -count=1", timeoutSec: 600 }
  - { name: TestFollow_ParentDispatch_EquivalentToChildEvent, run: "go test ./internal/runs -run '^TestFollow_ParentDispatch_EquivalentToChildEvent$' -count=1", timeoutSec: 600 }
  - { name: TestFollow_Parent_HumanSentChildRun_Notifies, run: "go test ./internal/runs -run '^TestFollow_Parent_HumanSentChildRun_Notifies$' -count=1", timeoutSec: 600 }
  - { name: TestPeer_Handoff_ReachesLead, run: "go test ./internal/runs -run '^TestPeer_Handoff_ReachesLead$' -count=1", timeoutSec: 600 }
  - { name: TestFollow_GrantSend_NotifiesSupervisorOnFinish, run: "go test ./internal/runs -run '^TestFollow_GrantSend_NotifiesSupervisorOnFinish$' -count=1", timeoutSec: 600 }
  - { name: TestFollow_NoticeIdempotentAcrossRestart, run: "go test ./internal/runs -run '^TestFollow_NoticeIdempotentAcrossRestart$' -count=1", timeoutSec: 600 }
  - { name: TestFollow_SupersededDispatch_StaleNotice, run: "go test ./internal/runs -run '^TestFollow_SupersededDispatch_StaleNotice$' -count=1", timeoutSec: 600 }
  - { name: TestFollow_PendingWork_SilentUntilSettled, run: "go test ./internal/runs -run '^TestFollow_PendingWork_SilentUntilSettled$' -count=1", timeoutSec: 600 }
  - { name: TestFollow_PendingLimit_NoticeGoesAnyway, run: "go test ./internal/runs -run '^TestFollow_PendingLimit_NoticeGoesAnyway$' -count=1", timeoutSec: 600 }
  - { name: TestFollow_OnSendOff_NoPerSendFollow, run: "go test ./internal/runs -run '^TestFollow_OnSendOff_NoPerSendFollow$' -count=1", timeoutSec: 600 }
  - { name: TestFollow_StandingCreatedWithChild_CancelledOnArchive, run: "go test ./internal/store -run '^TestFollow_StandingCreatedWithChild_CancelledOnArchive$' -count=1", timeoutSec: 600 }
  - { name: TestFollow_BackfillMigration_StandingFollowAndCutoff, run: "go test ./internal/store -run '^TestFollow_BackfillMigration_StandingFollowAndCutoff$' -count=1", timeoutSec: 600 }
  - { name: TestFollow_RootTaskBlocked_ReachesInboxSource, run: "go test ./internal/store -run '^TestFollow_RootTaskBlocked_ReachesInboxSource$' -count=1", timeoutSec: 600 }
  - { name: TestInboxList_RootTaskBlockedHandoff, run: "go test ./internal/inbox -run '^TestInboxList_RootTaskBlockedHandoff$' -count=1", timeoutSec: 600 }
mutations:
  - { id: M1, file: internal/runs/follow.go, change: "delete the `if f.State == store.FollowSuperseded { ... continue }` stale branch in evaluateTarget", expectFail: [TestFollow_SupersededDispatch_StaleNotice] }
  - { id: M2, file: internal/runs/follow.go, change: "delete the `if busy { ... }` pending block in evaluateTarget so a busy subtree notices at once", expectFail: [TestFollow_PendingWork_SilentUntilSettled] }
  - { id: M3, file: internal/runs/queue.go, change: "in replyChatFor, return 0 always", expectFail: [TestFollow_GrantSend_NotifiesSupervisorOnFinish] }
  - { id: M4, file: internal/store/follows.go, change: "make the notice id unique per call (append time.Now().UnixNano()) so a replay is not recognised", expectFail: [TestFollow_NoticeIdempotentAcrossRestart] }
  - { id: M5, file: internal/store/follows.go, change: "ListRootHandoffSignals: t.parent_task_id IS NULL becomes IS NOT NULL", expectFail: [TestFollow_RootTaskBlocked_ReachesInboxSource] }
frames: []
commands:
  - { id: C1, run: "perl -0pi -e 's/\\treturn fromChatID\\n\\}/\\treturn 0\\n}/' internal/runs/queue.go && go test ./internal/runs -run '^TestFollow_GrantSend_NotifiesSupervisorOnFinish$' -count=1; git checkout -- internal/runs/queue.go", timeoutSec: 600 }
  - { id: C2, run: "perl -0pi -e 's/Sprintf\\(\"f%d:%s\", followerTaskID, runID\\)/Sprintf(\"f%d:%s:%d\", followerTaskID, runID, time.Now().UnixNano())/' internal/store/follows.go && go test ./internal/runs -run '^TestFollow_NoticeIdempotentAcrossRestart$' -count=1; git checkout -- internal/store/follows.go", timeoutSec: 600 }
  - { id: C3, run: "perl -0pi -e 's/t\\.parent_task_id IS NULL AND t\\.archived_at IS NULL AND t\\.kind/t.parent_task_id IS NOT NULL AND t.archived_at IS NULL AND t.kind/' internal/store/follows.go && go test ./internal/store -run '^TestFollow_RootTaskBlocked_ReachesInboxSource$' -count=1; git checkout -- internal/store/follows.go", timeoutSec: 600 }
limits: { budgetUsd: 3, maxMinutes: 50 }
---

# #1246 follows (E3)

Issue https://github.com/spacingmind/smind/issues/1246. Backend only, plus one inbox kind label in the web UI (no frames: text label and group entry).

Live scenario not run live; covered by TestFollow_RootLead_GrantSend_ExactlyOneNotice (a grant send to a root lead chat, the lead finishes, exactly one notice on the supervisor chat) and TestFollow_RootLead_GrantSend_ReplayNoSecondNotice (journal replay plus sweep leave one notice).

Run every command in the foreground; never end your turn on a background job.

CI note: the only red CI job on this head is `go (rest)` -> internal/gitsafe git-spawn audit for internal/validation/mutate.go, which is develop's own break from #1249 (fixed by #1255); it is not part of this diff.
