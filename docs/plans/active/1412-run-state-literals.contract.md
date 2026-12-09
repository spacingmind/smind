---
v: 1
milestone: "Run-state constants and raw-literal guard (#1412)"
base: origin/develop
acs:
  - id: AC1
    text: "No raw run-state literal in internal/runs outside the constants file, other than baselined wire/SQL uses."
    covers: { tests: [TestRunStateLiterals_none_outside_constants], frames: [] }
  - id: AC2
    text: "internal/hygiene test fails on a new raw literal and names the constant to use."
    covers: { tests: [TestRunStateLiterals_fixture_reported], frames: [] }
  - id: AC3
    text: "Baseline can only shrink."
    covers: { tests: [TestRunStateLiterals_baseline_only_shrinks], frames: [] }
  - id: AC4
    text: "No behaviour change (existing tests green, constants equal the old strings)."
    covers: { commands: [build], frames: [] }
tests:
  - { name: TestRunStateLiterals_none_outside_constants, run: "go test ./internal/hygiene -run TestRunStateLiterals_none_outside_constants -count=1", timeoutSec: 300 }
  - { name: TestRunStateLiterals_fixture_reported, run: "go test ./internal/hygiene -run TestRunStateLiterals_fixture_reported -count=1", timeoutSec: 300 }
  - { name: TestRunStateLiterals_baseline_only_shrinks, run: "go test ./internal/hygiene -run TestRunStateLiterals_baseline_only_shrinks -count=1", timeoutSec: 300 }
mutations:
  - { id: M1, file: internal/hygiene/run_state_literals_test.go, find: "counts[f.file]++", replace: "// counts[f.file]++", expectFail: [TestRunStateLiterals_none_outside_constants] }
commands:
  - { id: build, run: "go build ./...", timeoutSec: 300 }
writeScope:
  paths:
    - internal/hygiene
    - internal/runs
    - internal/wsapi
    - docs
---

Contract for #1412 run-state constants and raw-literal guard.
---