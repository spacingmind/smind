---
v: 1
milestone: "connectivity-1387"
base: "origin/develop"
planRef: "https://github.com/spacingmind/smind/issues/1387"
acs:
  - id: PROBE-GATE
    text: "The probe loop probes nothing while no seat is active (no running run, no queued prompt), and probes a known host once work is active; notices are suppressed while inactive."
    covers:
      tests: [TestConnectivity_ProberOnlyWhileActive]
      mutations: [M_GATE]
  - id: PROBE-BACKOFF
    text: "A failing host is retried on exponential backoff (15s doubling to a 5m cap); a success resets it to the 5m healthy refresh."
    covers:
      tests: [TestConnectivity_ProberBackoff]
      mutations: [M_BACKOFF]
  - id: PROBE-STATE
    text: "A first failed probe marks the host degraded; a second consecutive failure marks it down; a successful probe marks it ok."
    covers:
      tests: [TestConnectivity_ProberDegradedThenDown]
      mutations: [M_DEGRADED, M_UP]
  - id: NOTICE-ONCE
    text: "A host down past the notice window produces exactly one notice per down period, and none before the window."
    covers:
      tests: [TestConnectivity_NoticeAfterThreshold]
      mutations: [M_NOTICE]
  - id: RECOVERY-RETRIES
    text: "Probe-driven recovery releases the held network retry of a seat waiting on the provider."
    covers:
      tests: [TestConnectivity_RecoveryResumesWaitingRuns]
      mutations: [M_UP]
  - id: WORK-ACTIVE
    text: "WorkActive is true while a run is running or a prompt is queued, and false when the daemon is idle (a retained finished run does not count)."
    covers:
      tests: [TestWorkActive_ReportsRunningAndQueued]
      mutations: [M_ACTIVE]
  - id: RUN-HEALTH
    text: "run.health's report includes the connectivity hosts (JSON connectivity), and `smind run health` renders them in text and --json."
    covers:
      tests: [TestRunHealthRPC_ShowsConnectivity, TestRunHealth_CLI_ShowsConnectivity]
      mutations: [M_HEALTH]
  - id: STATUS
    text: "`smind status` prints the daemon's connectivity hosts from /healthz."
    covers:
      tests: [TestStatus_ShowsConnectivity]
      mutations: [M_STATUS]
  - id: FOOTER
    text: "The footer Host popover shows provider connectivity (state and since time) from run.health."
    covers:
      tests: [Web_FooterHostPopoverShowsConnectivity]
  - id: PUSH
    text: "A connectivity notice maps to one daemon-level error alert (no task lookup) per down period, deduped by key."
    covers:
      tests: [TestPush_ConnectivityDownNotifies, TestPushInputConnectivityDown]
      mutations: [M_PUSH, M_PUSH_IN]
  - id: DIFF-REVIEW
    text: "Review every changed file in `git diff origin/develop...HEAD --stat`: the prober, tracker, runs gate, wsapi wiring, run.health, /healthz and status, push input, footer popover and docs. No new write path, no secret in an event or /healthz."
    covers:
      commands: [DIFF]
tests:
  - name: TestConnectivity_ProberOnlyWhileActive
    run: "go test ./internal/connectivity -run '^TestConnectivity_ProberOnlyWhileActive$' -count=1"
    timeoutSec: 120
  - name: TestConnectivity_ProberBackoff
    run: "go test ./internal/connectivity -run '^TestConnectivity_ProberBackoff$' -count=1"
    timeoutSec: 120
  - name: TestConnectivity_ProberDegradedThenDown
    run: "go test ./internal/connectivity -run '^TestConnectivity_ProberDegradedThenDown$' -count=1"
    timeoutSec: 120
  - name: TestConnectivity_NoticeAfterThreshold
    run: "go test ./internal/connectivity -run '^TestConnectivity_NoticeAfterThreshold$' -count=1"
    timeoutSec: 120
  - name: TestConnectivity_RecoveryResumesWaitingRuns
    run: "go test ./internal/runs -run '^TestConnectivity_RecoveryResumesWaitingRuns$' -count=1"
    timeoutSec: 300
  - name: TestWorkActive_ReportsRunningAndQueued
    run: "go test ./internal/runs -run '^TestWorkActive_ReportsRunningAndQueued$' -count=1"
    timeoutSec: 300
  - name: TestRunHealthRPC_ShowsConnectivity
    run: "go test ./internal/wsapi -run '^TestRunHealthRPC_ShowsConnectivity$' -count=1"
    timeoutSec: 300
  - name: TestPushInputConnectivityDown
    run: "go test ./internal/wsapi -run '^TestPushInputConnectivityDown$' -count=1"
    timeoutSec: 300
  - name: TestRunHealth_CLI_ShowsConnectivity
    run: "go test ./cmd/smind -run '^TestRunHealth_CLI_ShowsConnectivity$' -count=1"
    timeoutSec: 300
  - name: TestStatus_ShowsConnectivity
    run: "go test ./cmd/smind -run '^TestStatus_ShowsConnectivity$' -count=1"
    timeoutSec: 300
  - name: TestPush_ConnectivityDownNotifies
    run: "go test ./internal/push -run '^TestPush_ConnectivityDownNotifies$' -count=1"
    timeoutSec: 120
  - name: Web_FooterHostPopoverShowsConnectivity
    run: "bun --cwd web/packages/ui run test -- src/components/app-sidebar.test.tsx -t 'shows provider connectivity in the footer Host popover'"
    timeoutSec: 300
