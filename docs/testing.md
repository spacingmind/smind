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
  roots, and fails closed on snapshot/config read errors. Teardown fails on add,
  modify, or delete manifest drift. It never prints config or file contents.
- **Proof script** (`scripts/test-isolation-proof.py`): snapshots real roots,
  runs Go tests with isolated temp `SMIND_HOME`/`HOME` and an explicit temp
  `worktrees.root`, then compares snapshots after the run. It fails on drift
  even if the Go command fails, times out, or throws. It never removes existing
  leaked folders. Configured root parsing uses the Go helper
  `scripts/read-worktree-root.go` (reliable YAML parsing, no regex fallback).

Regression coverage for #1164 includes `internal/workspace.TestCreateTask_WorktreeStaysUnderIsolatedHome`,
which asserts task worktrees resolve under the isolated default root rather than
the real home.

The comparison covers persistent filesystem metadata (paths, modes, sizes, and
modification times), not content hashes or transient writes removed before the
comparison. Concurrent edits inside existing worktrees also cause drift: a real-root
proof needs a quiet interval. A failed comparison must not be reported as unchanged.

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

## Weekly full run

`.github/workflows/weekly-full.yml` runs every tier in full on `develop` at 03:00 Sunday
Asia/Ho_Chi_Minh (cron `0 20 * * 6` UTC, pinned by `scripts/weekly-full-schedule_test.sh`),
and on `workflow_dispatch`: all Go packages, all vitest projects, the script tests, vet,
the hosted-build guards and the full Playwright matrix (via `e2e.yml`). It opens or updates
one issue labelled `weekly-full` with the failing tests and the run link, and closes it when
a later run passes. A failure there that a PR did not show is a gap in the affected-only
selection. `workflow_dispatch` with `inject_failure=true` is the dry run that proves the
issue opens.

## CI integration

`.github/workflows/ci.yml` fans out into parallel jobs, and the job named `ci` is
the single aggregate status the develop ruleset requires (never rename it):

- `web-check`: web typecheck, the web build and the hosted-build guards.
- `web-test (1..4)`: the vitest suites; `@smind/ui` is sharded 4 ways (`vitest --shard`), the two small packages run on shard 1. `web` aggregates both web jobs.
- `go (runs|wsapi|cmd-smind|rest)`: the Go suite in four shards (the three slowest
  packages each get a shard, `rest` is everything else). Each shard runs
  `python3 scripts/test-isolation-proof.py --packages ...`, so every Go package still
  runs once under isolation proof with snapshot comparison. `GOCACHE` and `GOMODCACHE`
  are restored per shard (`actions/cache`, a new key per run plus a prefix restore).
- `misc`: `go vet`, gofmt, shellcheck, the script and desktop/docs node tests, version sync
  and the plugin examples.
- `ci`: fails unless `web`, `go` and `misc` all succeeded.

`.github/workflows/mobile-check.yml` (check `typecheck, unit, integration`) is the other
required check. Both workflows also run on `merge_group`, so the GitHub merge queue can
validate a queued PR; under `merge_group` mobile-check diffs
`merge_group.base_sha...head_sha`, and runs everything if the diff cannot be computed.
`select` runs `go run ./scripts/ciselect`: it diffs the PR against its base (the queue's
`base_sha` under `merge_group`), maps changed files to Go packages plus every package that
imports them (transitively; test importers one hop), and decides whether `web` (`vitest
--changed`), `go` and `misc` run. Docs-only changes run nothing. Shared inputs (`go.mod`,
`go.sum`, `Taskfile.yml`, workflows, `internal/testutil/`, web package manifests and test
setup, an unclassified path, no base, every push to a trunk branch) run the full set. The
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
