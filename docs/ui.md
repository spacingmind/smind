# UI

Where the user interface lives, how it is styled and fed with data, and the
review rules for UI changes. Related: [design.md](design.md) (token and
primitive reference), [workspaces.md](workspaces.md),
[remote-access.md](remote-access.md), [architecture.md](architecture.md),
[glossary.md](glossary.md).

## Where the UI lives

| Surface | Path | Notes |
|---|---|---|
| Web UI | `web/packages/ui/` | React + Vite; built into `internal/server/dist` and embedded in the daemon binary (`bun run build`) |
| Desktop shell | `desktop/` | Tauri app (`desktop/src-tauri`) that loads the same UI built with `build:desktop` into `desktop/ui/app`; a thin client over the daemon |
| Hosted web client | `web/packages/ui/src/hosted/` | the same UI served over the relay, built with `build:hosted` (`web/packages/relay-client`, `web/packages/relay-web`); see [remote-access.md](remote-access.md) |
| Mobile | `mobile/` | Expo app, separate codebase |

The web workspace root is `web/` (bun workspaces). Source layout under
`web/packages/ui/src`: `components/`, `components/ui/` (primitives), `hooks/`,
`stores/`, `lib/`, `theme/`, `palette/`, `keyboard/`.

## Astryx migration

(ADR-0064.) The web and desktop UI are moving onto the Astryx design system
(`@astryxdesign/core`, pinned in `web/packages/ui/package.json`).

- **Wrappers first.** Each primitive in `web/packages/ui/src/components/ui/`
  keeps its props and exports and is re-implemented on Astryx, so call sites do
  not change. Migrated so far (they import Astryx): button, input, checkbox,
  switch, dialog, sheet, popover, hover-card, tooltip, dropdown-menu,
  context-menu. The remaining primitives are still Radix/Tailwind based.
- **One smind theme.** `web/packages/ui/src/theme/smind-theme.ts` defines the
  color tokens with a light and a dark value each; `smind-theme.css` is built
  from it (`bun run build:theme`, `web/packages/ui/scripts/build-smind-theme.mjs`). Scoping is
  `[data-astryx-theme="smind"]` on `<html>` plus `data-theme="light|dark"`;
  `theme-attributes.ts` and the inline pre-paint script in `index.html` set
  them, and a test keeps the two in sync. The app keeps three modes: light,
  dark, follow the system (`lib/theme.ts`).
- **Build.** Astryx compiles from source through its Vite plugin
  (`@astryxdesign/build/vite`, see `web/packages/ui/vite.config.ts`), with
  Tailwind 4 kept for layout and spacing in screens not yet moved.
- **No size gate.** The hosted bundle has no size budget (removed 2026-12-05 by
  Human decision: a slightly larger bundle is acceptable and the gate cost a CI
  round trip on most UI PRs). `web/packages/ui/scripts/check-hosted-build.mjs`
  still checks the hosted CSP, the bundle hash and that no demo-only code ships.
- **Mobile is out of scope** of the migration.
- Motion stays quiet by default. Settings → Appearance has an **Accessibility** section: Motion follows the OS `prefers-reduced-motion` setting by default and can be overridden to **Reduce** or **Allow**; **Pause animations** stops non-essential animations and transitions; **High contrast** is a modifier on the existing light and dark themes (accent and density still apply). The effective reduced-motion state is written to `html[data-reduced-motion]`; high contrast sets `html[data-high-contrast="true"]`. Non-essential animations, transitions, and the opt-in "done" check mark respect the effective preference.

## Design tokens and rules

[design.md](design.md) is the reference. In short:

- Tokens are declared in `web/packages/ui/src/index.css` (a semantic layer
  derived from a reference desktop workbench, light and dark) and mirrored for
  Astryx in the smind theme above.
- Text tokens must meet WCAG AA contrast in both themes
  (`web/packages/ui/src/lib/contrast-tokens.test.ts`).
- Forbidden in application UI, enforced by tests: hardcoded colors
  (`web/packages/ui/src/test/no-hardcoded-colors.test.ts`), Tailwind text-size
  utilities outside the `text-ui-*` scale
  (`web/packages/ui/src/test/text-ui-scale.test.ts`), stacked or hand-rolled
  shadows, ad-hoc pane headers (use `PaneHeader`), a second font family.
- When two surfaces do the same thing differently, the shared primitive wins.
- Every keyboard Tab stop shows a focus ring. A focusable region that fills an `overflow-hidden` parent (the active
  tab panel, `components/ui/tabs.tsx`) draws it as a 2px outline inset inside its edge, because a box-shadow ring
  outside the box is clipped there (B-11, issue #1077; locked by `web/e2e/specs/a11y.spec.ts` J49).

## Icon registry

Every icon goes through `web/packages/ui/src/lib/icons.ts`. Components import
`Icons` and `ICON_SIZE` from it, never from the icon library directly;
`icons.test.ts` enforces this. Names are by meaning (`Icons.retry`), so the
same concept renders the same glyph everywhere and a swap is a one-line
change. Provider brand marks live in `components/provider-icon.tsx`, file-type
glyphs in `lib/file-icons.tsx`.

## Client state

(ADR-0032.) Two libraries split the state:

| State | Owner | Where |
|---|---|---|
| Daemon data fetched over the wire (providers, accounts, profiles, tasks, usage, `daemon.info`, ...) | TanStack Query | one `QueryClient` per daemon connection; `lib/query/` |
| Client-only state read by more than one component (tabs, layout, preferences, default agent, palette) | zustand | `stores/`; persisted ones use `persist` over `localStorage` |
| Component-local state nobody else reads | `useState` | the component |

Rules:

- Query keys are built only in `lib/query-keys.ts` (the RPC name plus its
  params); a test fails on an inline key.
- Daemon events invalidate or patch queries in one place, the event bridge
  (`lib/query/event-bridge.ts`). Components do not subscribe to events to
  refetch.
- Mutations go through `useMutation` and invalidate the keys they affect.
- Rate-limited data (plan usage) reads the daemon's cache and never triggers
  provider calls by mounting, focusing or retrying; tests assert call counts.
- New UI uses the shared stores and pickers rather than a private fetch.

## Restoring the view on reconnect

(#1143.) The daemon keeps each client's own view: the open workspace and task,
and each task's tabs, panes, focused pane and split sizes (`client.view.get` /
`client.view.set`, `internal/wsapi/client_view.go`, table `client_view_state`).
The web UI sends it, debounced, whenever the layout changes
(`hooks/use-client-view-sync.ts`, `lib/client-view.ts`). On every connection it
reads the view back and, once the sidebar tree has loaded:

- replaces each named task's layout with the stored one (a replace, never a
  merge), after `restoreLayout` drops repeated tabs (also across panes), tabs
  of another task and tasks the tree no longer holds, so a reconnect never
  shows a tab twice;
- on the first connection of a page with no task in the URL, opens the view's
  task (a URL still wins);
- keeps changes made while disconnected: when the layout differs from what the
  daemon last stored, it is sent instead of restored over.

Who the client is comes from the connection where it can: a relay session is
keyed by its verified device id (a clientId it sends is ignored); a direct
connection by a random id the browser keeps (`smind:client-id`). The window
label is part of the key, so two desktop windows keep separate views. Bounds:
64 KiB and 50 tasks per view (the web UI sends at most 20), 64 views in all,
the least recently written dropped first. A revoked device's views are deleted
(on `relay.device.revoke`, at startup for any device no longer approved, and on
its next read). Neither method is offered to agents or plugins. A daemon
without these methods leaves the local behaviour unchanged.

