---
v: 1
milestone: "ADR-0064 Wave 1: the full cascade layer order is really first in the built index.html"
base: origin/wave/astryx
planRef: docs/plans/active/astryx-wave1.md
acs:
  - id: AC1
    text: "The built index.html has the full layer order as its first @layer statement; the Astryx plugin's own statement is gone."
    covers: { tests: [built_demo_has_the_layer_order_first, layer_order_must_be_the_first_layer_statement_in_the_built_index_html], frames: [] }
  - id: AC2
    text: "The build check refuses any other @layer statement before it, in the demo and the production check."
    covers: { tests: [layer_order_must_be_the_first_layer_statement_in_the_built_index_html], frames: [] }
  - id: AC3
    text: "Nothing else regresses: typecheck, the unit suite and the hygiene test pass."
    covers: { tests: [], frames: [], commands: [C1, C2, C3] }
tests:
  - { name: built_demo_has_the_layer_order_first, run: "cd web/packages/ui && bun run build:demo && rm -rf dist-demo", timeoutSec: 900 }
  - { name: layer_order_must_be_the_first_layer_statement_in_the_built_index_html, run: "cd web/packages/ui && node --test --test-name-pattern layer_order_must_be_the_first scripts/check-demo-build.test.mjs", timeoutSec: 600 }
mutations:
  - { id: M1, file: web/packages/ui/vite.config.ts, change: "the .filter that drops the plugin's astryx-css-layer-order is removed", expectFail: [built_demo_has_the_layer_order_first] }
  - { id: M2, file: web/packages/ui/scripts/check-demo-build.mjs, change: "layerOrderErrors always returns an empty list", expectFail: [layer_order_must_be_the_first_layer_statement_in_the_built_index_html] }
frames: []
commands:
  - { id: C1, run: "cd web/packages/ui && bunx tsc -b", timeoutSec: 900 }
  - { id: C2, run: "cd web/packages/ui && bun run test", timeoutSec: 1800 }
  - { id: C3, run: "go test ./internal/hygiene/ -count=1", timeoutSec: 900 }
limits: { budgetUsd: 2, maxMinutes: 40 }
---

# Layer order validation contract

Found while preparing Wave 1: the Astryx Vite plugin injects `@layer reset, astryx-base, astryx-theme, product;` first in `<head>`, so Tailwind's preflight sat above `astryx-base`. The Wave 0 wrappers hid it with Tailwind utilities on top; components used directly would not have. The full e2e suite (527 passed, 0 failed) and a before/after frame pair showed no visual change.
