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
tests:
  - { name: TestFollow_ParentDispatch_EquivalentToChildEvent, run: "cd /Volumes/SN7100/Coding/.local/worktrees/smind/4/lead-claude-s-1246-e3-follows-root-grant-dndc9ytm81bk && go test ./internal/runs -run '^TestFollow_ParentDispatch_EquivalentToChildEvent$' -count=1", timeoutSec: 600 }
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
frames: []
commands: []
limits: { budgetUsd: 3, maxMinutes: 50 }
---

# #1246 follows (E3)

Issue https://github.com/spacingmind/smind/issues/1246. Backend only, plus one inbox kind label in the web UI (no frames: text label and group entry).
