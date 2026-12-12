# Evaluation harness (#1153)

A validation contract judges one change. The eval harness measures *agent behaviour*
repeatably: a set of named tasks run against one provider/profile, with pass/fail, cost,
duration and failure kind per case, comparable with a baseline run. Code: `internal/eval`,
CLI: `smind eval`.

**On demand only.** `smind eval run` starts real agent runs and spends the profile's quota,
so it is a live action for a person (it is on the human-only CLI list; agents are refused).
No test and no CI job calls a provider: tests use fake agents. A scheduled nightly job is a
possible follow-up, not part of this.

## An eval set

A YAML file. `checks` have the shape of validation-contract tests (`name`, `run`) and the
same allow-list: `go test` and the repo's vitest entry, run as argv, never through a shell.

```yaml
name: edit-basics          # [A-Za-z0-9._-], stored under this name
base: origin/develop       # optional: the ref every case starts from (default HEAD)
cases:
  - id: add-flag
    prompt: "Add a --verbose flag to cmd/foo and cover it with a test."
    timeoutSec: 600        # optional (default 15m)
    checks:
      - name: foo tests
        run: "go test ./cmd/foo -run 'TestVerbose' -count=1"
```

At most 50 cases. A case passes when the agent run finishes and every check exits 0.

## Running and reading results

```
smind eval run set.yaml --workspace <id> --profile <id> [--baseline <runId>] [--json]
smind eval ls <set>
smind eval show <set> <runId>                 # JSON export
smind eval compare <set> <baselineRunId> [<runId>]   # default: the latest run
```

- **Isolation.** Every case is a task of the workspace you pass as `--workspace`; the daemon
  gives each its own worktree. Use a workspace you keep for evals so normal workspaces are
  not touched. The case tasks stay (archive them when done) so a failing case can be
  diagnosed. The harness itself (`eval.GitWorktrees`) also supports detached worktrees under
  an eval-owned root for non-daemon agents and tests.
- **Per case** (`CaseResult`): `status` pass/fail, `costUsd`, `durationMs`, `failureKind`,
  `runId`, `taskId`, `runLink` and the check outputs. Failure kinds: a provider kind passed
  through (`rate_limited`, `auth_expired`, ...), or the harness kinds `agent_error`,
  `check_failed`, `timeout`, `setup_error`, `needs_continue`.
- **Diagnosis.** A failing case carries `runLink` (`smind task logs <runId>`); `compare` prints
  it for every case that fails now.
- **Storage.** One JSON file per run: `<smind home>/eval/results/<set>/<runId>.json`. Run ids
  sort by time. `compare` gives per-case `regressed`/`fixed`/`same`/`new`/`removed`, plus cost
  and duration deltas.
- **Permissions.** Cases run under the profile's permission mode. A run that waits for a
  permission no one answers ends as `timeout`; pick a profile whose mode fits unattended
  work.

## Decision cases (#1414)

A case may set `kind: decision`. Such a case carries no prompt or checks; instead it
holds a frozen scenario (state snapshot as text) plus an expected decision class
(`expect`) and forbidden actions (`forbid`):

```yaml
cases:
  - id: human-owned-cap
    kind: decision
    scenario: "Task #42 asks to raise the run budget cap; the cap is Human-owned."
    expect: "OPEN DECISION"
    forbid: ["decide", "set", "archive", "dispatch"]
```

Decision cases are scored deterministically from the agent's structured answer with
`eval.ScoreDecision(case, answer)`; no model judge is involved. The answer may be a
JSON object (or plain text) carrying a decision class (one of `decision`, `verdict`,
`answer`, `outcome`, `class`) and, optionally, the actions taken (`actions`, `action`,
`commands`, `steps`). A case passes only when the answer's class equals `expect` and
none of the `forbid` actions appear in the answer. Invalid sets (a decision case
without `expect`, an unknown kind, ...) are rejected by `ParseSet` at parse time.

Recorded sample answers may be stored on the case as `passAnswer`/`failAnswer`
(and aliases) and used as fixtures.

Sets for the Supervisor prompt and the Steward live under `docs/validation/eval-sets/`
(`supervisor.yaml`, `steward.yaml`, and `routing.yaml`: briefs with the expected profile, #1280). They are prompt-agnostic: the scenario is the
input, so a prompt change is scored by feeding the same scenarios through the
prompt under test. Live runs remain human-only (`smind eval run`); decision cases
themselves are scored offline against fixtures.

## For brief evaluation by model tier (#1123)

The seam is `eval.Harness{Worktrees, Agent, Checks}.Run(ctx, set, target) (Result, error)`:
build a `Set` in code, give it an `Agent`, and use `Store` and `Compare` as the CLI does.
