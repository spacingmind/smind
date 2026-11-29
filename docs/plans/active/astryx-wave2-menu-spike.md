# Wave 2.3 spike: our Radix-style menus on Astryx DropdownMenu/ContextMenu

Measurement spike only — no production code changed. Question (from
[astryx-wave2.md](astryx-wave2.md) §2.3 pre-read): can the compound
Radix-style menu wrappers move to Astryx `DropdownMenu` / `ContextMenu` via
**A** (keep compound wrappers, build Astryx `items` from React children with a
walker), **B** (move call sites to the `MenuEntry` model, `MenuEntries`
renders Astryx), or **C** (keep Radix until the final wave)?

Counts below are AST-exact: a TypeScript-parser walk over the JSX (scratch
script in `/tmp/astryx-wave2/menu-spike/analyze.ts`, never committed), not
grep. Astryx source read at `refs/astryx` commit checked out on this machine
(`@astryxdesign/core` 0.7.x, same pin the app builds with).

## 1. Call-site counts

21 files import the wrappers: 20 `components/ui/dropdown-menu`, 1
`components/ui/context-menu` (`app-context-menu.tsx`, which is itself the
model renderer). "Arbitrary body" = item children that are more than
icon + string (nested spans, components, conditionals, `.map` bodies, dynamic
label expressions).

| # | File | Items | Arbitrary body | Trigger (all asChild) | Sub | Content props | Notable item props | Label/Sep/Grp | Model? |
|---|---|---|---|---|---|---|---|---|---|
| 1 | `App.tsx` | 4 | 0 | 1 → `span` (split affordance) | 0 | `align` | `data-testid`, **`onClick`** (not `onSelect`) | 0/0/0 | yes: `AppContextMenu` + `tabMenu` (tab right-click) |
| 2 | `components/app-header-task.tsx` | 6 | 3 | 1 → Button | 0 | `align`, `data-testid` | 2 items spread `reachableDisabledProps` + `ignoreSelect`; `&&` bodies | 0/2/0 | no; `useMenuTooltip` |
| 3 | `components/app-sidebar.tsx` | 1 | 1 | 2 → Button | 0 | `align`×2, `side` | `disabled`, dynamic `{icon}{label}`; `MENU_CLOSE_INSTANT` | 0/0/0 | yes: `MenuEntries`+`DROPDOWN_PARTS` (task ⋯), 2× `AppContextMenu` (`taskRowMenu`, `rowMenu`/`workspaceRowItems`) |
| 4 | `components/composer/attach-menu.tsx` | 4 | 4 | 1 → Button | 0 | `align`, `side`, **`onCloseAutoFocus`**, conditional `className` | `disabled`×2; bodies are an `Entry` component (icon+label+description) | 0/0/0 | no |
| 5 | `components/diff-header-menu.tsx` | 2 | 1 | 1 → Button | 0 | `align`, `data-testid` | `disabled`; `ChoiceItem` with `role="menuitemradio"`+`aria-checked`+check-icon span | **2**/3/0 | no |
| 6 | `components/git/git-actions-menu.tsx` | 1 | 1 | 1 → Button | 0 | `align`, `data-testid` | `data-primary`, dynamic icon lookup, `reachableDisabledProps` spread | 0/0/0 | no |
| 7 | `components/git/sync-actions.tsx` | 1 | 1 | none (items only, embedded in other menus) | 0 | — | `reachableDisabledProps`+`ignoreSelect`, `title` tooltip, two-line reason `<span>` | 0/0/0 | no (hand-rolled entry list) |
| 8 | `components/hosts/host-row.tsx` | 3 | 0 | 1 → Button | 0 | `align` | `onSelect`, plain text | 0/0/0 | no |
| 9 | `components/inbox/inbox-screen.tsx` | 1 | 1 | 1 → Button | 0 | `align` | dynamic label | 0/0/0 | no |
| 10 | `components/open-in-editor-button.tsx` | 2 | 2 | 1 → Button | 0 | `align`, `data-testid` | `data-editor-id`, `&&` bodies | 0/1/0 | no; `useMenuTooltip` |
| 11 | `components/providers/account-row.tsx` | 3 | 0 | 1 → Button | 0 | `align` | `onSelect`; 1 **destructive** (`text-destructive`) | 0/0/0 | no |
| 12 | `components/send-to-agent-menu.tsx` | 1 | 1 | 1 → Button | 0 | `align` | `disabled`, `&&` body | 0/0/0 | no |
| 13 | `components/settings/mcp-servers-section.tsx` | 2 | 1 | 1 → Button | 0 | `align` | conditional body; root `onOpenChange` | 0/0/0 | no |
| 14 | `components/settings/plugins-section.tsx` | 4 | 0 | 1 → Button | 0 | `align` | `disabled`×4, `title` tooltip | 0/0/0 | no |
| 15 | `components/settings/profiles-section.tsx` | 2 | 1 | 1 → Button | 0 | `align` | conditional body; root `onOpenChange` | 0/0/0 | no |
| 16 | `components/sidebar-footer.tsx` | 4 | 0 | 1 → Button | 0 | `side`, `align` | `onSelect`, plain text | 0/0/0 | no; `useMenuTooltip` |
| 17 | `components/tab-overflow-menu.tsx` | 1 | 1 | 1 → Button | 0 | `align`, `data-testid` | `aria-current`, **`ref`**, `TabLabel` component body | 0/0/0 | no |
| 18 | `components/tab-registry.tsx` | 4 | 4 | 1 → Button | 0 | `align` | **`onClick`** (not `onSelect`); ChatIcon/PanelIcon bodies; root **controlled `open`** | 0/2/0 | no |
| 19 | `components/theme-toggle.tsx` | 1 | 1 | 2 → Button (held in a variable) | 0 | `align`, `side` | `role="menuitemradio"`, `aria-checked`, `onClick` | 0/0/0 | no; `useMenuTooltip` |
| 20 | `components/timeline/run-timeline.tsx` | 2 | 0 | 1 → Button | 0 | `align`, `data-testid` | `onSelect`, plain text | 0/0/0 | no; `useMenuTooltip` |
| 21 | `components/ui/app-context-menu.tsx` | 0 (context flavour) | — | 1 → `Slot.Root` wrapping caller's children | 0 | `contentProps` passthrough with `data-*` | model supplies everything | 0/0/0 | **is** the renderer (`CONTEXT_MENU_PARTS`) |

