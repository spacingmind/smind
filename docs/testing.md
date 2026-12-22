# Testing

How tests are run and kept isolated in smind.

## Go test isolation

Go tests must not write into a user's real smind home or worktree roots. The
leak path was `workspace.Manager.CreateTask` resolving worktrees through
`config.Load()` / `config.Dir()` and falling back to the real `~/.smind` or a
configured `worktrees.root` when tests did not isolate `SMIND_HOME`.

Two guards prevent regressions:

- **Suite guard** (`internal/testutil.GuardHome`): used by `TestMain` in packages
  that create workspace/task/store fixtures. It captures real default and
  configured worktree roots before overriding env (both actual `HOME/.smind`
  and explicit `SMIND_HOME` when different), isolates `SMIND_HOME`, `HOME`, and
  `USERPROFILE` to temporary directories, preserves Go caches, resolves symlink
  roots, and fails closed on snapshot/config read errors. Its manifest tracks
  top-level root entries, worktree slots, and each worktree's git metadata
  (set below), catching created, removed, or metadata-rewritten worktrees
  without walking working-tree files (`node_modules`, build output, concurrent
  edits in sibling worktrees) or the current worktree's `tmp/`. Teardown fails
  on add, modify, or delete manifest drift. It never prints config or file
  contents.

  Git metadata is tracked by a deny-list, so the manifest is complete by
  default: every entry under a `.git` directory is recorded (files up to
  64 KiB by mode + size + sha256, larger ones by mode + size; directories by
  mode) except this fixed noise set, which git rewrites on ordinary use:
  `objects/` and `logs/` (never read), `modules/*/objects`, `modules/*/logs`,
  `worktrees/*/logs`, `index`, `*.lock`, `FETCH_HEAD`, `ORIG_HEAD`,
  `COMMIT_EDITMSG`, `MERGE_*`, `gc.log`, `gc.pid`, `fsmonitor--daemon*` and
  `info/refs`. Under `refs/` only `*.lock` is ignored. A walk is capped at
  5000 entries; beyond that the manifest fails closed with an error.

  | Layout | Walked (deny-list applied) |
  | --- | --- |
  | Standalone `.git/` | the whole `.git` directory |
  | Linked worktree | the `.git` file, its admin dir, and the common dir only when it lies under the protected root |
  | Anywhere else | nothing: working-tree edits, `node_modules`, build output and the current worktree's `tmp/` are ignored |
- **Proof script** (`scripts/test-isolation-proof.py`): snapshots real roots,
  runs Go tests with isolated temp `SMIND_HOME`/`HOME` and an explicit temp
  `worktrees.root`, then compares snapshots after the run. It fails on drift
  even if the Go command fails, times out, or throws. It never removes existing
  leaked folders. Configured root parsing uses the Go helper
  `scripts/read-worktree-root.go` (reliable YAML parsing, no regex fallback).

Regression coverage for #1164 includes `internal/workspace.TestCreateTask_WorktreeStaysUnderIsolatedHome`,
which asserts task worktrees resolve under the isolated default root rather than
the real home.

The full-root proof script comparison covers persistent filesystem metadata
(paths, modes, sizes, and modification times), not content hashes or transient
writes removed before the comparison. Concurrent edits inside existing worktrees
can still drift the proof script's full-root walk (whereas `GuardHome` ignores
working-tree file edits inside existing worktrees and the current worktree's
`tmp/`): a full real-root proof needs a quiet interval. A failed comparison must
not be reported as unchanged.

## Run-state literals

Raw run-state wire strings (`"running"`, `"done"`, ...) outside the defining
packages (`internal/runs`, `internal/tasktree`) are guarded by
`internal/hygiene.TestRunStateLiterals_none_outside_constants` (plus
`..._fixture_reported` and `..._baseline_only_shrinks`). Use the typed
constants (`runs.Status*`, `tasktree.State*`, `runs.ProgressState*`) instead;
the baseline in `internal/hygiene/testdata/run-state-baseline.txt` may only
shrink.

## Commands

Run from the repository root:

