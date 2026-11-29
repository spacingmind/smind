---
v: 1
milestone: "ADR-0064 Wave 2 (urgent fix): Radix overlays opened inside a dialog portal into it"
base: origin/wave/astryx
planRef: docs/decisions/0064-migrate-web-and-desktop-ui-to-astryx.md
acs:
  - id: AC1
    text: "Select, dropdown menu and popover content opened from inside a dialog render inside that dialog (its overlay-root node); outside a dialog they still portal to body."
    covers: { tests: [radix_overlays_opened_inside_a_dialog_portal_into_it, radix_overlays_outside_a_dialog_still_portal_to_body], frames: [] }
  - id: AC2
    text: "In the real app a select opened inside the New task dialog is visible above the dialog (a hit test at the list centre lands on the list) and an option can be chosen, in light and dark at 1280 and 390."
    covers: { tests: [W2-03-select-in-dialog], frames: [] }
  - id: AC3
    text: "Nothing else regresses."
    covers: { tests: [], frames: [], commands: [C1, C2, C3] }
tests:
  - { name: radix_overlays_opened_inside_a_dialog_portal_into_it, run: "cd web/packages/ui && bunx vitest run src/components/ui/overlay-container.test.tsx -t radix_overlays_opened_inside_a_dialog_portal_into_it", timeoutSec: 900 }
  - { name: radix_overlays_outside_a_dialog_still_portal_to_body, run: "cd web/packages/ui && bunx vitest run src/components/ui/overlay-container.test.tsx -t radix_overlays_outside_a_dialog_still_portal_to_body", timeoutSec: 900 }
  - { name: W2-03-select-in-dialog, run: "cd web/packages/ui && bun run build && cd ../../.. && go build -o bin/smind ./cmd/smind && cd web/e2e && E2E_FULL=1 PW_CHROMIUM_PATH=$HOME/Library/Caches/ms-playwright/chromium-1148/chrome-mac/Chromium.app/Contents/MacOS/Chromium bunx playwright test specs/astryx-w2-overlays.spec.ts", timeoutSec: 1200 }
mutations:
  - { id: M1, file: web/packages/ui/src/components/ui/select.tsx, change: "the SelectContent portal ignores the overlay container (container={(useOverlayContainer(), undefined)})", expectFail: [radix_overlays_opened_inside_a_dialog_portal_into_it, W2-03-select-in-dialog] }
  - { id: M2, file: web/packages/ui/src/components/ui/dropdown-menu.tsx, change: "the DropdownMenuContent portal ignores the overlay container", expectFail: [radix_overlays_opened_inside_a_dialog_portal_into_it] }
frames: []
commands:
  - { id: C1, run: "cd web/packages/ui && bunx tsc -b", timeoutSec: 900 }
  - { id: C2, run: "cd web/packages/ui && bun run test", timeoutSec: 1800 }
  - { id: C3, run: "go test ./internal/hygiene/ -count=1", timeoutSec: 900 }
limits: { budgetUsd: 3, maxMinutes: 50 }
---

# Overlay container validation contract

Found while starting Wave 2.2: our Dialog is a native `<dialog>` in the browser's top layer; a Radix overlay portalled to `<body>` painted under it, so every select, dropdown menu and popover opened from inside a dialog was invisible (present in the DOM). Wave 0 shipped this and no test saw it. Frames (light and dark, 1280 and 390, the select open in the New task dialog) are opened by the Lead.
