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
