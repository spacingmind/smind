# Astryx final wave: integration evidence and real-window debt

Size: M (5) — scope 1, PRs 1, risk 0, decisions 1, verification 2.
Owner: Lead B, task #899. Prepared 2026-11-30 for the Supervisor/Human.
Decision record: [ADR-0064](../../decisions/0064-migrate-web-and-desktop-ui-to-astryx.md).

## Acceptance criteria and named scenarios

- AC1 / `final_bundle_measurement`: record initial hosted JS/CSS gzip on the exact #1032 candidate, compare FINAL_BUDGET, and draft an exception with trimming and residual-cost rationale.
- AC2 / `real_window_debt_inventory`: enumerate every requested wave PR, its surfaces/states, light/dark and default/minimum window evidence, plus the audit-app build to use. Unknown or missing evidence stays open.
- AC3 / `final_pr_draft`: save the final `wave/astryx -> develop` PR body at `~/.smind/dogfood/astryx-wave3/final-pr-body.md`; do not open that PR or merge anything.
- AC4 / `wave3b_exact_head_handoff`: cite #1032's exact pushed head, verify/browser results, independent reviews, frames, and validation request. A pending request is not an acceptance verdict.

## Decisions

- #1031 is merged at `a5432f462f06fd2fa48072c278745f2629a39bd9`. It is an ancestor of the #1032 candidate; no further integration merge was needed.
- #1032 candidate: `1b5f295073fdc3c7d8434ebcbf01f2f6d71e5c9d`, branch `smind/task-lead-agy-astryx-wave-3b-select-remove-dn7tz7h7d0uo`. This supersedes the handed-off `84525b9e6` after two reproducible regressions were fixed.
- This document lives on `docs/astryx-final-wave-evidence`, branched from `origin/wave/astryx`. Preparing docs here preserves the candidate SHA while validation is held for the Supervisor to repair the validator profile. The detached measurement worktree is at the candidate SHA. Neither preparation worktree changes #1032.
- The final wave PR is ONE merge-commit PR into `develop`, opened only when the Human says. REAL-WINDOW debt and Human visual comparison must be complete before that integration. Bundle exception text below is a request, not an approval.

## Bundle measurement and draft ADR-0064 exception

`bun run build:hosted` passes on the candidate, Node **22.23.4**, Bun **1.2.5**, gzip **level 9**. Totals sum the entry/modulepreload JS and stylesheet assets in `index.html`, using `initialAssets` from `check-hosted-build.mjs`. The CSS total includes both `index-*.css` and `astryx-stylex-*.css`. Lazy chunks are outside this initial-load budget. This measures the hosted client that replaced the demo; historical demo totals are not substituted for it.

| Metric | Recorded post-#1031 base `a5432f462` | Candidate `1b5f29507` | Change vs base | FINAL_BUDGET | Gap to final | Enforced ceiling |
|---|---:|---:|---:|---:|---:|---:|
| Initial JS gzip | 1,273,833 B | **1,244,639 B** | **-29,194 B** | 1,150,000 B | **+94,639 B** | 1,245,000 B |
| Initial CSS gzip | 53,211 B | **53,044 B** | **-167 B** | 35,840 B | **+17,204 B** | 53,100 B |

The base figures are the prior Lead's controlled, same-machine measurements recorded in the #1032 ADR section, not a new base rebuild by this takeover. Current measurement evidence: `~/.smind/dogfood/astryx-wave3/codex-takeover/{hosted-build.log,bundle.json}`. The measurement worktree is `~/.smind/dogfood/astryx-wave3/measure-head1b5/`.

Draft text to add to ADR-0064 when the final wave head is reviewed:

> **Final integration size exception requested (2026-11-30; candidate `1b5f295073fdc3c7d8434ebcbf01f2f6d71e5c9d`).** The hosted entry assets measure 1,244,639 B JS and 53,044 B CSS gzip at level 9 using Node 22.23.4 and `bun run build:hosted`. They exceed FINAL_BUDGET by 94,639 B and 17,204 B respectively, while shrinking against the post-#1031 base by 29,194 B and 167 B. The per-PR ratchet remains enforced at 1,245,000 / 53,100 B; FINAL_BUDGET remains in the gate script.
>
> Trimming removed `radix-ui`, `class-variance-authority`, their remaining consumers and retired direct/transitive dependencies; replaced CVA with static variant tables and Slot with a local composition helper; retained deep Astryx imports and source-compiled styles instead of the full prebuilt stylesheet; used native semantic adapters for incompatible thin primitives; and reused the already-bundled Dialog/Popover infrastructure rather than adding Selector/Drawer implementations. The required Astryx controls, layer/focus/positioning infrastructure and theme still serve the migrated wrappers. Removing that infrastructure would undo the accepted migration. Further application code splitting has not been measured or validated in this behavior-preserving wave; this is not a claim that no further optimization is possible, nor an attribution of the entire total gap solely to Astryx across concurrent develop changes.
>
> The Human must explicitly accept this measured exception for final integration or require additional trimming. The final merged wave tip must be remeasured if its source changes. This request does not waive REAL-WINDOW capture or Human light/dark comparison.

