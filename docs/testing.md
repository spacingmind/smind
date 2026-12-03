# Testing

How tests are run and kept isolated in smind.

## Go test isolation

Go tests must not write into a user's real smind home or worktree roots. The
leak path was `workspace.Manager.CreateTask` resolving worktrees through
`config.Load()` / `config.Dir()` and falling back to the real `~/.smind` or a
configured `worktrees.root` when tests did not isolate `SMIND_HOME`.

Two guards prevent regressions:

- **Suite guard** (`internal/testutil.GuardHome`): used by `TestMain` in packages
  that create workspace/task/store fixtures. It captures the real default
  `~/.smind/worktrees` and configured `worktrees.root` before overriding env,
  isolates `SMIND_HOME`, `HOME`, and `USERPROFILE` to temporary directories,
  preserves Go caches, and fails teardown if the protected real roots changed.
  It never prints config or file contents.
- **Proof script** (`scripts/test-isolation-proof.py`): snapshots real roots,
  runs Go tests with isolated temp `SMIND_HOME`/`HOME` and an explicit temp
  `worktrees.root`, then compares snapshots after the run. It fails on drift
  even if the Go command fails. It never removes existing leaked folders.

## Commands

Run from the repository root:

```bash
# Synthetic mutation-detection self-test
python3 scripts/test-isolation-proof.py --self-test

# Full-suite isolation proof (captures real roots, runs go test with isolated env)
python3 scripts/test-isolation-proof.py

# Narrow proof for specific packages
python3 scripts/test-isolation-proof.py --packages ./internal/workspace ./internal/wsapi ./internal/runs
```

For manual Go test runs in this environment, use isolated env and bounded
resources:

```bash
TMPDIR=/Volumes/SN7100/Coding/.local/tmp \
GOMAXPROCS=4 \
SMIND_HOME=$(mktemp -d /Volumes/SN7100/Coding/.local/tmp/smind-home.XXXXXX) \
go test -p 2 -timeout 600s ./...
```

## CI integration

The proof script is suitable for CI as a post-test or wrapper step around the Go
suite on runners that have access to the real user home layout. Its exit code is
non-zero when protected roots change or when the wrapped Go command fails. CI
should keep the self-test (`--self-test`) as a cheap check that mutation
detection still works.