A workspace deleted on the daemon disappears from every client: the sidebar
drops its row on `workspace.deleted` (or the resume refetch), the open task is
closed when it belonged to that workspace (the URL is cleared), its tasks'
stored layouts are dropped, and `client.view.get` never returns a deleted or
archived task or a deleted workspace. Unsent drafts are not synced between
devices.

## Appearance

The Appearance settings section (`components/settings/appearance-section.tsx`) controls the app theme (light, dark, or
follow the system), the accent colour, the "Celebrate finished work" toggle, motion/high-contrast accessibility settings,
plugin themes, custom themes imported from files, the interface/content/code font sizes, the Layout group (density,
zoom, transcript density) and the terminal's own font and colour theme.

- **Accent colour.** Six hue swatches (Neutral, Blue, Green, Violet, Orange, Rose). Neutral is the default and keeps the
  shipped neutral accent; other swatches override `--primary`, `--primary-foreground`, `--ring` and the matching
  sidebar/Astryx accent tokens for the resolved scheme. The choice is one for the whole app, separate from light/dark,
  persisted in `localStorage` (`smind:accent`, `lib/accent.ts`, `stores/accent-store.ts`, `components/accent-applier.tsx`).
  `index.html` pre-paints the stored accent before first render to avoid a flash; a sync test keeps the pre-paint map
  aligned with `ACCENT_SWATCHES`. Accent token values must keep AA contrast for primary/primary-foreground and readable
  text/focus on both themes (`lib/accent.test.ts`).
- **Accessibility.** Motion follows the OS `prefers-reduced-motion` setting by default and can be overridden to **Reduce**
  or **Allow**; **Pause animations** stops non-essential animations and transitions. **High contrast** is a modifier on the
  existing light and dark themes, not a separate theme, so accent and density still apply. The effective preference is
  written to `html[data-reduced-motion]`; high contrast sets `html[data-high-contrast="true"]`. Non-essential animations,
  transitions, and the opt-in "done" check mark respect the effective preference.