## REAL-WINDOW frame debt table

**No row below is paid by a WEB-HARNESS screenshot.** No fresh macOS WKWebView or Windows WebView2 capture was collected in this takeover. The prior Lead reported a locked macOS session. Every required state below needs a settled light/dark pair at **1280×800 default** and **800×520 minimum**, with before/after comparison against the approved pre-migration reference where required by ADR-0064. A single capture may pay several rows only when its manifest identifies each covered state. Do not count the number of files as coverage.

`OPEN / OPEN` means default/minimum captures and Human comparison are both still owed in that theme. Capture filenames should identify PR, surface, state, theme, actual logical size, and `REAL-WINDOW`; record source SHA, app binary identity, OS/webview, capture time, and reviewer beside them. Put new captures under `~/.smind/dogfood/astryx-wave3/real-window/`.

| PR | Surfaces | Required visible states / interaction checks | Light default / minimum | Dark default / minimum | Supporting evidence only |
|---|---|---|---|---|---|
| #1007 | Add project dialog and path Input | Initial empty path with solid enabled primary; autofocus; typed valid/invalid path after blur; keyboard focus; close/reopen | OPEN / OPEN | OPEN / OPEN | Historical Wave 1 before/after Chromium frames; W1-01 now passes in all four projects |
| #1009 | Shared dialog/form controls affected by cascade order | Add project Input/button, dialog fill/border, Checkbox states with the full layer order; compare the same states as #1007/#1010/#1013 | OPEN / OPEN | OPEN / OPEN | Layer-order build guard and its mutation; historical layer frames |
| #1010 | Checkbox consumers in forms/settings | Unchecked, checked, mixed, disabled+checked, keyboard focus, label click; verify one visible label and indicator | OPEN / OPEN | OPEN / OPEN | Historical `w12` Chromium checked/disabled/focus pairs; Checkbox unit scenarios |
| #1013 | Shared Dialog shell: Add project, Add host/form textarea, New task | Open and settled surface/background/border/shadow/radius; focused field; long content/scroll; Escape/backdrop and return focus | OPEN / OPEN | OPEN / OPEN | Historical pre/fixed dialog Chromium pairs; W1-03 computed styles |
| #1016 | Tooltip on sidebar/footer, composer and transcript actions | Settled pointer-hover and keyboard-focus tooltip; dismissal after click/Escape/leave; near-edge anchoring; no stuck tooltip after fast hover+click | OPEN / OPEN | OPEN / OPEN | Wave 2 tooltip Chromium pairs; W2-01/W2-02 |
| #1021 | Model picker Popover, task budget Popover, HoverCard | Settled opaque open surface; keyboard focus/return; hover trigger-to-card retention; outside/Escape dismissal; viewport edges; nested modal where an actual consumer exists | OPEN / OPEN | OPEN / OPEN | Historical settled light 1280 picker; W2-04 computed-style/center hit tests. Historical settled dark/390 completeness was not claimed |
| #1028 | Task tabs, SegmentedControl, sidebar, Separator, ScrollArea; Sheet where reachable | Active/inactive/overflow tabs and keyboard focus; selected segment and long/short labels; expanded/collapsed sidebar; long scroll content/scrollbar; separator orientations; Sheet open/close and nested top layer | OPEN / OPEN | OPEN / OPEN | 14 Wave 3A WEB-HARNESS frames in `~/.smind/dogfood/astryx-wave3/`; W3-01/W3-02 |
| #1029 | Toolbar/profile DropdownMenu, task/workspace ContextMenu, nested menus in Settings | Root menu, submenu, applicable disabled/check/radio states, pointer/keyboard highlight, Escape/focus return; Settings profile menu must stay next to its trigger and above the dialog | OPEN / OPEN | OPEN / OPEN | `~/.smind/dogfood/astryx-wave2/menus/`; W2-05/W2-06. The review introduced a positioning regression subsequently fixed at `1b5f29507` |
| #1032 | Every Select consumer; Settings shell; attachment lightbox; Draft Switch | Closed/selected/placeholder and open focused options; keyboard/typeahead/IME and return focus; provider catalog change; disabled/long list where applicable; nested Settings/Usage/transport selectors; viewport-edge positioning; settled Settings scroll; lightbox image/document and dismissal; Draft label click | OPEN / OPEN | OPEN / OPEN | 22 freshly captured WEB-HARNESS frames in `~/.smind/dogfood/astryx-wave3/wave3b/`, source manifest at `frames-manifest.json`; W3B-01..04 |

