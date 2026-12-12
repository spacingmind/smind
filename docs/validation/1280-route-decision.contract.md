---
v: 1
milestone: '#1280 structured routing decision (size M)'
base: origin/develop
planRef: https://github.com/spacingmind/smind/issues/1280
acs:
  - id: AC1
    text: task_send/run.start accept route {profile, reason, confidence}; it is stored on the run and shown in task.tree as run.route; an invalid route is refused.
    covers: {tests: [TestRoute_RecordedOnRun_ShownInTree, TestRoute_InvalidRoute_Rejected, TestMCPTaskSend_RouteRidesRunStart, TestRunRoute_ValidateAndRoundTrip], mutations: [persist, tree, validate]}
  - id: AC2
    text: With a confidence floor set, a route below it does not start the child and posts a question to the tree for the parent; at the floor, or with the floor off (the default), the child starts.
    covers: {tests: [TestRoute_BelowFloor_QueuesQuestionNotStart, TestRoute_FloorOff_StartsLowConfidence], mutations: [floor]}
  - id: AC3
    text: A fixture set of briefs with the expected profile is exported in the eval harness decision-case format.
    covers: {tests: [TestRoute_FixtureExport_ForEval]}
  - id: SCOPE
    text: Review every changed file; the floor is read from config only (no tool or RPC sets it), is off by default, and no existing field changes meaning.
    covers: {commands: [diff, floorsetters]}
tests:
  - name: TestRoute_RecordedOnRun_ShownInTree
    run: go test ./internal/wsapi -run '^TestRoute_RecordedOnRun_ShownInTree$' -count=1
  - name: TestRoute_InvalidRoute_Rejected
    run: go test ./internal/wsapi -run '^TestRoute_InvalidRoute_Rejected$' -count=1
  - name: TestRoute_BelowFloor_QueuesQuestionNotStart
    run: go test ./internal/wsapi -run '^TestRoute_BelowFloor_QueuesQuestionNotStart$' -count=1
  - name: TestRoute_FloorOff_StartsLowConfidence
    run: go test ./internal/wsapi -run '^TestRoute_FloorOff_StartsLowConfidence$' -count=1
  - name: TestRoute_FixtureExport_ForEval
    run: go test ./internal/eval -run '^TestRoute_FixtureExport_ForEval$' -count=1
  - name: TestMCPTaskSend_RouteRidesRunStart
    run: go test ./cmd/smind -run '^TestMCPTaskSend_RouteRidesRunStart$' -count=1
  - name: TestRunRoute_ValidateAndRoundTrip
    run: go test ./internal/store -run '^TestRunRoute_ValidateAndRoundTrip$' -count=1
mutations:
  - id: floor
    file: internal/wsapi/handlers.go
    find: 'floor > 0 && p.Route.Confidence < floor'
    replace: 'floor > 0 && p.Route.Confidence < floor && false'
    expectFail: [TestRoute_BelowFloor_QueuesQuestionNotStart]
  - id: persist
    file: internal/wsapi/handlers.go
    find: 'startOpts = append(startOpts, runs.WithRoute(*p.Route))'
    replace: '_ = runs.WithRoute'
    expectFail: [TestRoute_RecordedOnRun_ShownInTree]
  - id: tree
    file: internal/tasktree/tree.go
    find: 'Route: f.Route,'
    replace: ''
    expectFail: [TestRoute_RecordedOnRun_ShownInTree]
  - id: validate
    file: internal/store/run_route.go
    find: 'if !(r.Confidence >= 0 && r.Confidence <= 1) {'
    replace: 'if false {'
    expectFail: [TestRunRoute_ValidateAndRoundTrip]
commands:
  - id: diff
    run: git diff origin/develop --stat
  - id: floorsetters
    run: git grep -n 'SetRouteConfidenceFloor' -- internal cmd
writeScope:
  paths: [internal/store, internal/runs, internal/tasktree, internal/wsapi, internal/config, internal/eval, cmd/smind, docs]
limits: {budgetUsd: 5, maxMinutes: 25}
---

Size M. Spec: #1280, part of #1225. The Lead is on a non-free model; validation is
required because the item is size M.
`task_new` takes no route by decision (it starts no run); the PR body lists this.
The route confidence floor is the Human setting `orchestration.routeConfidenceFloor`.
