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
| Hosted web client | `web/packages/ui/src/hosted/` | the same UI served over the relay, built with `build:hosted` (`web/packages/relay-client`, `web/packages/relay-web`); reconnect status is a compact native modal `<dialog>` over a `--color-overlay` `::backdrop` so the inert app stays visible behind it; see [remote-access.md](remote-access.md) |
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
- **Size ratchet.** A wave PR may not grow the hosted bundle against its base;
  `web/packages/ui/scripts/check-hosted-build.mjs` enforces it (and the hosted
  CSP and bundle hash).
- **Mobile is out of scope** of the migration.
- Motion stays quiet; the only added effect is an opt-in "done" check mark.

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

## Settings → Providers

A drill-down at every width (`components/providers/providers-screen.tsx`). The list page shows full-width rows, never an
icon rail: brand icon, name, `recipe` / `unverified` / `Instance of X` tags, ONE summary line, a status word with its
dot, and a chevron. Rows group as **Needs attention**, **Ready** and **Not set up** (empty groups hidden); a search
field appears only above 8 providers (`lib/provider-list-model.ts`). One header **Add provider** menu opens Connect an
account (always asks which provider), Add an instance or Add from a recipe as a dialog over the list (full width at 390).

The summary line follows a fixed precedence: cooling down until T, not installed, not signed in, the error text,
checking, ready ("Ready · CLI login", "Ready · 2 accounts · 11 models"). "Not installed" is derived in the UI from the
`provider.test` text (the daemon has no installed flag); its action is the install guide link. A failed `provider.test`
reads "Couldn't check" and never "Ready".

Selecting a row opens the detail (breadcrumb "Providers › Name", Back, Settings' own back and Escape pop it; focus returns
to the row). Detail order: status banner with the one primary action for the state (Sign in, Install guide, Retry check,
clear cooldown), the pinned "Use the CLI's own login" card where runs use the CLI login (accounts are then optional and
only route the proxy), accounts, default model and settings, models, diagnostics with Copy and Re-run. Remove and rename
dialogs name the account; removing the last account says what the next run uses. With no accounts the screen shows one
card per provider with its own state and action. A failed `account.list` / `provider.list` shows an alert with Retry above
the still-usable list. Journeys PU-01..07 are in `web/e2e/specs/providers-ui.spec.ts` (frames when `PROV_FRAMES_DIR` is set).
Not built: removing an instance or custom provider from the UI (no `provider.remove` RPC), model curation (shown-models
checklist, custom model ids).

## Mobile

(ADR-0036.) `mobile/` is an Expo app. Routing is Expo Router's native stack:
route files only under `mobile/app/` (`_layout.tsx`, `index.tsx`,
`task/`, `inbox.tsx`, ...); screens, hooks and logic live in `mobile/src/`.
`_layout.tsx` owns the connection; route access is chosen by one pure gate
function in `mobile/src/navigation/` (pairing, connection status, app).
Native controls come from `@expo/ui`. Mobile talks to the daemon through the
relay with end-to-end encryption ([remote-access.md](remote-access.md)).

Design tokens live in one file, `mobile/src/theme.ts` (`lightTheme` /
`darkTheme`, resolved by `theme/ThemeProvider.tsx`; spacing follows
Tailwind's numeric scale, [design.md](design.md) §4). The colours share the
same reference-derived token family as the web tokens in
`web/packages/ui/src/index.css`, with two deliberate deviations kept from the
mobile redesign: `status` is an AA text tier (light `#166b32` / `#a85f00` /
`#c42b2b` for success / warning / danger; the dark values match the web tokens)
beside the `statusDot` fill tier, and `foregroundSubtle` alpha is 0.65 / 0.64
instead of the web's 60% so small text keeps AA contrast. `unread` is a
mobile-only cue with no web token (`plugins/themeMap.ts`).
`mobile/src/__tests__/theme.test.ts` pins the values and the AA floors.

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

The multi-agent rules are in [WORKSPACE_PROTOCOL.md](WORKSPACE_PROTOCOL.md).