For #1032 the Select surface inventory is: `accounts-dialog.tsx` (provider), `pickers/mode-select.tsx` (permission mode in composer/profile/agent consumers), `pickers/thinking-select.tsx` (thinking level), `run-config-options.tsx` (session model), `settings/settings-workspace-picker.tsx` (workspace), `settings/mcp-servers-section.tsx` (transport), `crud-dialogs.tsx` (New task space), and `account-usage/usage-controls.tsx` (account filter, with two locally stubbed accounts). Include the nested Profiles permission mode and the provider-switch case that exposed stale labels during takeover.

Additional wave changes are accounted for rather than silently omitted:

| Change | Remaining evidence obligation |
|---|---|
| Wave 0 baseline | Settings, Dialog, Input, Switch and Textarea: empty/filled/disabled/focused, switch off/on, dialog open/closed; both themes and default/minimum real windows. Reuse the matrix above only with explicit state coverage |
| #1011 and #1014 | ADR/plan-only changes: no independent visual surface |
| #1015 | Build-cache change: no independent visual surface; cold/warm byte-equality checks support the same final app captures |
| #1012 (closed; done-feedback work carried into the wave) | Header done feedback with preference off/on and reduced motion; both themes and default/minimum real windows. The final browser suite exercises its scenarios, but does not pay this visual debt |
| #1018 (closed; overlay-container fix carried into later work) | Nested overlay containment is paid only by the #1021/#1029/#1032 real-window states, never by the closed PR status |
| #1031 | Integration creates no new primitive, but all captures must use the post-integration candidate/final wave build; earlier binaries cannot pay the final-head debt |

**390px and platform accounting.** The actual desktop app enforces 800×520 (`desktop/src-tauri/src/window_chrome.rs`, `MIN_WINDOW`), so 390px is not its minimum. The responsive sidebar/bottom Sheet and other 390px-only states still need an actual browser/mobile real-window pass in light/dark if included in the final visual acceptance; record them separately from native desktop frames. The current 390px Chromium harness frames are supporting evidence. No Windows webview verification is claimed; keep that platform explicit in the final review instead of implying that macOS evidence covers it.

## Desktop audit app to use

Use a **fresh isolated audit build of the final wave source after #1032 is merged**, or the exact #1032 candidate above for candidate-only comparison. The old `~/.smind/dogfood/astryx-wave1/app/sMind Audit.app` is from Wave 1 and must not be used to close final-head debt. This takeover has not built a new desktop app or claimed that an existing binary contains `1b5f29507`.

From the chosen source worktree, record `git rev-parse HEAD`, then build:

```sh
AUDIT_ID=astryx-final TMPDIR=/private/tmp \
  sh scripts/desktop-audit-build.sh "$HOME/.smind/dogfood/astryx-wave3/audit-app"
```

The resulting app is `~/.smind/dogfood/astryx-wave3/audit-app/sMind Audit.app`, executable `Contents/MacOS/smind-desktop`. The script supplies an isolated bundle identifier/deep-link scheme, disables reachable updater endpoints, and enables `audit-guard`. Pair it with a separately owned scratch daemon using an isolated `SMIND_HOME` and port; pass that home and `SMIND_DAEMON_URL` when launching the executable directly. Record every started PID and stop only those PIDs. Never use the real daemon home/config. If the host's cached esbuild again receives signal 9, the copied signed tool used for this verification is `~/.smind/dogfood/astryx-wave3/codex-takeover/esbuild` and can be selected through `ESBUILD_BINARY_PATH` without changing repository dependencies.

## Review findings and fixes

