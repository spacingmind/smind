# @smind/e2e

Playwright regression suite for the web UI (UAT phase 3, `docs/plans/active/uat-ui-phase3.md`). It drives the real web app served by a real `smind serve` with a fake agent: no model call, no provider secret, nothing under the real `~/.smind`.

## Run it

```sh
task build                                   # produces bin/smind with the web UI embedded
cd web/e2e
nice -n 10 bunx playwright test --workers=2   # default projects: light-1280 and dark-390
E2E_FULL=1 bunx playwright test               # adds dark-1280 and light-390
bunx playwright test specs/tabs.spec.ts -g J19
```

Environment:
- `SMIND_BIN`: the daemon binary (default `<repo>/bin/smind`).
- `PW_CHROMIUM_PATH`: use an already installed Chromium instead of the Playwright download (e.g. `~/Library/Caches/ms-playwright/chromium-1148/chrome-mac/Chromium.app/Contents/MacOS/Chromium`).
- `bunx playwright install chromium` once if you have no Chromium (pinned `@playwright/test` 1.49.1 expects revision 1148).

## How it is isolated

- One daemon per Playwright worker: a temp `SMIND_HOME` and `HOME` (marker file `.smind-e2e`), a free port, seeded over the websocket (workspaces alpha/beta/gamma, a finished task, a hanging run with queued prompts, a Lead with two Peers, ...). `fixtures/guard.ts` refuses a home outside the OS temp dir and the ports 4648/4870; `guard.spec.ts` covers it.
- The agent is `fixtures/uat-agent.cjs` (scenarios `default`, `hang`, `slow`, `permission`, `error`, `long`, read from a `scenario` file in the task worktree, written before the prompt). A spec that sends always asserts the provider chip is UAT, never Claude Code.
- `stop()` kills the daemon's process group and removes the temp home; an aborted run leaves no process or directory (`specs/daemon-lifecycle.spec.ts`).

## Rules for specs

- Title starts with the journey id (`J19`, `A-01`, ...). No `waitForTimeout` (`bun run lint` fails on it): web-first assertions and `waitForRpc`.
- Narrow-only specs skip the 1280 projects and the reverse.
- Mutating specs create their own task; never consume or archive the seeded ones.
- A spec that passes only on retry is reported in `test-results/flaky.json` (CI retries once).

## CI