```bash
# Synthetic self-test (root discovery, env override/configured root, symlink target,
# timeout/failing child preserving snapshot checks)
python3 scripts/test-isolation-proof.py --self-test

# Go suite with isolation proof (used by task test:go)
python3 scripts/test-isolation-proof.py

# Narrow proof for specific packages
python3 scripts/test-isolation-proof.py --packages ./internal/workspace ./internal/wsapi ./internal/runs

# Bounded proof run
python3 scripts/test-isolation-proof.py --timeout-seconds 600 --packages ./...
```

Taskfile integration:

```bash
task test:go  # self-test + isolation proof wrapper for go test ./...
task test     # affected-only when SMIND_TEST_BASE is set (verify.sh sets it), else the whole suite
task test:all # web tests + test:go + desktop/docs/install/script checks
```

## Test tiers

| Tier | What it is | How to mark it | Runs |
|---|---|---|---|
| unit | Pure logic: no subprocess, listener, real WebSocket server, browser, git worktree, wall-clock wait or on-disk daemon. The default. | nothing | always; `go test -short` and `vitest --project unit` run only this tier |
| integration | Starts a process (a fake ACP agent, git), a real wsapi or relay server, SQLite on disk, or a browser. | Go: `testutil.Integration(t)` first thing (skips under `-short`; no build tags). Web: name the file `*.int.test.ts[x]` (the `integration` vitest project of `@smind/ui`). | CI and verify.sh run both tiers by default |
| e2e | The Playwright suite (`web/e2e`, `e2e.yml`). | its own directory | `e2e.yml` (path-filtered on PRs) and the weekly full run |

Drift guards (they fail with the helper to use):

- Go: `TestTierDrift_UnitTestsDoNotSpawnOrListen` (`internal/testutil`) fails for a `Test`
  function whose own body calls `exec.Command`, `net.Listen`, `httptest.NewServer` and
  friends without `testutil.Integration(t)`. `internal/testutil/testdata/tier_baseline.txt`
  lists the older tests that predate the tiers; it only shrinks (marking a test makes its
  baseline line stale, and the guard says so).
- Go, speed: `go test -json ./... | go run ./scripts/tierslow` fails for a test over 1 s that
  never logged the integration marker and is not in `scripts/tierslow/slow_baseline.txt`.
  The weekly full run runs it as advisory (the baseline is empty until it is measured on a
  quiet CI run); it needs a full run, so it is not a per-PR check.
- Web: `src/test/tier-drift.test.ts` (`@smind/ui`) fails for a `*.test.ts[x]` that imports
  `child_process`, `net`, `http`, `ws` or Playwright; rename it `*.int.test.ts[x]`.

## Follow property tests

`internal/runs/follow_property_test.go` uses stdlib `math/rand` and an in-memory
SQLite store. The three issue #1413 scenarios (`TestFollowProperty_legal_terminal_states`,
`TestFollowProperty_notice_at_most_once`, `TestFollowProperty_replay_enqueues_nothing`)
each check the same operation model: follow/unfollow, settle, pending work,
supersede, cancel, archive either side, poke, replay, registry restart and journal
gap recovery. Each seed shuffles a complete operation set before a random suffix,
so event coverage does not depend on luck.

The oracle checks expected states and both the notice ledger and queue blocks
after every operation, including missing notices and duplicate coalesced blocks.
Replay compares the entire queue snapshot; a direct repeated enqueue also tests
the unique notice claim inside the transaction. Durable enqueue is the boundary
under test; provider execution and turn-boundary queue delivery remain covered by
the existing example tests. Restart reconstructs the registry over the retained
database; gap recovery directly invokes the table sweep rather than an async
dispatcher. No on-disk database, provider process, sleep or wake timer is needed
by this unit harness.

Run from the repository root:

```bash
go test ./internal/runs -run '^TestFollowProperty_' -count=1 -v
# Repeat the fixed regression seeds (1413, 1225, 0):
go test ./internal/runs -run '^TestFollowProperty_' -count=200
# Sweep seeds 0..199, or reproduce one failure (seed and operation prefix are logged):
SMIND_FOLLOW_SEEDS=200 go test ./internal/runs -run '^TestFollowProperty_' -count=1
SMIND_FOLLOW_SEED=1413 go test ./internal/runs -run '^TestFollowProperty_' -count=1 -v
```

