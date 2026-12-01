---
v: 1
milestone: "ADR-0064 Wave 3A: Sheet on Astryx Dialog; Tabs, Separator, ScrollArea, SegmentedControl, Sidebar off radix-ui"
base: origin/wave/astryx
planRef: docs/plans/active/astryx-wave3.md
acs:
  - id: AC1
    text: "Sheet renders on @astryxdesign/core/Dialog with zero radix-ui, supports all 4 sides, wires ARIA, strips live regions, and provides OverlayContainerProvider."
    covers: { tests: [sheet_opens_closes_wires_aria_and_returns_focus, sheet_supports_all_sides_and_keeps_surface_classes, sheet_leaves_no_live_region_that_defeats_aria_hidden, sheet_nested_radix_overlay_portals_into_the_sheet], frames: [] }
  - id: AC2
    text: "Tabs preserves all exports, variants, forceMount, data/aria attributes, and keyboard navigation with zero radix-ui."
    covers: { tests: [tabs_switches_panels_with_click_and_arrow_keys, tabs_keeps_force_mount_panel_in_dom_when_inactive, tabs_preserves_variants_and_data_attributes], frames: [] }
  - id: AC3
    text: "Separator preserves decorative and semantic orientations and classes with zero radix-ui."
    covers: { tests: [separator_renders_decorative_and_semantic_orientations], frames: [] }
  - id: AC4
    text: "ScrollArea preserves viewport contract ([&>div]:block!) and ScrollBar export with zero radix-ui."
    covers: { tests: [scroll_area_keeps_viewport_contract_and_scrollbar_export], frames: [] }
  - id: AC5
    text: "SegmentedControl preserves radiogroup/radio semantics, arrow/Home/End keys, and never clears selection on re-click with zero radix-ui."
    covers: { tests: [segmented_control_a11y, segmented_control_navigates_with_arrow_keys_and_home_end], frames: [] }
  - id: AC6
    text: "In the real app, tabs, separator, segmented control, and sheet keep computed-style parity light and dark and Sheet passes a center hit test."
    covers: { tests: [W3-01-surfaces-parity, W3-02-sheet-hit-test], frames: [] }
  - id: AC7
    text: "Typecheck, unit suite, and hygiene pass with zero regressions and demo bundle stays within ratchet."
    covers: { tests: [], frames: [], commands: [C1, C2, C3, C4] }
tests:
  - { name: sheet_opens_closes_wires_aria_and_returns_focus, run: "cd web/packages/ui && bunx vitest run src/components/ui/sheet.test.tsx -t sheet_opens_closes_wires_aria_and_returns_focus", timeoutSec: 900 }
  - { name: sheet_supports_all_sides_and_keeps_surface_classes, run: "cd web/packages/ui && bunx vitest run src/components/ui/sheet.test.tsx -t sheet_supports_all_sides_and_keeps_surface_classes", timeoutSec: 900 }
  - { name: sheet_leaves_no_live_region_that_defeats_aria_hidden, run: "cd web/packages/ui && bunx vitest run src/components/ui/sheet.test.tsx -t sheet_leaves_no_live_region_that_defeats_aria_hidden", timeoutSec: 900 }
  - { name: sheet_nested_radix_overlay_portals_into_the_sheet, run: "cd web/packages/ui && bunx vitest run src/components/ui/sheet.test.tsx -t sheet_nested_radix_overlay_portals_into_the_sheet", timeoutSec: 900 }
  - { name: tabs_switches_panels_with_click_and_arrow_keys, run: "cd web/packages/ui && bunx vitest run src/components/ui/tabs.test.tsx -t tabs_switches_panels_with_click_and_arrow_keys", timeoutSec: 900 }
  - { name: tabs_keeps_force_mount_panel_in_dom_when_inactive, run: "cd web/packages/ui && bunx vitest run src/components/ui/tabs.test.tsx -t tabs_keeps_force_mount_panel_in_dom_when_inactive", timeoutSec: 900 }
  - { name: tabs_preserves_variants_and_data_attributes, run: "cd web/packages/ui && bunx vitest run src/components/ui/tabs.test.tsx -t tabs_preserves_variants_and_data_attributes", timeoutSec: 900 }
  - { name: separator_renders_decorative_and_semantic_orientations, run: "cd web/packages/ui && bunx vitest run src/components/ui/separator.test.tsx -t separator_renders_decorative_and_semantic_orientations", timeoutSec: 900 }
  - { name: scroll_area_keeps_viewport_contract_and_scrollbar_export, run: "cd web/packages/ui && bunx vitest run src/components/ui/scroll-area.test.tsx -t scroll_area_keeps_viewport_contract_and_scrollbar_export", timeoutSec: 900 }
  - { name: segmented_control_a11y, run: "cd web/packages/ui && bunx vitest run src/components/ui/segmented-control.test.tsx -t segmented_control_a11y", timeoutSec: 900 }
  - { name: segmented_control_navigates_with_arrow_keys_and_home_end, run: "cd web/packages/ui && bunx vitest run src/components/ui/segmented-control.test.tsx -t segmented_control_navigates_with_arrow_keys_and_home_end", timeoutSec: 900 }
  - { name: W3-01-surfaces-parity, run: "cd web/packages/ui && bun run build && cd ../../.. && go build -o bin/smind ./cmd/smind && cd web/e2e && E2E_FULL=1 bunx playwright test specs/astryx-w3-surfaces.spec.ts -g W3-01", timeoutSec: 1200 }
  - { name: W3-02-sheet-hit-test, run: "cd web/packages/ui && bun run build && cd ../../.. && go build -o bin/smind ./cmd/smind && cd web/e2e && E2E_FULL=1 bunx playwright test specs/astryx-w3-surfaces.spec.ts -g W3-02", timeoutSec: 1200 }
mutations:
  - { id: M1, file: web/packages/ui/src/components/ui/sheet.tsx, change: "OverlayContainerProvider is removed from SheetContent", expectFail: [sheet_nested_radix_overlay_portals_into_the_sheet] }
  - { id: M2, file: web/packages/ui/src/components/ui/sheet.tsx, change: "the live-region cleanup is removed", expectFail: [sheet_leaves_no_live_region_that_defeats_aria_hidden] }
  - { id: M3, file: web/packages/ui/src/components/ui/tabs.tsx, change: "forceMount handling in TabsContent is removed", expectFail: [tabs_keeps_force_mount_panel_in_dom_when_inactive] }
frames: []
commands:
  - { id: C1, run: "cd web/packages/ui && bunx tsc -b", timeoutSec: 900 }
  - { id: C2, run: "cd web/packages/ui && bun run test", timeoutSec: 1800 }
  - { id: C3, run: "cd web/packages/ui && bun run build:demo", timeoutSec: 900 }
  - { id: C4, run: "go test ./internal/hygiene/ -count=1", timeoutSec: 900 }
limits: { budgetUsd: 3, maxMinutes: 50 }
---

# Astryx Wave 3A validation contract

Spec: `docs/plans/active/astryx-wave3.md`. Frames are captured and visually inspected by the Lead under `~/.smind/dogfood/astryx-wave3/`.