- `.github/workflows/e2e.yml` (job `e2e`, non-required, not on the merge queue): on PRs touching `web/**` or the daemon paths it runs the PR subset (`light-1280`, `dark-390`) with `--grep-invert @flaky`, 12-minute cap. The nightly (03:17 UTC) and a manual dispatch with `full` run all four projects and the `@flaky` specs, 35-minute cap. A red nightly opens or comments on the `e2e-nightly` issue.
- Every run writes a job summary (totals, slowest 5 specs, flaky table, the first failing spec's `bunx playwright show-trace` command) via `scripts/flake-report.mjs --summary`. A failing run uploads `web/e2e/test-results/` as `e2e-failures-<run>` (7 days); every run uploads `results.json` and `flaky.json` as `e2e-timing-<run>` (30 days).
- `.github/workflows/e2e-weekly-report.yml` (Mondays 04:23 UTC) downloads the timing artifacts of the last 20 runs and runs `flake-report.mjs --weekly`: flake rate and p50/p95 per spec, plus `Quarantine candidates` (more than 2 flaky runs in 20). With at least one candidate it opens or updates one `e2e-flaky` issue.
- The report script has its own tests: `bun run test:scripts` (or `node --test web/e2e/scripts/*.test.mjs`).

### Quarantine

Put `@flaky` in a spec's title (`test('J19 tabs @flaky', ...)`). PRs run with `--grep-invert @flaky`, so it stops blocking them; the nightly passes no grep-invert and still runs it. Fix or delete it within 14 days; remove the tag when the weekly report no longer lists it.

## Mutation proof (AC7)

To prove a spec is load-bearing, reintroduce the bug in `web/packages/ui/src` (or the daemon for A-12), rebuild
(`bun run --filter @smind/ui build && go build -o $TMPDIR/smind-e2e-mut ./cmd/smind`), and run the targeted spec
against that binary (`SMIND_BIN=$TMPDIR/smind-e2e-mut bunx playwright test specs/<file> --workers=2`): it must fail.
Restore with `git checkout -- <files>`, rebuild, and rerun green. Every row below was run that way; the 2026-12-03
pass left no diff outside `web/e2e/` (plus the `permissions.spec.ts` wait-for-all-arrived robustness tweak).

| spec | lock | mutation reverted | RED observed | GREEN restored |
|---|---|---|---|---|
| `tabs.spec.ts` | A-02 | header terminal button opens the indexed `Terminal 2` tab again | `J19` fails both projects | yes (suite PR) |
| `tabs.spec.ts` | B-01 | the `task.archived` selection move disabled | `J39` fails both | yes (suite PR) |
| `narrow.spec.ts` | A-01 | CRUD dialogs mounted back inside the mobile Sheet | both `A-01` palette specs fail at 390 | yes (suite PR) |
| `narrow.spec.ts` | pill | Jump-to-latest pill made `absolute` over the log | both pill specs fail (the first spec version passed; rewritten to assert real overlap) | yes (suite PR) |
| `permissions.spec.ts` | A-08 | Open task skipped on permission rows (`!permission && hasTask`) | `J12/A-08` fails both | 2026-12-03 |
| `queue-stop.spec.ts` | queue/stop class | `QueuedPrompts` returns `null` (queued row dropped) | `J13`, `J14` fail both | 2026-12-03 |
| `tabs.spec.ts` | A-03 | `revealInDiff` back to a no-op (no Diff tab opened) | `J24/A-03` fails both | 2026-12-03 |
| `tabs.spec.ts` | A-05 | `visibleEntries` returns the raw list (no folders-first, `.git` shown) | `J22/A-05` fails both | 2026-12-03 |
| `routing.spec.ts` | B-02 | an unknown task degrades to the empty state (no `Task not found`, no hash clear) | both `J47` specs fail | 2026-12-03 |
| `routing.spec.ts` | B-03 | the "Can't reach the daemon" row disabled (spinner stays) | `J51` fails both | 2026-12-03 |
| `narrow.spec.ts` | A-09 | `[&>*]:min-w-0` removed from the folder-picker dialog | `A-09` fails at 390 | 2026-12-03 |
| `narrow.spec.ts` | B-07 | the 36px classes removed (toggle, quick actions, group-mode radios) | `B-07` fails at 390; 1280 sizes unchanged | 2026-12-03 |
| `narrow.spec.ts` | B-10 | invite field loses `title` and Copy loses `shrink-0` | `B-10` fails both | 2026-12-03 |
| `narrow.spec.ts` | A-13 | diff header loses `whitespace-nowrap` and its width-driven stacking | `A-13` fails at 390 (stat on 4 text lines) | 2026-12-03 |
| `a11y.spec.ts` | B-05 | light `--muted-foreground` back to `oklch(0.556 0 0)` | sidebar, Inbox and Settings scans fail at light-1280 (4.46:1) | 2026-12-03 |
| `a11y.spec.ts` | B-08 | focus rings removed from Permission mode and `task-collapse-toggle` | `J49` fails | 2026-12-03 |
| `toolcall.spec.ts` | A-10 | an edit tool call falls back to `inlineDiff(input)` only | `A-10` fails both (ACP diff content shows as raw JSON) | 2026-12-03 |
| `toolcall.spec.ts` | A-12 | the session note replayed as a plain chunk (no blockquote) | `A-12` fails both (no blockquote on the replay path) | 2026-12-03 |

Token redaction (`redactToken`) is covered by the vitest `never puts the access token in the error message` test, not by an e2e mutation, because the e2e routing spec never renders the raw URL. B-04, B-06, B-11, A-14 and A-15 have no e2e spec lock (B-11 is tolerated and not fixed; A-14/A-15 are open design questions), so no mutation is recorded for them.

No spec needed strengthening in the 2026-12-03 pass beyond the `permissions.spec.ts` wait-for-all-arrived tweak: every reverted fix turned its own spec red on the first run.

## Hosted web client (specs-hosted)

`specs-hosted/` is a separate suite for the hosted web client (ADR-0052, `docs/plans/active/web-relay-client.md`): the real UI built with `build:hosted`, served by `vite preview` on `127.0.0.1:4174`, against a real Go relay and daemon hub (`internal/relay/bridge/devharness`, started per test by `fixtures/relay-harness.ts` with `-allowed-origin http://127.0.0.1:4174`). It needs Google Chrome 137 or newer (WebCrypto Ed25519; Playwright's bundled Chromium is too old) and Go; no provider, no network beyond localhost.

```sh
cd web/e2e
PW_CHROMIUM_PATH="/Applications/Google Chrome.app/Contents/MacOS/Google Chrome" bunx playwright test -c playwright.hosted.config.ts   # or: bun run test:hosted
E2E_FULL=1 ...                    # adds dark-1280 and light-390
HOSTED_FRAMES_DIR=<dir> ...       # also writes the light/dark review frames
```

## Desktop-mode specs (mocked Tauri bridge)

`specs/task-window-desktop-mode.spec.ts` frames and asserts the desktop build's multi-window UI without a real window. It needs the web UI built with the desktop flag and a daemon binary that embeds it, and a mocked Tauri bridge (the spec injects `window.__TAURI_INTERNALS__` with the window label `main` or `task-1`, records every `invoke`, and answers `window_open_task` with a label or a refusal). It is skipped unless `E2E_DESKTOP_MODE=1`:

```sh
cd web && VITE_SMIND_DESKTOP=1 bun run --filter '@smind/ui' build && cd .. && go build -o bin/smind-desktop-mode ./cmd/smind
cd web/e2e && SMIND_BIN=$PWD/../../bin/smind-desktop-mode E2E_DESKTOP_MODE=1 E2E_FULL=1 TASK_WINDOW_FRAMES_DIR=/path/to/frames bunx playwright test specs/task-window-desktop-mode.spec.ts
task build   # rebuild the normal web UI afterwards (the first command overwrote internal/server/dist)
```

The spec reads `desktop/src-tauri/capabilities/task-window.json` and asserts that a task window only invoked commands that file grants. macOS chrome is framed with a stand-in for the native vibrancy backdrop (a browser has none); the real window, native menus and the shell are not exercised.

