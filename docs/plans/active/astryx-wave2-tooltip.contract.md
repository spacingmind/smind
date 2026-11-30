---
v: 1
milestone: "ADR-0064 Wave 2.1: Tooltip on Astryx behind the same compound API"
base: origin/wave/astryx
planRef: docs/plans/active/astryx-wave2.md
acs:
  - id: AC1
    text: "Hover and keyboard focus open the tooltip; blur and Escape close it; an asChild trigger keeps the child element."
    covers: { tests: [tooltip_opens_on_focus_and_closes_on_blur_and_escape, tooltip_aschild_trigger_keeps_the_child_element, tooltip_click_right_after_hover_closes_it_before_react_has_rendered, W2-02-tooltip-click-closes], frames: [] }
  - id: AC2
    text: "Controlled open works and useMenuTooltip still drops a tooltip requested within 400 ms after a menu closed."
    covers: { tests: [tooltip_controlled_open_and_use_menu_tooltip_grace], frames: [] }
  - id: AC3
    text: "The surface keeps the old classes and, measured in Chromium, the same computed colours, radius and padding as the pre-migration build, light and dark."
    covers: { tests: [tooltip_surface_keeps_the_old_classes, W2-01-tooltip-surface], frames: [] }
  - id: AC4
    text: "No aria-live region survives in the tooltip."
    covers: { tests: [tooltip_leaves_no_live_region_that_defeats_aria_hidden], frames: [] }
  - id: AC5
    text: "Nothing else regresses: typecheck, unit suite, hygiene."
    covers: { tests: [], frames: [], commands: [C1, C2, C3] }
tests:
  - { name: tooltip_opens_on_focus_and_closes_on_blur_and_escape, run: "cd web/packages/ui && bunx vitest run src/components/ui/tooltip.test.tsx -t tooltip_opens_on_focus_and_closes_on_blur_and_escape", timeoutSec: 900 }
  - { name: tooltip_aschild_trigger_keeps_the_child_element, run: "cd web/packages/ui && bunx vitest run src/components/ui/tooltip.test.tsx -t tooltip_aschild_trigger_keeps_the_child_element", timeoutSec: 900 }
  - { name: tooltip_controlled_open_and_use_menu_tooltip_grace, run: "cd web/packages/ui && bunx vitest run src/components/ui/tooltip.test.tsx -t tooltip_controlled_open_and_use_menu_tooltip_grace", timeoutSec: 900 }
  - { name: tooltip_click_right_after_hover_closes_it_before_react_has_rendered, run: "cd web/packages/ui && bunx vitest run src/components/ui/tooltip.test.tsx -t tooltip_click_right_after_hover_closes_it_before_react_has_rendered", timeoutSec: 900 }
  - { name: W2-02-tooltip-click-closes, run: "cd web/packages/ui && bun run build && cd ../../.. && go build -o bin/smind ./cmd/smind && cd web/e2e && E2E_FULL=1 PW_CHROMIUM_PATH=$HOME/Library/Caches/ms-playwright/chromium-1148/chrome-mac/Chromium.app/Contents/MacOS/Chromium bunx playwright test specs/astryx-w2-tooltip.spec.ts -g W2-02", timeoutSec: 1200 }
  - { name: tooltip_surface_keeps_the_old_classes, run: "cd web/packages/ui && bunx vitest run src/components/ui/tooltip.test.tsx -t tooltip_surface_keeps_the_old_classes", timeoutSec: 900 }
  - { name: tooltip_leaves_no_live_region_that_defeats_aria_hidden, run: "cd web/packages/ui && bunx vitest run src/components/ui/tooltip.test.tsx -t tooltip_leaves_no_live_region_that_defeats_aria_hidden", timeoutSec: 900 }
  - { name: W2-01-tooltip-surface, run: "cd web/packages/ui && bun run build && cd ../../.. && go build -o bin/smind ./cmd/smind && cd web/e2e && E2E_FULL=1 PW_CHROMIUM_PATH=$HOME/Library/Caches/ms-playwright/chromium-1148/chrome-mac/Chromium.app/Contents/MacOS/Chromium bunx playwright test specs/astryx-w2-tooltip.spec.ts", timeoutSec: 1200 }
mutations:
  - { id: M1, file: web/packages/ui/src/components/ui/tooltip.tsx, change: "the live-region cleanup is removed", expectFail: [tooltip_leaves_no_live_region_that_defeats_aria_hidden] }
  - { id: M2, file: web/packages/ui/src/components/ui/tooltip.tsx, change: "bg-foreground and text-background are removed from the surface className", expectFail: [tooltip_surface_keeps_the_old_classes, W2-01-tooltip-surface] }
  - { id: M3, file: web/packages/ui/src/components/ui/tooltip.tsx, change: "the 400 ms menu-close grace in useMenuTooltip is removed", expectFail: [tooltip_controlled_open_and_use_menu_tooltip_grace] }
  - { id: M4, file: web/packages/ui/src/components/ui/tooltip.tsx, change: "setOpen no longer updates the latest-open ref synchronously (cur.open = next removed)", expectFail: [tooltip_click_right_after_hover_closes_it_before_react_has_rendered] }
frames: []
commands:
  - { id: C1, run: "cd web/packages/ui && bunx tsc -b", timeoutSec: 900 }
  - { id: C2, run: "cd web/packages/ui && bun run test", timeoutSec: 1800 }
  - { id: C3, run: "go test ./internal/hygiene/ -count=1", timeoutSec: 900 }
limits: { budgetUsd: 3, maxMinutes: 50 }
---

# Tooltip validation contract

Spec: `docs/plans/active/astryx-wave2.md` (2.1). Frames (light and dark, 1280 and 390, the tooltip open on a button) are opened by the Lead; the validator checks tests, mutations and commands.