Already on the model: the workspace-tab right-click (`App.tsx` → `tabMenu`),
the file explorer's two row menus (`file-explorer-pane.tsx` → `fileRowMenu`,
`dirRowMenu`, through `AppContextMenu`), and the sidebar's task rows (2×
`AppContextMenu` + the ⋯ dropdown through `MenuEntries`). That is 5 menu
surfaces; 16 files remain pure compound.

Totals:

- **49** literal `<DropdownMenuItem>`; **0** literal `<ContextMenuItem>`
  (every context item is model-rendered through `MenuEntries`).
- **22** triggers, all `asChild`: 19 wrap our `Button`, 1 a `span`, 2 a
  `Button` held in a variable, 1 is `Slot.Root` wrapping caller children. (The
  pre-read's "25" counted `asChild` occurrences on any element, including
  Tooltip/HoverCard triggers.)
- **0** literal `Sub`/`SubTrigger`/`SubContent` in any call site. Sub menus
  exist only through the model: one today ("Move to space",
  `lib/menu-models.tsx:249`), rendered by `MenuEntries` into both flavours.
- **23/49** items have arbitrary bodies: 19 with real nested JSX (spans,
  components, `&&`/ternary, `.map`), 4 more dynamic label expressions only.
- **9** literal items take `disabled`; **4** spread `reachableDisabledProps`
  (aria-disabled + aria-describedby + `ignoreSelect`); the model renders more
  dynamically (`menu-models.tsx` defines 24 item builders, ~8 of them with
  `note`/`reachable`).
- **1** destructive item (`account-row.tsx:163`, `text-destructive` +
  `focus:bg-menu-hover`); the model has none.
- **0** `DropdownMenuCheckboxItem` / `DropdownMenuRadioItem` anywhere
  (confirmed by grep); 2 files hand-roll `role="menuitemradio"` +
  `aria-checked` (`theme-toggle.tsx`, `diff-header-menu.tsx`).
- Label ×2, Separator ×8, Group ×0, Portal ×0 (direct).
- Content props used: `align` (19 files), `side` (3), **`sideOffset` (0** —
  only the wrapper default 4), `onCloseAutoFocus` (1), `data-testid` on
  Content (6), conditional `className` for `MENU_CLOSE_INSTANT` (4 files).