`SMIND_FOLLOW_SEEDS` takes precedence over `SMIND_FOLLOW_SEED` when both are set.
The validation contract is [testing-follow.contract.md](testing-follow.contract.md).

## Weekly full run

`.github/workflows/weekly-full.yml` runs every tier in full on `develop` at 03:00 Sunday
Asia/Ho_Chi_Minh (cron `0 20 * * 6` UTC, pinned by `scripts/weekly-full-schedule_test.sh`),
and on `workflow_dispatch`: all Go packages, all vitest projects, the script tests, vet,
the hosted-build guards and the full Playwright matrix (via `e2e.yml`), plus a `go-race` job
that runs the race detector (`go test -race`) over `internal/events`, `internal/runs`,
`internal/store`, `internal/wsapi` and `internal/terminal` (not a PR gate; its failures and
`WARNING: DATA RACE` excerpts go in the same issue). It opens or updates
one issue labelled `weekly-full` with the failing tests and the run link, and closes it when
a later run passes. A failure there that a PR did not show is a gap in the affected-only
selection. `workflow_dispatch` with `inject_failure=true` is the dry run that proves the
issue opens.

## CI integration

### Go lint ratchet (issue #1416)

`task lint:go` runs golangci-lint (version pinned in `Taskfile.yml`, run through `go run`, so nothing is installed
on the host) with `.golangci.yml`: `errcheck`, `staticcheck`, `unused` and the diagnostic `gocritic` checks, with
unchecked `Close`/`Flush`/`Remove`/`fmt.Fprint*` and errcheck in tests excluded. `scripts/lintratchet` compares the
findings with `.golangci-baseline.txt` (file, linter and message, counted; no line numbers, so an edit above a finding
does not churn it). A finding beyond the baseline fails, and so does a baselined finding that is gone but still
listed: after fixing findings, `task lint:go:baseline` rewrites the file, so it only shrinks. `task lint` runs it,
and CI runs it as a required step in the `misc` job (`.github/workflows/ci.yml`). Package import seams stay in
`internal/hygiene`'s AST test (#1411), so no `depguard` rules are configured.

### Web lint ratchet (issue #1417)

`task lint:web` (or `bun run lint` in `web/packages/ui`) runs ESLint with `web/packages/ui/eslint.config.mjs`: the
React hooks rules `rules-of-hooks` and `exhaustive-deps`, as errors, on `src`. The findings that existed when it
landed are ESLint bulk suppressions in `web/packages/ui/eslint-suppressions.json` (per file and rule, counted): a new
finding fails, and so does a suppression whose finding is gone, until `bun run lint:prune` removes it, so the file
only shrinks. `no-floating-promises` needs type information and waits for a baseline made with the workspace's
dependencies installed. CI runs it as a required step in the `web-check` job (`.github/workflows/ci.yml`).

`.github/workflows/ci.yml` fans out into parallel jobs, and the job named `ci` is
the single aggregate status the develop ruleset requires (never rename it):

- `web-check`: web typecheck, the web lint ratchet (`#1417`), the web build and the hosted-build guards.
- `web-test (1..4)`: the vitest suites; `@smind/ui` is sharded 4 ways (`vitest --shard`), the two small packages run on shard 1. `web` aggregates both web jobs.
- `go` runs three test buckets apiece for `internal/runs`, `internal/wsapi` and
  `cmd/smind`. `rest` runs all other packages, including subpackages. Each shard
  uses `scripts/test-isolation-proof.py` with `-p=4`. `TestGoShardCoverage` checks
  that the workflow patterns select each top-level test exactly once.
  Only pushes to develop save per-shard Go caches. Scheduled weekly tests of
  develop also save a shared fallback under the default branch (master), which
  queue refs can restore.
- `misc`: `go vet`, gofmt, shellcheck, the Go lint ratchet (`#1416`), the script and desktop/docs node tests, version sync
  and the plugin examples.
