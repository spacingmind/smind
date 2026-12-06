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
  - id: AC10
    text: "Table + one additive migration: follows and follow_notices exist, runs.no_follow_notify added, standing follows backfilled (covered by AC7 backfill test); schema.sql and migrate.go carry it."
    covers: { tests: [TestFollow_BackfillMigration_StandingFollowAndCutoff, TestMigrate_IdempotentAcrossRepeatedOpen], frames: [] }
  - id: AC11
    text: "Consumer behaviour kept from today: coalescing and max-hold, never interrupts a running turn, quiescence, queue-full retry, failed wake keeps the item, daemon-restart stop notifies, text format."
    covers: { tests: [TestParentNotify_CoalescesThreeChildrenIntoOneItem, TestParentNotify_DeliveredAtTurnBoundaryNeverInterrupts, TestParentNotify_QuiescenceBlocksWhileDescendantRunning, TestParentNotify_QuiescenceBlocksWhileQueuedItem, TestParentNotify_QueueFullLeavesRunUnclaimed, TestParentNotify_FailedWakeDoesNotConsumeEvent, TestParentNotify_DaemonRestartStopNotifies, TestParentNotify_SupervisorHearsOnceAfterLeadSettles], frames: [] }
  - id: AC12
    text: "Replacement: replyChatFor is the per-send follower rule (parent excluded, sender chat otherwise, notifyOnFinish:false opts out); the parent_notified_at scan is gone; run.start paths agree."
    covers: { tests: [TestReplyChat_SetOnlyForAgentSendFromParent, TestReplyChat_OptOut, TestReplyChat_QueuedItemKeepsItAcrossDelivery, TestReplyChat_RootTaskNever, TestRunStart_FromIdsFilledFromIdentity, TestRunStart_NotifyOnFinishParam], frames: [] }
  - id: AC13
    text: "Flags: orchestration.follow.pendingLimitMinutes (default 30, rejects < 1) and orchestration.follow.onSend (default true) load, are in the allow-list and reload live."
    covers: { tests: [TestConfig_OrchestrationFollowDefaults, TestKinds_RegistryDrift], frames: [] }
  - id: AC14
    text: "Journal consumer plumbing: the run.settled kind is registered, crash policy knows the new goroutine sites, the dispatcher runs a Processor outside the transaction and advances its cursor after."
    covers: { tests: [TestKinds_RegistryDrift, TestCrashGoSitesHavePolicy, TestCrashGoStatementsCovered], frames: [] }
  - id: AC15
    text: "Inbox UI: the handoff_blocked kind has its own group and label on the web inbox."
    covers: { tests: [handoff_blocked], frames: [] }
  - id: AC16
    text: "A rejected or withdrawn send creates and keeps no follow."
    covers: { tests: [TestFollow_RejectedSendCreatesNoFollow], frames: [] }
  - id: AC17
    text: "Docs: docs/orchestration.md has a Follows section replacing Child events; architecture.md links it; public docs list handoff_blocked and the two config keys."
    covers: { tests: [], commands: [C4], frames: [] }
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
  - { name: TestParentNotify_CoalescesThreeChildrenIntoOneItem, run: "go test ./internal/runs -run '^TestParentNotify_CoalescesThreeChildrenIntoOneItem$' -count=1", timeoutSec: 600 }
  - { name: TestParentNotify_DeliveredAtTurnBoundaryNeverInterrupts, run: "go test ./internal/runs -run '^TestParentNotify_DeliveredAtTurnBoundaryNeverInterrupts$' -count=1", timeoutSec: 600 }
  - { name: TestParentNotify_QuiescenceBlocksWhileDescendantRunning, run: "go test ./internal/runs -run '^TestParentNotify_QuiescenceBlocksWhileDescendantRunning$' -count=1", timeoutSec: 600 }
  - { name: TestParentNotify_QuiescenceBlocksWhileQueuedItem, run: "go test ./internal/runs -run '^TestParentNotify_QuiescenceBlocksWhileQueuedItem$' -count=1", timeoutSec: 600 }
  - { name: TestParentNotify_QueueFullLeavesRunUnclaimed, run: "go test ./internal/runs -run '^TestParentNotify_QueueFullLeavesRunUnclaimed$' -count=1", timeoutSec: 600 }
  - { name: TestParentNotify_FailedWakeDoesNotConsumeEvent, run: "go test ./internal/runs -run '^TestParentNotify_FailedWakeDoesNotConsumeEvent$' -count=1", timeoutSec: 600 }
  - { name: TestParentNotify_DaemonRestartStopNotifies, run: "go test ./internal/runs -run '^TestParentNotify_DaemonRestartStopNotifies$' -count=1", timeoutSec: 600 }
  - { name: TestParentNotify_SupervisorHearsOnceAfterLeadSettles, run: "go test ./internal/runs -run '^TestParentNotify_SupervisorHearsOnceAfterLeadSettles$' -count=1", timeoutSec: 600 }
  - { name: TestReplyChat_SetOnlyForAgentSendFromParent, run: "go test ./internal/runs -run '^TestReplyChat_SetOnlyForAgentSendFromParent$' -count=1", timeoutSec: 600 }
  - { name: TestReplyChat_OptOut, run: "go test ./internal/runs -run '^TestReplyChat_OptOut$' -count=1", timeoutSec: 600 }
  - { name: TestReplyChat_QueuedItemKeepsItAcrossDelivery, run: "go test ./internal/runs -run '^TestReplyChat_QueuedItemKeepsItAcrossDelivery$' -count=1", timeoutSec: 600 }
  - { name: TestReplyChat_RootTaskNever, run: "go test ./internal/runs -run '^TestReplyChat_RootTaskNever$' -count=1", timeoutSec: 600 }
  - { name: TestRunStart_FromIdsFilledFromIdentity, run: "go test ./internal/wsapi -run '^TestRunStart_FromIdsFilledFromIdentity$' -count=1", timeoutSec: 600 }
  - { name: TestRunStart_NotifyOnFinishParam, run: "go test ./internal/wsapi -run '^TestRunStart_NotifyOnFinishParam$' -count=1", timeoutSec: 600 }
  - { name: TestFollow_RejectedSendCreatesNoFollow, run: "go test ./internal/store -run '^TestFollow_RejectedSendCreatesNoFollow$' -count=1", timeoutSec: 600 }
  - { name: TestMigrate_IdempotentAcrossRepeatedOpen, run: "go test ./internal/store -run '^TestMigrate_IdempotentAcrossRepeatedOpen$' -count=1", timeoutSec: 600 }
  - { name: TestConfig_OrchestrationFollowDefaults, run: "go test ./internal/config -run '^TestConfig_OrchestrationFollowDefaults$' -count=1", timeoutSec: 600 }
  - { name: TestKinds_RegistryDrift, run: "go test ./internal/events -run '^TestKinds_RegistryDrift$' -count=1", timeoutSec: 600 }
  - { name: TestCrashGoSitesHavePolicy, run: "go test ./internal/crash -run '^TestCrashGoSitesHavePolicy$' -count=1", timeoutSec: 600 }
  - { name: TestCrashGoStatementsCovered, run: "go test ./internal/crash -run '^TestCrashGoStatementsCovered$' -count=1", timeoutSec: 600 }
  - { name: handoff_blocked, run: "cd web/packages/ui && NODE_OPTIONS=--no-experimental-webstorage bunx vitest run src/components/inbox/inbox-screen.test.tsx -t handoff_blocked", timeoutSec: 600 }
