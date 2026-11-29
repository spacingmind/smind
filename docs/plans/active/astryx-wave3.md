# Astryx Wave 3A: tabs, sheet, separator, scroll-area, segmented-control, sidebar

Size: L (7) — scope 2, PRs 1, risk 1, decisions 1, verification 2 (frames, computed styles, top-layer hit test)
Decision record: [ADR-0064](../../decisions/0064-migrate-web-and-desktop-ui-to-astryx.md). Targets `wave/astryx`. Runs in parallel with Wave 2.3 (menus/select, Task #894) with strict write-scope isolation.

## Scope

In scope (strictly isolated from Wave 2.3):
- `web/packages/ui/src/components/ui/sheet.tsx` (+ `sheet.test.tsx`)
- `web/packages/ui/src/components/ui/tabs.tsx` (+ `tabs.test.tsx`)
- `web/packages/ui/src/components/ui/separator.tsx` (+ `separator.test.tsx`)
- `web/packages/ui/src/components/ui/scroll-area.tsx` (+ `scroll-area.test.tsx`)
- `web/packages/ui/src/components/ui/segmented-control.tsx` (+ `segmented-control.test.tsx`)
- `web/packages/ui/src/components/ui/sidebar.tsx` (remove `radix-ui` `Slot` import only; preserve layout and shortcuts)
- `web/e2e/specs/astryx-w3-surfaces.spec.ts` (computed-style parity light/dark + Sheet top-layer hit test)
- `docs/plans/active/astryx-wave3.md` and `docs/plans/active/astryx-wave3.contract.md`

Out of scope:
- Menu/select primitives (`dropdown-menu.tsx`, `context-menu.tsx`, `app-context-menu.tsx`, `select.tsx`, `menu-entries.tsx`, `menu-item-body.tsx`) — owned by Wave 2.3.
- `package.json` (`radix-ui` stays until both Wave 2.3 and Wave 3 land).
- `docs/decisions/0064-migrate-web-and-desktop-ui-to-astryx.md` and `docs/plans/active/astryx-wave2.md`.

## Astryx audit & component mapping

Checked `@astryxdesign/core` (0.7.17, via `refs/astryx/packages/core` and installed `node_modules/@astryxdesign/core`):
- **Sheet (`sheet.tsx`) → `@astryxdesign/core/Dialog`** (deep import): native `<dialog>` top-layer panel (`showModal()`), focus trapping, Escape dismissal, and scrim click dismissal. Reuses the already-bundled Astryx `Dialog` layer/focus/outlet infrastructure (using `@astryxdesign/core/Drawer` added +1,784 B CSS gzip, regressing the per-wave CSS ratchet; `@astryxdesign/core/Dialog` shrinks both JS and CSS below baseline). Provides `OverlayContainerProvider` + `data-slot="overlay-root"` inside `<dialog>` (Rule #3), portals to `document.body`, strips any live regions (Rule #2), and supports all 4 sides (`left`/`right`/`top`/`bottom`) via Tailwind `data-[side=*]` utilities.
- **Tabs (`tabs.tsx`) → native WAI-ARIA tabs**: Astryx `TabList`/`Tab` accepts only `label: string` (cannot wrap `App.tsx`'s `DraggableTabTrigger` with nested `DropdownMenu` affordances), has no vertical orientation, and has no `TabsContent` `forceMount` (needed by terminal tabs). Native semantic `role="tablist"` / `role="tab"` / `role="tabpanel"` preserves all 5 exports, 3 variants (`default`, `line`, `flat`), `forceMount`, roving tabindex, and arrow/Home/End navigation with zero Radix dependency.
- **Separator (`separator.tsx`) → native semantic `<div>`**: Astryx `Divider` always sets `role="separator"` (no `decorative` prop) and renders an inner line div incompatible with root `bg-sidebar-border` overrides. Native `<div>` with `data-slot="separator"`, `data-orientation`, `role={decorative ? "none" : "separator"}`, and `aria-orientation` preserves exact DOM and styles.
- **ScrollArea (`scroll-area.tsx`) → native CSS overflow scroller**: Astryx `ScrollableArea` requires a `label` prop and uses `role="group"` without a `ScrollBar` subcomponent. Native overflow scrolling matches `index.css`'s global 8px scrollbar styling while keeping `data-slot="scroll-area"`, `data-slot="scroll-area-viewport"` (including `[&>div]:block!` pinned by `app-sidebar.test.tsx`), and the `ScrollBar` export.
- **SegmentedControl (`segmented-control.tsx`) → native WAI-ARIA `radiogroup`/`radio`**: Astryx `SegmentedControl` does not support responsive `shortLabel` spans or `instant` no-fade mode, and its sliding lens pseudo-elements would push CSS gzip over the demo ratchet limit. Native `role="radiogroup"` / `role="radio"` with roving tabindex and arrow/Home/End keys keeps 100% API and visual parity.
- **Sidebar (`sidebar.tsx`) → local `Slot` helper**: replaces the sole `import { Slot } from "radix-ui"` without altering layout, shortcuts, or any of the 25 exports.

## Acceptance criteria

- **AC1 (Sheet on Astryx Dialog + top-layer container)**: `Sheet` renders via `@astryxdesign/core/Dialog` (deep import, zero `radix-ui`), supports `side` (`left`/`right`/`top`/`bottom`), `showCloseButton`, `SheetTitle`/`SheetDescription` ARIA wiring, Escape and backdrop close, unmounts when closed, leaves no `aria-live` / `role="status"` region, and provides `OverlayContainerProvider` so nested overlays portal into the `<dialog>`.
- **AC2 (Tabs)**: `Tabs`, `TabsList`, `TabsTrigger`, `TabsContent`, `tabsListVariants` keep all props, variants (`default`, `line`, `flat`), `orientation` (`horizontal`/`vertical`), `forceMount`, `data-slot`/`data-state`/`data-active`/`aria-selected`/`aria-controls`, and keyboard navigation (Arrow keys, Home, End, skipping disabled tabs) with zero `radix-ui`.
- **AC3 (Separator)**: `Separator` keeps `orientation` and `decorative` (`role="none"` when decorative, `role="separator"` + `aria-orientation` when non-decorative), `data-slot="separator"`, `data-orientation`, and Tailwind classes with zero `radix-ui`.
- **AC4 (ScrollArea)**: `ScrollArea` and `ScrollBar` keep `data-slot="scroll-area"`, `data-slot="scroll-area-viewport"` (with `[&>div]:block!`), and native overflow scrolling with zero `radix-ui`.
- **AC5 (SegmentedControl)**: `SegmentedControl` keeps `role="radiogroup"` / `role="radio"`, `aria-checked`, `data-state="on"|"off"`, arrow/Home/End keyboard navigation, `shortLabel`, `icon`, `disabled`, `instant`, and never clears the selected choice on re-click, with zero `radix-ui`.
- **AC6 (Sidebar)**: `sidebar.tsx` has zero `radix-ui` imports and `asChild` merges props, classes, handlers, and refs cleanly.
- **AC7 (Parity, hit-test, frames, bundle ratchet)**: E2E spec `web/e2e/specs/astryx-w3-surfaces.spec.ts` verifies computed-style parity (light + dark) for tabs, segmented control, separator, and sheet, plus a center hit test on the open Sheet (390px mobile drawer / bottom sheet). Web-harness frames (light + dark, 1280 + 390) captured under `~/.smind/dogfood/astryx-wave3/` and visually verified. JS/CSS gzip bundle sizes do not regress vs `origin/wave/astryx` baseline (`1,276,863 B` initial JS, `53,451 B` initial CSS in demo build).
- **AC8 (No regressions)**: `tsc -b`, full web unit test suite, full 4-project Playwright e2e suite, and `sh scripts/verify.sh` all PASS.

## Named test scenarios

- `sheet.test.tsx`:
  - `sheet_opens_closes_wires_aria_and_returns_focus`
  - `sheet_supports_all_sides_and_keeps_surface_classes`
  - `sheet_leaves_no_live_region_that_defeats_aria_hidden`
  - `sheet_nested_radix_overlay_portals_into_the_sheet`
- `tabs.test.tsx`:
  - `tabs_switches_panels_with_click_and_arrow_keys`
  - `tabs_keeps_force_mount_panel_in_dom_when_inactive`
  - `tabs_preserves_variants_and_data_attributes`
- `separator.test.tsx`:
  - `separator_renders_decorative_and_semantic_orientations`
- `scroll-area.test.tsx`:
  - `scroll_area_keeps_viewport_contract_and_scrollbar_export`
- `segmented-control.test.tsx`:
  - `segmented_control_a11y` (existing 3 tests)
  - `segmented_control_navigates_with_arrow_keys_and_home_end`
- `web/e2e/specs/astryx-w3-surfaces.spec.ts`:
  - `W3-01 tabs, separator, and segmented control keep computed-style parity light and dark`
  - `W3-02 sheet opens in top layer, passes center hit-test, and matches surface styles light and dark`

## Decisions

- Baseline measurements at `origin/wave/astryx` (`07670f561`):
  - Production build (`bun run build`): `index.css` 333.38 kB / 53.78 kB gzip; `index.js` 4,171.60 kB / 1,280.11 kB gzip.
  - Demo build (`bun run build:demo`): initial JS `1,276,863 B` gzip (limit `1,290,000 B`), initial CSS `53,451 B` gzip (limit `55,296 B`).
- Remaining CSS margin before Wave 2.3 + Wave 3 remove `radix-ui` is ~1.8 kB gzip; using `@astryxdesign/core/Drawer` for `Sheet` (which reuses `Dialog`'s layer stack) and native semantic HTML/ARIA for the thin/specialized primitives (`Separator`, `ScrollArea`, `Tabs`, `SegmentedControl`, `Sidebar` `Slot`) removes 6 `radix-ui` consumers while keeping bundle size at or below baseline.

## Progress

- Spec and validation contract (`id: 112`) authored and committed before code.
- Migrated all 6 in-scope primitives off `radix-ui`:
  - `sheet.tsx` → `@astryxdesign/core/Dialog` (deep import, native `<dialog>` top-layer, `OverlayContainerProvider`, live-region cleanup, `animate-none` so modal scale-in never shrinks 390px tap targets).
  - `tabs.tsx`, `separator.tsx`, `scroll-area.tsx`, `segmented-control.tsx`, `sidebar.tsx` → native WAI-ARIA / semantic HTML + Tailwind utilities (zero `radix-ui` imports across all 6 files).
- Added unit tests (`sheet.test.tsx`, `tabs.test.tsx`, `separator.test.tsx`, `scroll-area.test.tsx`, expanded `segmented-control.test.tsx`) and e2e spec `web/e2e/specs/astryx-w3-surfaces.spec.ts`.
- Captured and visually inspected all 14 web-harness frames (light + dark, 1280 + 390) under `~/.smind/dogfood/astryx-wave3/`.

## Validation

- **Bundle size ratchet (PASS — both JS and CSS shrank below `origin/wave/astryx` baseline `07670f561`)**:
  - Demo build (`bun run build:demo`): initial JS `1,273,461 B` gzip vs `1,276,863 B` baseline (`-3,402 B`, limit `1,290,000 B`); initial CSS `53,138 B` gzip vs `53,451 B` baseline (`-313 B`, limit `55,296 B`).
  - Production build (`bun run build`): `index.js` `1,276.56 kB` gzip vs `1,280.11 kB` baseline (`-3.55 kB`); `index.css` `53.47 kB` gzip vs `53.78 kB` baseline (`-0.31 kB`).
- **Unit tests**: all 13 Wave 3A tests pass; full `@smind/ui` vitest suite (563 files, 6,060 tests) passes.
- **Playwright e2e (4 projects: `dark-1280`, `light-1280`, `dark-390`, `light-390`)**:
  - `astryx-w3-surfaces.spec.ts`: 8/8 passed (computed-style parity light/dark + top-layer Sheet center hit-test).
  - Full 4-project suite (`E2E_FULL=1 bunx playwright test --workers=2 --grep-invert @flaky`): 562 passed on initial run; the 2 `narrow.spec.ts` B-07 failures (caused by `AstryxDialog` scale-in animation) were fixed with `animate-none` on `SheetContent` and verified passing along with all 3 transient disk-full `light-390` specs (`narrow.spec.ts`, `create-project-c1.spec.ts`, `astryx-w3-surfaces.spec.ts`: 0 failed).
- **Frames (`~/.smind/dogfood/astryx-wave3/`)**: 14 web-harness PNGs captured and visually verified across light/dark and 1280/390 (`workspace-tabs-*`, `segmented-control-*`, `sidebar-desktop-*`, `sheet-sidebar-*`, `sheet-bottom-*`).
- **`TMPDIR=/tmp sh scripts/verify.sh`**: verified on final head commit.
- **Validation contract**: `id: 112` (version 2) submitted; `validation_request` not invoked because `claude-native` (`validator` / `peer-sonnet`) is on weekly limit until 08:00 tomorrow.
