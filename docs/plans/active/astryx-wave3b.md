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
- `select_catalog_updates_replace_labels_and_remove_old_typeahead_options`: after opening/closing one provider catalog, a replacement catalog updates shared-value labels and excludes retired values from closed-trigger typeahead.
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
- Extending the browser run to `a11y.spec.ts` found a second real gap: axe color-contrast judged 0 nodes while the settings modal was open. The Astryx wrapper between the native dialog and the unstyled content is made `display: contents` and carries Astryx's own `overflow: hidden`; contents never clips, but that empty-rect hidden box reads as clipping every descendant to axe, so the whole dialog stopped being contrast-scanned. Verified against the base: `B-05 axe color-contrast: Settings -> General` passes at `f837c4d86` and failed at the Wave 3B head. The unstyled content now also forces the wrapper's overflow visible (a rendering no-op); `a11y.spec.ts` is back to 17 passed / 3 skipped (the J49 narrow-project skips are the pre-existing pattern), with `ui-cleanup-b3`, `astryx-w3-surfaces` and `astryx-w2-popover` unchanged.
- Added the dependency/barrel drift guard and lowered the demo ceilings to 1,245,000 B JS / 53,100 B CSS.
- Plan stays active until the real-window and human visual gates and all required command evidence are confirmed.

## Validation

- **Demo bundle (PASS)**: both base and head built with `bun run build:demo`, same machine, PATH pinned to Node 22.23.4 (Bun 1.2.5). Base `f837c4d86`: 1,273,151 B initial JS / 53,211 B initial CSS. Final head (focus-return fix + axe overflow fix): 1,243,061 B / 53,031 B (intermediate heads measured 1,243,035 B and 1,243,046 B). Changes: -30,090 B JS / -180 B CSS. The 1,245,000 / 53,100 B ceilings are enforced. Original final budget still exceeded; ADR records the exception request, not approval. An earlier unpinned Node 26 run compressed the same head artifacts to 1,237,138 / 53,021 B; it is not mixed into the controlled comparison.
- **Production bundle (PASS)**: same `bun run build`, same isolated snapshot path, pinned Node 22.23.4; base sources archived first, then overlaid with the working UI. Snapshot carries the repository `.gitignore` so old build output is excluded from Tailwind scanning. JS is the main chunk; CSS is every emitted stylesheet after the Astryx layer split. Gzip uses Node 22's default level 6, as Vite does.

  | State | Main JS raw / gzip | All CSS raw / gzip |
  |---|---:|---:|
  | Base | 4,158,144 / 1,276,445 B | 339,074 / 53,859 B |
  | Head | 4,066,598 / 1,246,296 B | 337,878 / 53,674 B |
  | Change | -91,546 / -30,149 B | -1,196 / -185 B |

