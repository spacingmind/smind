# @smind/e2e

Playwright regression suite for the web UI (UAT phase 3, `(removed 2026-12-09, see git history)`). It drives the real web app served by a real `smind serve` with a fake agent: no model call, no provider secret, nothing under the real `~/.smind`.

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

- `.github/workflows/e2e.yml` (three parallel Playwright shards on PRs, nightly and dispatch, non-required, not on the merge queue): on PRs touching `web/**` or the daemon paths it runs the PR subset (`light-1280`, `dark-390`) with `--grep-invert @flaky`, 12-minute cap. The nightly (03:17 UTC) and a manual dispatch with `full` run all four projects and the `@flaky` specs, 35-minute cap. A red nightly opens or comments on the `e2e-nightly` issue.
- Each shard writes a job summary (totals, slowest 5 specs, flaky table, the first failing spec's `bunx playwright show-trace` command) via `scripts/flake-report.mjs --summary`. A failing shard uploads `web/e2e/test-results/` as `e2e-failures-<run>-<shard>` (7 days); each shard uploads `results.json` and `flaky.json` as `e2e-timing-<run>-<shard>` (30 days). The weekly report groups shards by run and uses the longest shard for wall time.
- `.github/workflows/e2e-weekly-report.yml` (Mondays 04:23 UTC) downloads the timing artifacts of the last 20 runs and runs `flake-report.mjs --weekly`: flake rate and p50/p95 per spec, plus `Quarantine candidates` (more than 2 flaky runs in 20). With at least one candidate it opens or updates one `e2e-flaky` issue.
- The report script has its own tests: `bun run test:scripts` (or `node --test web/e2e/scripts/*.test.mjs`).

### PR subset measurement (AC5 remeasure, 2026-12-14)

**The required-check promotion bar is still not met: the PR job got slower.** Collected 2026-12-14 from the
`e2e.yml` runs API: every run created after the 2026-12-03 snapshot below, **500 runs created 2026-12-03 14:47:08 UTC
through 2026-12-13 18:21:53 UTC** (490 `pull_request`, 10 `schedule`; `e2e.yml` has no `merge_group` trigger), with
the `e2e` job of every attempt (510 attempts). The [510-row ledger](../../docs/validation/1076-e2e-runner-history-2026-12-14.csv)
keeps run ID, attempt, event, conclusion, job and Playwright-step seconds, failed step and head SHA, one row per attempt.

| Population / metric | 2026-12-14 (this window) | 2026-12-03 snapshot |
|---|---|---|
| PR job attempts | 500: 375 success, 28 failure, 96 cancelled, 1 cancelled before the job started | 97 |
| Completed PR job runtime (403 success/failure attempts) | p50 **8m06s (486 s)**; p95 **9m43s (583 s)**; max 11m43s | p50 7m14s; p95 8m41s |
| Successful PR job runtime (375) | p50 8m07s (487 s); p95 9m41s (581 s) | p95 8m21s |
| Playwright step (399 attempts that reached it) | p50 **6m13s (373 s)**; p95 **7m21s (441 s)** | p50 5m35s; p95 6m41s |
| Completed PR jobs over 6 min / over 8 min | 399 / 403; 211 / 403 | |
| PR runs with a completed attempt | 399: 371 green on the first attempt, 4 red then green on a re-run of the same SHA, 24 red | |
| Re-run-to-pass (job-level retried pass) | **4 / 399 = 1.0%** (3 in the Playwright step, 1 Build step that hit a Go module proxy stream error) | |
| First-attempt red | 28 / 399 = 7.0% (24 Playwright step, 4 Build step) | 5 / 89 |
| Test-level retry-pass (`status: "flaky"`) | **unknown**: see below | 6 / 87 suites (6.90%); 6 / 28,076 tests |
| Consecutive green PR runs at 2026-12-13 18:21 UTC | **28** first-attempt greens (longest in window 59); 66 if a re-run-to-pass counts as green | 34; 3 without retries |
| Nightly full matrix (`schedule`) | 10/10 success; p50 13m32s, max 16m07s (35-minute cap) | |

Where the time goes (375 successful PR jobs, p50/p95): Playwright 6m11s/7m18s, Build 64 s/95 s, Install Chromium
17 s/35 s, everything else under 15 s; queue time p50 2 s. Playwright is about three quarters of the job, so trimming
setup alone cannot reach a 6-minute p95. No PR job reached the 12-minute cap.

Retries inside a green job are not visible in the job conclusion: Playwright retries once in CI and a retry-pass still
exits 0. The test-level count needs the `e2e-timing-<run>` artifacts (409 unexpired in this window). Their download
redirects to the Actions artifact storage host, which the collecting session's network could not reach, so this window
has **no test-level flake number**. That is unknown coverage, not zero flakes. One indirect signal: the 2026-12-07
`e2e-weekly-report` run passed its quarantine-candidate check (at least one spec with more than 2 flaky runs in its
20-run window) and then failed in the step that opens the `e2e-flaky` issue, so no such issue exists. Failed PR jobs
were not re-run in most cases and many repeat on one branch (7 on one PR branch, 5 on another), which reads as
in-progress PRs that were red for a real reason; without logs or failure artifacts each one stays unclassified, so the
re-run-to-pass rate is a lower bound on flakiness. Three Build-step failures were build errors in the code (a Go
`undefined:` symbol, twice `build:web` exiting 2, per the check-run annotations); one was the Go proxy error above.

Method (read-only REST API; job timings and annotations need no artifact download):

```sh
gh api "repos/spacingmind/smind/actions/workflows/e2e.yml/runs?per_page=100&page=$k"   # k=1..10; keep created_at > 2026-12-03T12:54:17Z
gh api "repos/spacingmind/smind/actions/runs/$run_id/attempts/$attempt/jobs?per_page=100" # every attempt 1..run_attempt
gh api "repos/spacingmind/smind/check-runs/$job_id/annotations"                           # failed jobs only
```

Take the job named exactly `e2e`. Job runtime is `completed_at - started_at` (excludes queue time); the Playwright
figure uses the `Playwright` step's timestamps. Percentiles are nearest rank (`ceil(p * N)`, one-based) over completed
(`success`/`failure`) `pull_request` attempts; cancelled attempts (concurrency cancels on a new push) and the scheduled
full matrix are excluded. A run counts as a re-run-to-pass when its first completed attempt failed and a later attempt
of the same run, hence the same head SHA, succeeded. Streaks walk PR runs newest first by `created_at`, skip runs with
no completed attempt, and stop at the first run whose first completed attempt failed (the 66 variant uses the run's
final conclusion). The ledger reproduces the runtime numbers without the API:
`python3 -c 'import csv,math; r=[x for x in csv.DictReader(open("docs/validation/1076-e2e-runner-history-2026-12-14.csv")) if x["event"]=="pull_request" and x["conclusion"] in ("success","failure")]; v=sorted(int(x["job_seconds"]) for x in r); print(len(v), v[math.ceil(.5*len(v))-1], v[math.ceil(.95*len(v))-1])'`
prints `403 486 583`.

Promotion assessment (no setting or policy changed): 20 consecutive green runs **passes** (28 strict). Flake under 2%
**passes at job level** (1.0% re-run-to-pass) but **is unproven at test level**: the last measured window had 6.90% of
PR suites with a retry-pass, and this window could not be measured. p95 under 6 min **fails** (9m43s; the Playwright
step alone is 7m21s), and the issue's recommended 8-minute target **also fails** (p50 is already 8m06s). The runtime
grew about 12% in ten days as specs were added. Choosing the target, the flake denominator and whether to trim the PR
subset stays with the Human, as does flipping the required check.

### PR subset measurement (AC5, 2026-12-03)

**The required-check promotion bar is not met.** The last 100 completed workflow runs returned at collection time
covered creation times **2026-11-29 12:44:38 UTC through 2026-12-03 12:54:17 UTC**. This is a snapshot, not a rolling
claim about current CI. The [100-row ledger](../../docs/validation/1076-e2e-runner-history.csv) preserves run IDs,
attempt, event, conclusion, durations, artifact IDs and retry counts; each row links to the original run.
Raw API responses and downloaded reports were retained locally under `~/.smind/dogfood/ui-1082-1076-1077/history/`.

| Population / metric | Observation |
|---|---|
| Workflow window | 100 runs: 97 PR, 3 scheduled; all attempt 1 |
| PR outcomes | 84 success, 5 failure, 8 cancelled |
| Completed PR job runtime (89 success/failure jobs) | p50 **7m14s (434 s)**; p95 **8m41s (521 s)** |
| Successful PR job runtime (84 jobs) | p95 **8m21s (501 s)** |
| Playwright step runtime (87 PR jobs that reached it) | p50 **5m35s (335 s)**; p95 **6m41s (401 s)** |
| Retry-report coverage | 87/87 executed PR suites have both `results.json` and `flaky.json` |
| Test executions, excluding skipped tests | 28,076 project/test cases; 6 passed only on retry; 30 remained unexpected failures |
| Test-case flake rate | **6 / 28,076 = 0.0214%** (each project/test counts once, regardless of attempts) |
| PR-run flake incidence | **6 / 87 = 6.90%** of executed PR suites contain at least one retry-pass |
| Current consecutive successful PR conclusions | **34**, ignoring cancelled runs and schedules; **3** if retry-passes interrupt the streak |

Two failed PR jobs ([46827122411](https://github.com/spacingmind/smind/actions/runs/46827122411),
[46621573267](https://github.com/spacingmind/smind/actions/runs/46621573267)) failed the Build step and skipped
Playwright. They remain in job runtime and failure counts, but have blank test counts in the ledger and are excluded
from test/flake denominators. They are not treated as zero-flake suites. Cancelled PR jobs and scheduled full-matrix
runs are excluded from all PR runtime percentiles and flake rates; the ledger retains them so exclusions are auditable.
The test population evolves across commits; this measures the observed PR subset, not a fixed benchmark suite.

All six retry-passes occurred in otherwise successful jobs, so success conclusions alone hide them:

| Run | Test | Project | Attempt outcomes |
|---|---|---|---|
| [47089795769](https://github.com/spacingmind/smind/actions/runs/47089795769) | `providers-ui.spec.ts` PU-11 | light-1280 | failed → passed |
| [47087165212](https://github.com/spacingmind/smind/actions/runs/47087165212) | `create-project-c1.spec.ts` UC-C1-08 | dark-390 | failed → passed |
| [47041855074](https://github.com/spacingmind/smind/actions/runs/47041855074) | `routing.spec.ts` J47 warm | dark-390 | failed → passed |
| [47028105976](https://github.com/spacingmind/smind/actions/runs/47028105976) | `astryx-w3b-select.spec.ts` W3B-01 | dark-390 | failed → passed |
| [46981631093](https://github.com/spacingmind/smind/actions/runs/46981631093) | `create-project-c1.spec.ts` UC-C1-08 | dark-390 | failed → passed |
| [46674969988](https://github.com/spacingmind/smind/actions/runs/46674969988) | `create-project-c1.spec.ts` UC-C1-08 | dark-390 | failed → passed |

Method (read-only GitHub CLI/API; downloads require Actions artifact access):

```sh
gh run list --workflow e2e.yml --limit 100 \
  --json databaseId,event,status,conclusion,createdAt,startedAt,updatedAt,headSha,url,attempt
# For EACH run ID and its listed attempt (not a mixture of attempts):
gh api "repos/spacingmind/smind/actions/runs/$run_id/attempts/$attempt/jobs?per_page=100"
gh api "repos/spacingmind/smind/actions/runs/$run_id/artifacts?per_page=100"
# Select the unexpired artifact named e2e-timing-<run_id>; download and unzip:
gh api "repos/spacingmind/smind/actions/artifacts/$artifact_id/zip" > timing.zip
```

Select the job named exactly `e2e`, rather than the `nightly-issue` job. Job runtime is `completed_at - started_at`
(includes setup/build/browser installation/teardown, excludes queue time); the Playwright diagnostic uses the matching
step's timestamps, not job time or the sum of parallel tests. Percentiles use nearest rank: sort ascending and take
`ceil(p * N)` with one-based indexing. For the 89 completed PR jobs, p95 is rank 85. Count nested `suites[].specs[].tests[]`
recursively in `results.json`: an executed test has results and is not `skipped`, a retry-pass has `status: "flaky"`.
Cross-check each run's flaky count against `flaky.json` (all 87 match) and verify the report has exactly `light-1280`
and `dark-390` projects. The six listed cases each have `failed, passed` results. Count the newest consecutive PR
successes in descending `createdAt` order, stopping at the first failed PR; omit cancellations and schedules.
To reproduce this snapshot later, query the ledger's fixed run IDs rather than a new moving window. Missing or expired
future artifacts mean unknown retry coverage, never zero flakes.

Promotion assessment: 20 consecutive successful conclusions **passes (34)**; if "green" also requires no retry, it
**fails (3)**. Flake <2% **passes per test case (0.0214%) but fails per PR run (6.90%)**; both denominators are shown
because the original bar does not name one. Whole-job p95 <6 min **fails (8m41s)**; even the isolated Playwright step
fails (6m41s). Thus the bar fails under either flake interpretation. No repository setting or policy was changed.
Recommendation for the Human: keep `e2e` non-required, reduce PR latency and repair recurring UC-C1-08 retries, then
remeasure before promotion. The issue's earlier suggested 8-minute job target would still fail this window. The Human
chooses the policy/denominator and flips the required check; this evidence PR addresses AC5 only, not all of #1076.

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

Token redaction (`redactToken`) is covered by the vitest `never puts the access token in the error message` test, not by an e2e mutation, because the e2e routing spec never renders the raw URL. B-04 and B-06 have no e2e spec lock, so no mutation is recorded for them. A-14, A-15 and B-11 (issue #1077) are locked by `a14-new-task-no-selection.spec.ts`, `a15-bad-path-plain-wording.spec.ts` and `a11y.spec.ts` J49 (the chat tabpanel's inset outline); their mutations are not recorded yet: a box-shadow ring back on `TabsContent` should turn J49 red, and `daemonSentence` back in the Add project open-folder catch should turn A-15 red.

No spec needed strengthening in the 2026-12-03 pass beyond the `permissions.spec.ts` wait-for-all-arrived tweak: every reverted fix turned its own spec red on the first run.

## Hosted web client (specs-hosted)

`specs-hosted/` is a separate suite for the hosted web client (ADR-0052, `(removed 2026-12-09, see git history)`): the real UI built with `build:hosted`, served by `vite preview` on `127.0.0.1:4174`, against a real Go relay and daemon hub (`internal/relay/bridge/devharness`, started per test by `fixtures/relay-harness.ts` with `-allowed-origin http://127.0.0.1:4174`). It needs Google Chrome 137 or newer (WebCrypto Ed25519; Playwright's bundled Chromium is too old) and Go; no provider, no network beyond localhost.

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

