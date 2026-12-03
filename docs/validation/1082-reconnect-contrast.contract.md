---
v: 1
milestone: reconnect-contrast
base: origin/develop
planRef: '#1082'
acs:
  - id: AC-CONTRAST
    text: Reconnect status text uses its rendered token pair and reaches WCAG AA 4.5 on light and dark with no literal colors.
    covers:
      tests: [reconnect_status_contrast]
      mutations: [low-contrast]
tests:
  - name: reconnect_status_contrast
    run: cd web/packages/ui && bun run test src/hosted/hosted-app.test.tsx src/lib/contrast-tokens.test.ts src/components/pair/relay-status-card.test.tsx
    timeoutSec: 120
mutations:
  - id: low-contrast
    file: web/packages/ui/src/index.css
    change: In each theme separately, set the foreground token used by the reconnect status text equal to its background token. Restore after observing the reconnect contrast test fail. Do not introduce color literals.
    expectFail: [reconnect_status_contrast]
commands:
  - id: lint
    run: task lint
    timeoutSec: 240
writeScope:
  paths: [web/packages/ui/src, docs/ui.md, docs/remote-access.md]
limits:
  maxMinutes: 30
  budgetUsd: 1.5
---
Size S (3): scope 1, PR 1, risk 0, decisions 0, verification 1.
Spec: #1082 supplies the acceptance criteria; this milestone completes only its remaining contrast criterion. Use existing tokenContrast helpers and bind the regression to the actual rendered reconnect status classes and card surface, including inherited/child overrides. Fix tokens only if measured contrast fails. No reconnect behavior changes or hard-coded color literals. Existing browser journeys and hosted bundle ratchet remain regression checks.
Validator: immediately cd into your own absolute scratch worktree, verify pwd and git rev-parse HEAD before any test or read. Never run checks in the Lead or Peer's worktree. All evidence belongs under ~/.smind/dogfood. Export TMPDIR=/Volumes/SN7100/Coding/.local/tmp GOMAXPROCS=4. Give Go tests an isolated temporary SMIND_HOME. One heavy command at a time, with a timeout.
