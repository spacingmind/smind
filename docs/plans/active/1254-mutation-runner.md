# 1254: mutation runner runs only declared tests, from the stored contract

Spec source: issue #1254 (Part of #1225, follow-up to #1248). Size M, security work.

## Decisions (no open architecture question)

- **Contract source.** `smind validation mutate --task <taskId> [<mutationId>…]` reads the task's stored
  contract through the daemon (`validation.contract.get`, same path as `contract show`). `--contract <file>`
  stays for local dry runs only: the file must resolve inside the worktree (symlinks resolved). There is no
  `contract.md` auto-discovery. The `lv-mutate` rule text denies `--contract` and `--workdir`.
- **No shell.** A test `run` is tokenised in Go (single quotes literal, nothing else) and executed as argv.
  Accepted: `go test …`, `bunx vitest run …`, `bun run test …`, `bun run --filter <pkg> test …`,
  `bun --cwd <rel> run test …`. Anything else, or a shell metacharacter outside single quotes
  (`; | & $ ` > < ( ) \ "` and newline), is `rejected` before any file is touched. Code-running flags
  (`go test -exec/-toolexec/-overlay/-modfile/-o/-*profile`, `vitest --config/--root`) are rejected.
- **Revert.** The runner keeps the target's original bytes and mode and writes them back. It never runs
  `git checkout -- .` or `git clean`. The target must be tracked and clean (`git status --porcelain -- <file>`).
- **Caches.** `GOCACHE`/`GOMODCACHE` come from `go env` and are passed explicitly; `HOME`/`SMIND_HOME`
  point at a per-mutation temp dir (under `TMPDIR`) that is deleted afterwards.
- A test that times out, or a runner that panics, is `error` (never a kill) and the file is restored.

## Acceptance criteria and tests

| AC | Test |
|---|---|
| literal find/replace killed | `TestMutate_LiteralFindReplace_KilledWhenTestFails` |
| surviving mutation = fail | `TestMutate_SurvivingMutation_ReportedFail` |
| always reverts (timeout, panic) | `TestMutate_AlwaysReverts_OnTimeoutAndPanic` |
| path outside worktree | `TestMutate_RejectsPathOutsideWorktree` |
| one file only | `TestMutate_RejectsMultiFileChange` |
| isolated HOME, shared Go cache | `TestMutate_IsolatedHome_SharedGoCache` |
| policy rule allows runner only | `TestPolicy_LvMutate_AllowsRunnerOnly_NotPerlSed` (in `cmd/smind`, uses the engine behind `smind policy test`) |
| no shell | `TestMutate_RejectsShellCommand` |
| dirty target untouched | `TestMutate_RejectsDirtyTarget_KeepsEdits` |
| contract from store | `TestMutate_ContractFromTaskStore` (in `cmd/smind`) |

Go names are `Test…`; the issue's names are the suffixes after `Test`.

## Progress

Tracked in issue #1254 comments and the PR.