- `ci` requires successful selection. It accepts success or a skip for `web`,
  `go` and `misc`, and fails on cancellation or failure.

Pushes run the full Go suite and skip web tests, web checks, misc and Windows.
The separate Windows terminal job runs only on PRs that select Go. Only PR
updates cancel earlier CI runs. Desktop checks skip same-repository
`release-please--*` PRs. The misc version check covers both Cargo.lock files.

`.github/workflows/mobile-check.yml` (check `typecheck, unit, integration`) is the other
required check. Both workflows also run on `merge_group`, so the GitHub merge queue can
validate a queued PR; under `merge_group` mobile-check diffs
`merge_group.base_sha...head_sha`, and runs everything if the diff cannot be computed.
`select` runs `go run ./scripts/ciselect`: it diffs the PR against its base (the queue's
`base_sha` under `merge_group`), maps changed files to Go packages plus every package that
imports them (transitively; test importers one hop), and decides whether `web` (`vitest
--changed`), `go` and `misc` run. Docs-only changes run nothing. Shared inputs (`go.mod`,
`go.sum`, `Taskfile.yml`, workflows, `internal/testutil/`, web package manifests and test
setup) expand the relevant suite. Unknown paths or a missing base select everything.
Release metadata, CHANGELOG.md and desktop version files select misc. Public docs
select their Go test readers and the repo guards. Plugin examples follow the
import graph from the package embedding the built-in packs. Any
Go change also runs the packages whose tests read the whole tree (`repoWideGuardPackages`
in `scripts/ciselect/select.go`, such as the `crash.Go` policy table and the tier drift
check); `TestSelect_EveryRepoScanningTestIsAGuard` fails when a test that walks the tree
from the module root lives in a package missing from that list (#1519). The
job summary lists what ran. `scripts/verify.sh` uses the same selection (`VERIFY_BASE`,
`VERIFY_FULL=1`).

Each Go shard also sets up explicit temporary isolation proof roots before
its `Test` step: a temporary `SMIND_HOME` (with `worktrees.root` pointing at a
separate temporary configured root containing a sentinel file) is exported through
`GITHUB_ENV`, while `HOME` stays the runner's. This makes the configured
original root explicit in the job log and keeps the protected-root comparison to
a quiet, dedicated runner where the default `~/.smind/worktrees`, the temporary
home's worktrees root, and the configured root are stable. A final
`if: always()` step removes only that setup-owned directory (guarded to be
non-empty and under `RUNNER_TEMP`); it never deletes external roots.

Local runs on a busy developer machine can still fail the full-root comparison
when other agents legitimately create or edit worktrees in the same roots during
the run. That is expected and meaningful: it is not a leak and must not be
suppressed or excluded. Rerun on a quiet machine or a dedicated CI runner.

## Import boundaries

`internal/hygiene/import_boundaries_test.go` scans non-test sources for forbidden
import edges between load-bearing packages and the transport layer
(`internal/wsapi`, `internal/server`). The table of edges and reasons lives in the
test file; `testdata/import-boundaries-baseline.txt` is a shrinking baseline of
pre-existing violations.

## Desktop Rust tests on Linux

The pure-logic desktop crates (`desktop/daemon-client` and `desktop/crash-report`)
have no GUI system dependencies and run with plain `cargo test` on any Linux host.

Building or testing the Tauri shell (`desktop/src-tauri`) on Linux links against
GTK 3 and WebKitGTK 4.1 via `pkg-config` (`gdk-sys` / `webkit2gtk-sys`). Install
the Tauri v2 Linux system libraries first (Debian/Ubuntu):

```bash
sudo apt-get update && sudo apt-get install -y \
  pkg-config \
  libgtk-3-dev \
  libwebkit2gtk-4.1-dev \
  libayatana-appindicator3-dev \
  librsvg2-dev \
  libssl-dev
```

Then run:

```bash
(cd desktop/src-tauri && cargo test)
(cd desktop/crash-report && cargo test)
(cd desktop/daemon-client && cargo test)
```
