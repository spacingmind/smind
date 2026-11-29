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
`tooltip_opens_on_focus_and_closes_on_blur_and_escape`, `tooltip_aschild_trigger_keeps_the_child_element`, `tooltip_controlled_open_and_use_menu_tooltip_grace`, `tooltip_surface_keeps_the_old_classes`, `tooltip_leaves_no_live_region_that_defeats_aria_hidden`, and the e2e `W2-01 the tooltip surface equals the pre-migration surface, light and dark` in `web/e2e/specs/astryx-w2-tooltip.spec.ts`.

## Build-time cache (separate item)

Warm `vite build` went from 3.8 s to about 6.7 s: 2.2 s of it is the StyleX Babel transform of the Astryx library files, repeated on every build. The unplugin already shares its collected rules through `globalThis.__stylex_unplugin_store`, and `collectCss` merges that store, so a small Vite plugin pair can cache the transformed output of `node_modules/@astryxdesign/**` on disk: a `pre` plugin (before the StyleX plugin) returns a cached result and restores its rules on a hit; a `post` plugin (after) stores the result and the rules on a miss. Cache key: hash of the input code, the `@astryxdesign/*` and `@stylexjs/*` versions, the plugin options and the file path; location `node_modules/.cache/smind-stylex`. A hit must produce **byte-identical CSS and JS** to a cold build.

**Acceptance criteria**: AC-B1 a cached build equals a cold build byte for byte (CSS and JS); AC-B2 the cache key changes with an Astryx version, the options or the file content; AC-B3 a corrupt or missing cache falls back to the normal transform; AC-B4 warm build time recorded before and after (target: near 4 s). **Named tests**: `stylex_cache_hit_equals_a_cold_build_byte_for_byte` and `stylex_cache_key_changes_with_versions_options_and_content` and `stylex_cache_falls_back_when_corrupt` in `web/packages/ui/scripts/stylex-cache.test.mjs`.

## Decisions

- Staffing (Human): Codex (`peer-codex`) and GLM (`peer-glm`) in parallel, at most two; `peer-sonnet` only when both are unavailable, with the reason logged from the run record in the PR body; never `peer-opencode`.
- Select is a popover listbox: it follows 2.3 if the menu model absorbs it, otherwise it is its own step.

## Progress

- 2.1 Tooltip: #1016. Build cache: #1015. Overlays inside dialogs (found in Wave 2): #1018. 2.2 Popover and HoverCard: this PR. Staffing: Codex out of credits, GLM at its 5-hour window, so `peer-sonnet` for 2.1, the cache and 2.2 (GLM wrote the first Popover commit before its 429); the quotes are in each PR body.

## Validation

(filled per PR)

## Finding during Wave 2 (2026-11-29): overlays inside a dialog

Wave 0's `Dialog` is a native `<dialog>` shown with `showModal()`, so it lives in the browser's top layer, which paints above everything outside it whatever the z-index. A Radix overlay (select, dropdown menu, context menu, popover, hover card) portals to `<body>` by default, so every one opened from inside a dialog opened **behind** it: in the DOM, invisible. No unit test or Playwright visibility check sees it; a hit test at the overlay's centre does. PR #1018 fixes it: `DialogContent` renders an `overlay-root` node and provides it through `components/ui/overlay-container.tsx`, and the Radix portals take it as their `container`. The rule for every step below: **any surface that is itself a top-layer element must provide the same container to what opens from inside it**, and every overlay wrapper needs a hit-test e2e (the point at its centre belongs to it), not only a computed-style check. The Tooltip is exempt: it is a top-layer popover opened after the dialog, so it stacks above.

## 2.2 Popover and HoverCard

`popover.tsx` (`Popover`, `PopoverTrigger`, `PopoverAnchor`, `PopoverContent`) and `hover-card.tsx` (`HoverCard`, `HoverCardTrigger`, `HoverCardContent`) render the Astryx `Popover` and `HoverCard` behind the same exports and the props the call sites use (7 and 2 files). Same design as the Tooltip: the wrapper owns the open state and the behaviour (Escape and outside press close, focus moves into the content and returns to the trigger, `onOpenAutoFocus` and `onCloseAutoFocus` keep working; the hover card opens after `openDelay` and stays open while the pointer is on the card) and mounts the Astryx surface only while open.

