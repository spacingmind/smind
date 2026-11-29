---
v: 1
milestone: "ADR-0064 Wave 2.3: DropdownMenu and ContextMenu on Astryx behind the same compound API"
base: origin/wave/astryx
planRef: docs/plans/active/astryx-wave2.md
acs:
  - id: AC1
    text: "DropdownMenu opens via pointer and keyboard, supports arrows, typeahead, submenus, radio/checkbox roles, disabled and reachable-disabled items, Escape, focus return, onCloseAutoFocus, and useMenuTooltip grace."
    covers: { tests: [dropdown_menu_opens_navigates_with_arrows_typeahead_and_closes_on_escape, dropdown_menu_supports_submenus_disabled_and_reachable_disabled_items, dropdown_menu_respects_on_close_auto_focus_and_use_menu_tooltip_grace], frames: [] }
  - id: AC2
    text: "ContextMenu opens on right-click and Shift+F10 without wrapping the trigger in an extra div, supports submenus, disabled/reachable-disabled items, Escape, focus return, and onCloseAutoFocus."
    covers: { tests: [context_menu_opens_on_right_click_without_wrapper_div_and_runs_items, context_menu_supports_submenus_escape_and_on_close_auto_focus], frames: [] }
  - id: AC3
    text: "Both menu surfaces keep their pre-migration Tailwind classes and leave zero stray aria-live or role=status regions."
    covers: { tests: [dropdown_menu_surface_keeps_the_old_classes_and_leaves_no_live_region, context_menu_surface_keeps_the_old_classes_and_leaves_no_live_region], frames: [] }
  - id: AC4
    text: "Both menus portal into useOverlayContainer() inside a Dialog, provide an OverlayContainerProvider themselves, and pass a center hit-test inside a Dialog in Chromium."
    covers: { tests: [dropdown_menu_nested_overlay_portals_into_the_menu, W2-06-menu-in-dialog-hittest], frames: [] }
  - id: AC5
    text: "In Chromium (light and dark), computed styles of the dropdown and context menu surfaces and items match pre-migration values."
    covers: { tests: [W2-05-menus-surface], frames: [] }
  - id: AC6
    text: "Zero call-site regressions: typecheck, full unit suite, hygiene."
    covers: { tests: [], frames: [], commands: [C1, C2, C3] }
tests:
  - { name: dropdown_menu_opens_navigates_with_arrows_typeahead_and_closes_on_escape, run: "cd web/packages/ui && bunx vitest run src/components/ui/dropdown-menu.test.tsx -t dropdown_menu_opens_navigates_with_arrows_typeahead_and_closes_on_escape", timeoutSec: 900 }
  - { name: dropdown_menu_supports_submenus_disabled_and_reachable_disabled_items, run: "cd web/packages/ui && bunx vitest run src/components/ui/dropdown-menu.test.tsx -t dropdown_menu_supports_submenus_disabled_and_reachable_disabled_items", timeoutSec: 900 }
  - { name: dropdown_menu_respects_on_close_auto_focus_and_use_menu_tooltip_grace, run: "cd web/packages/ui && bunx vitest run src/components/ui/dropdown-menu.test.tsx -t dropdown_menu_respects_on_close_auto_focus_and_use_menu_tooltip_grace", timeoutSec: 900 }
  - { name: dropdown_menu_surface_keeps_the_old_classes_and_leaves_no_live_region, run: "cd web/packages/ui && bunx vitest run src/components/ui/dropdown-menu.test.tsx -t dropdown_menu_surface_keeps_the_old_classes_and_leaves_no_live_region", timeoutSec: 900 }
  - { name: dropdown_menu_nested_overlay_portals_into_the_menu, run: "cd web/packages/ui && bunx vitest run src/components/ui/dropdown-menu.test.tsx -t dropdown_menu_nested_overlay_portals_into_the_menu", timeoutSec: 900 }
  - { name: context_menu_opens_on_right_click_without_wrapper_div_and_runs_items, run: "cd web/packages/ui && bunx vitest run src/components/ui/context-menu.test.tsx -t context_menu_opens_on_right_click_without_wrapper_div_and_runs_items", timeoutSec: 900 }
  - { name: context_menu_supports_submenus_escape_and_on_close_auto_focus, run: "cd web/packages/ui && bunx vitest run src/components/ui/context-menu.test.tsx -t context_menu_supports_submenus_escape_and_on_close_auto_focus", timeoutSec: 900 }
  - { name: context_menu_surface_keeps_the_old_classes_and_leaves_no_live_region, run: "cd web/packages/ui && bunx vitest run src/components/ui/context-menu.test.tsx -t context_menu_surface_keeps_the_old_classes_and_leaves_no_live_region", timeoutSec: 900 }
  - { name: W2-05-menus-surface, run: "cd web/packages/ui && bun run build && cd ../../.. && go build -o bin/smind ./cmd/smind && cd web/e2e && E2E_FULL=1 PW_CHROMIUM_PATH=$HOME/Library/Caches/ms-playwright/chromium-1148/chrome-mac/Chromium.app/Contents/MacOS/Chromium bunx playwright test specs/astryx-w2-menus.spec.ts -g W2-05", timeoutSec: 1200 }
  - { name: W2-06-menu-in-dialog-hittest, run: "cd web/packages/ui && bun run build && cd ../../.. && go build -o bin/smind ./cmd/smind && cd web/e2e && E2E_FULL=1 PW_CHROMIUM_PATH=$HOME/Library/Caches/ms-playwright/chromium-1148/chrome-mac/Chromium.app/Contents/MacOS/Chromium bunx playwright test specs/astryx-w2-menus.spec.ts -g W2-06", timeoutSec: 1200 }
mutations:
  - { id: M1, file: web/packages/ui/src/components/ui/dropdown-menu.tsx, change: "the live-region cleanup is removed", expectFail: [dropdown_menu_surface_keeps_the_old_classes_and_leaves_no_live_region] }
  - { id: M2, file: web/packages/ui/src/components/ui/dropdown-menu.tsx, change: "bg-menu is removed from the surface className", expectFail: [dropdown_menu_surface_keeps_the_old_classes_and_leaves_no_live_region] }
  - { id: M3, file: web/packages/ui/src/components/ui/dropdown-menu.tsx, change: "the OverlayContainerProvider around the menu content is removed", expectFail: [dropdown_menu_nested_overlay_portals_into_the_menu] }
  - { id: M4, file: web/packages/ui/src/components/ui/context-menu.tsx, change: "onCloseAutoFocus preventDefault handling is removed", expectFail: [context_menu_supports_submenus_escape_and_on_close_auto_focus] }
frames: []
commands:
  - { id: C1, run: "cd web/packages/ui && bunx tsc -b", timeoutSec: 900 }
  - { id: C2, run: "cd web/packages/ui && bun run test", timeoutSec: 1800 }
  - { id: C3, run: "go test ./internal/hygiene/ -count=1", timeoutSec: 900 }
limits: { budgetUsd: 3, maxMinutes: 50 }
---

# DropdownMenu and ContextMenu validation contract

Spec: `docs/plans/active/astryx-wave2.md` (2.3). Frames (light and dark, 1280 and 390) are opened and visually inspected by the Lead; the validator checks tests, mutations and commands.
