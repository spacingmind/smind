# 1239 — UI test deflake (App + reconnect)

Status: active (issue #1239, Part of #1225)

## Problem

CI red rounds (PRs #1217, #1197, 2026-12-04..05) failed in `@smind/ui test` with
timeouts in `App.test.tsx` and reconnect tests. Re-running passed.

## Reproduction (this worktree, develop base)

Environment: macOS (darwin), bun, `web/packages/ui` vitest (jsdom).

Targeted files (the named flaky surface): `src/App.test.tsx`, `src/lib/reconnect.test.ts`.

- 10 sequential runs: 10/10 passed, 113 tests each, ~28-74s per run.
  Log: `/Users/lounguyen/.smind/scratch/1236/opencode/1239-seq.log`.
- 3 rounds x 2 parallel runs (contention): 6/6 passed, ~30-32s per run.
  Log: `/Users/lounguyen/.smind/scratch/1236/opencode/1239-par.log`.

No local reproduction of the timeout. The failures are CI-load sensitive (ubuntu runners).

## Root-cause hypothesis (evidence)

- `App.test.tsx` already uses `vi.useFakeTimers()` and a 30s per-test timeout (set for CI load).
  The 8s connect-timeout tests advance fake timers but did not flush React microtasks after the
  timer advance in every case, leaving a small timing window under load. Reconnect tests advance
  timers and flush, but the flush helper was a fixed 3-tick microtask drain.
- `lib/reconnect.test.ts` is already deterministic (fake timers + `advanceTimersByTimeAsync`).
- Several UI tests carry fixed-delay real sleeps (`setTimeout(..., N>0)`) which are load-sensitive;
  none are the reported reconnect/App timeout, but they are the same class of flake.

## Fix

1. `App.test.tsx`: make `flush()` drain microtasks in a loop (condition-style, bounded) and flush
   after each fake-timer advance in the 8s connect-timeout tests so state commits before assertions.
   No fixed sleeps, no timeout increase.
2. `src/test/no-fixed-sleeps.test.ts` + `fixed-sleep-baseline.txt`: a ratchet guard that fails on
   new fixed-delay waits (`setTimeout`/sleep with delay > 0) in UI tests, baseline covering existing ones.

## Not changed

- No product behaviour change.
- No `.github/workflows`, `Taskfile.yml`, `scripts/verify.sh`, or test tier naming (#1240).

## Verification

- `sh scripts/verify.sh` (recorded in PR body / handoff).
- After fix: 10 consecutive runs of `App.test.tsx` + `lib/reconnect.test.ts`, and 3 rounds x 2 parallel
  contention runs, zero failures. Counts recorded in PR.