- Codex reviewer task #906 inspected `a4dec306d`: 0 P0, 0 P1, eight P2 and one P3. Commit `0fa875266` addresses open-list IME, viewport clamping/flipping, prefix/repeated-letter/Space typeahead, wrapped option metadata, controlled-close focus return, empty/all-disabled focus fallback and stale center transforms. Named Select and overlay-position tests cover these; W3B-01..04 cover the browser surfaces.
- GLM reviewer task #907 inspected the same head: 0 P0, 0 P1, two P2 and ten P3. `0fa875266` restores the Switch input's external-label id, dispatches Dialog autofocus events with `currentTarget`, and expands the manifest guard to optional/peer dependencies. The corresponding named Switch/Dialog/drift tests pass. Both prior reviewer tasks were archived by the previous Lead; no fallback reviewer was launched in this takeover.
- Lower-priority notes remain explicit: callback-ref cleanup parity; duplicated Sidebar/Sheet Slot handling of explicit undefined handlers; Astryx-version coupling in Escape veto; inert custom-dialog animation classes; unused legacy DialogPortal/Overlay exports; custom DialogContent id/trigger linkage; non-button DialogAction `type`; test polyfills in production modules. The tight ratchet/final-budget note is addressed by measured exception review above. These are not represented as fixed; no P0/P1 was reported. Keep Astryx pinned and require focused follow-up before relying on the unexercised APIs or changing its version.
- This takeover found two further reproducible regressions. `76767a445` keeps current declarative option metadata authoritative and prevents removed options surviving in closed-trigger typeahead (existing Composer test plus new Select catalog scenario; 79/79 focused tests). Its mutation fails on removed `plan` selection. `1b5f29507` clears stale position longhands before resetting `inset`, so Astryx's right-edge rule cannot override the viewport correction (W2-06 fails before, passes after).

## Progress and validation

- Exact pushed candidate: `1b5f295073fdc3c7d8434ebcbf01f2f6d71e5c9d` (#1032, targeting `wave/astryx`). `sh scripts/verify.sh`: **build: PASS; test: PASS; lint: PASS; VERIFY: PASS**. UI: 572 files / 6,109 tests; all Go and required script suites pass. Command environment: `TMPDIR=/tmp GOMAXPROCS=2 GOFLAGS=-parallel=2 VITEST_MAX_WORKERS=4`, plus `ESBUILD_BINARY_PATH` for the copied signed esbuild tool. Logs: `codex-takeover/verify-head1b5.log` and its `verify-head1b5/` step directory.
- Browser command from `web`: `TMPDIR=/private/tmp E2E_FULL=1 SMIND_BIN=<repo>/bin/smind bunx playwright test -c e2e/playwright.config.ts --workers=2 --grep-invert @flaky`. **117 skipped; 603 passed (6.5m)**, zero failures. Four projects: light/dark × 1280/390. Log/results: `codex-takeover/e2e-head1b5.log`, `e2e-final-results/`. Initial `/tmp` path-comparison failures and a non-reproducing Inbox count failure are retained in the earlier logs; the Inbox also passes 3 isolated repeats. Skips are not counted as passes.
- Hosted build: **check-hosted-build: ok** at the measured candidate, with totals above. This takeover did not run a new native desktop build, desktop Rust checks, or real webview audit; the validator contract separately requires the desktop UI build.
- Supporting frames: 22 fresh WEB-HARNESS PNGs at `wave3b/`, manifest records source SHA, actual dimensions and hashes. Representative nested Select and minimum Settings light/dark frames were opened; this is not the Human's before/after acceptance pass.
- Validation **109**, contract **115 v2**, source `docs/plans/active/astryx-wave3b.contract.md`, exact candidate above, validator task **915** / run `c8062a0ab3b3ff634aefb711b1e1cb91`. **Structured status: blocked; blockedReason: crashed; mergeReady: false.** The daemon records that the run ended without submitting a verdict (`items: []`); this contains no substantive code verdict. The Supervisor confirmed that the Antigravity Sonnet validator in default mode asked permission for every command and one mutation permission request hit a deny timeout. This is a validator permission-flow failure, not evidence of a code defect. **Do not re-request validation until the Supervisor says the profile is fixed.** Keep #1032 at the exact candidate above; do not borrow the stale #1031 verdict #107.
- Docs preparation checks: `git diff --check` and `TMPDIR=/private/tmp GOMAXPROCS=2 go test ./internal/hygiene` PASS on the separate docs branch (log: `codex-takeover/docs-hygiene.log`). No product code changes are included on that branch.
- Final PR draft: `~/.smind/dogfood/astryx-wave3/final-pr-body.md`. No final PR opened, no merge performed. This plan remains active until the real-window inventory and Human decisions are closed.
