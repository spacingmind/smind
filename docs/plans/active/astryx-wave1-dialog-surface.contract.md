---
v: 1
milestone: "ADR-0064 Wave 1: every dialog keeps the surface it had (background, border, shadow)"
base: origin/wave/astryx
planRef: docs/plans/active/astryx-wave1.md
acs:
  - id: AC1
    text: "The dialog surface is the page background colour with a 1px border and a shadow, light and dark (the Astryx default is a whiter fill with no border)."
    covers: { tests: [dialog_surface_keeps_the_background_border_and_shadow_the_radix_dialog_had, W1-03-dialog-surface], frames: [] }
  - id: AC2
    text: "Nothing else regresses: typecheck, unit suite, hygiene."
    covers: { tests: [], frames: [], commands: [C1, C2, C3] }
tests:
  - { name: dialog_surface_keeps_the_background_border_and_shadow_the_radix_dialog_had, run: "cd web/packages/ui && bunx vitest run src/components/ui/dialog.test.tsx -t dialog_surface_keeps_the_background_border_and_shadow_the_radix_dialog_had", timeoutSec: 900 }
  - { name: W1-03-dialog-surface, run: "cd web/packages/ui && bun run build && cd ../../.. && go build -o bin/smind ./cmd/smind && cd web/e2e && E2E_FULL=1 PW_CHROMIUM_PATH=$HOME/Library/Caches/ms-playwright/chromium-1148/chrome-mac/Chromium.app/Contents/MacOS/Chromium bunx playwright test specs/astryx-w1-add-project-button.spec.ts -g W1-03", timeoutSec: 1200 }
mutations:
  - { id: M1, file: web/packages/ui/src/components/ui/dialog.tsx, change: "bg-background, border and shadow-md are removed from the dialog className", expectFail: [dialog_surface_keeps_the_background_border_and_shadow_the_radix_dialog_had, W1-03-dialog-surface] }
frames: []
commands:
  - { id: C1, run: "cd web/packages/ui && bunx tsc -b", timeoutSec: 900 }
  - { id: C2, run: "cd web/packages/ui && bun run test", timeoutSec: 1800 }
  - { id: C3, run: "go test ./internal/hygiene/ -count=1", timeoutSec: 900 }
limits: { budgetUsd: 2, maxMinutes: 40 }
---

# Dialog surface validation contract

Found in the review of the Checkbox frames: the dialog surface had become `rgb(255,255,255)` / `rgb(32,32,32)` with no border (Astryx's default) instead of the page background `rgb(248,248,248)` / `rgb(22,22,22)` with `border` and `shadow-md`, so our own controls (whose fill is the page background) looked grey inside it. The computed values after the fix equal those of the pre-migration build in light and dark. Full e2e, four projects: 531 passed, 0 failed.
