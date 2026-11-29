# Astryx Wave 3B: Select and dependency removal

Base: `wave/astryx` at `f837c4d86711a3c159485efbf13490d36df7b145`.
Decision: [ADR-0064](../../decisions/0064-migrate-web-and-desktop-ui-to-astryx.md).

## Acceptance criteria

- AC1: Preserve Select's compound exports and call sites, controlled/uncontrolled value and open state, placeholder and rich option labels, disabled options, listbox semantics, arrow/Home/End/typeahead, selection, Escape, focus return, and nested dialog portal behavior.
- AC2: Remove remaining Radix and CVA imports and direct dependencies. Preserve button/tab/sidebar variants, Slot event/ref composition, checkbox/switch props, and settings/lightbox dialog behavior.
- AC3: Add a drift guard for retired packages and Astryx barrel imports. Keep the demo JS/CSS ratchet at or below the measured base; record production/demo measurements and final-budget disposition in ADR-0064.
- AC4: Run `task test`, `task lint`, production/demo/desktop builds, and relevant Playwright across all four projects. Capture touched states in light/dark at default and minimum real-window sizes; record human comparison and any outstanding evidence truthfully.
- AC5: Commit, push, and open a PR targeting `wave/astryx`, with validation and outstanding evidence.

## Named scenarios

- `select_keyboard_selection_and_rich_label`: arrows, disabled skipping, typeahead, selection and label-only trigger.
- `select_controlled_placeholder_and_portal`: controlled state, reset, dialog overlay container and Escape.
- `slot_composes_handlers_styles_and_refs`: child-first handlers, merged classes/style and both refs.
- Existing dialog, settings, attachment-lightbox, create-pr, picker and composer unit tests.
- Existing Astryx overlay/menu/surface, settings, picker and attachment Playwright specs.

## Decisions

- Keep public compound APIs. Astryx Selector owns a data-driven trigger and option tree and cannot wrap existing SelectTrigger/SelectValue content. Use the existing Astryx Popover adapter for layer/position/focus infrastructure with native listbox/options, matching the native semantic adapters accepted in Wave 3A.
- Replace CVA's three static variant tables with explicit typed class lookups; preserve class order and nullable variant handling.
- Reuse the Astryx dialog shell for the two custom content surfaces, with a layout-free content option; retain settings' cancelable Escape handling.

## Progress

- Migrated Select onto the existing Astryx Popover infrastructure with listbox semantics; call sites keep the compound API.
- Removed all Radix/CVA application imports and direct dependencies; lockfile pruning is intentional dependency removal.
- Shared Slot composition and static variant tables replace the final utility imports. Settings/lightbox use the shared Astryx shell; the draft-PR switch uses the shared Switch.
- Browser checks caught focus-before-show and transformed-dialog positioning. Both now have browser regression coverage; dropdown and Popover share the existing positioning helper.
- The GLM baseline audit's three call-outs were verified and closed (2026-11-30): `W3B-04` covers the Usage account picker in the full-bleed sheet with two accounts (hit target, keyboard selection, focus, filter effect, reset); `aria-expanded`/`aria-controls` are asserted in browser and jsdom; live-region parity is pinned in `select.test.tsx` (no announcement existed to preserve, and no Astryx live region survives on the layer).
- The audit's focus check found one real gap: keyboard (and pointer) selection left focus on the unmounting option — Astryx's layer does not return focus for the listbox role, and our Escape path was the only one that did. `setValue` now returns focus to the trigger when a selection closes the list, as Radix did.
- Added the dependency/barrel drift guard and lowered the demo ceilings to 1,245,000 B JS / 53,100 B CSS.
- Plan stays active until the real-window and human visual gates and all required command evidence are confirmed.

## Validation

