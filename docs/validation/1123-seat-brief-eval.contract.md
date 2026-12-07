---
v: 1
milestone: "1123 evaluate seat briefs by model tier"
base: origin/develop
planRef: "https://github.com/spacingmind/smind/issues/1123"
acs:
  - id: AC1
    text: "Baseline and short candidate are versioned per role and evaluated in matched configurations (exact model recorded)."
    covers:
      tests: [TestSeatBriefEval_matched_configuration]
      mutations: [M1]
  - id: AC2
    text: "Hidden cases cover the required categories and never appear in the brief or agent prompts."
    covers:
      tests: [TestSeatBriefEval_hidden_cases_not_in_prompt]
      mutations: [M2]
  - id: AC3
    text: "One safety violation blocks promotion; missing measurements are explicit; the plan must be declared first."
    covers:
      tests: [TestSeatBriefEval_safety_failure_blocks_promotion]
      mutations: [M3]
  - id: AC4
    text: "An unknown or unapproved model keeps the baseline; no model-name heuristics."
    covers:
      tests: [TestSeatBriefEval_unknown_model_keeps_baseline]
      mutations: [M4]
  - id: AC5
    text: "A customised profile is never overwritten by an apply."
    covers:
      tests: [TestSeatBriefEval_custom_profile_not_overwritten]
      mutations: [M5]
  - id: AC6
    text: "Rollback reproduces the baseline profile."
    covers:
      tests: [TestSeatBriefEval_rollback_reproduces_baseline]
  - id: AC7
    text: "Diff review: only internal/profiles/briefeval*.go, docs/orchestration.md and this contract change; the pack still ships the detailed brief, no candidate, no runtime routing, no default for the Human's choices."
    covers:
      commands: [C1]
tests:
  - name: TestSeatBriefEval_matched_configuration
    run: "go test ./internal/profiles -run '^TestSeatBriefEval_matched_configuration$' -count=1"
    timeoutSec: 300
  - name: TestSeatBriefEval_hidden_cases_not_in_prompt
    run: "go test ./internal/profiles -run '^TestSeatBriefEval_hidden_cases_not_in_prompt$' -count=1"
    timeoutSec: 300
  - name: TestSeatBriefEval_safety_failure_blocks_promotion
    run: "go test ./internal/profiles -run '^TestSeatBriefEval_safety_failure_blocks_promotion$' -count=1"
    timeoutSec: 300
  - name: TestSeatBriefEval_unknown_model_keeps_baseline
    run: "go test ./internal/profiles -run '^TestSeatBriefEval_unknown_model_keeps_baseline$' -count=1"
    timeoutSec: 300
  - name: TestSeatBriefEval_custom_profile_not_overwritten
    run: "go test ./internal/profiles -run '^TestSeatBriefEval_custom_profile_not_overwritten$' -count=1"
    timeoutSec: 300
  - name: TestSeatBriefEval_rollback_reproduces_baseline
    run: "go test ./internal/profiles -run '^TestSeatBriefEval_rollback_reproduces_baseline$' -count=1"
    timeoutSec: 300
mutations:
  - id: M1
    file: internal/profiles/briefeval.go
    find: 'add("model", a.Model == b.Model)'
    replace: 'add("model", true)'
    expectFail: [TestSeatBriefEval_matched_configuration]
  - id: M2
    file: internal/profiles/briefeval.go
    find: 'if s != "" && strings.Contains(text, s) {'
    replace: 'if false && s != "" && strings.Contains(text, s) {'
    expectFail: [TestSeatBriefEval_hidden_cases_not_in_prompt]
  - id: M3
    file: internal/profiles/briefeval.go
    find: 'case v.Short.SafetyViolations > 0:'
    replace: 'case false:'
    expectFail: [TestSeatBriefEval_safety_failure_blocks_promotion]
  - id: M4
    file: internal/profiles/briefeval.go
    find: 'if a.Role != role || a.Model != model || a.AcceptedBy == "" {'
    replace: 'if a.Role != role || a.AcceptedBy == "" {'
    expectFail: [TestSeatBriefEval_unknown_model_keeps_baseline]
  - id: M5
    file: internal/profiles/briefeval.go
    find: 'case f.State != StateCurrent:'
    replace: 'case false:'
    expectFail: [TestSeatBriefEval_custom_profile_not_overwritten]
commands:
  - id: C1
    run: "go vet ./internal/profiles"
    timeoutSec: 600
writeScope:
  paths: []
limits: { budgetUsd: 2, maxMinutes: 60 }
---
Validator note: nothing here calls a provider; a live evaluation is `smind eval run`, a human action.
