---
v: 1
milestone: "Recover after host sleep/wake (#1244)"
base: origin/develop
planRef: "#1244"
acs:
  - id: AC1
    text: "A wall-clock jump larger than the threshold triggers exactly one reconcile pass."
    covers: { tests: [TestWake_TimeJump_TriggersReconcileOnce], mutations: [M1] }
  - id: AC2
    text: "A running run whose provider process is dead is marked interrupted with reason process_gone and disposition needs-continue."
    covers: { tests: [TestReconcile_DeadProviderProcess_MarksInterruptedNeedsContinue], mutations: [M2] }
  - id: AC3
    text: "A running run whose provider process is alive is kept running and has its timers re-armed."
    covers: { tests: [TestReconcile_AliveProcess_KeepsRunAndRearmsTimers] }
  - id: AC4
    text: "Each reconciled run notifies its parent exactly once; a root run's notice goes to the inbox."
    covers: { tests: [TestReconcile_NotifiesParentOnce_RootGoesToInbox], mutations: [M3] }
  - id: AC5
    text: "Queued chat items are delivered once after a sleep."
    covers: { tests: [TestReconcile_QueuedItemsDeliveredOnce_AfterSleep] }
  - id: AC6
    text: "Relay and fleet connections reconnect with backoff and resume."
    covers: { tests: [TestReconnect_RelayAndFleet_BackoffThenResume] }
tests:
  - { name: TestWake_TimeJump_TriggersReconcileOnce, run: "cd /Volumes/SN7100/Coding/.local/worktrees/smind/4/lead-free-1244-recover-after-sleep-wake-dndbt1vrd4c8 && go test ./internal/wake -run '^TestWake_TimeJump_TriggersReconcileOnce$' -count=1", timeoutSec: 300 }
  - { name: TestReconcile_DeadProviderProcess_MarksInterruptedNeedsContinue, run: "cd /Volumes/SN7100/Coding/.local/worktrees/smind/4/lead-free-1244-recover-after-sleep-wake-dndbt1vrd4c8 && go test ./internal/runs -run '^TestReconcile_DeadProviderProcess_MarksInterruptedNeedsContinue$' -count=1", timeoutSec: 300 }
  - { name: TestReconcile_AliveProcess_KeepsRunAndRearmsTimers, run: "cd /Volumes/SN7100/Coding/.local/worktrees/smind/4/lead-free-1244-recover-after-sleep-wake-dndbt1vrd4c8 && go test ./internal/runs -run '^TestReconcile_AliveProcess_KeepsRunAndRearmsTimers$' -count=1", timeoutSec: 300 }
  - { name: TestReconcile_NotifiesParentOnce_RootGoesToInbox, run: "cd /Volumes/SN7100/Coding/.local/worktrees/smind/4/lead-free-1244-recover-after-sleep-wake-dndbt1vrd4c8 && go test ./internal/runs -run '^TestReconcile_NotifiesParentOnce_RootGoesToInbox$' -count=1", timeoutSec: 300 }
  - { name: TestReconcile_QueuedItemsDeliveredOnce_AfterSleep, run: "cd /Volumes/SN7100/Coding/.local/worktrees/smind/4/lead-free-1244-recover-after-sleep-wake-dndbt1vrd4c8 && go test ./internal/runs -run '^TestReconcile_QueuedItemsDeliveredOnce_AfterSleep$' -count=1", timeoutSec: 300 }
  - { name: TestWake_ServeWiring_KeepsLiveRunAndInterruptsDeadRun, run: "cd /Volumes/SN7100/Coding/.local/worktrees/smind/4/lead-free-1244-recover-after-sleep-wake-dndbt1vrd4c8 && go test ./cmd/smind -run '^TestWake_ServeWiring_KeepsLiveRunAndInterruptsDeadRun$' -count=1", timeoutSec: 300 }
  - { name: TestReconnect_RelayAndFleet_BackoffThenResume, run: "cd /Volumes/SN7100/Coding/.local/worktrees/smind/4/lead-free-1244-recover-after-sleep-wake-dndbt1vrd4c8 && go test ./internal/relay/client -run '^TestReconnect_RelayAndFleet_BackoffThenResume$' -count=1", timeoutSec: 300 }