- **Demo bundle (PASS)**: both base and head built with `bun run build:demo`, same machine, PATH pinned to Node 22.23.4 (Bun 1.2.5). Base `f837c4d86`: 1,273,151 B initial JS / 53,211 B initial CSS. Head after the focus-return fix: 1,243,046 B / 53,017 B (the pre-fix head measured 1,243,035 B; the fix adds 11 B). Changes: -30,105 B JS / -194 B CSS. The 1,245,000 / 53,100 B ceilings are enforced. Original final budget still exceeded; ADR records the exception request, not approval. An earlier unpinned Node 26 run compressed the same head artifacts to 1,237,138 / 53,021 B; it is not mixed into the controlled comparison.
- **Production bundle (PASS)**: same `bun run build`, same isolated snapshot path, pinned Node 22.23.4; base sources archived first, then overlaid with the working UI. Snapshot carries the repository `.gitignore` so old build output is excluded from Tailwind scanning. JS is the main chunk; CSS is every emitted stylesheet after the Astryx layer split. Gzip uses Node 22's default level 6, as Vite does.

  | State | Main JS raw / gzip | All CSS raw / gzip |
  |---|---:|---:|
  | Base | 4,158,144 / 1,276,445 B | 339,074 / 53,859 B |
  | Head | 4,066,598 / 1,246,296 B | 337,878 / 53,674 B |
  | Change | -91,546 / -30,149 B | -1,196 / -185 B |

- **Desktop UI build (PASS)**: `bun run build:desktop` on frozen source, including strict TypeScript checking and the PDF viewer. This is the bundled UI, not a real-window audit-app capture.
- **Full web suites (PASS)**: UI 568 files / 6,074 tests, relay-client 232 tests, relay-web 31 tests in the frozen-source `task test` run. This includes the drift guard, all legacy consumer tests, Slot composition, and the new dialog autofocus-once regression. A separate final Dialog/Settings/Sync/Quick Open run passes 45 tests.
- **Relevant Playwright (PASS)**, all four projects: initial broad run 62 passed / 6 skipped; after sharing transformed-anchor positioning, Select/lightbox/dropdown/Popover run 24 passed / 4 skipped; final rebuilt binary Select/lightbox/Settings run 30 passed / 2 skipped. After the audit's focus fix and `W3B-04`, the rebuilt binary's `astryx-w3b-select` run is 16 passed / 0 skipped across all four projects (W3B-01 now also asserts `aria-expanded` false → true → false). The four nested-Popover skips are because the real New task dialog has no Popover trigger; nested Select/Popover containment is covered by unit tests. The two narrow minimum-sheet skips are desktop-resize-only cases; 390px coverage and explicit 800×520 frames run separately.
- **`task lint` (PASS)** on frozen source, with `GOMAXPROCS=2 TMPDIR=/tmp`.
- **`task test`**: final repository result pending Go and shell checks. Command: `GOMAXPROCS=2 TMPDIR=/tmp VITEST_MAX_WORKERS=4 GOFLAGS=-p=1 task test`. No tests are skipped by those settings; they constrain parallel work. Earlier attempts exhausted disk and produced esbuild service/Go linker failures. Disk space was recovered externally; this final run is separate from those failures.
- **Build scripts (PASS)**: modified budget tests 19/19; clean task-local StyleX cache suite 3/3 (cold/warm byte equality, cache keys, corrupt-entry recovery). The first additional script pass was 25/26 because its corruption test selected a stale entry; the clean-cache rerun resolved that fixture condition.
- **Frames**: `/Users/lounguyen/.smind/worktrees/4/astryx-3b-frames/`, files explicitly named `WEB-HARNESS-*`. Opened the Select, nested Select, attachment preview, and settled minimum Settings light/dark pairs, including 1280×800, 800×520, and 390×844. The Usage account picker has its own light/dark 1280 and 390 pairs (`WEB-HARNESS-usage-select-*`). Settings transition frames in `settings/` are supplementary captures, not a claim that every transition frame has been inspected. The final browser binary includes the autofocus fix, trigger ARIA and the focus-return fix.
- **E2E TypeScript check (existing failure)**: `astryx-done-feedback.spec.ts:84` rejects `test.use({ reducedMotion: 'reduce' })` as a fixture property. The same line exists at base `f837c4d86`; no new e2e type error was reported.
- **Required outstanding merge evidence**: REAL-WINDOW captures (macOS session locked), human light/dark comparison, final size-exception review. No Windows webview capture is claimed. Plan remains active until the outstanding acceptance evidence is confirmed.
