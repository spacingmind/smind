---
v: 1
milestone: "1070 F4: provider-instance window change publishes provider.updated"
base: origin/develop
planRef: "#1070"
acs:
  - id: AC1
    text: "A provider-instance (cached plan) window change arms a single timer at the earliest pending edge and publishes provider.updated exactly once when it passes; no publish early, no repeat on a second tick, no fetch across the edge."
    covers:
      tests: [TestProviderWindowEdgePublishesOneProviderUpdated]
      mutations: [M1, M2]
  - id: AC2
    text: "seed records the initial signature without publishing before clients connect; close stops the timer; the timer callback runs under the crash guard."
    covers:
      tests: [TestProviderWindowEdgePublishesOneProviderUpdated]
  - id: AC3
    text: "A completed provider-usage fetch that crosses an exhaustion edge refreshes picker gates."
    covers:
      tests: [TestProviderWindowEdgePublishesOneProviderUpdated]
tests:
  - name: TestProviderWindowEdgePublishesOneProviderUpdated
    run: "TMPDIR=/Volumes/SN7100/Coding/.local/tmp GOMAXPROCS=4 go test -p 2 ./internal/wsapi -run '^TestProviderWindowEdgePublishesOneProviderUpdated$' -count=1"
    timeoutSec: 300
mutations:
  - id: M1
    file: internal/wsapi/provider_gate.go
    change: "make armEdgeLocked a no-op (return immediately) so no window-edge timer is ever armed"
    expectFail: [TestProviderWindowEdgePublishesOneProviderUpdated]
  - id: M2
    file: internal/wsapi/provider_gate.go
    change: "drop the fold of *e.Gate.Until in snapshot so no gate's own Until (including the provider-instance window) arms an edge timer"
    expectFail: [TestProviderWindowEdgePublishesOneProviderUpdated]
commands:
  - id: C1
    run: "go vet ./internal/wsapi/ && test -z \"$(gofmt -l internal/wsapi/provider_gate.go)\""
    timeoutSec: 300
  - id: C2
    run: "TMPDIR=/Volumes/SN7100/Coding/.local/tmp GOMAXPROCS=4 go test -p 2 ./internal/wsapi/"
    timeoutSec: 1800
writeScope:
  paths: []
limits: { budgetUsd: 2, maxMinutes: 60 }
---