mutations:
  - { id: M1, file: internal/wake/detector.go, change: "cd /Volumes/SN7100/Coding/.local/worktrees/smind/4/lead-free-1244-recover-after-sleep-wake-dndbt1vrd4c8 && perl -0pi -e 's/if gap > d\\.Threshold {/if gap < d.Threshold {/' internal/wake/detector.go && go test ./internal/wake -run '^TestWake_TimeJump_TriggersReconcileOnce$' -count=1; git checkout -- internal/wake/detector.go", expectFail: [TestWake_TimeJump_TriggersReconcileOnce] }
  - { id: M2, file: internal/runs/reconcile.go, change: "cd /Volumes/SN7100/Coding/.local/worktrees/smind/4/lead-free-1244-recover-after-sleep-wake-dndbt1vrd4c8 && perl -0pi -e 's/r\\.status = StatusInterrupted/r.status = StatusRunning/' internal/runs/reconcile.go && go test ./internal/runs -run '^TestReconcile_DeadProviderProcess_MarksInterruptedNeedsContinue$' -count=1; git checkout -- internal/runs/reconcile.go", expectFail: [TestReconcile_DeadProviderProcess_MarksInterruptedNeedsContinue] }
  - { id: M3, file: internal/runs/reconcile.go, change: "cd /Volumes/SN7100/Coding/.local/worktrees/smind/4/lead-free-1244-recover-after-sleep-wake-dndbt1vrd4c8 && perl -0pi -e 's/reg\\.NotifyPendingChildren\\(\\)/reg.NotifyPendingChildren(); reg.NotifyPendingChildren()/' internal/runs/reconcile.go && go test ./internal/runs -run '^TestReconcile_NotifiesParentOnce_RootGoesToInbox$' -count=1; git checkout -- internal/runs/reconcile.go", expectFail: [TestReconcile_NotifiesParentOnce_RootGoesToInbox] }
  - { id: M4, file: cmd/smind/wake_wiring.go, change: "cd /Volumes/SN7100/Coding/.local/worktrees/smind/4/lead-free-1244-recover-after-sleep-wake-dndbt1vrd4c8 && perl -0pi -e 's/api\\.Runs\\.Reconcile\\(reason, table\\)/api.Runs.Reconcile(reason, nil)/' cmd/smind/wake_wiring.go && go test ./cmd/smind -run '^TestWake_ServeWiring_KeepsLiveRunAndInterruptsDeadRun$' -count=1; git checkout -- cmd/smind/wake_wiring.go", expectFail: [TestWake_ServeWiring_KeepsLiveRunAndInterruptsDeadRun] }
  - { id: M5, file: cmd/smind/wake_wiring.go, change: "cd /Volumes/SN7100/Coding/.local/worktrees/smind/4/lead-free-1244-recover-after-sleep-wake-dndbt1vrd4c8 && perl -0pi -e 's/api\\.Runs\\.Reconcile\\(reason, table\\)/api.Runs.Reconcile(reason, runs.ContextProcessTable{})/' cmd/smind/wake_wiring.go && go test ./cmd/smind -run '^TestWake_ServeWiring_KeepsLiveRunAndInterruptsDeadRun$' -count=1; git checkout -- cmd/smind/wake_wiring.go", expectFail: [TestWake_ServeWiring_KeepsLiveRunAndInterruptsDeadRun] }
writeScope:
  paths:
    - internal/runs
    - internal/wake
    - cmd/smind
    - internal/relay/client
    - docs
limits:
  budgetUsd: 1
  maxMinutes: 60
---

Run every command in the foreground; never end your turn on a background job.
No frames: no UI changes. Broad suites are covered by CI.