- Root props: `onOpenChange` on 10 files (5 of them the `useMenuTooltip`
  grace window), controlled `open` on 1 (`tab-registry.tsx`).

Loading note: 2 files use `onClick` on items instead of `onSelect` (App.tsx
split, tab-registry), 1 puts a `ref` on an item (tab-overflow), and 1 passes
`title` for a native tooltip (sync-actions, plugins) — any replacement must
absorb those too.

## 2. Keyboard parity and the Astryx capability matrix

What the Radix-based tests and e2e pin today (grep over
`web/packages/ui/src/**/*.test.ts*` and `web/e2e/specs`):

| Behaviour | Pinned where | Astryx does it | Evidence |
|---|---|---|---|
| Enter/Space on trigger opens | `composer-attach-menu.test.tsx:84` ("Enter on the trigger opens it") | Yes — trigger `onKeyDown` handles Enter, Space, ArrowDown (ArrowUp opens on the last row) | `DropdownMenu.tsx:1718-1750` |
| ArrowDown moves between items | `composer-attach-menu.test.tsx:84` (ArrowDown + Enter picks) | Yes — `useListFocus` vertical arrows, wrap-around on (macOS-style) | `useListFocus.ts:785-790`, `DropdownMenu.tsx:1291-1302` |
| Home/End | **not pinned anywhere** | Yes — `hasHomeEnd` default true, jumps to first/last enabled row | `useListFocus.ts:84-87, 791-792` |
| Typeahead | **not pinned anywhere** | Yes — `useTypeahead` over row `textContent`, matches label only, disabled rows included | `DropdownMenu.tsx:1306-1316` |
| Escape closes the menu | e2e `context-menus.spec.ts` CM-01 (Escape → `role="menu"` count 0); `app-sidebar-rows.test.tsx:672` | Yes — `onEscape: closeMenu` consumed in the list handler; sub-menus: Escape closes just that level (APG) | `DropdownMenu.tsx:1296-1301`, `DropdownMenuSubMenu.tsx:1078-1085` |
| Escape/focus return to trigger | not pinned directly for menus (Radix behaviour; App.tsx *prevents* it for tab Rename, attach-menu *redirects* it to the textarea via `onCloseAutoFocus`) | Yes — `returnFocusForLastInput` returns focus to the trigger, ring suppressed after pointer input (our B3 rule); **no `onCloseAutoFocus` hook to prevent/redirect it** | `DropdownMenu.tsx:1147-1155`, `utils/focusReturn.ts` |
| Enter/Space selects the item | `composer-attach-menu.test.tsx:92` | Yes — synthesized click carrying the key's modifiers, `detail: 0`; auto-repeat ignored | `menuItemRoles.ts:70-90`, `DropdownMenuSubMenu.tsx:1087-1099` |
| Sub menu opens with ArrowRight | `app-sidebar-rows.test.tsx:700-712` (pointerMove + ArrowRight on the SubTrigger) | Yes — ArrowRight/Enter/Space opens the flyout and focuses its first item; **ArrowLeft** closes it and returns focus to the row (RTL-aware) | `DropdownMenuSubMenu.tsx:1005-1030, 1107-1111` |
| Disabled-but-reachable items | heavily pinned: `aria-disabled="true"` + `aria-describedby` → reason id + "selecting it does nothing" (`git-actions-menu.test.tsx:47-56`, `sync-menu.test.tsx:82-85`, `app-header-task.test.tsx:277-302`, e2e CM-04) | Yes — `reachesDisabledItems: true`: arrows/Home/End/typeahead visit `[aria-disabled="true"]` rows, which stay inert; hover skips them | `DropdownMenu.tsx:1293`, `useListFocus.ts:146-156`, `menuItemRoles.ts:33-40`, `menuItemHover.ts` |
| Checkbox/radio items | **we use none** (no `DropdownMenuCheckboxItem`/`RadioItem` anywhere, grep); 2 call sites hand-roll `role="menuitemradio"`+`aria-checked` (`theme-toggle.test.tsx:32-45` pins it, `diff-header-menu` ChoiceItem) | Yes — `DropdownMenuCheckboxItem`/`RadioItem` exist; their roles are in the roving selector set; our hand-rolled radio can keep `aria-checked` via host attrs but **`role` is forced to the row's own** — radio semantics need the real components | `menuItemRoles.ts:15-27`, `DropdownMenuCheckboxItem.tsx`, `DropdownMenuRadioItem.tsx`, `DropdownMenuItem.tsx:14-17` |
| Destructive styling | 1 item (`account-row.tsx:163` `text-destructive focus:bg-menu-hover`) | Yes — `variant: 'destructive'` recolours label/description/icon in the error colour; our Tailwind class can stay on top (`className` is merged) | `DropdownMenuItem.tsx:104-111, 257-261` |
| Item icon + rich start content | `menu-item.test.tsx` (icon, title, description, shortcut; `data-slot="menu-item-shortcut"`) | Yes — `icon: ReactNode \| IconType`, `label: ReactNode` (JSX accepted), `description`, `endContent` (right side) | `DropdownMenuItem.tsx:126-130`, `DropdownMenuItemData` `DropdownMenu.tsx:330-365` |
| Custom node as label | 23/49 items | Yes — `label: ReactNode` | `DropdownMenu.tsx:344` |
| `asChild` trigger (our Button) | 22 triggers, all `asChild` | Yes — `renderTrigger={props => <Button {...props}/>}` spreads ref/id/press/keyboard/ARIA props; our own Button keeps its look | `DropdownMenu.tsx:395-417, 425-452, 1904-1906` |
| Controlled open | `tab-registry.tsx:394` (`open`/`onOpenChange`) | Yes — `isMenuOpen` + `onOpenChange`; a mounted-open does not steal focus (#5976) | `DropdownMenu.tsx:2056-2081, 1322-1345` |
| `side`/`align` | `align` in 19 files, `side` in 3 | Yes — `placement: 'above'\|'below'\|'start'\|'end'` and `alignment: 'start'\|'center'\|'end'` with viewport auto-flip (CSS anchor positioning) | `useLayer.tsx:326-331`, `DropdownMenu.tsx:466-476` |
| `sideOffset` | 0 call sites (wrapper default 4) | Fixed, not a prop: the popover offset is `--spacing-1` (4px) — matches our default exactly; a call site that ever needs another offset has no knob | `DropdownMenu.tsx:1972` |
| Width control | conditional `className` (`min-w-56`, `MENU_CLOSE_INSTANT`) | Yes — `menuWidth` (min-width by default, intrinsic sizes honoured), `menuMaxHeight` lifts the 300px cap; `className` merges on the menu element | `DropdownMenu.tsx:447-460, 1955-1975`, `menuWidth.ts:20-33` |
| Portal/container | `overlay-container.test.tsx` pins: content inside the dialog's `overlay-root` when opened in a dialog, else `document.body` | **No container prop.** The menu renders inline (native `popover` API → top layer, paints above everything, including our native `<dialog>`), and only portals out when an ancestor cannot contain it (overflow/transform) | `useLayer.tsx:400-420, 1226-1228`, `DropdownMenu.tsx:560-575, 1066-1090` |
| Touch bottom sheet at 390 | we want the desktop popover at every width | **The popover is the default.** `presentation` omitted → `'popover'`; the sheet appears only when `presentation: 'adaptive'`/`'bottom-sheet'` is passed (compact + coarse pointer). Note: sub-menus default to `presentation: 'adaptive'` drill-in on coarse pointers — pass `'flyout'` to pin | `DropdownMenu.tsx:2053-2054`, `useAdaptivePresentation.ts:44-68`, `DropdownMenuSubMenu.tsx:417-430` |
| aria-live / role=status | Wave 2 rule: no live region left behind | The menu itself renders none (`useAnnounce`'s page-body regions are created lazily on first *announce* call; the popover's announce path is dialog-role-only). Our wrappers already strip Button's | `useAnnounce.ts:200-216, 285+`, `usePopover.tsx:814-847` |
| Native popover top layer | n/a (Radix portals + `hideOthers`) | Yes — `popover="auto"` + `popovertarget` press-hold; sub-menu flyouts are `popover="manual"` nested inside, closed via `hidePopover()` | `DropdownMenu.tsx:553-575, 1066-1090`, `useLayer.tsx` |
| Context menu keyboard open (Shift+F10/Menu key) | `app-context-menu.tsx` implements it itself on the trigger | Yes — a keyboard-initiated `contextmenu` (Shift+F10 / Menu key) opens it and shows the focus ring; right-click opens without one | `ContextMenu.tsx:530-533, 698` |
| Hover moves the highlight | Radix default (pinned only by frames) | Yes — DOM focus is the single highlight; mouse `pointermove` focuses the row under it with `preventScroll` (no runaway scroll) | `menuItemHover.ts:22-52` |
| Tab key | Radix default | Tab dismisses the whole menu stack and moves focus on from the trigger (APG menu button) | `DropdownMenuSubMenu.tsx:1050-1068` |
| `MENU_CLOSE_INSTANT` (no exit fade under a dialog) | 4 files pass a conditional `className` | The wrapper can still pass `className`; Astryx's exit motion is `layerAnimations` StyleX — overriding it from Tailwind needs verification in the real window | `Popover/usePopoverSurfaceMotion.ts` |

Two gaps worth naming now, because both are wrapper-owned behaviour today:

1. **`onCloseAutoFocus` has no Astryx equivalent** (attach-menu redirects
   focus to the composer textarea; App.tsx prevents Radix's restore during tab
   Rename). The wrapper must re-implement the redirect around Astryx's
   internal `returnFocusForLastInput`, or the behaviour is lost.
2. **`role` on an item cannot be overridden** (`DropdownMenuItem.tsx:14-17`),
   so the two hand-rolled `menuitemradio` call sites must move to
   `DropdownMenuRadioItem` (or keep the Radix item).

Also confirmed by reading: a data-mode item that should keep the menu open
sets `hasCloseOnSelect: false` (not `onSelect` + `preventDefault` — we have
no `preventDefault` uses today); `DropdownMenuSubMenu` is **one** component
(row + flyout), not the Radix `Sub`/`SubTrigger`/`SubContent` trio, and its
flyout renders inline (native popover), not portalled
(`DropdownMenuSubMenu.tsx:29-44, 1325, 1403-1440`).

## 3. Throwaway render check (jsdom, vitest)

A temp test (`src/components/ui/spike-astryx-dropdown.test.tsx`, deleted
afterwards, never committed) rendered
`@astryxdesign/core/DropdownMenu` with `renderTrigger={props => <Button …{…props}/>}`
(our Button) and data items: one with a JSX label body, one plain, one
`isDisabled`, one with nested `items`. Verbatim observations
(full log: `/tmp/astryx-wave2/menu-spike/step3-observations.txt`):

- **Opens on click.** `[2] trigger aria-expanded after click: true
  aria-haspopup: menu aria-controls: _r_0_ resolves: yes`. Our Button works
  as the trigger through `renderTrigger` (props spread: ref/id/press/keys/
  ARIA all landed on it).
- **Roles/attributes.** Menu: `<div id=_r_0_ role="menu" tabindex="-1"
  aria-labelledby=<trigger id> data-astryx-menu-press
  class="astryx-dropdown-menu" data-presentation="popover">`. Items:
  `<div tabindex="-1" role="menuitem">` (a real div, no button wrapper).
  Disabled item: `aria-disabled="true"` — the same convention our
  reachable-disabled items use. Submenu row: `aria-haspopup="menu"
  aria-expanded="false"`. Description renders as a second line inside the
  row.
- **Live region: none.** `[2] live regions after open: 0 []` (and 0 before).
  Our Button wrapper's live-region strip holds under the menu too.
- **Keyboard.** ArrowDown on the trigger → focus on the first item; a second
  ArrowDown → the next item. Enter on the first item → `jsxSelect calls after
  Enter on first item: 1`, `trigger aria-expanded: false` (selected +
  closed). Escape → `menus after Escape: 2, active: button[spike-trigger]`,
  `trigger after close: false` — focus returned to the trigger. ArrowRight on
  the submenu row → `row aria-expanded: true`, and the sub child row is
  `display: block` inside the flyout's own `role="menu"`. Click on the sub
  child → handler called, whole menu closed.
- **Controlled open.** `isMenuOpen` false→true renders the menu (1
  `role="menu"`), calls `onOpenChange` once, and a code-open focuses the
  first item.
- **Compound mode works too.** Children (`DropdownMenuItem` /
  `DropdownMenuSubMenu`) render the same surface (`aria-label="Compound"`).
- **DOM placement: inline, not portalled.** The chain from the menu to body
  is `div < div#_r_2_[popover=auto] < div < div#_r_0_` with
  `body children: 1` (the test container): the popover layer renders beside
  the trigger, and the layer wrapper carries `popover="auto"` (jsdom has no
  `showPopover`; Astryx falls back to display toggling and open/close still
  worked).
- **The DOM stays mounted while closed.** `menus after Escape: 2` (the root
  menu and the sub flyout remain in the DOM, hidden), and 2 `role="menu"`
  elements exist even before the first open. Our e2e asserts
  `[role="menu"]` `toHaveCount(0)` after close/choice (5 places:
  `tabs-overflow.spec.ts:25,34,42`, `tabs-reorder.spec.ts:24`,
  `task-window-desktop-mode.spec.ts:153`, plus CM-01) and
  `composer-attach-menu.test.tsx:53` asserts `queryByRole("menu")` is null —
  those break unless the wrapper mounts the Astryx surface only while open
  (exactly the Wave 2.2 Popover wrapper's pattern).

## 4. Cost of A and cost of B

**The pre-read's central fear is already answered by the source: option A
does not need a general children walker.** Astryx `DropdownMenu` has a
compound mode — `children` render straight into the menu
(`DropdownMenu.tsx:519-523, 1819-1821`), with the item components
(`DropdownMenuItem`, `DropdownMenuSubMenu`, `DropdownMenuDivider`) reading
the shared context. So our compound wrappers can *re-render* each child as
the Astryx equivalent instead of collecting data: the only structure that
needs hoisting is the Radix `Sub`/`SubTrigger`/`SubContent` trio into
Astryx's single `DropdownMenuSubMenu` — and **no literal call site uses the
trio** (Step 1: 0 everywhere); the only consumer is `MenuEntries`, which is
ours and can render `DropdownMenuSubMenu` directly.

### Cost of A (keep compound wrappers, Astryx compound mode underneath)

| Piece | Today | Estimate | Notes |
|---|---|---|---|
| `dropdown-menu.tsx` rewrite | 183 lines | **350-450** | Root owns open state + mount-while-open with exit-animation phases (the proven `popover.tsx` pattern, 440 lines incl. its phases); `Trigger` = `Slot` merge of `renderTrigger` props; `Content` → Astryx root children, `align`/`side` → `alignment`/`placement` (the same map `popover.tsx` already has), `className`/`data-testid` passthrough; `Item` → Astryx item with `label={children}`, `icon`/`description`/`shortcut`→`icon`/`description`/`endContent`, `disabled`→`isDisabled`, `onSelect`→`onClick` |
| `menu-entries.tsx` | 89 | **~60 diff** | `MenuParts` collapses to Item/Sub(one component)/Separator rendering Astryx; `reachableDisabledProps` maps almost 1:1 (Astryx rows already carry `aria-disabled` and stay in roving focus) |
| `app-context-menu.tsx` | 95 | **~40 diff** | Astryx `ContextMenu` wraps `children` in a trigger `div` (no Slot/`asChild`): accept one extra wrapper element on the 5 model-driven surfaces, or keep the Radix context menu for them; the native desktop path is untouched |
| Behaviour the wrapper must re-own | — | **~60** | `onCloseAutoFocus` has no Astryx hook (attach-menu's focus redirect, App.tsx's prevent); `MENU_CLOSE_INSTANT` becomes unmount timing instead of a class |
| Call sites | 21 files | **0 lines** | The whole point of A |
| Tests | — | **200-350 lines, ~8 files** | `menu-item.test.tsx` (re-pin `data-slot`/classes onto the wrapper's nodes), `overlay-container.test.tsx` (the portal-into-`overlay-root` contract is unsatisfiable — rewrite to a hit/inline assertion), keyboard tests should pass unchanged if behaviour holds; the e2e `toHaveCount(0)` assertions fix themselves via mount-while-open |

**Total A: ~500-700 production lines, 0 call-site lines, 200-350 test
lines.** Risks: focus/Escape/close timing lives in the wrapper's phase
machine; the two `menuitemradio` call sites must move to
`DropdownMenuRadioItem` (role cannot be overridden); the ContextMenu
trigger wrapper `div` changes the DOM of 5 row surfaces.

### Cost of B (move call sites to the `MenuEntry` model)

Everything in A's first three rows is still required — the shell (root,
trigger, content, `MenuEntries` on Astryx) is identical work. On top:

- **Model extension, ~100-150 lines** (`menu-model.ts`, `menu-entries.tsx`):
  the model's `label` is `string` and `toNative`/`nativeLabel` consume
  strings (`menu-model.ts:19, 84-107`); the 23 arbitrary bodies need a rich
  body field beside the native-safe label (icon, description, shortcut/
  `endContent`, note styling), a radio kind for the 2 `menuitemradio` sites,
  and `enabled`/`reachable` semantics map onto `isDisabled`. The model forks
  into "native label + web body" unless carefully shaped.
- **Call-site rewrites: ~600-1,000 changed lines across 16 pure-compound
  files** (49 items + 22 triggers). Easy end: `sidebar-footer` (~30 lines,
  4 plain items). Hard end: `tab-registry` (~120: controlled open, `.map`
  lists, conditionals, trailing spans, 4 `data-*`), `app-header-task`
  (~120: 2 reachable-disabled spreads), `attach-menu` (~80: `Entry`
  component + `onCloseAutoFocus`), one 25-60-line slice for each of the
  rest. Every rewritten menu re-risks its own disabled/conditional logic,
  and each file's tests exercise it again.
- The model menus (5 surfaces) ride along free — they already feed
  `MenuEntries`.

**Total B: A's ~500-600 production lines + ~100-150 model lines +
600-1,000 call-site lines**, i.e. roughly **2x A's diff with call-site
regression risk in 16 files**, in exchange for one data model across web
and native (which the 5 model surfaces already give us where it matters:
the task/file/tab menus that also pop natively on desktop).

### Cost of C

Zero now, but the final wave must remove `radix-ui` (ADR-0064 step 3,
`FINAL_BUDGET`), so C only postpones the same wrapper work while both menu
systems ship in the initial bundle until then.

## 5. Bundle delta

Method: production build (`cd web/packages/ui && bun run build`, the same
command and machine), `initialSizes` from `scripts/check-demo-build.mjs`
(entry + modulepreloads JS, stylesheets, gzip level 9) on
`internal/server/dist`, before and after a throwaway branch-local change
that imported `@astryxdesign/core/DropdownMenu` and
`@astryxdesign/core/ContextMenu` (deep imports) and rendered each once
from `App`. The change was reverted with `git checkout -- .` and
`git status` confirmed clean; the baseline rebuild reproduced the same
numbers byte for byte.

| | Initial JS (gzip) | Initial CSS (gzip) |
|---|---|---|
| Baseline (Wave 2.2 head) | 1,273,164 B | 52,568 B |
| + Astryx DropdownMenu + ContextMenu | 1,304,594 B | 56,099 B |
| **Delta** | **+31,430 B (+2.5%)** | **+3,531 B (+6.7%)** |

- Raw entry delta: 4,163,368 → 4,262,494 B (+99,126 B raw).
- All of the CSS delta is the Astryx StyleX stylesheet
  (19,516 → 23,047 B gzip); Tailwind's `index.css` is byte-identical.
- **How much is Popover/Layer code we already ship: none of it.** The
  baseline already contains the whole Layer stack (`hidePopover`,
  `showPopover`, `anchorName`, `position-visibility`, `layerStack` all
  present before the change) because Waves 0/2.1/2.2 ship Popover, Tooltip
  and Dialog. Every menu-specific marker (`popovertarget`,
  `reachesDisabledItems`/useListFocus, `@astryx.dropdownMenu.label`,
  `@astryx.contextMenu.label`, `data-astryx-submenu-host`) was absent in the
  baseline and appears with the menus: the +31.4 KB is the menu family
  itself (DropdownMenu, SubMenu, Item/Divider/selectable items,
  ContextMenu, useListFocus, useTypeahead, useMenuPress, useMenuHover,
  i18n).
- The touch bottom-sheet machinery is **code-split out of the initial JS**:
  the with-menus build adds lazy chunks (`MenuBottomSheet`,
  `MenuBottomSheetActionList`, `resolveSnapPoint`, `SwipeActionsLayer`) that
  are not preloaded and cost 0 initial bytes unless a menu asks for the
  sheet presentation (we never would).
- Against the size gate (ADR-0064 Decision 9): the temporary budgets are
  initial JS 1,290,000 B and initial CSS 55,296 B. The menu addition alone
  lands JS at 1,304,594 (**+14,594 over**) and CSS at 56,099 (**+803 over**).
  The same PR removes Radix's menu code: the radix modules our wrappers pull
  (`@radix-ui/react-dropdown-menu` 2,401 + `react-context-menu` 2,828 +
  `react-menu` 6,950 + `react-roving-focus` 2,687 B gzip of source,
  tree-shaken in the bundle) are **~14.9 KB gzip**, so the expected net is
  about **+16.5 KB JS** (≈ 1,289,700 — just inside the JS budget) and
  **+3.5 KB CSS** (≈ 800 B over, since Radix ships no CSS to offset it).
  2.3 must trim ~1 KB of CSS or move the ratchet with that justification.

## 6. Recommendation

**A — keep the compound wrappers, render Astryx's compound mode underneath,
and let `MenuEntries` render Astryx items directly.** (The pre-read's
Recommendation B assumed Astryx `DropdownMenu` was data-only; it is not —
compound children are a first-class mode, `DropdownMenu.tsx:519-523,
1819-1821`, verified rendering in Step 3 — so A keeps its zero-call-site
property AND gets the model path for free, because `MenuEntries` is ours.)

The numbers behind it:

- **Diff**: A ≈ 500-700 production lines, **0 call-site lines**; B ≈ the
  same wrapper work **plus** ~100-150 model lines **plus** 600-1,000
  call-site lines across 16 files (≈ 2x A with regression risk in every
  rewritten menu). C is 0 now and the same work later.
- **Keyboard/a11y parity**: every behaviour our tests pin is present in
  Astryx source and the jsdom check (Step 2/3), including the
  reachable-disabled convention (`aria-disabled` + roving through disabled
  rows) that we hand-built — Astryx does it natively
  (`reachesDisabledItems: true`).
- **The model already lives where it pays**: the 5 surfaces that also pop
  the native desktop menu already go through `MenuEntry`; the 16 compound
  call sites are dropdown-only and would gain nothing from B.
- **Bundle**: +31,430 B gzip JS / +3,531 B CSS for Astryx menus, ~14.9 KB
  of radix menu source leaves in the same PR → net ≈ +16.5 KB JS, and
  none of it is new Layer/Popover code (already shipped).

Top 3 risks:

1. **Focus and close choreography in the wrapper** (the biggest): the
   mount-while-open phase machine (exit animation), replacing
   `onCloseAutoFocus` (attach-menu's textarea redirect, App.tsx's tab-Rename
   prevent), the `useMenuTooltip` grace window (5 call sites), and
   `MENU_CLOSE_INSTANT` as unmount timing. Mitigation: the Wave 2.2
   `popover.tsx` pattern is proven; pin each with the existing per-file
   tests.
2. **`ContextMenu`'s trigger wrapper `div`** (no Slot/`asChild`): one extra
   element around the 5 model-driven row surfaces; needs the CM e2e hit
   tests and frames, and possibly `triggerAs="span"`. Worst case those five
   surfaces keep Radix ContextMenu until their own step.
3. **The size gate**: CSS lands ~803 B over the 55,296 ratchet and JS ~300 B
   inside 1,290,000 only if radix's menu code really frees ~14.9 KB — my
   radix figure is module-source gzip, not the bundled/tree-shaken figure,
   so 2.3 must re-measure in-PR and trim or justify ~1 KB of CSS.

Go/no-go per option:

- **A: GO** — with the conditions above (radio call sites move to
  `DropdownMenuRadioItem` since `role` cannot be overridden; wrapper mounts
  the surface only while open so the closed-DOM stays empty; `onCloseAutoFocus`
  re-owned; real-window frames light/dark at 1280 and 390 plus the
  hit-test-inside-a-dialog gate from the Wave 2 finding).
- **B: NO-GO** as the migration strategy — double the diff for no new
  capability, and it forces the `MenuEntry` model to fork a native-safe
  `string` label from a rich web body.
- **C: NO-GO** — it defers identical work, keeps ~14.9 KB of radix menu
  code in the initial bundle, and leaves the largest, riskiest primitive
  for the end of the migration when the least calendar time is left. Keep C
  only as the fallback if A's frame loop finds a hard blocker.
