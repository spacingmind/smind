---
v: 1
milestone: "Line stop: one workspace switch that stops new runs, pullable by any agent, released only by the Human (#1432)"
base: origin/develop
planRef: "#1432"
acs:
  - id: AC1
    text: "With the line stopped, every run start path refuses with a line stopped reason: direct start (run.start/prepareStart), queue delivery, auto-resume, follow wake delivery, and validation request. Each path is covered."
    covers: { tests: [TestLineStop_EveryStartPathRefuses, TestLineStop_AgentPullsCannotRelease] }
  - id: AC2
    text: "Running runs continue by default when the line is stopped, and --halt-runs stops them through the existing stop path."
    covers: { tests: [TestLineStop_RunningRunsContinue, TestLineStop_HaltRuns] }
  - id: AC3
    text: "An agent can pull the stop with a reason (rate-limited to one pull per agent per hour). An agent can never release it (Human-only)."
    covers: { tests: [TestLineStop_AgentPullsCannotRelease] }
  - id: AC4
    text: "The stop survives a daemon restart (persisted in store)."
    covers: { tests: [TestLineStop_SurvivesRestart] }
  - id: AC5
    text: "The pull creates exactly one inbox item and one push notification."
    covers: { tests: [TestLineStop_SingleInboxAndPush] }
  - id: AC6
    text: "Releasing the stop lets queued work start again in its original order."
    covers: { tests: [TestLineStop_ReleaseResumesQueueOrder] }
tests:
  - { name: TestLineStop_EveryStartPathRefuses, run: "go test ./internal/runs -run '^TestLineStop_EveryStartPathRefuses$' -count=1 -timeout 300s", timeoutSec: 400 }
  - { name: TestLineStop_RunningRunsContinue, run: "go test ./internal/runs -run '^TestLineStop_RunningRunsContinue$' -count=1 -timeout 300s", timeoutSec: 400 }
  - { name: TestLineStop_HaltRuns, run: "go test ./internal/wsapi -run '^TestLineStop_HaltRuns$' -count=1 -timeout 300s", timeoutSec: 400 }
  - { name: TestLineStop_AgentPullsCannotRelease, run: "go test ./internal/wsapi -run '^TestLineStop_AgentPullsCannotRelease$' -count=1 -timeout 300s", timeoutSec: 400 }
  - { name: TestLineStop_SurvivesRestart, run: "go test ./internal/store -run '^TestLineStop_SurvivesRestart$' -count=1 -timeout 120s", timeoutSec: 180 }
  - { name: TestLineStop_SingleInboxAndPush, run: "go test ./internal/wsapi -run '^TestLineStop_SingleInboxAndPush$' -count=1 -timeout 300s", timeoutSec: 400 }
  - { name: TestLineStop_ReleaseResumesQueueOrder, run: "go test ./internal/runs -run '^TestLineStop_ReleaseResumesQueueOrder$' -count=1 -timeout 300s", timeoutSec: 400 }
mutations:
  - id: M1
    file: internal/runs/registry.go
    change: "prepareStart ignores an active line stop so runs can start while stopped"
    find: "if stop, ok, serr := reg.st.GetLineStop(task.WorkspaceID); serr == nil && ok {"
    replace: "if stop, ok, serr := reg.st.GetLineStop(task.WorkspaceID); serr == nil && ok && false {"
    expectFail: [TestLineStop_EveryStartPathRefuses]
  - id: M2
    file: internal/runs/queue.go
    change: "queue delivery no longer treats line-stop refusal as leave-queued (it would cancel/wedge)"
    find: "if errors.As(err, &lineStopErr) {"
    replace: "if false && errors.As(err, &lineStopErr) {"
    expectFail: [TestLineStop_ReleaseResumesQueueOrder]
  - id: M3
    file: internal/wsapi/line_stop.go
    change: "release is no longer human-only (agent can release)"
    find: "if err := refuseAgent(m, rc); err != nil {"
    replace: "if err := refuseAgent(m, rc); err != nil && false {"
    expectFail: [TestLineStop_AgentPullsCannotRelease]
  - id: M4
    file: internal/store/line_stop.go
    change: "pull rate limit is disabled so an agent can pull repeatedly within an hour"
    find: "if !last.Before(cutoff) {"
    replace: "if false && !last.Before(cutoff) {"
    expectFail: [TestLineStop_AgentPullsCannotRelease]
limits:
  budgetUsd: 3
---

Covers the 7 named start sources by exercising prepareStart/Start (task_send/run.start path), StartWhenBusy queueing, queue delivery, auto-resume, and validation request start; follow wakes are delivered through the same queue delivery/start path. UI (web tree/CLI status) is not screenshot-tested in this headless run - verified by code inspection and command output.