**Acceptance criteria**: AC1 open, close and focus return, the old surface classes (`bg-popover border shadow-md rounded-md p-3 w-72`); AC2 no live region; AC3 a Radix overlay opened from inside the popover portals into it; AC4 the hover card's delay and stay-open behaviour; AC5 computed background, border, radius, padding, shadow and width equal the pre-migration build's, light and dark, plus a hit test at the surface; AC6 no regression.

**Named tests**: `popover_opens_closes_and_returns_focus_to_the_trigger`, `popover_surface_keeps_the_old_classes`, `popover_leaves_no_live_region_that_defeats_aria_hidden`, `popover_nested_radix_overlay_portals_into_the_popover`, `hover_card_opens_after_the_delay_and_stays_open_on_the_card`, `hover_card_surface_keeps_the_old_classes`, and the e2e `W2-04 the popover and hover card surfaces equal the pre-migration surface, light and dark` (`web/e2e/specs/astryx-w2-popover.spec.ts`). Contract: validation contract 95 (milestone "Wave 2.2").

## 2.3 DropdownMenu and ContextMenu (next: spike first)

20 and 1 call sites; `menu-entries.tsx` and `menu-item-body.tsx` hold our own menu entry model, so the wrapper keeps the compound Radix-style API and renders the entries on the Astryx `DropdownMenu` / `ContextMenu` surface, again with the wrapper owning behaviour (arrow keys, typeahead, Escape, focus return, sub menus, checkbox and radio items, disabled items that stay reachable, `useMenuTooltip` interplay). Biggest risk: keyboard behaviour and sub menus; measure computed styles of the surface and an item (hover, focus, disabled, destructive) against the pre-migration build; hit test at the centre of the open menu inside a dialog; `Select` follows if the model absorbs it.


### 2.3 pre-read findings (2026-11-29, before any code)

The Popover/Tooltip pattern (wrapper owns behaviour, Astryx supplies the surface) does not carry over unchanged, because Astryx's `DropdownMenu` is not a surface: it is a 2,144-line, data-driven component (`items: DropdownMenuOption[]`, its own trigger via `button` or `renderTrigger`, its own sub menu drill-in, and an adaptive touch presentation that becomes a bottom sheet) with sub menus in a further 1,540 lines. Our call sites are Radix-compound:

- 20 files import `ui/dropdown-menu`; 49 `<DropdownMenuItem>` (children are arbitrary JSX: icon, label, note span, description, shortcut); 25 `asChild` triggers (our own buttons); no checkbox or radio items; no `preventDefault` in `onSelect`.
- Two flavours already render a data model: `MenuEntries` (`app-context-menu.tsx`, `app-sidebar.tsx`).

Options (a Human/Steward decision, rule (d)): **A** keep the compound wrappers and build the Astryx `items` array from the children (a collector that walks `DropdownMenuItem` / `Sub` elements; arbitrary item bodies need a fallback or are dropped); **B** move the call sites to the `MenuEntry` model, then `MenuEntries` renders Astryx `DropdownMenu` (the model already carries icon, label, note, testId, enabled/reachable, sub menus); **C** keep Radix menus until the final wave and replace them there (then FINAL_BUDGET needs the radix menu package gone, so C only postpones the same work).

Recommendation: **B**, preceded by a spike (go/no-go, like Wave 0 and the Input pilot) that measures on Astryx `DropdownMenu`: `renderTrigger` with our buttons, reachable-disabled items with a tooltip and `aria-describedby`, rich item bodies, sub menus, the touch bottom sheet at 390 (we want the desktop popover at every width, as now), a hit test inside a dialog (top layer), and computed styles of surface and item (hover, focus, disabled, destructive) against `832f670f7`.
