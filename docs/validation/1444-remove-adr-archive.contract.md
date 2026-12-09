---
v: 1
milestone: "#1444 remove legacy ADR archive, docs/plans and adr skill"
base: origin/develop
planRef: "#1444"
acs:
  - id: AC1
    text: "docs/decisions/, docs/plans/ and the adr skill are gone, and skills-lock.json and the .claude/skills symlinks are consistent."
    covers:
      commands: [ac1-paths-gone]
  - id: AC2
    text: "git grep for docs/(decisions|plans)/ returns only the docs/README.md history note."
    covers:
      commands: [ac2-grep-only-readme]
  - id: AC3
    text: "Affected tests, lint, and docs-site build/link check pass."
    covers:
      tests: [hygiene, docs-site-test, config, store, codex]
      commands: [docs-site-build]
  - id: AC4
    text: "AGENTS.md rule (d) tells agents how to raise an architecture question (Proposals Discussion) without the adr skill."
    covers:
      commands: [ac4-agents-rule]
tests:
  - name: hygiene
    run: "go test ./internal/hygiene -count=1 -run TestPublicText -timeout 300s"
    timeoutSec: 300
  - name: docs-site-test
    run: "node --test docs-site/scripts/docs-site.test.mjs"
    timeoutSec: 120
  - name: config
    run: "go test ./internal/config -count=1 -timeout 300s"
    timeoutSec: 300
  - name: store
    run: "go test ./internal/store -count=1 -run TestMigrate -timeout 300s"
    timeoutSec: 300
  - name: codex
    run: "go test ./internal/codex -count=1 -run TestClient -timeout 300s"
    timeoutSec: 300
mutations: []
commands:
  - id: ac1-paths-gone
    run: "test ! -e docs/decisions -a ! -e docs/plans -a ! -e .agents/skills/adr -a ! -e .claude/skills/adr"
    timeoutSec: 30
  - id: ac2-grep-only-readme
    run: "git grep -nE docs/decisions/ -- docs/README.md"
    timeoutSec: 60
  - id: ac4-agents-rule
    run: "grep -q Proposals AGENTS.md"
    timeoutSec: 30
  - id: docs-site-build
    run: "npm --prefix docs-site run build"
    timeoutSec: 300
writeScope:
  - "docs/"
  - ".agents/skills/adr/"
  - ".claude/skills/"
  - "AGENTS.md"
  - "NOTICE"
  - ".gitignore"
  - ".github/workflows/"
  - "docs-site/"
  - "internal/hygiene/"
  - "internal/permpolicy/"
  - "internal/store/"
  - "internal/config/"
  - "internal/codex/"
  - "cmd/smind/"
  - "skills-lock.json"
  - "docs/validation/1444-remove-adr-archive.contract.md"
---
# 1444 remove legacy ADR archive, docs/plans and adr skill

Scope: delete docs/decisions/, docs/plans/, and the adr skill; update AGENTS.md, docs/README.md, skills, hygiene/docs-site tests, and concrete path references per issue #1444. Code comments citing ADR-NNNN remain. Keep docs/validation/ and docs/research/local/.
