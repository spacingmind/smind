# Astryx Wave 2: menus, popover, tooltip, dropdown

Size: L (7) — scope 2, PRs 3+, risk 1, decisions 1, verification 2 (frames, computed styles)
Decision record: [ADR-0064](../../decisions/0064-migrate-web-and-desktop-ui-to-astryx.md). All Wave PRs target `wave/astryx`.

Wave 2 puts the overlay primitives in `components/ui` on Astryx behind the SAME wrappers (same exported names and props, so call sites do not change unless a wrapper truly cannot absorb a difference). Order, one PR per coherent step: **2.1 Tooltip** (18 call sites), **2.2 Popover and HoverCard** (7 and 2), **2.3 DropdownMenu and ContextMenu with the menu entry model** (20 and 1; the largest and riskiest), then Select moves with the last step if it fits. A separate small item: the build-time cache.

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
- Select is a popover listbox: it follows 2.3 if the menu model absorbs it, otherwise it is its own step.

## Progress

(filled as steps land)

## Validation

(filled per PR)
