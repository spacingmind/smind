---
v: 1
milestone: "automation-chat-target-1251"
base: "origin/develop"
planRef: "https://github.com/spacingmind/smind/issues/1251"
acs:
  - id: STICKY
    text: "A chat-target automation fired into a chat with a sticky profile delivers a run using that profile, permission mode and model (not a one-off last-run mode)."
    covers:
      tests: [TestAutomation_TargetExistingChat_KeepsStickyProfile_OnDelivery]
      mutations: [M_STICKY]
  - id: HUMANONLY
    text: "Through wsapi, an agent or seat caller is refused on create with a target and on retarget of a human-made automation to a target."
    covers:
      tests: [TestAutomation_TargetExistingChat_HumanOnly_CreateAndRetarget]
      mutations: [M_HUMANONLY_CREATE, M_HUMANONLY_UPDATE]
  - id: UNDELIVERABLE
    text: "A target-mode fire whose queue item can never be delivered ends failed or paused, never running."
    covers:
      tests: [TestAutomation_TargetDeleted_FiringNotLeftRunning]
      mutations: [M_UNDELIVERABLE]
tests:
  - name: TestAutomation_TargetExistingChat_KeepsStickyProfile_OnDelivery
    run: "go test ./cmd/smind/ -run '^TestAutomation_TargetExistingChat_KeepsStickyProfile_OnDelivery$' -count=1"
    timeoutSec: 300
  - name: TestAutomation_TargetExistingChat_HumanOnly_CreateAndRetarget
    run: "go test ./internal/wsapi/ -run '^TestAutomation_TargetExistingChat_HumanOnly_CreateAndRetarget$' -count=1"
    timeoutSec: 300
  - name: TestAutomation_TargetDeleted_FiringNotLeftRunning
    run: "go test ./cmd/smind/ -run '^TestAutomation_TargetDeleted_FiringNotLeftRunning$' -count=1"
    timeoutSec: 300
mutations:
  - id: M_STICKY
    file: cmd/smind/automation_wire.go
    change: "perm = taskrunner.PermissionSettings{Mode: prof.PermissionMode, AutoAccept: prof.AutoAccept} => perm = taskrunner.PermissionSettings{Mode: last.PermissionMode, AutoAccept: last.AutoAccept}"
    expectFail: [TestAutomation_TargetExistingChat_KeepsStickyProfile_OnDelivery]
  - id: M_HUMANONLY_CREATE
    file: internal/wsapi/automations.go
    change: "if d.Target != nil && (rc == nil || rc.runScoped) { => if false && d.Target != nil && (rc == nil || rc.runScoped) {"
    expectFail: [TestAutomation_TargetExistingChat_HumanOnly_CreateAndRetarget]
  - id: M_HUMANONLY_UPDATE
    file: internal/wsapi/automations.go
    change: "if p.Target != nil && (rc == nil || rc.runScoped) { => if false && p.Target != nil && (rc == nil || rc.runScoped) {"
    expectFail: [TestAutomation_TargetExistingChat_HumanOnly_CreateAndRetarget]
  - id: M_UNDELIVERABLE
    file: cmd/smind/automation_wire.go
    change: "if gone { => if gone && false {"
    expectFail: [TestAutomation_TargetDeleted_FiringNotLeftRunning]
commands:
  - id: C1
    run: "gofmt -l cmd/smind/automation_wire.go internal/wsapi/automations.go"
    timeoutSec: 120
writeScope:
  paths: []
limits: { budgetUsd: 1.5, maxMinutes: 30 }
---
