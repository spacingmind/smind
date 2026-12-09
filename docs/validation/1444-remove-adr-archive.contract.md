---
v: 1
milestone: "#1444 remove legacy ADR archive, retired plans, and adr skill"
base: origin/develop
planRef: "#1444"
acs:
  - id: AC1
    text: "Legacy ADR archive, retired plans directory, and the adr skill are gone; skills lock/symlinks consistent."
    covers:
      commands: [ac1-paths-gone]
  - id: AC2
    text: "git grep for removed legacy doc paths returns only the docs/README.md history note."
    covers:
      commands: [ac2-readme-note]
  - id: AC3
    text: "Affected tests, lint, and docs-site build/link check pass."
    covers:
      tests: [hygiene, config, store-migrate, codex, steward-digest, wsapi-steward-collect]
      commands: [ac3-mobile-filter]
  - id: AC4
    text: "AGENTS.md rule (d) tells agents how to raise an architecture question (Proposals Discussion) without the adr skill."
    covers:
      commands: [ac4-agents-rule]
tests:
  - name: hygiene
    run: "go test ./internal/hygiene -count=1 -run TestPublicText -timeout 300s"
    timeoutSec: 300
  - name: config
    run: "go test ./internal/config -count=1 -timeout 300s"
    timeoutSec: 300
  - name: store-migrate
    run: "go test ./internal/store -count=1 -run TestMigrate_AddsApprovalPolicyToPreExistingRunsTable -timeout 120s"
    timeoutSec: 120
  - name: codex
    run: "go test ./internal/codex -count=1 -run TestClient -timeout 300s"
    timeoutSec: 300
  - name: steward-digest
    run: "go test ./internal/steward -run TestDigest_TestsChangedRatio -count=1 -timeout 300s"
    timeoutSec: 300
  - name: wsapi-steward-collect
    run: "go test ./internal/wsapi -run TestStewardCollect_TwoAxisSpecInputs -count=1 -timeout 300s"
    timeoutSec: 300
mutations: []
commands:
  - id: ac1-paths-gone
    run: "test ! -e docs/decisions -a ! -e docs/plans -a ! -e .agents/skills/adr -a ! -e .claude/skills/adr"
    timeoutSec: 30
  - id: ac2-readme-note
    run: "grep -n 'removed on 2026-12-09' docs/README.md"
    timeoutSec: 60
  - id: ac4-agents-rule
    run: "grep -q Proposals AGENTS.md"
    timeoutSec: 30
  - id: ac3-mobile-filter
    run: "sh scripts/mobile-check-filter_test.sh"
    timeoutSec: 60
---
# 1444 remove legacy ADR archive, retired plans, and adr skill

Scope: delete the frozen ADR archive, retired plans directory, and the adr skill; update AGENTS.md, docs README, skills, hygiene/docs-site tests, and concrete path references per issue #1444. Code comments citing ADR-NNNN remain. Keep docs/validation/ and docs/research/local/.
