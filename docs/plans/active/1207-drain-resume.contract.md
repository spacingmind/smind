---
v: 1
milestone: "Drain on upgrade, resume interrupted runs once, settle only with a handoff (#1207)"
base: origin/develop
planRef: "#1207"
acs:
  - id: AC1
    text: "After drain mode starts (smind serve --drain / POST /api/drain), run.start queues instead of starting, the queue survives a restart and is delivered by a fresh registry; Drain waits for in-flight runs and returns the deadline error when they outlast it."
    covers: { tests: [TestDrain_RejectsNewRunsKeepsQueue, TestDrain_WaitsForInFlight, TestDrain_Endpoint_RequiresTokenAndSignalsDrain], mutations: [M3] }
  - id: AC2
    text: "A validation interrupted by a restart is reconciled at startup (reuses #1204)."
    covers: { tests: [TestRestart_ReconcilesInterruptedValidation] }
  - id: AC3
    text: "Auto-resume is opt-in (default off). When on, a daemon-interrupted run with no side effects is resumed once in the same chat; a run with side effects is held for its follower; a Human-stopped run is never resumed; a run that was itself an automatic resume is not resumed again."
    covers: { tests: [TestRestart_AutoResumeOffByDefault, TestRestart_InterruptedRun_ResumedOnceAutomatically, TestRestart_InterruptedRunWithSideEffects_HeldForFollower, TestRestart_HumanStoppedRun_NotResumed, TestRestart_SecondInterruption_GoesToFollowerNotResume], mutations: [M1, M2] }
  - id: AC4
    text: "A lead/peer/validator run that ends done without a json handoff or validation verdict is reported to its follower as an escalation (stopped without handoff), not as done."
    covers: { tests: [TestRunEnd_NoHandoff_EscalatesToFollower], mutations: [M4] }
  - id: AC5
    text: "Diff review: read every changed file line by line: cmd/smind/main.go, cmd/smind/serve.go, cmd/smind/serve_drain_test.go, cmd/smind/stop.go, docs/orchestration.md, internal/config/allowlist.go, internal/config/config.go, internal/inbox/inbox.go, internal/inbox/interrupted_test.go, internal/runs/autoresume.go, internal/runs/childevent_text.go, internal/runs/drain.go, internal/runs/drain_resume_test.go, internal/runs/hold.go, internal/runs/parentnotify.go, internal/runs/queue.go, internal/runs/registry.go, internal/runs/settled.go, internal/server/drain_test.go, internal/server/server.go, internal/store/autoresume.go, internal/store/chat_queue.go, internal/wsapi/config_reload_handler.go, internal/wsapi/git_handlers_test.go, internal/wsapi/inbox.go, internal/wsapi/server.go, internal/wsapi/validation_restart_test.go. Nothing else is touched, no host-affecting code."
    covers: { tests: [TestRestart_InterruptedRun_ResumedOnceAutomatically] }
tests:
  - { name: TestDrain_RejectsNewRunsKeepsQueue, run: "go test ./internal/runs -run '^TestDrain_RejectsNewRunsKeepsQueue$' -count=1", timeoutSec: 600 }
  - { name: TestDrain_WaitsForInFlight, run: "go test ./internal/runs -run '^TestDrain_WaitsForInFlight$' -count=1", timeoutSec: 600 }
  - { name: TestDrain_Endpoint_RequiresTokenAndSignalsDrain, run: "go test ./internal/server -run '^TestDrain_Endpoint_RequiresTokenAndSignalsDrain$' -count=1", timeoutSec: 600 }
  - { name: TestRestart_ReconcilesInterruptedValidation, run: "go test ./internal/wsapi -run '^TestRestart_ReconcilesInterruptedValidation$' -count=1", timeoutSec: 600 }
  - { name: TestRestart_AutoResumeOffByDefault, run: "go test ./internal/runs -run '^TestRestart_AutoResumeOffByDefault$' -count=1", timeoutSec: 600 }
  - { name: TestRestart_InterruptedRun_ResumedOnceAutomatically, run: "go test ./internal/runs -run '^TestRestart_InterruptedRun_ResumedOnceAutomatically$' -count=1", timeoutSec: 600 }
  - { name: TestRestart_InterruptedRunWithSideEffects_HeldForFollower, run: "go test ./internal/runs -run '^TestRestart_InterruptedRunWithSideEffects_HeldForFollower$' -count=1", timeoutSec: 600 }
  - { name: TestRestart_HumanStoppedRun_NotResumed, run: "go test ./internal/runs -run '^TestRestart_HumanStoppedRun_NotResumed$' -count=1", timeoutSec: 600 }
  - { name: TestRestart_SecondInterruption_GoesToFollowerNotResume, run: "go test ./internal/runs -run '^TestRestart_SecondInterruption_GoesToFollowerNotResume$' -count=1", timeoutSec: 600 }
  - { name: TestRunEnd_NoHandoff_EscalatesToFollower, run: "go test ./internal/runs -run '^TestRunEnd_NoHandoff_EscalatesToFollower$' -count=1", timeoutSec: 600 }
mutations:
  - id: M1
    file: internal/runs/autoresume.go
    find: "if r.Origin == store.ChatQueueSourceAutoResume {"
    replace: "if false {"
    expectFail: [TestRestart_SecondInterruption_GoesToFollowerNotResume]
  - id: M2
    file: internal/runs/autoresume.go
    find: |
      	if DispositionFor(Status(r.Status), r.StopReason) != DispositionNeedsContinue {
      		return false
      	}
      	if r.StopReason != StopReasonDaemonRestart && r.StopReason != StopReasonHostSleep && r.StopReason != StopReasonProcessGone {
      		return false
      	}
    replace: |
      	_ = r.StopReason
    expectFail: [TestRestart_HumanStoppedRun_NotResumed]
  - id: M3
    file: internal/runs/drain.go
    find: "reg.draining.Store(true)"
    replace: "reg.draining.Store(false)"
    expectFail: [TestDrain_RejectsNewRunsKeepsQueue]
  - id: M4
    file: internal/runs/parentnotify.go
    find: "!reg.isRunSettled(run, f.LastText)"
    replace: "false"
    expectFail: [TestRunEnd_NoHandoff_EscalatesToFollower]
writeScope:
  paths:
    - cmd/smind
    - internal/runs
    - internal/store
    - internal/server
    - internal/wsapi
    - internal/inbox
    - internal/config
    - docs
limits:
  budgetUsd: 1
  maxMinutes: 90
---

#1207. No frames: no UI changes. Live sandbox check recorded in the PR (drain then restart, run auto-resumed exactly once). Broad suites are covered by CI.
