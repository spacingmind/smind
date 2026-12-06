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
    covers: { tests: [TestReconcile_DeadProviderProcess_MarksInterruptedNeedsContinue, TestReconcile_RealDeadPID_MarksInterrupted], mutations: [M2, M6] }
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
    text: "The daemon wiring keeps a live run running and interrupts a dead run after a time jump."
    covers: { tests: [TestWake_ServeWiring_KeepsLiveRunAndInterruptsDeadRun], mutations: [M4, M5] }
tests:
  - { name: TestWake_TimeJump_TriggersReconcileOnce, run: "go test ./internal/wake -run '^TestWake_TimeJump_TriggersReconcileOnce$' -count=1", timeoutSec: 300 }
  - { name: TestReconcile_DeadProviderProcess_MarksInterruptedNeedsContinue, run: "go test ./internal/runs -run '^TestReconcile_DeadProviderProcess_MarksInterruptedNeedsContinue$' -count=1", timeoutSec: 300 }
  - { name: TestReconcile_AliveProcess_KeepsRunAndRearmsTimers, run: "go test ./internal/runs -run '^TestReconcile_AliveProcess_KeepsRunAndRearmsTimers$' -count=1", timeoutSec: 300 }
  - { name: TestReconcile_NotifiesParentOnce_RootGoesToInbox, run: "go test ./internal/runs -run '^TestReconcile_NotifiesParentOnce_RootGoesToInbox$' -count=1", timeoutSec: 300 }
  - { name: TestReconcile_QueuedItemsDeliveredOnce_AfterSleep, run: "go test ./internal/runs -run '^TestReconcile_QueuedItemsDeliveredOnce_AfterSleep$' -count=1", timeoutSec: 300 }
  - { name: TestWake_ServeWiring_KeepsLiveRunAndInterruptsDeadRun, run: "go test ./cmd/smind -run '^TestWake_ServeWiring_KeepsLiveRunAndInterruptsDeadRun$' -count=1", timeoutSec: 300 }
  - { name: TestReconcile_RealDeadPID_MarksInterrupted, run: "go test ./internal/runs -run '^TestReconcile_RealDeadPID_MarksInterrupted$' -count=1", timeoutSec: 300 }
mutations:
  - id: M1
    file: internal/wake/detector.go
    find: |
      if gap > d.Threshold {
    replace: |
      if false && gap > d.Threshold {
    expectFail: [TestWake_TimeJump_TriggersReconcileOnce]
  - id: M2
    file: internal/runs/reconcile.go
    find: |
      r.status = StatusInterrupted
    replace: |
      r.status = StatusRunning
    expectFail: [TestReconcile_DeadProviderProcess_MarksInterruptedNeedsContinue]
  - id: M3
    file: internal/runs/reconcile.go
    find: |
      reg.NotifyPendingChildren()
    replace: |
      reg.NotifyPendingChildren()
      reg.NotifyPendingChildren()
    expectFail: [TestReconcile_NotifiesParentOnce_RootGoesToInbox]
  - id: M4
    file: cmd/smind/wake_wiring.go
    find: |
      api.Runs.Reconcile(reason, table)
    replace: |
      api.Runs.Reconcile(reason, nil)
    expectFail: [TestWake_ServeWiring_KeepsLiveRunAndInterruptsDeadRun]
  - id: M5
    file: cmd/smind/wake_wiring.go
    find: |
      api.Runs.Reconcile(reason, table)
    replace: |
      api.Runs.Reconcile(reason, runs.ContextProcessTable{})
    expectFail: [TestWake_ServeWiring_KeepsLiveRunAndInterruptsDeadRun]
  - id: M6
    file: internal/runs/reconcile.go
    find: |
      return ProcessAlivePID(pid)
    replace: |
      return true
    expectFail: [TestReconcile_RealDeadPID_MarksInterrupted]
writeScope:
  paths:
    - internal/runs
    - internal/wake
    - cmd/smind
    - docs
limits:
  budgetUsd: 1
  maxMinutes: 60
---

Run every command in the foreground; never end your turn on a background job.
No frames: no UI changes. Broad suites are covered by CI.
All six #1244 ACs covered.