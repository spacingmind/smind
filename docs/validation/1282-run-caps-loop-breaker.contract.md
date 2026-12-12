---
v: 1
milestone: '#1282 plugin profile run caps, repeat-loop breaker, exchange cap (size M)'
base: origin/develop
planRef: https://github.com/spacingmind/smind/issues/1282
acs:
  - id: AC1
    text: A plugin profile file may set maxTurns and budgetUsd; they load into the owned profile, and a value below the profile create ceilings (maxTurns >= 1, budgetUsd > 0) rejects the plugin at install.
    covers: {tests: [TestPluginProfile_CapsLoaded_WithCeilings], mutations: [plugincaps]}
  - id: AC2
    text: With orchestration.loopRepeats set, a run whose finished tool calls repeat the same (tool, args, result) that many times is stopped with stop reason loop_detected; unconfigured, nothing changes.
    covers: {tests: [TestRun_RepeatedToolCall_StopsLoopDetected, TestRun_RepeatedToolCall_OffByDefault, TestRun_PartialResultUpdates_NotRepeats], mutations: [loop, partial]}
  - id: AC3
    text: With orchestration.maxParentChildExchanges set, the send past the cap between one parent and child is refused; siblings and the off state are free; a refused or held send gives its exchange back.
    covers: {tests: [TestTree_ParentChildExchangeCap_Enforced, TestRunStart_AgentExchangeCap_CountsHumanSourcedSend], mutations: [exchange, handler, refund]}
  - id: SCOPE
    text: Review every changed file; all new settings are config-file only and default off, and no merge or permission policy changes.
    covers: {commands: [diff]}
tests:
  - name: TestPluginProfile_CapsLoaded_WithCeilings
    run: go test ./internal/plugins -run TestPluginProfile_CapsLoaded_WithCeilings -count=1
  - name: TestRun_RepeatedToolCall_StopsLoopDetected
    run: go test ./internal/runs -run TestRun_RepeatedToolCall_StopsLoopDetected -count=1
  - name: TestRun_RepeatedToolCall_OffByDefault
    run: go test ./internal/runs -run TestRun_RepeatedToolCall_OffByDefault -count=1
  - name: TestRun_PartialResultUpdates_NotRepeats
    run: go test ./internal/runs -run TestRun_PartialResultUpdates_NotRepeats -count=1
  - name: TestTree_ParentChildExchangeCap_Enforced
    run: go test ./internal/runs -run TestTree_ParentChildExchangeCap_Enforced -count=1
  - name: TestRunStart_AgentExchangeCap_CountsHumanSourcedSend
    run: go test ./internal/wsapi -run TestRunStart_AgentExchangeCap_CountsHumanSourcedSend -count=1
mutations:
  - id: plugincaps
    file: internal/plugins/contrib.go
    find: 'MaxTurns: ps.MaxTurns, BudgetUSD: ps.BudgetUSD,'
    replace: ''
    expectFail: [TestPluginProfile_CapsLoaded_WithCeilings]
  - id: loop
    file: internal/runs/loopguard.go
    find: 'return n >= cfg.repeats'
    replace: 'return false'
    expectFail: [TestRun_RepeatedToolCall_StopsLoopDetected]
  - id: exchange
    file: internal/runs/loopguard.go
    find: 'if int64(c.n[key]) >= limit {'
    replace: 'if false {'
    expectFail: [TestTree_ParentChildExchangeCap_Enforced]
  - id: handler
    file: internal/wsapi/handlers.go
    find: 'p.Source == store.ChatQueueSourceAgent || (rc != nil && rc.runScoped)'
    replace: 'p.Source == store.ChatQueueSourceAgent'
    expectFail: [TestRunStart_AgentExchangeCap_CountsHumanSourcedSend]
  - id: refund
    file: internal/wsapi/handlers.go
    find: 'if !exchangeDelivered {'
    replace: 'if !exchangeDelivered && false {'
    expectFail: [TestRunStart_AgentExchangeCap_CountsHumanSourcedSend]
  - id: partial
    file: internal/runs/loopguard.go
    find: 'sig.result = e.ToolResult'
    replace: '_ = e.ToolResult'
    expectFail: [TestRun_PartialResultUpdates_NotRepeats]
commands:
  - id: diff
    run: git diff origin/develop --stat
writeScope:
  paths: [internal/plugins, internal/profiles, internal/runs, internal/config, internal/wsapi, cmd/smind, docs]
limits: {budgetUsd: 5, maxMinutes: 25}
---

Size M. Spec: #1282, part of #1225. The Lead is on a non-free model; validation is
required because the item is size M.
