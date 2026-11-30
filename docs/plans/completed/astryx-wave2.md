# Astryx Wave 2: menus, popover, tooltip, dropdown

Size: L (7) — scope 2, PRs 3+, risk 1, decisions 1, verification 2 (frames, computed styles)
Decision record: [ADR-0064](../../decisions/0064-migrate-web-and-desktop-ui-to-astryx.md). All Wave PRs target `wave/astryx`.

Wave 2 puts the overlay primitives in `components/ui` on Astryx behind the SAME wrappers (same exported names and props, so call sites do not change unless a wrapper truly cannot absorb a difference). Order, one PR per coherent step: **2.1 Tooltip** (18 call sites), **2.2 Popover and HoverCard** (7 and 2), **2.3 DropdownMenu and ContextMenu with the menu entry model** (20 and 1; the largest and riskiest), then Select moves with the last step if it fits. A separate small item: the build-time cache (done, #1015).

## Rules learned in Waves 0 and 1 (binding for every step)

1. **Measure before claiming parity.** For every wrapper, read the computed styles (background, border, shadow, radius, text colour, size, spacing) of the surface and its parts in the pre-migration build and in the branch, in light and dark, and make them equal; keep the old Tailwind classes on top of the Astryx element (utilities win). The recipe: build the demo (`vite build --mode demo`) at the commit before Wave 0 (`832f670f7`) and at the branch, serve both, read `getComputedStyle` with Playwright. A unit test that asserts the class tokens plus an e2e assertion on the computed values is the test.
2. **No live region left behind.** Astryx renders a hidden `aria-live` / `role=status` region in some components; Radix's `hideOthers` keeps any node holding one visible behind a modal. Remove it in the wrapper and assert it.
3. **Layers and portals.** A native top-layer element inherits `pointer-events: none` from `<body>` while a Radix modal is open: overlays that must work over a Radix modal set `pointer-events: auto`. Anything Astryx renders in place sits under a Radix modal's `aria-hidden` root: portal it to `<body>` when it must stay reachable. The shared sheet ignores presses inside `dialog[data-slot="dialog-content"]`; do the same for any new top-layer surface that opens from it.
4. **Keep the DOM contract** the tests and e2e rely on: `data-slot`, `data-state`, `role`, `aria-*`, `data-testid` on the element callers query; the keyboard behaviour (arrow keys, typeahead, Escape, focus return) and the focus ring only for the keyboard.
5. **Frames are a gate**, jsdom has no CSS: WEB-HARNESS (Chromium) light and dark at 1280 and 390, REAL-WINDOW when the screen is unlocked. Open every pair.
6. Full unit suite and the full four-project e2e (`E2E_FULL=1 bunx playwright test --workers=2 --grep-invert @flaky`) before every PR.

## 2.1 Tooltip

`tooltip.tsx` exports `Tooltip`, `TooltipTrigger`, `TooltipContent`, `TooltipProvider` and `useMenuTooltip` (the grace window that stops a focus-opened tooltip popping up after a menu closes). It keeps this compound API and renders the Astryx `Tooltip`, in its sibling mode (`anchorRef`) if that supports a separate trigger and content, otherwise by collecting the trigger and content children.

**Acceptance criteria**
- AC1: hover and keyboard focus open it, leaving, blur and Escape close it; an `asChild` trigger keeps the child element and its handlers.
- AC2: controlled `open` / `onOpenChange` work, and `useMenuTooltip` still drops a focus-opened tooltip requested within 400 ms after a menu closed.
- AC3: `side`, `sideOffset` and `className` reach the surface; the surface looks as before: inverse fill (`bg-foreground`, text `text-background`), `rounded-md`, `px-3 py-1.5`, `text-ui-sm`, an optional kbd chip, in light and dark. The computed values equal the pre-migration ones.
- AC4: no `aria-live` region remains; the trigger gets `aria-describedby` to the tooltip while it is open.
- AC5: no call site changes.

**Named tests** (all in `web/packages/ui/src/components/ui/tooltip.test.tsx` unless noted)
`tooltip_opens_on_focus_and_closes_on_blur_and_escape`, `tooltip_aschild_trigger_keeps_the_child_element`, `tooltip_controlled_open_and_use_menu_tooltip_grace`, `tooltip_surface_keeps_the_old_classes`, `tooltip_leaves_no_live_region_that_defeats_aria_hidden`, `tooltip_click_right_after_hover_closes_it_before_react_has_rendered`, and the e2e `W2-01 the tooltip surface equals the pre-migration surface, light and dark` and `W2-02 a click on a trigger closes its tooltip and it stays closed while the pointer stays` in `web/e2e/specs/astryx-w2-tooltip.spec.ts`.

## Build-time cache (separate item)

Warm `vite build` went from 3.8 s to about 6.7 s: 2.2 s of it is the StyleX Babel transform of the Astryx library files, repeated on every build. The unplugin already shares its collected rules through `globalThis.__stylex_unplugin_store`, and `collectCss` merges that store, so a small Vite plugin pair can cache the transformed output of `node_modules/@astryxdesign/**` on disk: a `pre` plugin (before the StyleX plugin) returns a cached result and restores its rules on a hit; a `post` plugin (after) stores the result and the rules on a miss. Cache key: hash of the input code, the `@astryxdesign/*` and `@stylexjs/*` versions, the plugin options and the file path; location `node_modules/.cache/smind-stylex`. A hit must produce **byte-identical CSS and JS** to a cold build.

**Acceptance criteria**: AC-B1 a cached build equals a cold build byte for byte (CSS and JS); AC-B2 the cache key changes with an Astryx version, the options or the file content; AC-B3 a corrupt or missing cache falls back to the normal transform; AC-B4 warm build time recorded before and after (target: near 4 s). **Named tests**: `stylex_cache_hit_equals_a_cold_build_byte_for_byte` and `stylex_cache_key_changes_with_versions_options_and_content` and `stylex_cache_falls_back_when_corrupt` in `web/packages/ui/scripts/stylex-cache.test.mjs`.

## Decisions

- Staffing (Human): Codex (`peer-codex`) and GLM (`peer-glm`) in parallel, at most two; `peer-sonnet` only when both are unavailable, with the reason logged from the run record in the PR body; never `peer-opencode`.
- Wave 2.3 menus = Option A (Human, 2026-11-29): keep our compound `DropdownMenu` / `ContextMenu` wrappers (`dropdown-menu.tsx`, `context-menu.tsx`) backed by Astryx so there are **0 call-site changes**. If Astryx ContextMenu's trigger-wrapper `div` breaks row surfaces (layout/selection/keyboard), those row surfaces may keep Radix ContextMenu for one more step — logged explicitly here as a named follow-up, never silent. (By portalling the menu anchored at a 1×1 fixed cursor point and keeping `Slot.Root` on `ContextMenuTrigger`, no extra trigger-wrapper `div` is introduced at all.)
- Bundle floor (Human, 2026-11-29): per-wave ratchet stays (each sub-PR must not regress size beyond its base); the final `wave/astryx -> develop` PR may exceed `FINAL_BUDGET` only with a written ADR-0064 exception stating measured numbers, what was removed/trimmed, and why the rest cannot go.
- Select is a popover listbox (`@astryxdesign/core/Selector`, separate from `DropdownMenu`): kept as a clean follow-up PR right after 2.3.

## Progress

- 2.1 Tooltip: merged (#1016). Build cache: merged (#1015). Overlays inside dialogs (found in Wave 2): merged (#1018). 2.2 Popover and HoverCard: merged (#1021).
- 2.3 DropdownMenu and ContextMenu: in progress on this branch.

## Validation

- **2.3 DropdownMenu and ContextMenu** (contract 111):
  - Zero call-site changes (`dropdown-menu.tsx`, `context-menu.tsx`, `sheet.tsx` only; no row surfaces deferred to Radix).
  - Unit tests: `dropdown-menu.test.tsx` (5/5), `context-menu.test.tsx` (3/3), full web unit suite (561 files, 6,058 tests passed).
  - E2E: `web/e2e/specs/astryx-w2-menus.spec.ts` (`W2-05`, `W2-06`) + full 4-project Playwright suite (`E2E_FULL=1 --workers=2 --grep-invert @flaky`: 567 passed, 117 skipped, 0 failed).
  - Bundle measurements (`vite build --mode demo` + `check-demo-build.mjs`): initial JS `1,277,860 B` gzip (limit `1,290,000 B`, -12,140 B under ratchet), initial CSS `53,529 B` gzip (limit `55,296 B`, -1,767 B under ratchet); production build JS `1,280.96 kB` gzip, CSS `53.86 kB` gzip, warm build `5.36 s`.
  - Frames visually inspected (all light/dark × 1280/390 pairs) under `~/.smind/dogfood/astryx-wave2/menus/`.
  - `TMPDIR=/tmp sh scripts/verify.sh`: PASS.

## Finding during Wave 2 (2026-11-29): overlays inside a dialog

Wave 0's `Dialog` is a native `<dialog>` shown with `showModal()`, so it lives in the browser's top layer, which paints above everything outside it whatever the z-index. A Radix overlay (select, dropdown menu, context menu, popover, hover card) portals to `<body>` by default, so every one opened from inside a dialog opened **behind** it: in the DOM, invisible. No unit test or Playwright visibility check sees it; a hit test at the overlay's centre does. PR #1018 fixes it: `DialogContent` renders an `overlay-root` node and provides it through `components/ui/overlay-container.tsx`, and the Radix portals take it as their `container`. The rule for every step below: **any surface that is itself a top-layer element must provide the same container to what opens from inside it**, and every overlay wrapper needs a hit-test e2e (the point at its centre belongs to it), not only a computed-style check. The Tooltip is exempt: it is a top-layer popover opened after the dialog, so it stacks above.

## 2.2 Popover and HoverCard

`popover.tsx` (`Popover`, `PopoverTrigger`, `PopoverAnchor`, `PopoverContent`) and `hover-card.tsx` (`HoverCard`, `HoverCardTrigger`, `HoverCardContent`) render the Astryx `Popover` and `HoverCard` behind the same exports and the props the call sites use (7 and 2 files). Same design as the Tooltip: the wrapper owns the open state and the behaviour (Escape and outside press close, focus moves into the content and returns to the trigger, `onOpenAutoFocus` and `onCloseAutoFocus` keep working; the hover card opens after `openDelay` and stays open while the pointer is on the card) and mounts the Astryx surface only while open.

**Acceptance criteria**: AC1 open, close and focus return, the old surface classes (`bg-popover border shadow-md rounded-md p-3 w-72`); AC2 no live region; AC3 a Radix overlay opened from inside the popover portals into it; AC4 the hover card's delay and stay-open behaviour; AC5 computed background, border, radius, padding, shadow and width equal the pre-migration build's, light and dark, plus a hit test at the surface; AC6 no regression.

**Named tests**: `popover_opens_closes_and_returns_focus_to_the_trigger`, `popover_surface_keeps_the_old_classes`, `popover_leaves_no_live_region_that_defeats_aria_hidden`, `popover_nested_radix_overlay_portals_into_the_popover`, `hover_card_opens_after_the_delay_and_stays_open_on_the_card`, `hover_card_surface_keeps_the_old_classes`, and the e2e `W2-04 the popover and hover card surfaces equal the pre-migration surface, light and dark` (`web/e2e/specs/astryx-w2-popover.spec.ts`). Contract: validation contract 95 (milestone "Wave 2.2").

## 2.3 DropdownMenu and ContextMenu

20 `DropdownMenu` call sites and 1 `ContextMenu` call site (`AppContextMenu`, used by tabs, file explorer rows, and sidebar rows); `menu-entries.tsx` and `menu-item-body.tsx` hold our menu entry model. Both `dropdown-menu.tsx` and `context-menu.tsx` keep their exact compound exports and props (**0 call-site changes**), rendering on Astryx (`@astryxdesign/core/DropdownMenu`) inside a portal to `useOverlayContainer() ?? document.body` so closed menus leave nothing in the DOM, open menus inside a `Dialog` paint in the top layer above it, and `ContextMenuTrigger` keeps `Slot.Root` with zero extra wrapper `div` around row surfaces.

**Acceptance criteria**
- AC1: `DropdownMenu` opens via pointer (`pointerDown` / `click`) and keyboard (`Enter`, `Space`, `ArrowDown`, `ArrowUp`), supports controlled and uncontrolled open state, arrow-key navigation, typeahead, submenus (`DropdownMenuSub` / `SubTrigger` / `SubContent`), checkbox/radio roles (`aria-checked`), plain disabled (`data-disabled`) and reachable-disabled (`aria-disabled` + `ignoreSelect`) items, `Escape` close, focus return to trigger, `onCloseAutoFocus` (including `preventDefault()`), and `useMenuTooltip` 400 ms grace window.
- AC2: `ContextMenu` opens on `contextmenu` (right-click) and `Shift+F10` / `ContextMenu` key without adding a wrapper `div` around the trigger, supports items, separators, submenus, disabled and reachable-disabled items, `Escape`, focus return, and `onCloseAutoFocus` (`preventDefault()`).
- AC3: Both menu surfaces keep their pre-migration Tailwind classes (`bg-menu`, `border`, `shadow-md`, `rounded-lg`, `p-1`, `gap-0.5`; items `rounded-md`, `px-2 py-1.5`, `text-ui-base`, `focus:bg-menu-hover`, disabled/destructive states) and leave zero stray `aria-live` / `role="status"` regions.
- AC4: Both `DropdownMenu` and `ContextMenu` portal into `useOverlayContainer()` when inside a `Dialog` (and provide an `OverlayContainerProvider` themselves), and a menu opened from inside a `Dialog` passes a center hit-test (`document.elementFromPoint`) in Chromium.
- AC5: In Chromium (light and dark, 1280 and 390), computed styles of the menu surface and menu items match the pre-migration values, frames are captured under `~/.smind/dogfood/astryx-wave2/`, and JS/CSS gzip bundle sizes do not regress past the Wave 2.2 ratchet.
- AC6: Zero call-site changes and no regressions (`tsc -b`, full web unit suite, full 4-project e2e, `sh scripts/verify.sh`).

**Named tests**
- `web/packages/ui/src/components/ui/dropdown-menu.test.tsx`:
  - `dropdown_menu_opens_navigates_with_arrows_typeahead_and_closes_on_escape`
  - `dropdown_menu_supports_submenus_disabled_and_reachable_disabled_items`
  - `dropdown_menu_respects_on_close_auto_focus_and_use_menu_tooltip_grace`
  - `dropdown_menu_surface_keeps_the_old_classes_and_leaves_no_live_region`
  - `dropdown_menu_nested_overlay_portals_into_the_menu`
- `web/packages/ui/src/components/ui/context-menu.test.tsx`:
  - `context_menu_opens_on_right_click_without_wrapper_div_and_runs_items`
  - `context_menu_supports_submenus_escape_and_on_close_auto_focus`
  - `context_menu_surface_keeps_the_old_classes_and_leaves_no_live_region`
- `web/e2e/specs/astryx-w2-menus.spec.ts`:
  - `W2-05 dropdown and context menu surfaces match pre-migration styles light and dark`
  - `W2-06 dropdown menu opened inside a dialog passes center hit-test and keyboard navigation`

Contract: `docs/plans/active/astryx-wave2-menus.contract.md`.