- **Custom themes (#1157).** A "Custom themes" group (`components/settings/imported-themes-group.tsx`) imports smind
  theme files from one or more picked files or a folder (only its `.json` files are read, at most 50 per import, 256 KB
  each). The format is smind's own JSON (`lib/imported-themes.ts`): the `light` and/or `dark` token sets of a plugin
  theme file (every colour token, values in the plugin-theme grammar) plus optional `smindTheme: 1`, `id` and `label`,
  so a plugin's theme file imports as is. A file is parsed with `JSON.parse` and checked token by token, never executed
  or injected as stylesheet text; each file shows a result (Supported, or Unsupported with the reasons: invalid JSON,
  another format, unknown or missing tokens, unsafe values, newer format version) and a declared-but-incomplete scheme
  refuses the file. A theme without a light or dark variant is accepted with a note and leaves that scheme on the stock
  theme, as plugin themes do. Imported themes are kept per device in `localStorage` (`smind:imported-themes`,
  `stores/imported-themes-store.ts`), each with a light/dark preview tile, an enable switch, Use and Remove. Enabled
  ones also appear in the theme picker next to plugin themes (`<label> · imported`); their qualified id starts with
  `@imported:`, which no plugin name can, and `PluginThemeApplier` resolves them from the local list rather than the
  daemon, dropping the selection when the theme is disabled or removed. **Export** saves the theme in use (plugin or
  imported) as `<id>.smind-theme.json` in the same format; the built-in theme is not exportable (its tokens use
  `var()`/`color-mix()`, which the format does not allow). A **Warp theme** (`.yaml`/`.yml`, `lib/warp-theme.ts`)
  imports too: its `details` (`darker` or `lighter`) picks the dark or light scheme, the background, foreground and 16
  ANSI colours are used as they are, and every other token is mixed from them as a hex colour (surfaces step from the
  background toward the foreground; error, success, warning, diff and git colours use the ANSI red, green, yellow and
  blue; the accent is the ring and terminal cursor, and the first side of a gradient accent). The other scheme stays on
  the stock theme. The file is read by a small parser for plain `key: value` maps only (no lists, anchors, flow
  collections or multiple documents), and every colour must be hex. A folder import reads `.json`, `.yaml` and `.yml`
  files. Other formats (VS Code JSON) are refused with a note.

- **Terminal (#1159).** A "Terminal" group (`components/settings/terminal-appearance-group.tsx`) sets the terminal's
  font and colours apart from the code font and syntax colours that diffs and file views use. **Follow code font** (on by
  default) gives the terminal the code font (the platform monospace stack) at 13px times the Code size step (12/13/15px
  for Small/Medium/Large); off, it has its own **font family** (a CSS font list; letters, digits, spaces, commas, quotes,
  dots, dashes and underscores only, with the code font as fallback) and **font size** (8 to 32px). **Colour theme** is
  "Same as app" (default: the app theme's `--terminal-*` tokens, so a plugin or imported app theme still themes the
  terminal), the built-in **Light** or **Dark** palette, or any plugin theme or enabled imported theme: its `--terminal-*`
  tokens are the palette, so the Custom themes import pipeline is also the terminal theme import. A theme with one
  scheme keeps it in both light and dark. A live preview shows sample output and the 16 ANSI colours in the chosen font
  and palette. The choice is one value in `localStorage` (`smind:settings:terminalAppearance`, `lib/terminal-appearance.ts`,
  `stores/terminal-appearance-store.ts`) that stores the chosen palette itself, so the terminal keeps it if the source
  theme is later disabled or removed (pick it again to take a re-imported version). Open terminals pick up changes live
  (`TerminalPane` re-applies xterm's `theme`, `fontFamily` and `fontSize` and re-fits); a chosen palette only reaches xterm
  and its inset, never the document, so the app theme and the syntax highlighting (`--syntax-*`) stay as they are.

- **Desktop window (desktop build only, #1160).** A "Desktop window" group sets sidebar **vibrancy** and its material
  (Sidebar, Window, HUD, Menu), **window opacity** (60 to 100%) and a **task window theme** (Same as app, Light, Dark,
  System). Rust owns the values in `appearance.json` next to the other desktop state (`desktop/src-tauri/src/appearance.rs`,
  commands `appearance_get`/`appearance_set`), per machine, read on launch. Vibrancy needs a transparent window, so
  vibrancy and opacity exist on macOS only (default: vibrancy on there, no effect elsewhere); opacity is applied by the UI
  as page opacity and Rust clamps it to 0.6..=1. The task theme is one setting for every task window (the pool labels
  `task-1..8` are reused by unrelated tasks); a pinned task window never writes the stored preference nor main's remembered
  launch surface. The launch sequence is unchanged: windows are created hidden with an opaque surface background, which
  is the pinned theme's surface for a task window.

- **Layout (#1158).** A "Layout" group (`components/settings/layout-density-group.tsx`) under Font size sets three
  things, kept per device in `localStorage` (`smind:settings:layout`, `lib/layout-density.ts`,
  `stores/layout-preferences-store.ts`) and put on `<html>` by `main.tsx` before the first frame, so a reload or a new
  launch keeps them. Each value falls back to its default on its own when the stored one is missing or invalid.
  - **Density** (Compact, Comfortable, Spacious; default Comfortable) sets `html[data-density]`, which rescales
    Tailwind's one spacing token `--spacing` (0.21875rem, 0.25rem, 0.28125rem). Every padding, margin, gap and size
    utility is a multiple of that token, so spacing changes across the app together and layout stays proportional.
  - **Zoom** (80, 90, 100, 110, 125%; default 100%) multiplies the root font size and the two px-based type scales
    (`--ui-font-size` for `text-ui-*`, `--content-size` for prose) by `--ui-zoom`, with `html[data-ui-zoom]` set when it
    is not 100%. The viewport breakpoints are media queries, which a root font-size change does not move, so the phone
    layout starts at the same window width at every zoom (container queries in rem do follow the zoom). Zoom is global
    on web. The desktop app already has a per-machine webview zoom (View, Zoom In/Out/Reset), so there the row only
    points to it and the web zoom is not applied, so the two never compound; a per-window desktop zoom is not built.
  - **Transcript** (Compact, Comfortable, Spacious; default Comfortable, the transcript's previous spacing) sets
    `html[data-transcript-density]`, which sets the transcript's own variables: the gap between turns
    (`--transcript-turn-gap`), between a turn's parts (`--transcript-item-gap`) and between timeline rows
    (`--transcript-row-gap`), and the prompt bubble's maximum width (`--transcript-bubble-max`: 95%, 85%, 75%). Compact
    also hides a finished run's routine metadata line (model, effort, duration, age and the like: the footer marked
    `data-transcript-meta="routine"`); an abnormal ending's sentence and its actions always stay.

## Sidebar, New task and hosts

- **Top quick actions:** New workspace (opens the Add project dialog), Search, Automations. There is no top "New task":
  a task is always created from inside a workspace.
- **New task from a row:** hovering or keyboard-focusing a workspace row shows a `+` ("New task in <workspace>") beside
  the ⋯ menu; a space row has the same `+` and opens the dialog with its Space field already set to that space (still
  editable). The command palette keeps its "New task in <workspace>" entries: one per workspace, so with nothing
  selected there is never a workspace-less "New task" that would have to guess (A-14, issue #1077; a lone workspace's
  entry reads just "New task").
- **Add project, a path that is not there (A-15, issue #1077):** the folder check says "This folder does not exist on
  <host>." under the field before submit. A submit that reaches `workspace.create` first (Enter straight from the
  field) gets the daemon's raw stat error back; the dialog shows that same plain sentence (and "This path is a file,
  not a folder." for a file), never Go's `stat … no such file or directory`. Other refusals stay the daemon's sentence.
- **Footer icon line:** Usage, Inbox, Hosts, then Help, Theme, Settings. There is no add-workspace icon.
- **New task dialog** keeps its width whatever the branch names: the dialog body and form are single `minmax(0,1fr)`
  grid tracks, branch rows truncate with an ellipsis and carry the full name as their `title`.
- **Runs on (issue 1142):** with fleet on and at least one approved host, the New task dialog shows a "Runs on" radio
  list (`remote.targets`): this host, then each host, disabled with the daemon's reason when its link is down or its
  grant lacks create. Only a sub-task can run on another host (the remote task is filed under its parent, so it shows
  in the tree); a top-level task lists the hosts disabled with that reason. Picking a host swaps the local controls
  (worktree, base, space) for the host's project (`remote.read workspaces`), agent, model and first prompt, and submit
  sends `remote.write {op: "create", parentTaskId}`. The pick is remembered per client in `smind:new-task-host` and
  reused while that host still takes creates.
- **Add project on a connected host (issue 1142):** in the Add project dialog's Where step, a connected host whose grant
  names project folders offers "New project here": pick one of those folders, name the new folder, keep or drop git, and
  "Add on <host>" sends `remote.write {op: "project"}`. Other fleet hosts stay disabled with "This host doesn't let this
  computer add projects". The grant editor (Settings → Hosts) has "Add new projects under these folders" with one folder
  per line; approval needs at least one folder while it is on.
- **Only workspaces added here (issue 1142):** `workspace.create` takes the browser's `clientId` and the daemon labels
  the new workspace with the client that added it (`createdByClient`: `local:<clientId>` on a direct connection,
  `device:<id>` over the relay, nothing for the CLI or an agent). `client.whoami {clientId}` gives a connection its own
  label. When a workspace another client added is in the tree, the Task list header shows a host toggle that hides those
  workspaces and their tasks (remembered per client in `smind:sidebar-hide-other-clients`); unlabelled workspaces always
  stay, pins and notifications of hidden ones are kept, and a filter that hides every workspace says so. A clone is not
  labelled yet (an older daemon refuses unknown clone params).
- **Hosts popover** (footer icon) is about hosts and the daemon only: the connection state, this daemon (name and
  version), provider connectivity when the daemon knows any host (state and since time from `run.health`), the Daemon
  and Daemon server settings entries (desktop), the other saved connections (click to switch the
  whole app; with a run live it asks first), approved fleet hosts (listed, not switchable) and "Add host". The icon's
  dot reflects the connection only. Providers and Profiles are agent setup and live in Settings.

## Composer

The composer sends prompts on the selected chat. A chat is bound to the provider of its first run. The model picker lists every available provider and its models, current provider first. A pick under the bound provider changes the model as usual; a pick under another provider stages a switch (provider, model, mode) for the next turn, shown in the composer and on the picker trigger, with a toast "Switched to <provider> · <model> for the next turn" and an Undo that clears it. The staged choice is applied atomically when the next prompt is sent, preserving per-provider session handles on the daemon-owned timeline (#1295): switching back to a provider with a saved handle resumes it natively, while switching to a provider with no saved handle starts a fresh session seeded with bounded history (`chat.switchBudget`) and the task brief, and the timeline marks the boundary with its carry mode (#1147, #1295). If the switch cannot be applied (for example unconfigured provider, unsupported permission mode, or a failed start), the chat stays unchanged, nothing stays staged, and an error toast shows the reason. The staged state lives in the composer only, is human-only, and is cleared once applied.

A mid-turn steer shows as one "You steered" row in the timeline, live and after a reload. The daemon records a steer when it sends it and again when the state changes (the agent has it, it fell back to the queue, or it could not be delivered); those events share a `steerId`, and the later one updates the row in place ("You steered — queued instead", "You steered — not delivered").

Below 768px, the model button opens one **Agent settings** sheet. The current profile, provider, model and effort
stay together above the profiles and providers. Search from there to see models grouped by provider. Pick a provider
to browse its models or open Effort for the current model’s choices. Back and Escape leave search or a subpage.
Escape at the top closes the sheet and returns focus to the button. Picks configure the next run immediately.
**Custom** marks a changed profile and **Reset** restores its saved settings. Closing never sends or edits a profile.
Wider layouts keep the provider rail, searchable popover and separate effort control.

With focus in the composer, **Ctrl+Alt+M** opens the picker and **Ctrl+Alt+E** cycles the available effort choices.
The palette offers **Choose model**, **Cycle effort** and the existing **Use profile** commands for the active composer.
Permission mode stays separate.

Shown-first models (#1130): in a provider's model list each model row has a pin control ("Show <model> first").
Marked models move under a **Shown first** heading, in catalog order, and every other model stays under **All models**
and in search; with nothing marked the list is the catalog's own order under **Models**. **Reset** on the Shown first
heading puts that provider back to catalog order. Marking selects nothing. The marks are a display preference of this
client only (`lib/model-shortlist.ts`, `stores/model-shortlist-store.ts`, localStorage key `smind:model-shortlist`),
kept per daemon connection (the query cache's connection identity) and per provider; they never change the daemon's
catalog, a profile or a provider default. A mark the catalog no longer lists is kept but not shown. With the composer's
picker, a selected model or a model a profile pins that the catalog does not list keeps a row of its own, labelled with
its id and "Selected / Pinned by <profile> · not in the model list". Settings' field pickers keep the plain catalog list.

Profile glyphs (#1130): a profile wears one glyph everywhere it appears — the picker's profile rows and its "Edit
profile" control, the Settings → Profiles rows and the profile editor's live preview, and the palette's "Use profile"
commands (`ProfileGlyph` in `components/provider-icon.tsx`, `lib/profile-glyph.ts`). It is derived only from existing
fields: up to two initials from the name, on a square or a round chip picked from the id (a new profile's preview uses
its name until it is saved). It carries no colour, so it reads the same in light, dark and high contrast, and it is
decorative: the name is always written beside it. A name with no letter or digit falls back to the generic profile
star. The editor's preview line shows the glyph with the same provider · model · mode · thinking summary the picker
row shows (`describeProfile`). No stored per-profile icon or colour field exists; that needs its own Proposal.

## Settings → Providers

A drill-down at every width (`components/providers/providers-screen.tsx`). The list page shows full-width rows, never an
icon rail: brand icon, name, `recipe` / `unverified` / `Instance of X` tags, ONE summary line, a status word with its
dot, and a chevron. Rows group as **Needs attention**, **Ready** and **Not set up** (empty groups hidden); a search
field appears only above 8 providers (`lib/provider-list-model.ts`). One header **Add provider** menu opens Connect an
account (always asks which provider), Add an instance or Add from a recipe as a dialog over the list (full width at 390).

Provider marks (`components/provider-icon.tsx`): a family with a logo wears it — Claude, Codex, GLM (Z.AI's rounded
square), Kimi, OpenCode, GitHub Copilot, Cline, Cursor — monochrome via `currentColor`, so light and dark need no
variants. Goose, Antigravity, Oh My Pi and Mistral Vibe keep the initial-in-a-chip monogram (no canonical mark that reads at 16px), and any
id the catalog does not know (a custom ACP agent) wears the generic provider glyph. The marks live in the initial
bundle.

The summary line follows a fixed precedence: cooling down until T, not installed, not signed in, the error text,
checking, ready ("Ready · CLI login", "Ready · 2 accounts · 11 models"). "Not installed" is derived in the UI from the
`provider.test` text (the daemon has no installed flag); its action is the install guide link. A failed `provider.test`
reads "Couldn't check" and never "Ready".

Selecting a row opens the detail. One back control: the breadcrumb "Providers › Name" with its Back at wide widths;
at 390 the Settings header's back (the back guard pops the detail first) is the only one. Settings' own back and Escape
pop it at every width; focus returns to the row. Detail order: status banner with the one primary action for the state
(Sign in, Install guide, Retry check, clear cooldown), the pinned "Use the CLI's own login" card where runs use the CLI
login (accounts are then optional and only route the proxy), accounts, default model and settings, models, diagnostics
with Copy and Re-run. The banner's sentence is the ONE status line on the detail: the subtitle under the title says
only what the provider is (its kind — "OAuth account", "Managed by its own CLI"), never health or account counts; the
account rows carry their own state. The default-model select and the other field-variant pickers draw at the form
inputs' `text-ui-base` size at every width (no larger 16px text below 768). Remove and rename dialogs name the
account; removing the last account says what the next run uses. With no accounts the screen shows one
card per provider with its own state and action. A failed `account.list` / `provider.list` shows an alert with Retry above
the still-usable list. Journeys PU-01..11 are in `web/e2e/specs/providers-ui.spec.ts` (frames when `PROV_FRAMES_DIR` is set).
Not built: removing an instance or custom provider from the UI (no `provider.remove` RPC), model curation (shown-models
checklist, custom model ids).

## Desktop app menu

The native File / Edit / View / Window / Help menu is built once
(`desktop/src-tauri/src/menu.rs`). Three items follow the open task, from one
pure function (`web/packages/ui/src/lib/app-menu-state.ts`): **New Tab** when a
pane is focused, **Close Tab** when that pane's active tab is closable, and
**Find** when a visible pane is a chat, a file or a terminal. The web sends
that snapshot with `app_menu_set_state` only when it changes, and again when
the window gains focus. The command takes item ids and booleans only. An
unknown id is ignored, so the page cannot disable Quit or any other item, and
a call from a window that is not focused is ignored because the menu is
app-wide. Neither the web hook (`use-app-menu-state.ts`) nor the command is
platform-gated: Windows and Linux build the same three items and run the same
apply path as macOS. Tests: `use-app-menu-state.test.tsx` (tabs opening and
closing change what is sent, and only on change), and in `menu.rs`
`app_menu_state_flips_items_with_the_web_state` and
`app_menu_state_stale_and_unknown_ids_change_nothing`. Context menus stay on
their own model.

## Desktop task windows

**Open in new window** on a task opens it in its own window (`window_open_task`, `desktop/src-tauri/src/windows.rs`).
The page passes one integer task id; Rust picks a label from the fixed pool `task-1..task-8` and builds the URL. A task
has at most one window (opening it again focuses that window), and a ninth window is refused with a plain message. Task
windows get the same chrome as `main` (`window_chrome::configure`: on macOS the overlay title bar with a hidden title,
traffic lights inside the UI's 48 px header and sidebar vibrancy), the same navigation guard and `window.open` deny.
Closing a task window destroys it and frees its slot; only `main` hides to the tray on close.

**macOS window tabbing is not shipped (#1058).** No window sets `tabbing_identifier`, so windows never group into
native macOS tabs. A throwaway probe build on a real Mac (2026-12-03, macOS 27.2.1, Apple silicon) added
`tabbing_identifier` to the task windows, in a second pass to `main` as well, and gave each task window a real title.
In both passes AppKit offered no tabbing at all: the Window menu held only Minimize and Hide, with no Show Tab Bar,
Merge All Windows or Move Tab to New Window, so no tab group could be formed. The titles themselves were right
(`sMind - task N`). Because no group ever formed, nothing could be checked about a native tab bar against the 48 px
header and vibrancy, the traffic lights inside a group, `main`'s hide-on-close inside a group, restoring a group after
Cmd+Q, or confusion between a native tab bar and the in-app tab strip. Shipping the identifier would therefore add a
setting that does nothing today and whose chrome effects are untested, so windows stay untabbed. This follows the
issue's recommendation and is the Human's to reverse.

To revisit it, first find out why AppKit shows no tabbing items for these windows (for example the app's or the
windows' tabbing mode, or how the Window menu is registered with AppKit) and get a probe build in which Merge All
Windows appears. Then run the remaining probe checks in a real window: the tab bar against the 48 px header and
vibrancy, traffic lights after resize and after moving a tab out, `main`'s hide-on-close in a group, restore after
Cmd+Q, and native tabs next to the in-app tab strip. Shipping would then also need a real title per task window,
`main` kept out of the group (or tested in it), a Rust source pin for the builder call and the `main` exclusion, and
the exact-list capability test unchanged.

## Mobile

(ADR-0036.) `mobile/` is an Expo app. Routing is Expo Router's native stack:
route files only under `mobile/app/` (`_layout.tsx`, `index.tsx`,
`task/`, `inbox.tsx`, ...); screens, hooks and logic live in `mobile/src/`.
`_layout.tsx` owns the connection; route access is chosen by one pure gate
function in `mobile/src/navigation/` (pairing, connection status, app).
Native controls come from `@expo/ui`. Mobile talks to the daemon through the
relay with end-to-end encryption ([remote-access.md](remote-access.md)).

### Sync across devices (#1300)

Appearance is per device by default. A **Sync across devices** group in Settings → Appearance
(`components/settings/appearance-sync-group.tsx`) has one switch per setting group: `theme`, `accent`, `fonts`,
`density`, `accessibility`. The switches are kept on the device (`smind:appearance-sync`).

A synced group's value is stored by the daemon (`appearance_settings` table, one JSON object per group) and read and
written with `appearance.get {}` and `appearance.set {group, value}` (`internal/wsapi/appearance.go`; a group is
stored only once some client syncs it). `lib/appearance-sync.ts` does a lazy sync on each connection
(`hooks/use-appearance-sync.ts`): when the daemon has the group, it is applied and wins; otherwise this device
publishes its value. Later local changes to a synced group are pushed. The existing local stores are the cache: while
the daemon is unreachable, or too old to have `appearance.get`, the group keeps its last local value until the next
sync. The mobile app supports the same per-group sync for its available groups (`theme`, `fonts`, `accessibility`) via
`mobile/src/theme/appearanceSync.ts`, `AppearanceSyncController`, and the **Sync across devices** section in
`AppearanceScreen.tsx`, using the identical `appearance.get` / `appearance.set` wire payloads and local SecureStore
cache.

### Mobile appearance

The mobile **Appearance** screen (`mobile/app/appearance.tsx`,
`mobile/src/screens/AppearanceScreen.tsx`, issue #1163) is web's Appearance
section adapted to touch, opened from the Connection sheet's **Appearance**
row. It carries the first slice only: the theme, the font sizes, and the
Accessibility group. Accent, density and terminal settings are not on mobile yet.

- **Theme.** A Light / Dark / System segmented choice (default System, which
  follows the phone), then the plugin theme list (`ThemePicker`, the same one
  as the Plugins screen and the same `smind.pluginTheme` preference). A pinned
  scheme also sets React Native's `Appearance` override, so alerts and the
  keyboard match, and the status bar follows the app's scheme, not the phone's.
- **Text size.** Interface, Content and Code, each Small / Medium / Large with
  web's multipliers (0.9, 1, 1.15). Content scales the `reading` type role,
  Code scales `mono`, Interface scales every other role; font size and line
  height scale together, on top of the phone's own text size.
- **Accessibility.** Motion is System / Reduce / Allow as on web: System
  follows the OS Reduce Motion setting, the others override it. Components
  read the effective value with `useReducedMotionPreference()`, never the OS
  alone: banner and queued-prompt fades are skipped, stack screens cross-fade
  instead of sliding, and the transcript's jump to the bottom does not animate.
  **High contrast** is a modifier on the light and dark colours (and on a
  plugin theme), built from the existing tokens with web's alphas: subtle and
  subtlest text move towards the foreground and borders become clearly
  visible; surfaces, status colours and the primary are unchanged.

The theme in effect is built in this order: the app's colours for the scheme
in effect, the plugin theme over them, then font sizes and high contrast
(`mobile/src/theme/appearance.ts`, applied by `ThemeProvider.tsx`). The
preferences are one JSON value under `smind.appearance` in
`expo-secure-store`, per device, never sent to the daemon, restored at launch
(a change made before the restore finishes wins); Expo web keeps them in
memory for the page.

## Files and Changes panel

Files and Changes live in one docked panel on the right of the chat, not in the
tab strip. A header button (**Files and changes**) and `Mod+Shift+E` toggle it.
Its open state, width (420 px default, 320 to 720, never over half the content
region) and active tab persist per window (`smind:right-panel`, one entry per
window label). It is a flex sibling of the pane tree, so the chat never sits
under it; it opens and closes by animating its own width with its content at a
fixed width. The transcript's diff chip opens it on Changes; a file mention, a
terminal file link, quick open or a file row open that file inside the panel
(with a Back row to the tree). Old `#/…/files`, `#/…/diff` and `#/…/file/<path>`
links open the panel; persisted Files/Diff/file tabs are dropped on load. Below
768 px it is a full-screen sheet with a close button. Code:
`components/right-panel/`, `lib/right-panel.ts`.

The file editor highlights syntax by file extension (A-04, issue #1077): Go, JavaScript and TypeScript (with JSX),
JSON, Markdown, Python, YAML, CSS, HTML and Rust. Each grammar is a lazy chunk loaded when a file of its kind opens;
any other file is plain text. Colors come from the `--syntax-*` tokens the diff uses, so they follow light and dark.
Code: `lib/codemirror-languages.ts`, `components/code-mirror-editor.tsx`.

The resize handle is a sibling of the panel (the panel clips its own overflow),
an 8 px hit area straddling the panel's left border like the sidebar rail, with
a `col-resize` cursor and a hover/drag line. Dragging resizes live within the
width limits, double-click resets the 420 px default, and the arrow keys, Home
and End work on the focused handle.

### Review notes on the diff

In the Changes tab, clicking a diff line opens a note composer under it;
Shift-clicking another numbered line of the same file and side while the
composer is open selects the range between the first-clicked line and that one
(issue #1120). Side-by-side's left table is the old side (context lines
included), the right table the new side; unified context lines count as new.
A Shift-click on the other side, or a range that spans the gap between two
hunks, starts a fresh one-line selection instead of quoting a partial range.
The range's text is read from the file's diff text.

A note stores the path, side, first line, last line (`endLine`, only for a
range) and the selected lines' original text, quoted for context. The excerpt
is capped at 40 lines and 4000 characters (whole lines from the top; an
over-long first line is cut); the cap marks the note as cut and never drops its
location or comment. The location is the original review location, not proof
the file still reads that way: nothing re-anchors a note. A note sits inline
under the first line of its range while that line still matches, and is listed
after the diff otherwise.

Notes are kept per task in localStorage (`smind.review-drafts`), so they
survive collapsing a file, switching tabs, a reload and later file edits;
single-line notes saved before ranges existed load unchanged. An open composer
is dropped when the pane switches task. **Submit review** sends every note of
the task as one prompt to the focused chat (queued when it is busy, under that
chat's own run config). Each note names its side and original line or range,
and every excerpt line is quoted behind `> ` with a header saying the quotes
are context, not instructions. A failed send keeps the notes; a successful one
removes only the notes it sent, so a note added while the send was pending
stays. Code: `lib/review-drafts.ts`, `lib/diff-lines.ts`,
`components/review-comments.tsx`, `components/diff-viewer-pane.tsx`.

## Plan usage pace estimate (issue #1119)

Each window row on a full usage card (the Usage modal, Settings → Usage → Plan usage, a provider's plan usage)
may carry one muted line under its meter: "Estimate: on track", "Estimate: tight by reset" (projected above 90%) or
"Estimate: may run out around 2:05 PM", always followed by the sample's age ("· sampled 3m ago"). The sidebar summary
does not show it. `lib/account-usage/pace.ts` computes it from the cached report alone: the window's used share over
the time elapsed at `fetchedAt` (start = `resetsAt` − `durationSeconds`), carried to the reset. The clock only
expires it; it never forms a new rate. There is no line when the duration, reset, percent or sample time is missing or
unreadable, when under a tenth of the window had passed at the sample, when the report is stale, when the window has
reset or the forecast time has passed, when the limit is reached (100%, or status `rejected`) or while a cooldown is in
force. Zero use reads "on track". The used/remaining preference does not change it. One timeout to the earliest
estimate's end re-renders the card (`use-usage-paces.ts`); it fetches nothing and changes no routing or gate. On a
pinnable row the line is the checkbox's accessible description.

## Usage history (issue #1131)

Settings → Usage has a third tab, **History**, beside Plan usage and Token usage. A provider row on top picks
**All providers** or one provider; every section below shows the same window and source: the last 7 days in the
viewer's own timezone (named on screen), each day a half-open local midnight-to-midnight range, and only runs smind
recorded (bucketed by run start; work outside smind is not scanned). A provider pane also shows that provider's existing
plan cards (account cards and provider-instance cards, with their freshness, error remedies and Refresh), read from the
usage cache only: the tab is not a touching surface and adds no `account.usage`/`provider.usage` `touch` or `refresh`
call (only a card's own Refresh does, under the existing budget), and the pace line on a card stays #1119's. While the
shared cached read is pending or after it failed, the pane says so, with Try again re-reading the cache.

- **Daily tokens:** one `usage.summary` read per day (`scope: runs`, `groupBy: provider`, `since`/`until` the day's
  bounds), so 7 reads per load or Refresh; switching provider re-slices those answers and reads nothing. Input, cache
  reads and output are side-by-side bars, never stacked or added together, because some providers count cache reads
  inside input or reasoning inside output; reasoning is not charted. A day read with no runs is a known zero ("No
  recorded usage"); a day whose read failed is "Unavailable" (dashed, never 0); a count a provider did not report is
  unavailable, and a sum that only some providers reported is marked partial (faded bar, "(partial)"). Today is
  labelled "so far". The chart has a text summary and a "Daily values as a table" disclosure with every number.
- **Recent sessions:** chats from the shared `run.list` entry (the runs the daemon keeps in memory, up to 200 finished
  runs), started in the window, grouped once by chat id; a run listed twice counts once. Each row shows the task and
  workspace, last activity, the model ("Mixed models (n)" or "Unknown model"), input, output, cache reads and cache share
  (cache reads ÷ (input + cache reads + cache writes), "Unavailable" when input or cache reads are unknown or the
  denominator is 0). A running chat's totals are partial. At most 10 chats are listed, and the note says the list is a
  capped in-memory sample, not complete history. No prompt text, run log or history is read for it.
- **States:** the first load reserves each section; a Refresh keeps the last good chart and table with a
  "Refreshing…" line and the load time, and a failed Refresh keeps them under a warning with Try again. An empty
  window, a host without `usage.summary` ("cannot report usage history"), a disconnected host, failed days and partial
  data each have their own message. A late answer from an earlier load is dropped.
- **Cost:** none. Cost estimates stay in Token usage, with the API-list-price caveat.

Code: `components/account-usage/usage-history.tsx`, `lib/account-usage/history.ts`.

## Run efficiency (issue #1171)

Settings → Usage has a fourth tab, **Efficiency**, beside Plan usage, Token usage and History. It queries
`runs.efficiency` over completed user runs in the chosen range (Today, 7 days, 30 days) and groups aggregates by
**Profile** or **Provider**:

- **Metrics:** completed runs, average turns, median/p90 time to first token (estimated from prompt-sent to first agent
  event and labelled `(est.)`; the model proxy's measured samples went with the proxy, #1442), tool calls per turn, same-file edit
  splits, read-only shell searches, read bytes (preserving original sizes from `skel.out.n` on skeletonized runs),
  cache hit ratio (`cache reads ÷ (input + cache reads + cache writes)`), long inter-turn gaps (>60 s) and gap-induced
  cache misses (computed only when per-turn usage reports are present).
- **Unknowns:** any metric whose source data is missing (no reported usage, pruned history, or no per-turn usage)
  renders as `Unknown` and is never guessed as 0 or 0%.
- **Export and CLI:** **Export JSON** downloads the report for A/B comparisons; the same metrics are available from
  `smind runs efficiency <run-id|--profile <id|name>> [--json]`.
- **Per-run popover:** completed runs in the chat timeline offer a lazy-loaded **Run efficiency** popover on the footer
  action bar with a JSON copy button.
- **Responsive layout:** desktop viewports render a full comparison table; narrow viewports (390 px) render stacked
  cards without horizontal overflow, using semantic theme tokens for both light and dark modes.

Code: `internal/runs/efficiency.go`, `internal/wsapi/run_efficiency.go`, `cmd/smind/runs_efficiency.go`,
`components/account-usage/usage-efficiency-panel.tsx`, `components/timeline/run-efficiency-popover.tsx`,
`lib/account-usage/efficiency.ts`.

## Task budget chip

The task header's budget chip (`TaskBudgetControl`) is an opt-in feature, off by
default: **Settings → General → Features → Task budgets** (client preference
`smind:task-budgets`). Off, a task without a cap shows no chip. A root task that
already has a cap (set from the CLI, by an agent or before the switch) still
shows its usage chip, so an over-budget stop never happens out of sight. On,
the chip reads "Set budget", then "$x / $y", then "Over budget". Enforcement in
the daemon is unchanged; this only hides the UI entry point.

## Agents tab

The task tab strip includes an **Agents** tab (`#/workspace/<ws>/task/<id>/agents`)
that renders a live tree view for the selected task. It reads the existing
`task.tree` read model, `run.list`, and profile names, then projects them through
`web/packages/ui/src/lib/agent-monitoring.ts`.

Per row it shows the task title, actual run state, resolved profile/model,
elapsed time, context usage (labelled as context; unknown is `context unavailable`,
never a fabricated 0%), own input/output token counts, subtree cost, and pending
approval/question counts. Actions are limited to existing controls: **Open chat**
jumps to the task and **Stop** calls `run.stop` for a running run. Remote rows
remain read-only.

This increment does not fabricate owner phase/accepted-planned progress or
watched background jobs; the panel shows those slots as not reported/unavailable.
Provider-native subagent and background-work row kinds are reserved in the
projection but have no live producer yet (#1126/#1128/#1121 dependencies).

The Agents tab also shows non-parent/child relation edges (`handoff`,
`validates`, `continues`, `same-issue`, `same-pr`, `remote`) from
`task.tree`'s `relations` list alongside each agent row.

## Task relations and issue-centred view

Every task view displays a **Related** line (`TaskRelatedSection`) directly
under the chat meta header whenever the task has derived relations or linked
GitHub issue numbers. It is always one line: relations are grouped by kind into
one pill each (**Validations**, **Same issue**, **Handoff**, **Continues**,
**Issue/PR**, plus **Remote**), and the line scrolls sideways instead of
wrapping, so the transcript keeps its height whatever the number of relations.

- A pill shows the count of non-archived relations with status segments
  (`1 fail · 4 pass`, at most two). Pills with a live or failed relation come
  first and carry a warning dot; settled ones follow.
- A pill opens a panel (popover on wide screens, bottom sheet below 768 px;
  `lib/task-relation-groups.ts` does the grouping). Rows list the title, state
  badge and a short subtitle (commit short SHA, relation type, archived), live
  and failed first. A row opens its task and leaves a hop, so the opened task's
  Related line starts with **Back to <task>** (in memory, one hop per open, popped
  by Back; `stores/related-back-store.ts`). A row opens its task; remote and archived rows stay
  read-only. Linked issues sit under **Issue/PR** and open the **Issue-centred
  view** (`IssueCentredView`), which queries `task.list` with `{ workspaceId,
  issueNumber }` and lists every active and archived task, validation verdict,
  and pull request for that GitHub issue in one place.
- Archived relations are hidden by default; the panel's **Show archived (n)**
  toggle expands them in place. The Validations panel also offers **Archive
  finished…**, the tree's dry-run-first archive dialog.

Relations are computed on read from existing store tables (`run_handoffs`,
`validations`, `tasks`, `task_pr_state`, `fleet_remote_tasks`) — they survive
daemon restarts and derived `same-issue` / `same-pr` links are recomputed on
read rather than stored twice.

## Work rail under the composer

The chat's **Child tasks** and **Other feeds** chips sit in the status row
directly under the composer card, beside the diff, PR and conflicts chips, in
the same chip style. The row occupies layout space rather than floating over
output, Jump to latest, permission/question cards or composer controls.
At narrow widths the tracks scroll horizontally and can receive keyboard focus;
category buttons remain on one line. Details use a popover on wide screens and
a bottom sheet below 768px, with Escape dismissal and focus returned to the pill.

The rail and Agents tab share `useAgentMonitoring`, the daemon-scoped query
cache, `task.tree`, `run.list` and the same child count projection. Counts cover
reported descendants, excluding the owner; truncated trees are labelled partial.
Running, failed, waiting permission and needs-continue states remain named.
Reading a parent does not acknowledge or clear a child's failure. A disconnect
marks retained rows stale until a fresh snapshot arrives; refresh errors keep
prior rows and offer Retry. Initial loading, confirmed empty, stale and error
are distinct. Late cancelled reads cannot overwrite a replacement snapshot;
task and daemon changes have separate cache scopes.

**Open in own tab** uses the child's existing task/chat tab layout. Its workspace,
parent relationship and run are preserved; closing a tab changes layout only.
The **Spawned by <parent title>** link names the return destination; it sits
directly above the composer card (not in the meta row), so the way back is next
to where the user types.
**Archive finished** opens the existing server dry-run confirmation and submits
its selected IDs. Active, queued and pending work stay guarded by the server;
skipped tasks are named with their reasons, including work that became busy after
the preview; skipped outcomes and per-task failures keep the dialog open. There
is no auto-archive.

**Other feeds · not reported** groups Provider subagents, Background work and
Todos into one disclosure. Each is explicitly Unsupported, without a fabricated
zero or live activity. The rail does not parse prose into todos or add provider
events, lifecycle storage, command execution or stop authority. Four populated
categories are covered by browser-only presentation fixtures, including a
read-only provider result, passive watch versus wake-up command, and explicit
todo completed/total. They are not connected to production feeds.

A category selection focuses that branch in the shared Agents view; **View in
Agents** opens its full tab. The Agents branch controls use the same availability
states. Owner phase and worker steps remain optional/not reported. Context fill
is labelled **Context resource use**, never completion and never a todo count.
Browser evidence can be reproduced from any checkout with
`CHAT_TRACKS_FRAMES_OUT="$HOME/.smind/dogfood/chat-tracks/frames" node web/e2e/chat-tracks-frames.mjs`.
The harness serves that checkout on an ephemeral port and refuses sockets.

## Chat compaction (issue #1151)

The chat header has a **Compact** action (disabled while a run is running). It
opens an inline panel: the number of recent turns to keep verbatim (default 6)
and **Compact**; a refusal (nothing older than the window, a busy chat) shows in
the panel. A compacted chat shows a banner under the header: when it happened,
how many older turns were summarised and kept, the size in tokens, and that the
full history stays stored. **View summary** opens the summary, the omission note
(tool calls and permission decisions the summary does not describe) and, when
the chat was compacted more than once, the history of compactions. **Restore**
undoes the compaction and is disabled once a run started from the view.
`web/e2e/chat-compaction-frames.mjs` captures the action, panel, banner and
summary at 1280 and 390 in both themes from an isolated fixture
(`CHAT_COMPACTION_FRAMES_OUT=<dir> node web/e2e/chat-compaction-frames.mjs`).

## Provider boundaries (issues #1147, #1295)

A chat's turns can run on more than one provider on one daemon-owned timeline
(through the composer's provider switch or in-place quota fallback with
`chat.fallbackInPlace`). Before a turn that ran on a different provider than the
turn before it, the timeline shows a divider "Continued on <provider> · <how its
session began>" (with `(fallback)` when triggered by quota/failure fallback;
`components/timeline/provider-boundary.tsx`; `providerBoundaryAt` and
`enrichProviderBoundary` in `lib/provider-boundary.ts`). How the session began
is the run's `carry`, recorded by the daemon when the turn reaches its provider
and sent on `run.list`, `run.status` and `chat.boundaries`:

- `native` — "resumed its own session": the run resumed the chat's saved
  per-provider session handle (including after switching back to a provider that
  ran earlier in the chat);
- `summary` — "earlier turns carried as a summary": a fresh session was given a
  bounded seeded continuation ahead of the prompt (an in-chat provider switch
  bounded by `chat.switchBudget` with the task brief, recent turns and an older
  summary, or a compaction, seeded fork or new-chat handoff). Under the divider,
  the read-only card ("Summary sent to the agent") holds the exact text behind
  **Show the summary**, collapsed and fetched with `run.carriedSummary {runId}`
  (human only) on first open;
- `none` — "earlier turns not carried": a fresh session with nothing carried
  (for example, a switch before any earlier turn finished).

When the daemon exposes `chat.boundaries` (older daemons fail silently and stay
read-only), each recorded boundary offers **Rewind to here** (`chat.rewind
{chatId, boundaryId}`, disabled while a run is active) to retire turns from that
boundary onward without deleting history and restore the prior provider. A turn
that has not reached its provider yet shows the provider alone; a native resume
shows no summary card; a turn on the same provider shows no divider. The chat
HTML export writes the divider line as plain text and leaves the summary out.
Frames: `PROVIDER_BOUNDARY_FRAMES_OUT=<dir> node web/e2e/provider-boundary-frames.mjs`
captures a native and a carried boundary (collapsed and open) at 1280 and 390
in both themes from an isolated fixture.

## Recommended plugin card (issue #1473)

Settings → Plugins offers the built-in Engineering pack while it is not
installed: a **Recommended** card with the pack's one-line description and
the counts of what it adds, read once from `plugin.builtins` (an older
daemon answers an error and no card shows). Its **Install** button calls
`plugin.install` with `builtin:engineering`; the mutation's list upsert
hides the card and opens the new row's consent summary, exactly like the
Install form. With `plugins.enabled` off the card shows no button and
offers the same `ConfigSwitchRow` the page header has (its confirm dialog
before `config.set`); no agent-facing tool can flip the switch. The four
`recommended_card_*` tests in `plugins-section.test.tsx` cover the states;
`web/e2e/plugins-recommended-frames.mjs` captures the card (switch on),
card (switch off) and after-install states in both themes from the
`plugins-recommended-frames.html` fixture.

## Chat history loading and attention resync (issue #1371)

Opening a chat backfills and renders only the newest page of run transcripts
(`RUN_BACKFILL_PAGE_SIZE`, 20, with at most `RUN_BACKFILL_CONCURRENCY`, 4,
`run.logs` in flight at once); scrolling near the top of the timeline (or
clicking **Show earlier runs (N)**) fetches and prepends the next page while
preserving scroll position. Reconnecting, switching chats or opening a fork's
parent chat re-loads one page, never one `run.logs` per run. The sidebar
attention resync reads one `run.list` snapshot: an unresolved permission comes
from each run row's `PendingPermission` flag (the daemon derives it from the
run's open requests), not from fetching every running run's whole log, and a
burst of `event.dropped` notifications collapses into one debounced resync.

## Review rules for UI changes

A UI change is not done on passing tests alone:

1. **Light and dark.** Take screenshots in both themes and compare each pair;
   a byte-identical light and dark frame is a bug in the capture.
2. **Every state and transition.** Open each state the change touched. A
   mid-animation glitch is rejected, so capture and review the transition
   frames, not only the end states.
3. **Real app.** On macOS, capture the real app window (launch the binary
   with an isolated `HOME` and `SMIND_HOME`; run `screencapture` outside the
   sandbox). A locked screen gives black captures: report that as unverified.
4. **Default and minimum window size** for desktop-affecting waves.
5. **Validation contracts.** UI changes are one of the cases that need a
   validation contract and a validator; frames are listed in the contract
   ([orchestration.md](orchestration.md)); `internal/qaframes` is the frame
   harness. Unverified: exactly which frames it captures.
6. `task lint` includes the web `tsc -b` typecheck; full-`<App>` web tests run
   with a measured 30 s timeout.

## Chat export as HTML

A selected chat can be exported as one self-contained UTF-8 HTML page (issue #1125). The action lives in the chat pane header (`Export HTML`) and opens a preview/summary dialog before downloading. The page is built client-side from the already-loaded runs, includes chat/task title, export time, ordered user/assistant turns across runs, tool output as native `<details>` disclosures, history-source markers for pruned/missing/truncated sections, and attachment names/types with already-loaded images inlined up to the image size cap. No daemon connection, external styles, fonts, scripts, trackers or network-fetched media are required; untrusted markup and unsafe link protocols are escaped. Empty chats, multiple runs, Unicode, large output, filename sanitization, cancellation and read failures leave the chat unchanged.

The multi-agent rules are in [WORKSPACE_PROTOCOL.md](WORKSPACE_PROTOCOL.md).

## Hosted reconnect status

The hosted client's reconnect status (`web/packages/ui/src/hosted/hosted-app.tsx`,
`ReconnectStatusDialog`) is a native modal `<dialog>` so it stays above any open
app dialog and keeps input blocked while the relay is down. Its `::backdrop` uses
the theme's overlay token (`--color-overlay`, injected as the `.rcb` rule at
runtime to keep the hosted CSS ratchet) and the status renders as a compact
centred card (`RelayStatusCard` with `compact`), so the app remains visible
behind it in both themes. Focus returns to the previously focused element on
recovery (HW-06/10/11/12). Contrast of the compact card's status text is
guarded by the `reconnect_status_contrast` test in
`web/packages/ui/src/hosted/hosted-app.test.tsx`, which measures
`--foreground-muted` on `--card` in both themes via `lib/contrast.ts`
(`parseThemeMaps`/`tokenContrast`); measured 6.00:1 (light) and 5.46:1 (dark),
threshold 4.5:1.

## Blocked journey verification (J44, J55)

Verified by `web/e2e/specs/blocked-journeys.spec.ts` (all four Playwright projects with `E2E_FULL=1`).

- **J44 Automations (issue #1077):** with the isolated fixture daemon, the test enables `automations.enabled` and `automations.paused` through loopback `config.set`, seeds a disabled cron automation via `automation.create` (explicitly disabled, unique name/profile per run), and verifies the real Automations list, the paused state, the New automation form (controls exercised, cron preview rendered, no submit/fire), and empty history for the seeded rule. The test deletes only its own automation/profile in `finally` before restoring config. No scheduler fire and no task prompts are sent.
- **J55 PDF preview (issue #1077):** the test creates a task with no prompt, writes a valid two-page PDF into its worktree, opens the task Files deep link, clicks the PDF, and verifies the real sandboxed `pdf.js` iframe renders actual text layer content ("Page one of two"/"Page two of two"), canvas, page count 2, zoom in/out changes actual canvas width, PageUp/PageDown paging works including the narrow 390 layout, and the iframe sandbox allows scripts without `allow-same-origin`. The viewer uses the pinned `pdfjs-dist` legacy compatibility build and worker so the bundled Playwright Chromium has the standard-API polyfills the modern build assumes. It fails on unexpected console.error/pageerror and CSP securitypolicyviolation. No route or message stubs.

Build fix: the Astryx/stylex build post-process (`linkStylesheetsForEveryPage`) injects a shared stylesheet link into every HTML file in `outDir`, which broke the sandboxed opaque-origin `public/pdf-viewer.html` with CORS errors. The separate PDF build (via `vite.pdf-viewer.config.ts` writeBundle hook) restores the standalone `public/pdf-viewer.html` after build output is written for the regular and desktop targets, keeping the viewer self-contained with its own inline styles and classic script, without weakening sandbox/CSP. Hosted builds do not ship `pdf-viewer.html` (hosted security removes it).

Scope exclusions: J56 (desktop shell, needs a dev build), S-01/S-02 real-app verification and the decision-gated
#1077 items (A-06, B-09) are not covered here; A-04 is under "Files and Changes panel". A-14, A-15 and B-11 are described under "Sidebar, New task
and hosts" and "Design tokens and rules".

## Run traces (issue #1152)

When `tracing.enabled` is true, each run writes one JSONL trace file under `$SMIND_HOME/traces/<runID>.jsonl` (OTLP-shaped span objects). The run view shows the stable trace id (derived from the run id) in the run footer so a run can be correlated with its trace file and logs. Tracing is off by default and makes no network calls unless `tracing.otlpEndpoint` is configured.

## Agent browser controls (#1055)

In **Settings → Browser**, choose a workspace. Browser access starts off.
**Keep cookies and logins for this workspace** is a separate opt-in. Changing
either setting ends the current session. The default ephemeral mode starts a
fresh profile each time. Persistent mode lets future runs in that workspace
reuse saved logins. Switching back to ephemeral leaves saved data on disk
until you choose **Clear browser data** and confirm.

The task header shows **agent is controlling the browser** while its workspace
has a live session. The main desktop window also checks workspaces with
running tasks, even when another task is selected. The indicator identifies
the task and run that last controlled the current tab. It shows the URL
origin (scheme, host and port) to keep secrets from paths and queries out of
the UI. Active windows poll every three seconds.

**Stop** and **End session** close the workspace session, including any tabs
other runs in that workspace use. They preserve stored settings and persistent
logins. A later authorized action can start a new session. Turn browser access
off to prevent that. **Clear browser data** also deletes the saved profile for
that workspace.

These controls work with headless Chromium. The native preview is still
under development. The desktop app does not receive agent actions yet.