mutations:
  - { id: M1, file: internal/runs/follow.go, change: "delete the `if f.State == store.FollowSuperseded { ... continue }` stale branch in evaluateTarget", expectFail: [TestFollow_SupersededDispatch_StaleNotice] }
  - { id: M2, file: internal/runs/follow.go, change: "delete the `if busy { ... }` pending block in evaluateTarget so a busy subtree notices at once", expectFail: [TestFollow_PendingWork_SilentUntilSettled] }
  - { id: M3, file: internal/runs/queue.go, change: "in replyChatFor, return 0 always", expectFail: [TestFollow_GrantSend_NotifiesSupervisorOnFinish] }
  - { id: M4, file: internal/store/follows.go, change: "make the notice id unique per call (append time.Now().UnixNano()) so a replay is not recognised", expectFail: [TestFollow_NoticeIdempotentAcrossRestart] }
  - { id: M5, file: internal/store/follows.go, change: "ListRootHandoffSignals: t.parent_task_id IS NULL becomes IS NOT NULL", expectFail: [TestFollow_RootTaskBlocked_ReachesInboxSource] }
frames: []
commands:
  - { id: C4, run: "grep -q '^## Follows' docs/orchestration.md && ! grep -q '^## Child events and the daemon wake-up' docs/orchestration.md && grep -q 'orchestration.md#follows' docs/architecture.md && grep -q handoff_blocked public-docs/inbox.md && grep -q orchestration.follow.onSend public-docs/configuration.md", timeoutSec: 60 }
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

## Scope: every changed package and file of PR #1252 (review all of it)

- internal/store: schema.sql, migrate.go, follows.go (+ follows_test.go), child_event.go, runs.go, tasks.go, types.go, journal.go, run_reply_test.go, child_event_test.go
- internal/events: dispatcher.go (Processor, PostCommitter), kinds.go (run.settled), events_test.go
- internal/runs: follow.go (+ follow_test.go), parentnotify.go, queue.go, registry.go, parentnotify_test.go, reply_chat_test.go, queue_test.go, failover_test.go, fallback_test.go, unpinned_model_test.go
- internal/inbox: inbox.go, inbox_test.go; internal/wsapi: inbox.go, server.go, config_reload_handler.go, session_test.go, run_start_reply_test.go
- internal/config: config.go, allowlist.go, config_test.go; internal/crash/policy_table_test.go; cmd/smind/serve.go
- web/packages/ui: lib/inbox-types.ts, components/inbox/inbox-screen.tsx, inbox-screen.test.tsx
- docs/orchestration.md, docs/architecture.md, public-docs/inbox.md, public-docs/configuration.md, docs/plans/active/1246-follows.contract.md

#1246 AC trace: Table -> AC10; State machine -> AC4/5/6/7; Creation (standing, per-send, rejected) -> AC7/AC16/AC3; Consumer -> AC1/AC4/AC11; Replacement + flag -> AC1/AC12/AC13; Root tasks -> AC8; Docs -> AC17 (read the diff of the four docs). Named scenarios: Follow_ParentDispatch_EquivalentToChildEvent, Follow_Parent_HumanSentChildRun_Notifies, Follow_GrantSend_NotifiesSupervisorOnFinish, Peer_Handoff_ReachesLead, Follow_NoticeIdempotentAcrossRestart, Follow_SupersededDispatch_StaleNotice, Follow_PendingWork_SilentUntilSettled, Follow_RootTaskBlocked_ReachesInbox (store + inbox tests), live scenario (AC9).
