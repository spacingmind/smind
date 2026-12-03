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
task test     # web tests + test:go + desktop/docs/install/script checks
```

## CI integration

`.github/workflows/ci.yml` runs `task test`, which runs `task test:go` as the Go
suite portion. `task test:go` runs `python3 scripts/test-isolation-proof.py --self-test`
and then `python3 scripts/test-isolation-proof.py`, so the Go suite is executed
once under isolation proof with snapshot comparison. Web tests and other task
test checks remain unchanged.

The Linux `ci` job also sets up explicit temporary isolation proof roots before
the `Test` step: a temporary `SMIND_HOME` (with `worktrees.root` pointing at a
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