mutations:
  - id: M_GATE
    file: internal/connectivity/prober.go
    find: "if p.active != nil && !p.active() {"
    replace: "if false && p.active != nil && !p.active() {"
    expectFail: [TestConnectivity_ProberOnlyWhileActive]
  - id: M_BACKOFF
    file: internal/connectivity/prober.go
    find: "d := p.backoffBase << (n - 1)"
    replace: "d := p.backoffBase"
    expectFail: [TestConnectivity_ProberBackoff]
  - id: M_DEGRADED
    file: internal/connectivity/prober.go
    find: "p.tr.MarkDegraded(h.Host, h.Provider, err.Error())"
    replace: "p.tr.MarkDown(h.Host, h.Provider, err.Error())"
    expectFail: [TestConnectivity_ProberDegradedThenDown]
  - id: M_NOTICE
    file: internal/connectivity/prober.go
    find: "now.Sub(h.Since) < p.noticeAfter"
    replace: "now.Sub(h.Since) < 0"
    expectFail: [TestConnectivity_NoticeAfterThreshold]
  - id: M_UP
    file: internal/connectivity/prober.go
    find: "p.tr.MarkUp(h.Host)"
    replace: "p.tr.MarkUp(\"\")"
    expectFail: [TestConnectivity_ProberDegradedThenDown, TestConnectivity_RecoveryResumesWaitingRuns]
  - id: M_ACTIVE
    file: internal/runs/registry.go
    find: "running := r.status == StatusRunning\n\t\tr.mu.Unlock()\n\t\tif running {\n\t\t\treg.mu.Unlock()\n\t\t\treturn true"
    replace: "running := r != nil\n\t\tr.mu.Unlock()\n\t\tif running {\n\t\t\treg.mu.Unlock()\n\t\t\treturn true"
    expectFail: [TestWorkActive_ReportsRunningAndQueued]
  - id: M_HEALTH
    file: internal/wsapi/run_health.go
    find: "rep.Connectivity = connectivityHosts()"
    replace: "rep.Connectivity = nil"
    expectFail: [TestRunHealthRPC_ShowsConnectivity]
  - id: M_STATUS
    file: cmd/smind/status.go
    find: "line := h.State + \"  \" + name"
    replace: "line := h.State\n\t\t_ = name"
    expectFail: [TestStatus_ShowsConnectivity]
  - id: M_PUSH
    file: internal/push/notifier.go
    find: "case in.Daemon:"
    replace: "case false:"
    expectFail: [TestPush_ConnectivityDownNotifies]
  - id: M_PUSH_IN
    file: internal/wsapi/push.go
    find: "Daemon: true,"
    replace: "Daemon: false,"
    expectFail: [TestPushInputConnectivityDown]
commands:
  - id: DIFF
    run: "git diff origin/develop...HEAD --stat"
    timeoutSec: 60
---

# Connectivity state, probe loop and outage notices (#1387 remainder)

Spec is the issue. #1402 already merged the `network` failure kind, the
`connectivity` tracker, the `connectivity_down` inbox item, the held network
retry released on recovery, and the registry-level RunHealth. This PR finishes
the remainder: the daemon probe loop (with backoff and no probes while idle),
degraded state, the push notice after N minutes, and the `smind status`,
`smind run health` and footer Host popover surfaces.
