---
v: 1
milestone: "ADR-0064 Wave 2.2: Popover and HoverCard on Astryx behind the same exports"
base: origin/wave/astryx
planRef: docs/plans/active/astryx-wave2.md
acs:
  - id: AC1
    text: "The popover opens and closes, returns focus to its trigger, and keeps its old surface classes (bg-popover, border, shadow-md, rounded-md, p-3, w-72)."
    covers: { tests: [popover_opens_closes_and_returns_focus_to_the_trigger, popover_surface_keeps_the_old_classes], frames: [] }
  - id: AC2
    text: "No aria-live region survives in the popover."
    covers: { tests: [popover_leaves_no_live_region_that_defeats_aria_hidden], frames: [] }
  - id: AC3
    text: "A Radix overlay opened from inside the popover portals into it (it is a top-layer element)."
    covers: { tests: [popover_nested_radix_overlay_portals_into_the_popover], frames: [] }
  - id: AC4
    text: "The hover card opens after its delay, stays open while the pointer is on the card, and keeps its old surface classes."
    covers: { tests: [hover_card_opens_after_the_delay_and_stays_open_on_the_card, hover_card_surface_keeps_the_old_classes], frames: [] }
  - id: AC5
    text: "In the real app the popover and hover card surfaces have the computed background, border, radius, padding, shadow and width of the pre-migration build, light and dark."
    covers: { tests: [W2-04-popover-surface], frames: [] }
  - id: AC6
    text: "Nothing else regresses."
    covers: { tests: [], frames: [], commands: [C1, C2, C3] }
tests:
  - { name: popover_opens_closes_and_returns_focus_to_the_trigger, run: "cd web/packages/ui && bunx vitest run src/components/ui/popover.test.tsx -t popover_opens_closes_and_returns_focus_to_the_trigger", timeoutSec: 900 }
  - { name: popover_surface_keeps_the_old_classes, run: "cd web/packages/ui && bunx vitest run src/components/ui/popover.test.tsx -t popover_surface_keeps_the_old_classes", timeoutSec: 900 }
  - { name: popover_leaves_no_live_region_that_defeats_aria_hidden, run: "cd web/packages/ui && bunx vitest run src/components/ui/popover.test.tsx -t popover_leaves_no_live_region_that_defeats_aria_hidden", timeoutSec: 900 }
  - { name: popover_nested_radix_overlay_portals_into_the_popover, run: "cd web/packages/ui && bunx vitest run src/components/ui/popover.test.tsx -t popover_nested_radix_overlay_portals_into_the_popover", timeoutSec: 900 }
  - { name: hover_card_opens_after_the_delay_and_stays_open_on_the_card, run: "cd web/packages/ui && bunx vitest run src/components/ui/hover-card.test.tsx -t hover_card_opens_after_the_delay_and_stays_open_on_the_card", timeoutSec: 900 }
  - { name: hover_card_surface_keeps_the_old_classes, run: "cd web/packages/ui && bunx vitest run src/components/ui/hover-card.test.tsx -t hover_card_surface_keeps_the_old_classes", timeoutSec: 900 }
  - { name: W2-04-popover-surface, run: "cd web/packages/ui && bun run build && cd ../../.. && go build -o bin/smind ./cmd/smind && cd web/e2e && E2E_FULL=1 PW_CHROMIUM_PATH=$HOME/Library/Caches/ms-playwright/chromium-1148/chrome-mac/Chromium.app/Contents/MacOS/Chromium bunx playwright test specs/astryx-w2-popover.spec.ts", timeoutSec: 1200 }
mutations:
  - { id: M1, file: web/packages/ui/src/components/ui/popover.tsx, change: "the live-region cleanup is removed", expectFail: [popover_leaves_no_live_region_that_defeats_aria_hidden] }
  - { id: M2, file: web/packages/ui/src/components/ui/popover.tsx, change: "bg-popover is removed from the surface className", expectFail: [popover_surface_keeps_the_old_classes, W2-04-popover-surface] }
  - { id: M3, file: web/packages/ui/src/components/ui/popover.tsx, change: "the OverlayContainerProvider around the content is removed", expectFail: [popover_nested_radix_overlay_portals_into_the_popover] }
frames: []
commands:
  - { id: C1, run: "cd web/packages/ui && bunx tsc -b", timeoutSec: 900 }
  - { id: C2, run: "cd web/packages/ui && bun run test", timeoutSec: 1800 }
  - { id: C3, run: "go test ./internal/hygiene/ -count=1", timeoutSec: 900 }
limits: { budgetUsd: 3, maxMinutes: 50 }
---

# Popover and HoverCard validation contract

Spec: `docs/plans/active/astryx-wave2.md` (2.2). Frames are opened by the Lead; the validator checks tests, mutations and commands.
