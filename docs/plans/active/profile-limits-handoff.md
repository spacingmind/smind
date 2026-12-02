# Per-profile limits and structured handoff (#1068)

Spec for issue #1068: ADR-0027's parked R5 (per-profile limits), R6 (structured
handoff) and the two named R8 checks (sizing class, brief with write-scope
overlap warning), pulled forward onto the seat contract ADR-0041 already
shipped. ADR-0027 sections 1, 3 (limits), 4 and 5 are the design; this plan
narrows them to what #1068 asks for and names the tests that pin each
behaviour. The seat contract itself (columns, run identity, admission, role
pack) is already built and is not touched.

## Goal

A Lead can cap a seat before it drifts, and a Peer's "done" cannot hide a
stop: per-profile turn/budget/concurrency limits enforced where the provider
allows it and honestly reported where it cannot be, plus a structured
handoff the daemon validates and a disposition that flags a contract run
that never reported one.

## R5. Per-profile limits

### Fields

Three nullable columns on `agent_profiles` (the ADR-0027 §1 contract fields
that ADR-0041 left parked), all human-authored, all NULL = unset:

| Column | Meaning | Enforcement |
|---|---|---|
| `max_turns` | per-run turn cap | provider flag where one exists |
| `budget_usd` | per-run USD cap | Claude flag; daemon stop elsewhere |
| `max_concurrent_runs` | cap on running runs in the caller's task subtree | the tree guard's critical section |

A profile with all three unset behaves exactly as today. The budget has no
default: unset means no cap, and no dollar number is invented. The columns are
additive (`addColumnIfMissing` in `internal/store/migrate.go`, plus the same
columns in `schema.sql`); the seeded role pack is not edited, and
`smind profile seed` is not run.

### Delivery and enforcement (ADR-0027 §2/§3)

The limits ride the same per-run contract the seat's role text already uses:
`runs.withRunContract` reads the profile and attaches the values to
`taskrunner.RunContract`, so `RunPrompt`'s signature is unchanged.

- **Claude (`claude-native`)**: `claudecode.WithMaxTurns(n)` and, for a
  budget, `claudecode.WithMaxBudgetUSD(b)` on every spawn of the run.
- **GLM (`glm`)**: no SDK option exists, so the daemon appends the per-run
  `--max-turns n` command flag to the spawned agent argv. If the configured
  command already carries a daemon-wide `--max-turns` (from
  `agents.glm.maxTurns`), the per-run value replaces it in place — a profile
  cap overrides the daemon-wide number for the one run, and a profile that
  sets none leaves the daemon-wide value alone. GLM has no budget flag: the
  daemon watches the run's usage events and stops the run at the **next
  usage event whose reported cost exceeds the budget** — stop reason
  `budget_exceeded`, status `done` (no new run status), disposition
  `needs-continue` (the reason is already in
  `runs.needsContinueStopReasons`). A usage event with no reported cost
  never stops anything: unreported usage is never estimated (ADR-0020).
- **Codex (`codex-native`)**: no turn limit and no budget flag are passed and
  none is faked. The caps are reported "not enforced" instead.

### "Not enforced" is a field, not a log line (ADR-0027 §3 honest limit)

- The run payload (`run.list`, `run.logs`, `run.status`) gains an additive
  `limits` object: `{maxTurns, budgetUsd, notEnforced[]}`. `notEnforced`
  carries `max_turns` for a codex-native run whose profile capped turns, and
  `budget_usd` for a finished non-Claude run whose budget could never fire
  because the run reported no cost. Claude budgets are CLI-enforced and are
  never marked not enforced.
- The profile payload (`profile.get`/`profile.list`) gains `maxTurns`,
  `budgetUsd`, `maxConcurrentRuns` and a computed `limitsNotEnforced[]`
  (codex-native: `max_turns` and `budget_usd`).

### Caller-subtree concurrency (ADR-0027 §1 "rooted at the caller's task")

`max_concurrent_runs` lives on the **caller's** profile (the Lead): a
run-scoped caller whose profile sets it may have at most N runs running in
the subtree of its own task (strict descendants — the caller's own run never
counts). The wsapi `run.start` handler resolves the caller's seat profile
and passes the cap into the start options; the check itself runs **inside
the same `reg.mu` critical section as the #289 tree guard** in
`runs.Start`/`runs.StartWhenBusy`, counting running runs whose ancestor
chain contains the caller's task, and rejects with the existing
`TreeBusyError` rooted at the caller's task. No second lock can disagree
with the tree guard. The cap rides a queued item's run config so delivery
re-checks it exactly as the tree guard is re-checked. Unset (NULL or 0) adds
no check.

## R6. Structured handoff

### `handoff_submit`

