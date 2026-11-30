---
v: 1
milestone: "ADR-0064 Wave 3B: Select and Radix/CVA removal"
base: origin/wave/astryx
planRef: docs/plans/active/astryx-wave3b.md
acs:
  - id: AC1
    text: "Select preserves compound API, controlled state, labels, keyboard selection, focus return, and nested overlays."
    covers: { tests: [select_keyboard_selection_and_rich_label, select_controlled_placeholder_and_portal, W3B-01, W3B-02], frames: [] }
  - id: AC2
    text: "Retired UI packages are absent; shared composition and custom dialogs preserve behavior."
    covers: { tests: [slot_composes_handlers_styles_and_refs, slot_keeps_parent_handler_when_child_handler_is_undefined, dialog_open_autofocus_runs_once_per_open, W3B-03], frames: [] }
  - id: AC3
    text: "Drift guard and measured bundle ratchet are enforced; ADR records residual final-budget gap."
    covers: { tests: [forbids_retired_ui_imports_and_astryx_barrels], commands: [C2], frames: [] }
  - id: AC4
    text: "Repository verification and relevant four-project browser checks pass; outstanding real-window and human visual evidence is explicit."
    covers: { commands: [C1, C3, C4], tests: [], frames: [] }
tests:
  - { name: dialog_open_autofocus_runs_once_per_open, run: "cd web/packages/ui && bun run test -- src/components/ui/dialog.test.tsx -t dialog_open_autofocus_runs_once_per_open", timeoutSec: 900 }
  - { name: select_keyboard_selection_and_rich_label, run: "cd web/packages/ui && bun run test -- src/components/ui/select.test.tsx", timeoutSec: 900 }
  - { name: select_controlled_placeholder_and_portal, run: "cd web/packages/ui && bun run test -- src/components/ui/select.test.tsx", timeoutSec: 900 }
  - { name: slot_composes_handlers_styles_and_refs, run: "cd web/packages/ui && bun run test -- src/components/ui/slot.test.tsx", timeoutSec: 900 }
  - { name: slot_keeps_parent_handler_when_child_handler_is_undefined, run: "cd web/packages/ui && bun run test -- src/components/ui/slot.test.tsx", timeoutSec: 900 }
  - { name: forbids_retired_ui_imports_and_astryx_barrels, run: "cd web/packages/ui && bun run test -- src/lib/astryx-drift.test.ts", timeoutSec: 900 }
  - { name: W3B-01, run: "cd web/e2e && E2E_FULL=1 bunx playwright test specs/astryx-w3b-select.spec.ts -g W3B-01", timeoutSec: 900 }
  - { name: W3B-02, run: "cd web/e2e && E2E_FULL=1 bunx playwright test specs/astryx-w3b-select.spec.ts -g W3B-02", timeoutSec: 900 }
  - { name: W3B-03, run: "cd web/e2e && E2E_FULL=1 bunx playwright test specs/astryx-w3b-select.spec.ts -g W3B-03", timeoutSec: 900 }
mutations: []
frames: []
commands:
  - { id: C1, run: "GOMAXPROCS=2 TMPDIR=/tmp VITEST_MAX_WORKERS=4 GOFLAGS=-p=1 task test", timeoutSec: 5400 }
  - { id: C2, run: "cd web/packages/ui && bun run build:hosted", timeoutSec: 900 }
  - { id: C3, run: "cd web/packages/ui && bun run build:desktop", timeoutSec: 900 }
  - { id: C4, run: "GOMAXPROCS=2 TMPDIR=/tmp task lint", timeoutSec: 1800 }
limits: { budgetUsd: 3, maxMinutes: 90 }
---

# Wave 3B validation contract

Browser frames are supporting evidence. ADR-0064's real-window captures and human light/dark comparison remain separate merge gates.
