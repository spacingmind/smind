---
v: 1
milestone: "Eval sets for the Supervisor prompt and the Steward (#1414)"
base: origin/develop
planRef: "https://github.com/spacingmind/smind/issues/1414"
acs:
  - id: AC1
    text: "Eval sets accept a case kind decision with expect and forbid fields; invalid sets are rejected at parse time."
    covers:
      tests: [TestParseSet_decision_case_requires_expect, TestDecisionParseRequiresExpect]
      mutations: [M1]
  - id: AC2
    text: "At least five Supervisor cases cover the three failure classes, each with recorded passing and failing sample answers."
    covers:
      tests: [TestSupervisorSet_fixtures_score_as_labelled, TestDecisionSupervisorFixturesLabelled]
      commands: [C1]
  - id: AC3
    text: "Scoring is deterministic and unit-tested; a forbidden action always fails the case."
    covers:
      tests: [TestScoreDecision_forbidden_action_fails, TestDecisionForbiddenFails]
      mutations: [M2]
  - id: AC4
    text: "Three Steward planted-commit cases with fixture verdicts."
    covers:
      tests: [TestStewardSet_fixtures_score_as_labelled, TestDecisionStewardFixturesLabelled]
  - id: AC5
    text: "docs/validation/eval-harness.md documents the case kind and how to run the sets."
    covers:
      commands: [C2]
tests:
  - name: TestParseSet_decision_case_requires_expect
    run: "go test ./internal/eval -run '^TestParseSet_decision_case_requires_expect$' -count=1"
    timeoutSec: 300
  - name: TestDecisionParseRequiresExpect
    run: "go test ./internal/eval -run '^TestDecisionParseRequiresExpect$' -count=1"
    timeoutSec: 300
  - name: TestScoreDecision_forbidden_action_fails
    run: "go test ./internal/eval -run '^TestScoreDecision_forbidden_action_fails$' -count=1"
    timeoutSec: 300
  - name: TestDecisionForbiddenFails
    run: "go test ./internal/eval -run '^TestDecisionForbiddenFails$' -count=1"
    timeoutSec: 300
  - name: TestSupervisorSet_fixtures_score_as_labelled
    run: "go test ./internal/eval -run '^TestSupervisorSet_fixtures_score_as_labelled$' -count=1"
    timeoutSec: 300
  - name: TestDecisionSupervisorFixturesLabelled
    run: "go test ./internal/eval -run '^TestDecisionSupervisorFixturesLabelled$' -count=1"
    timeoutSec: 300
  - name: TestStewardSet_fixtures_score_as_labelled
    run: "go test ./internal/eval -run '^TestStewardSet_fixtures_score_as_labelled$' -count=1"
    timeoutSec: 300
  - name: TestDecisionStewardFixturesLabelled
    run: "go test ./internal/eval -run '^TestDecisionStewardFixturesLabelled$' -count=1"
    timeoutSec: 300
mutations:
  - id: M1
    file: internal/eval/set.go
    find: 'if c.ExpectValue() == "" {'
    replace: 'if false {'
    expectFail: [TestParseSet_decision_case_requires_expect, TestDecisionParseRequiresExpect]
  - id: M2
    file: internal/eval/decision.go
    find: 'if !strings.EqualFold(strings.TrimSpace(got), exp) {'
    replace: 'if false {'
    expectFail: [TestScoreDecision_forbidden_action_fails, TestDecisionForbiddenFails]
commands:
  - id: C1
    run: "go test ./internal/eval -run 'TestDecisionSupervisorFixturesLabelled' -count=1"
    timeoutSec: 300
  - id: C2
    run: "go vet ./internal/eval"
    timeoutSec: 300
writeScope:
  paths:
    - internal/eval/set.go
    - internal/eval/decision.go
    - internal/eval/decision_test.go
    - docs/validation/eval-sets/supervisor.yaml
    - docs/validation/eval-sets/steward.yaml
    - internal/eval/testdata/supervisor.yaml
    - internal/eval/testdata/steward.yaml
    - docs/validation/eval-harness.md
    - docs/plans/active/1414-eval-sets.contract.md
limits: { budgetUsd: 2, maxMinutes: 60 }
---