A reporting tool beside the other smind MCP tools, callable by every
contract run including Peers (a Peer submits its own run's handoff; a
run-scoped caller cannot submit for any other run). Codex gets no handoff
tool: codex-native runs get no daemon-built MCP entry, and no fenced-block
fallback is built. Fields:

```
outcome     delivered | reopen_request | dependency_request | blocked
summary     required, non-empty
candidate   {commit, base, changedPaths}   required for delivered
verification {verified[], untested[], failed[], unknown[]}
residualRisk  required (say "none" when there is none)
ownership    required (keeps or gives up the write scope)
evidence, consequence, decisionNeeded   required for the three signal
                                        outcomes (reopen_request,
                                        dependency_request, blocked)
```

The daemon validates the per-outcome fields, then checks the candidate
against the task worktree's git: `candidate.commit` must name a commit that
exists in the run's task worktree, and `changedPaths` must equal
`git diff --name-only <base>..<commit>` as a set. A submit that fails either
check is refused with a model-readable error and nothing is stored. A valid
submit is stored in the new `run_handoffs` table (one row per run; a second
submit for the same run replaces it).

### `handoff_review`

`{runId, decision: accepted|rejected, reason}` per run: the Lead's record,
visible on the run payload, with **no permission effect** — it must not
approve or deny a permission request, and per ADR-0017 #1 the tool names
(`handoff_submit`, `handoff_review`) match none of `approve`/`deny`/
`respond`. A run-scoped reviewer must target a strict descendant task of its
own; a human reviews anything.

### Disposition (derived, never a status)

- A **contract run** is a run whose profile has a seat contract:
  `orchestration_tools` not null, or any of the three limit fields set. A
  contract run that ends normally (`done`) with no handoff row has
  disposition `unreported`. A legacy profile (no contract) keeps today's
  dispositions exactly.
- A turn-limit stop stays `needs-continue` even when a handoff claims
  `delivered`: `DispositionFor`'s cap reasons win over any handoff claim.
- `run_handoffs` rows and the review record are additive on the run payload
  (`run.list`/`run.logs`: `handoff {outcome, summary, candidate,
  verification, residualRisk, ownership, review {outcome, reason, at}}`).

## R8. Sizing and brief (only the two named checks)

### `TestSize_ClassFromPoints`

`tasks.size` becomes a nullable integer column (0–10 points,
`docs/WORKSPACE_PROTOCOL.md`'s five axes), settable at task creation and
readable on the task payload; it **never gates a run**. The pure map
follows the protocol's table: 0–2 → `S`, 3–5 → `M`, 6–8 → `L`, 9–10 → `XL`;
anything outside 0–10 maps to "" (unknown, ignored). No tier chip, no
profile editor, no `profile_list` ranking.

### `TestBrief_OverlappingWriteScopeWarns`

`task_send` (MCP) accepts an optional `brief`
`{outcome, writeScope[], invariants, acceptance, checks, reopenWhen}`,
rendered into the prompt in a fixed template before the prompt text, with
`writeScope` passed on to `run.start`. The daemon records the run's write
scope; a start whose write scope overlaps a **live** run's scope in the
same task tree returns a warning (prefix semantics: one path equals or is a
directory prefix of the other's) in an additive `warnings[]` field on the
`run.start` result. Non-overlapping scopes produce no warning. A warning is
advisory — never a rejection.

## Out of scope

R7 UI (tier chip, profile editor contract fields, disposition chip, frames),
R9 (`smind profile seed roles` or any live-profile edit), tier-scoped learned
skills, subtree dollar-budget work (`TestSubtreeBudget_*`), the run token and
method-allowlist rebuild, the turn-undo/steer files, `docs/plans/active/README.md`.

## Test plan

Exact names, all in the contract:

- `internal/taskrunner`: `TestRun_MaxTurnsPassedToClaudeAndGLM`
- `internal/runs`: `TestRun_BudgetStopsRunAtUsageEvent`,
  `TestRun_UnreportedUsageShownAsNotEnforced`,
  `TestConcurrency_CallerSubtreeLimitAtomic` (`-race`, 32 goroutines,
  exactly N admitted),
  `TestDisposition_ContractRunWithoutHandoffIsUnreported`,
  `TestDisposition_TurnLimitOverridesDeliveredClaim`
- `internal/wsapi`: `TestHandoff_RequiredFieldsPerOutcome`,
  `TestHandoff_CommitMustExistInWorktree`,
  `TestHandoff_ChangedPathsCheckedAgainstGit`,
  `TestHandoffReview_RecordedAndVisible`,
  `TestBrief_OverlappingWriteScopeWarns`
- `internal/store`: `TestSize_ClassFromPoints`
- `cmd/smind`: `TestMCPCatalog_HandoffToolsAreNotApprovalTools`

All against the repo's fake agents/CLIs; no live provider, no credits.