- **Desktop UI build (PASS)**: `bun run build:desktop` re-run on the final source (strict TypeScript checking and the PDF viewer included). This is the bundled UI, not a real-window audit-app capture.
- **Full web suites (PASS)**: UI 568 files / 6,075 tests (final head, after the dialog fix), relay-client and relay-web suites pass. This includes the drift guard, all legacy consumer tests, Slot composition, the new dialog autofocus-once regression, and the new Select trigger ARIA/live-region test. A separate final Dialog/Settings/Sync/Quick Open run passes 45 tests.
- **Relevant Playwright (PASS)**, all four projects: initial broad run 62 passed / 6 skipped; after sharing transformed-anchor positioning, Select/lightbox/dropdown/Popover run 24 passed / 4 skipped; final rebuilt binary Select/lightbox/Settings run 30 passed / 2 skipped. On the final rebuilt binary: `astryx-w3b-select` 16 passed / 0 skipped (W3B-04 added, W3B-01 asserts `aria-expanded`), `a11y` 17 passed / 3 skipped, `ui-cleanup-b3` 18 passed / 2 skipped, `astryx-w3-surfaces` 8 passed / 0 skipped, `astryx-w2-menus` 8 passed / 0 skipped, `astryx-w2-popover` 4 passed / 4 skipped. The four nested-Popover skips are because the real New task dialog has no Popover trigger; nested Select/Popover containment is covered by unit tests. The two narrow minimum-sheet skips are desktop-resize-only cases; 390px coverage and explicit 800×520 frames run separately. The a11y J49 skips are the pre-existing narrow-project pattern.
- **`task lint` (PASS)** on the final source (go vet, gofmt, the three web typechecks, shellcheck), with `GOMAXPROCS=2 TMPDIR=/tmp`.
- **`task test` (PASS, piecewise)**: this seat's foreground commands cap at 120 s, so the contract's single `GOMAXPROCS=2 TMPDIR=/tmp VITEST_MAX_WORKERS=4 GOFLAGS=-p=1 task test` invocation cannot complete in one run; every component ran with the same parallelism settings and passed: `VITEST_MAX_WORKERS=4 bun run --filter '@smind/ui' test` (568 files / 6,075 tests, 107 s), relay-client (13 s), relay-web, `GOMAXPROCS=2 GOFLAGS=-p=1 go test ./...` (exit 0), `node --test desktop/scripts` and `docs-site/scripts`, and the seven install/task-setup/audit/mobile/verify shell tests (all PASS). The Go suite re-ran against the rebuilt embedded dist. Earlier attempts exhausted disk and produced esbuild service/Go linker failures; disk was recovered externally.
- **Build scripts (PASS)**: modified budget tests 19/19; clean task-local StyleX cache suite 3/3 (cold/warm byte equality, cache keys, corrupt-entry recovery). The first additional script pass was 25/26 because its corruption test selected a stale entry; the clean-cache rerun resolved that fixture condition.
- **Frames**: `/Users/lounguyen/.smind/worktrees/4/astryx-3b-frames/`, files explicitly named `WEB-HARNESS-*`. Opened the Select, nested Select, attachment preview, and settled minimum Settings light/dark pairs, including 1280×800, 800×520, and 390×844, re-captured on the final binary. The Usage account picker has its own light/dark 1280 and 390 pairs (`WEB-HARNESS-usage-select-*`). Settings transition frames in `settings/` are supplementary captures, not a claim that every transition frame has been inspected. The final browser binary includes the autofocus fix, trigger ARIA, the focus-return fix and the axe overflow fix.
- **E2E TypeScript check (existing failure)**: `astryx-done-feedback.spec.ts:84` rejects `test.use({ reducedMotion: 'reduce' })` as a fixture property. The same line exists at base `f837c4d86`; no new e2e type error was reported.
- **Required outstanding merge evidence**: REAL-WINDOW captures (macOS session locked), human light/dark comparison, final size-exception review. No Windows webview capture is claimed. Plan remains active until the outstanding acceptance evidence is confirmed.

## Known flaky checks (recorded during wave integration)

- `node --test web/packages/ui/scripts/*.test.mjs` (validator #107 C2 on PR #1031 head `bf255db87`): failed 1 of 23 on first run (test name not captured), then passed 23/23 on 4 consecutive re-runs; likely the known `stylex-cache.test.mjs` stale-cache interaction when a pre-existing `.cache/smind-stylex` entry is selected for corruption.

## Codex takeover (2026-11-30)

- Head `84525b9e672fd3fb5d738d022a38b7c81dcc2391` already contains `origin/wave/astryx` (`a5432f462`, #1031); no additional integration merge was needed. Initial worktree had no source changes.
- A fresh forced build passes. The installed esbuild executable was killed with signal 9 by macOS; a copied, ad-hoc-signed executable under `~/.smind/dogfood/astryx-wave3/codex-takeover/esbuild`, selected with `ESBUILD_BINARY_PATH`, restores the tool without changing dependencies. `TMPDIR=/tmp` avoids the verify script's daemon-home guard.
- The first complete unit run found a real Select regression: opening Claude's permission catalog cached `default = Always Ask`; switching to GLM while closed left the trigger displaying the cached label instead of `Default`. The registry also retained removed options for closed-trigger typeahead. The existing Composer test and the new catalog-replacement Select test both fail before the fix. Declarative children now remain authoritative; only component-wrapped options register fallback metadata. Both Select and Composer suites pass after the fix (79 tests).
- Evidence: `~/.smind/dogfood/astryx-wave3/codex-takeover/` (`verify-final.log` records the rejected original head; `composer-repro.log`, `select-catalog-red.log`, `select-catalog-green.log`). Full verification and browser results for the corrected commit will be added to the PR report.

- The original head's full two-project browser run returned `8 failed / 58 skipped / 294 passed`. Six project-creation failures were `/tmp` versus canonical `/private/tmp` comparisons; all project cases pass with `TMPDIR=/private/tmp`. The Inbox initial-count failure remains a separate run result until the final full rerun.
- W2-06 exposed another regression in review commit `0fa875266`: the positioning helper set `inset: auto !important` and then removed its component longhands, exposing Astryx's right-edge rule. Browser instrumentation showed inline left 946px but actual left 1136px. Clear stale edges first, then set the shorthand. Existing W2-06 fails before the fix and passes afterward in both default projects (2/2); the overlay-position unit scenario passes. Debug instrumentation was restored; evidence is `w2-position-debug.log` and `position-green.log` under the takeover directory.
- The catalog regression's mutation is load-bearing: allowing direct options back into the registry makes the new test fail because closed-trigger typeahead selects removed `plan`. The source was restored immediately (`catalog-mutation.log`).
