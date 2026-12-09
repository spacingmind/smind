---
v: 1
milestone: "AST layering test for load-bearing internal package seams (#1411)"
base: origin/develop
planRef: "#1411"
acs:
  - id: AC1
    text: "A table of forbidden import edges, each with a written reason, checked on non-test sources."
    covers: { tests: [TestImportBoundaries_current_tree_clean, TestImportBoundaries_fixture_violation_reported] }
  - id: AC2
    text: "Existing violations are on a shrinking baseline; a new edge fails the test naming the fix."
    covers: { tests: [TestImportBoundaries_current_tree_clean, TestImportBoundaries_baseline_only_shrinks] }
  - id: AC3
    text: "Every table row is exercised by a fixture that violates it."
    covers: { tests: [TestImportBoundaries_fixture_violation_reported] }
  - id: AC4
    text: "docs/architecture.md lists the enforced seams."
    covers: { commands: [C1] }
tests:
  - { name: TestImportBoundaries_current_tree_clean, run: "go test ./internal/hygiene -run TestImportBoundaries_current_tree_clean -count=1", timeoutSec: 300 }
  - { name: TestImportBoundaries_fixture_violation_reported, run: "go test ./internal/hygiene -run TestImportBoundaries_fixture_violation_reported -count=1", timeoutSec: 300 }
  - { name: TestImportBoundaries_baseline_only_shrinks, run: "go test ./internal/hygiene -run TestImportBoundaries_baseline_only_shrinks -count=1", timeoutSec: 300 }
commands:
  - { id: C1, run: "grep -q \"Import boundaries\" docs/architecture.md" }
mutations:
  - id: M1
    file: internal/steward/seat.go
    change: "a load-bearing package grows a forbidden transport import"
    find: "package steward\n"
    replace: "package steward\n\nimport _ \"github.com/spacingmind/smind/internal/wsapi\"\n"
    expectFail: [TestImportBoundaries_current_tree_clean]
writeScope:
  paths: [internal/hygiene/import_boundaries_test.go, internal/hygiene/testdata/import-boundaries-baseline.txt, docs/architecture.md, docs/testing.md, docs/plans/active/1411-ast-layering.contract.md]
---
