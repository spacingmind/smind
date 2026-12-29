# Orchestration

> Much of this page is optional and off by default: goals, workflows, validation,
> the builder gate, handoffs, memory, the tree channel, supervision and the seat
> rules. `smind tools` shows what is on; see [tools.md](tools.md).

How smind runs agents that launch other agents. The contract for people and
agents working on this repo is [WORKSPACE_PROTOCOL.md](WORKSPACE_PROTOCOL.md);
this page describes what the daemon does. Related:
[permissions-and-safety.md](permissions-and-safety.md),
[workspaces.md](workspaces.md), [architecture.md](architecture.md),
[glossary.md](glossary.md).

## Task trees

A task may have child tasks (`parent_task_id`). A root task plus all its
descendants is a **tree**. `internal/tasktree` computes the `task.tree` read
model: a flat depth-first node list (capped at `tasktree.MaxNodes`, 500) with
per-node run state, subtree usage rollups (archived descendants included) and
live status counts. A live child of an archived parent becomes a root.

The chat's work rail and the Agents tab navigate the same scoped child-task
read model. A child opens its own task/chat tab layout, retaining its parent,
workspace and run. Closing that tab only changes layout. The named **Spawned
by <parent title>** breadcrumb returns to the parent. **View in Agents** opens
the full view with the selected category focused.

Child tasks are daemon-managed tasks with their own workspace/run identity.
Provider-native subagents are observed work inside a provider session, not
separate smind tasks. Background work represents commands or passive watches,
which may have different wake-up behavior. The latter feeds and Todos are
currently unsupported in this rail; absence is not a zero or a running claim.
Presentation fixtures do not establish a provider event or lifecycle contract,
and these navigation controls grant no additional stop authority.

Run states on a node: `running`, `waiting_permission`, `waiting_question`,
`waiting_decision`, `done`, `error`, `stopped`, `idle`. These are spelled by the
typed constants `runs.Status*` / `tasktree.State*` (and `runs.ProgressState*`
for progress payloads); raw string literals are guarded by
`internal/hygiene.TestRunStateLiterals_none_outside_constants`. A node also carries the
latest typed failure and, when a run ended at a turn, token or budget cap, the
disposition `needs-continue` (`internal/runs`, `disposition.go`).

Progress and decision flags (additive, `internal/runs/progress.go` and
`internal/runs/progress_consumer.go`):
- `noProgress` (bool, task.tree `run.noProgress`): the running run has been in a
  busy-wait loop, measured from the first call of the current repeat streak, or
  from the last progress event (a file write or a child dispatch), whichever is
  later — never from the run start. "No meaningful progress" is intentionally
  simple: the last `noProgressRepeatCount` (3) distinct tool calls target the
  same read/command (same tool name and input) with no new tool target, no file
  write and no child dispatch. A single long-running command is one tool call
  and is not a loop.
- `waiting_decision` (run state) / `waitingDecision` (bool): a done turn ended
  with a blocked JSON handoff (`status: "blocked"`) or a trailing question, so it
  needs a human decision rather than being treated as finished work.
- `wakeNoDispatch` (bool): an orchestrator wake/run (origin `orchestrator` or a
  `[child event]` prompt) ended without starting or queueing a child run (no
  `task_new`/`task_send` tool call).

Since E6 (#1275) the flags are derived from the event journal, not from polling
the in-memory run: a run appends a compact `run.progress` summary (its tool
window hashed, plus the closing turn's last text and wake facts) at most once
per `orchestration.progressDigestSeconds` (default 30, live-reloadable) and once
when it ends. The progress consumer (`internal/runs/progress_consumer.go`) reads
those rows with its own durable cursor and rebuilds the same window; liveness is
the last *meaningful* progress (a new tool target, a write, a dispatch), so a
busy-wait loop that keeps emitting summaries is not live. Each seat has a
**stuck-after**: `stuckAfterMinutes` on its profile (agent_profiles) overrides
the seat kind's default (`internal/profiles/stuckafter.go`: supervisor 30m,
lead/peer/steward 20m, validator 30m); a plain task falls back to
`orchestration.noProgressMinutes` (default 20, 0 disables). The in-memory
heuristic remains the fallback for a run whose summaries have not arrived.

The web/desktop **Agents** tab projects this same `task.tree` data with
`run.list {taskIds}` (only the shown tree's runs, at most 500 ids) and profile names
(`web/packages/ui/src/lib/agent-monitoring.ts`) for live monitoring. It uses actual parent links and profile labels; it never
infers roles from depth. Reported owner phase/accepted-planned progress and
explicit worker step reports are not fabricated: when no report producer exists
the UI shows "not reported", and context fill is labelled as context/resource
use, never task completion. Open chat/stop actions reuse existing task/run
controls; the view adds no new approval or merge authority.

## Repeat guards (#1282)

Both are Human settings in the config file (read at daemon start), default off, and no
tool or RPC lets a seat change them.

- **Repeat-loop breaker.** `orchestration.loopRepeats` (default `0` = off) and
  `orchestration.loopWindow` (default `0` = `max(loopRepeats, 20)`). The daemon hashes every
  finished tool call as (tool, arguments, status, result) over the run's last `loopWindow`
  calls; when one hash reaches `loopRepeats` the run is stopped with stop reason
  `loop_detected` (status `done`, no error, not needs-continue: continuing unchanged would
  loop again). This is distinct from the time-based `no_progress` flag above.
- **Exchange cap.** `orchestration.maxParentChildExchanges` (default `0` = no cap) limits the
  `run.start` (task_send) messages an identified agent sends between one parent task and one direct child task,
  counted per pair in either direction. The send past the cap is refused with an
  `exchange cap reached` error telling the seat to report to the Human. A send that is refused or held (bad profile, route below the floor, start error) gives its exchange back. The count is in
  memory and resets when the daemon restarts.
- **Plugin profile caps.** A plugin profile file may set `maxTurns` (>= 1) and `budgetUsd`
  (> 0), the same ceilings as `profile create`; a value below them rejects the plugin at install.


## Task relations

Beyond parent → child trees, `internal/wsapi/task_relations.go` derives typed
task relations on read from existing SQLite tables (no separate relations table
or schema migration):

- `handoff` — from `run_handoffs` + `runs` + `tasks.parent_task_id` (both ends,
  carrying the review outcome or handoff outcome, run id, and chat id).
- `validates` — from `validations.validator_task_id` → `validations.task_id`
  (both ends, carrying `commitSha`, `validationId`, and verdict status).
- `continues` — tasks in the same workspace sharing a non-in-place worktree or
  branch, ordered by creation time (both ends).
- `same-issue` / `same-pr` — derived on read from task titles, branches,
  `tasks.pr_number`, and `task_pr_state.snapshot` PR links; recomputed on every
  read so stale links disappear when metadata changes.
- `remote` — from `fleet_remote_tasks` + `fleet_hosts`.

`task.get` includes `relations`, `issueNumbers`, `validations`, and `prSummary`;
`task.list` accepts additive `withRelations` and `issueNumber` filters (for the
issue-centred view); and `task.tree` includes `relations` edges for the Agents
tab.

## Seats and roles

| Role | Who | Does |
|---|---|---|
| Human | the person | goals, priority, cost, releases, architecture choices, merging |
| Steward | an agent or the Human's delegate, outside the seats | briefs Leads, reads their PRs; holds no more authority than the Human gave |
| Lead | root task | owns one work item: spec, route, implementation, review, accept/reject of each Peer result, the PR. Never merges |
| Peer | child task | owns one bounded outcome from a Lead brief; has no orchestration tools |
| Validator | child task | judges an exact commit against a stored contract, in a fresh context |
| Steward seat | read-only review seat | second judgement of a finished item (below) |
| Chief of Staff | goal seat (#1589) | weighs the goals and the shared quota; proposes priority and quota as Inbox decisions, never writes a goal |

Sizing (a 0–10 complexity score) decides the route: S/M items go to one Lead
alone, L items may use up to two Peers, XL items are split first. A Peer
returns a structured handoff: a leading json block with `status`
(`done`/`blocked`/`failed`), `branch`, `commits`, `tests_run`,
`not_verified`, `notes`. The Lead accepts or rejects the exact candidate.
Full rules: [WORKSPACE_PROTOCOL.md](WORKSPACE_PROTOCOL.md).

## Profiles as role contracts

A profile (`internal/profiles`) bundles provider, model, permission mode,
prompt and, for seats, who it may launch (ADR-0014, ADR-0027):

| Field | Meaning |
|---|---|
| `childPolicy` | `none`, `leaf` or `profiles` (validated in `internal/profiles/registry.go`) |
| `childProfileIds` | allowed child profiles; required with `profiles`, rejected otherwise |
| `orchestrationTools` | `false` forces `childPolicy: none`; a Peer has none |
| `brief` | `required` checks the brief an agent sends to this seat (see "Lead-to-Peer briefs"); empty (default) = free text. `profile.update` keeps the stored value when absent; `none` clears it |
| `onRateLimit` | seats are seeded with `wait`: a rate-limited prompt is re-queued for the reset time, unless the reset is more than 24 hours away (then the run stays failed and the follower and inbox are told) |
| `targetLeadCount` | optional Human-only Supervisor target for concurrent live product leads (#1422); unset disables the capacity nudge |
| `tools` | optional MCP tool allowlist (#1283), see [Per-profile tool allowlist](#per-profile-tool-allowlist-1283); unset shows every tool as before |

`smind profile seed roles` seeds the role pack (`internal/profiles/rolepack.go`):
`lead`, `peer-sonnet`, `validator`, `steward`, `steward-standards`,
`chief-of-staff`.
Seeding is idempotent by name. `smind profile seed roles --check` / `--apply`
reports and applies later changes to the pack text (`rolesync.go`; a backup
first, customised fields only with `--take`). A follow-up to a seat's chat
keeps its last profile.

The daemon enforces who may launch whom. This is a drift guard, not a
sandbox: the provider permission mode is the real boundary.

### Per-profile tool allowlist (#1283)

`tools` is a list of patterns that limits which MCP servers and tools a run of
the profile sees, so its context holds fewer similar tools. A pattern is a bare
name or glob (`github`, `git*`: every tool of each matching server) or
`server__tool` with a glob on each side (`github__list_*`, `*__search`); `*` and
`?` are the only wildcards. Unset or `[]` changes nothing. `profile.update`
keeps a stored list when `tools` is absent and clears it with `[]`.

- **Server level, every provider.** The daemon drops from a run's MCP rows each
  server (registered, plugin-contributed, the built-in `smind` entry and
  `smind-browser`) that no pattern can match. A server that is kept is delivered
  whole.
- **Tool level, built-in server only.** The built-in `smind` entry receives the
  list in `SMIND_MCP_TOOLS` and leaves the other tools out of `tools/list` and
  refuses their calls. A broken value fails closed (the server does not start).
  Other servers cannot be narrowed below the server (the daemon does not see
  their catalogue), so `github__list_*` keeps the whole `github` server, except
  lazy plugin servers (below), which the proxy narrows tool by tool.
- **It only narrows.** The list is a context filter, not a permission: it never
  adds a server, never changes the permission mode, policy or merge rules, and
  validator and daemon-owned seat runs keep their fixed catalogue.
- **Plugin servers match by their wire name.** A plugin server reaches a run as
  `<plugin>__<server>`, so `acme__drive` or `acme__drive__read_*` names it.

#### Lazy plugin servers

A plugin can mark a stdio server `"lazy": true` in its manifest
(`contributes.mcpServers[]`; http and sse servers cannot be lazy). A run then
does not get the server directly: every lazy server of the run sits behind one
built-in proxy, `smind-lazy` (`smind mcp lazy`), whose two tools are all the
agent sees until it needs one:

- `lazy_search` (`query`, optional `server`) starts a server and lists its tools
  the first time that server is searched, and returns the matching tools with
  their input schemas.
- `lazy_call` (`server`, `tool`, `arguments`) starts the server on its first
  call and returns the tool's own result.

A server starts at most once per run. The proxy's instructions name the
servers it fronts. The profile's `tools` patterns reach the proxy, so a hidden
tool is neither listed nor callable, which also narrows lazy servers below the
server level. Each call is checked against the permission floor and policy
under the tool's own name (`mcp__<plugin>__<server>__<tool>`): a deny refuses
it, and so does an ask from the floor or a policy rule, since the proxy cannot
ask a human; the `lazy_call` itself goes through the provider's permission
gate like any tool. The proxied servers' env and args are scrubbed from error
text as before. `smind-lazy` is a reserved name for every run.

### Fast tools (#1296, #1653, #1654)

A managed seat (a lead or a peer) gets a second built-in MCP server,
`smind-fast` (`smind mcp fast`), with three read-only tools, a check runner and
an all-or-nothing multi-file edit that batch what an agent would otherwise do
in many small calls:

| Tool | What it does |
|---|---|
| `fast_search` | Up to 20 queries in one call: `text` (literal), `regex` (RE2), `glob` (file names) and `git` (read-only subcommands: `log`, `show`, `diff`, `ls-files`, `grep`, `blame`, `status`, `rev-parse`, `shortlog`, `ls-tree`, `cat-file`). |
| `fast_outline` | Functions, methods, types and headings with line numbers for up to 20 files (Go via its parser; Python, JS/TS, Rust, Swift, Kotlin, Java, Markdown and shell by line patterns). |
| `fast_slice` | Up to 20 line ranges with line numbers (at most 400 lines a range). |
| `fast_check` | Up to 5 check commands (build, test, lint) run in order with `sh -c` in the worktree, each with its own timeout (default 120 s, at most 600 s); `stopOnFailure` skips the rest after the first one that does not pass. Not read-only. |
| `fast_edit` | Up to 20 exact replacements across existing files, applied as one change (all or none), with an optional `verify` command; when the verify does not pass every file is restored. Not read-only. |

- **Scope.** The server serves the agent's working directory (its worktree), or
  `SMIND_FAST_ROOT` when set. A path that leaves the root, through `..` or a
  symlink, is refused; `.git` and `node_modules` are not walked.
- **Policy.** Every path is checked as a `Read` before it is opened: the
  permission floor always (for example `.env` and other secret names, the
  install state), and the policy file's deny rules while `steward.policy.enabled`
  is on. Only a deny refuses; a refused file is left out of a search and counted
  in `skipped`. Workspace permission scopes are not consulted yet.
- **Caps.** 100 matches and 16 KB per query, 64 KB per call, 2 MB per file,
  lines cut at 300 bytes, 50,000 files per walk, 20 s per git query. A capped
  result says `truncated`.
- **Git.** git runs in stripped mode (`gitsafe.StrippedArgs`, no repo hooks,
  no pager, no external diff or textconv); options that write files, run a
  program or point at another repository are refused.
- **Switch.** The profile field `fastTools` (CLI `--fast-tools=true|false|default`)
  turns the server off for one profile with `false`; unset is on. Validators,
  daemon-owned seats, the Chief of Staff and draft seats keep their fixed
  catalogue, and an unmanaged profile gets none (it would switch the run to
  strict MCP). A profile `tools` allowlist that names no `smind-fast` tool drops
  the server, and the name `smind-fast` is reserved like `smind`.
- **Permissions.** The calls go through the provider's permission gate like any
  MCP tool; a policy allow rule per tool (`tool: mcp:smind-fast.fast_search`,
  and the same for `fast_outline`, `fast_slice`, `fast_check` and `fast_edit`) lets them run without asking.
- **Check runner (#1653).** Every `fast_check` command is decided by the
  permission policy as a `Bash` request in the worktree before it starts, and
  only an `allow` runs it: a deny or an ask refuses that command (status
  `refused`) and the others still run. With `steward.policy.enabled` off nothing
  allows a command, so every command is refused; add `allow` rules for your
  check commands (for example `go test` as in the policy guide) to use it. A
  command runs in its own process group with the agent's environment minus
  `SMIND_*`, no stdin and `GIT_TERMINAL_PROMPT=0`; past its timeout the whole
  group is killed (status `timeout`). Output (stdout and stderr together) keeps
  its last 12 KB and says `truncated`. Each result has `status` (`passed`,
  `failed`, `timeout`, `refused`, `skipped` or `error`), `exitCode` and
  `durationMs`. A run that calls it counts as one that may have changed files.
- **Multi-file edit (#1654).** Each `fast_edit` replacement names an existing
  file, an `oldText` that must appear exactly once (or every occurrence with
  `replaceAll`) and a `newText`. Every path is resolved inside the worktree
  (also through symlinks; `.git` is never edited) and decided by the permission
  policy as an `Edit` before anything is written: a deny refuses the call, and
  so does an ask from the permission floor or a policy rule (an ask only because
  nothing matched does not, since the `fast_edit` call itself went through the
  provider's permission gate). All replacements are applied in memory first, so
  one that does not match leaves every file as it was. The `verify` command
  goes through the same check as a `fast_check` command (a refused verify
  refuses the edit before any write); when it does not pass, the files are put
  back and the result says `restored`. 20 edits a call, 64 KB of text an edit,
  2 MB a file.
- **Eval measurement (#1655).** Measured with `smind eval run` on a 4-task Go
  lead eval set (`claude-native` / `claude-haiku-5-5`, `orchestrationTools:
  true`, `bypassPermissions`, commit `b42144f18`):
  - `fastTools: false` vs `fastTools: true` (default, no extra prompt): 4/4 vs
    4/4 pass, 29 vs 27 turns, 92.7 s vs 88.5 s wall time, 1,059,707 vs 851,761
    total tokens ($0.0418 vs $0.0368). `smind-fast` was attached and active in
    every `fastTools: true` run, but Claude Code deferred its MCP schemas behind
    `ToolSearch`, so unprompted runs made 0 `smind-fast` calls — confirming
    negligible/zero idle overhead.
  - `fastTools: true` with a 1-line profile instruction to prefer `smind-fast`:
    4/4 pass, 28 turns, 97.7 s wall time, 1,316,200 total tokens ($0.0501),
    with 17/25 tool calls using `smind-fast` (0 read-only shell searches). On
    the cross-package search task it cut turns from 9 to 6 (-33%) and wall time
    from 27.1 s to 20.8 s (-23%); on small single-package tasks the 1-turn
    `ToolSearch` schema-load tax outweighed the savings.
  - **Decision:** keep `fastTools` default **on** for managed seats (leads and
    peers). Adding selective lead-prompt guidance for multi-file/cross-package
    exploration is left as a follow-up.

### Code Mode (PTC) (#1695)

An opt-in built-in MCP server, `smind-code` (`smind mcp code`), gives agents
programmatic tool calling (PTC) across **Claude Agent SDK (`claude-native`),
Codex, OpenCode, and ACP** while keeping Anthropic's unverified CLI REPL forced
off (`CLAUDE_CODE_EXPERIMENTAL_CODE_MODE=0`).

- **Tool.** `code_run` takes `{ script, timeoutMs? }` and executes `script` in a
  fresh isolated pure-Go JavaScript runtime (`internal/codemode`, `goja`), with
  no persistent cross-call state, no `require`, `process`, `fs`, or network
  globals. It returns `{ output, result, calls, truncated, durationMs, error? }`.
- **Host bindings.** Scripts call worktree-scoped helpers backed by
  `internal/fasttools`: `search(queries)`, `read(path, opts?)`,
  `outline(paths)`, `list(path?)`, `edit(edits, verify?)`, `check(command)`, and
  `print(...)` / `console.log(...)`.
- **Switch.** Off by default (`codeMode` nil or `false`). Enable per profile via
  `codeMode: true` (`profile.create` / `profile.update`), CLI
  `smind profile add|edit ... --code-mode=true|false|default`, or the "Code Mode
  (PTC)" toggle in Settings → Profiles. Works on both managed seats and unmanaged
  profiles (without forcing strict MCP on unmanaged profiles). Fixed-catalogue
  seats (validators, daemon-owned seats, Chief of Staff, draft seats) keep their
  fixed catalogue.
- **Reserved name & allowlist.** `smind-code` (and `smind-code__*`) is reserved
  for every run so user/plugin servers cannot spoof it. A profile `tools`
  allowlist that does not match `smind-code` / `smind-code__code_run` drops the
  server.
- **Safety rails & caps.** Every inner path is confined to the worktree root
  (symlinks resolved; `.git` refused for edits) and checked by the permission
  floor and `permpolicy` under its real tool name (`Read` for reads/lists,
  `Edit` for edits, `Bash` allow-only for `check`), returning generic
  `refused by the permission policy` errors without leaking rule IDs. Printed
  output, return values, and errors are scrubbed with `internal/learning/redact`
  (and guardrails when configured). Resource caps: 15 s default timeout (clamped
  to `100..60000` ms, enforced via `vm.Interrupt` and subprocess cancellation),
  100 host tool calls per script, and 64 KiB combined output + serialized return
  value.

`smind debug run-stats` also reports tool-selection errors: calls that ended failed (a
denied call is logged as a failed call) and calls that re-ran a named tool right
after a failure of that tool (`toolSelectionErrors` in the JSON report).

## Lead-to-Peer briefs (#1281)

The upward handoff is typed; the downward brief has a template
(`internal/profiles/brief.go`, `BriefTemplate`): `Goal`, `Constraints`,
`Files`, `Commands`, `Out of scope`, `Stop condition`. A section is a
`Name: text` line (bullets and bold allowed) or a `## Name` heading with text
below it.

For a seat whose profile sets `brief: required`, `run.start` / `task_send`
checks the prompt when an agent (a Lead, or the orchestrator source) sends it
and the chat has no earlier run. A missing `goal`, `constraints`, `files`,
`commands` or `out of scope` refuses the send and names every missing section.
A missing `stop condition` does not refuse: the result carries a warning in
`warnings`. Human messages and follow-ups to a chat that already ran are
never checked. A paired host's prompt (`fleet.task.create` / `fleet.task.send`)
is checked the same way, and its `warnings` ride the wire result back to the caller.

A Peer that cannot go on answers `blocked` and may add `openQuestions`
(`open_questions` is accepted too): at most 10, each under 500 bytes, only on
the `blocked` outcome. They are stored with the handoff (`run_handoffs.open_questions`,
shown by `handoff.show`) and the Lead's follow notice carries them in an
`<open-questions untrusted="true">` element after the `<child-response>`.

## Seat-to-seat messages are data (#1284)

A send from a seat that is not the receiver's own ancestor (a Peer's
follow-up to its Lead or to a sibling, a Supervisor's grant send, a profile
send that rides as `source=human` with the sender's ids) reaches the receiver
after its `[message from task #T, chat #C]` line inside
`<agent-message task="T" untrusted="true">`, escaped, with one line telling the
agent to treat it as data, the same way a `<child-response>` is fenced. A
Lead's brief to its own child (or any ancestor's send) is the child's work and
stays as today: the provenance line, then the text.

## Learning across seats

The self-learning collector ([ADR-0026](decisions/0026-self-learning-skills.md),
`internal/learning/service`) reflects on a workspace's chats in `propose`
mode. Its seat rules (#1308):

- `learning.skipSeats` (default `[supervisor, steward]`) skips those chats.
  A chat's seat is the profile of its latest user run, matched by role
  (`lead`, `peer`, `validator`, `supervisor`, `steward`) or exact profile
  name: orchestration and oversight chatter is not work evidence. An explicit
  `smind learn reflect` on such a chat is refused, and a queued job records
  the skip reason `seat`.
- Among the other seats, the tail flush ranks lead, peer and validator chats
  first, then the chat with more evidence of failed runs, corrections
  (interrupted runs) or rework (user runs after the first).
- The daily budget is a rolling 24-hour window compared in real time (UTC)
  whatever the local timezone stored on the runs, and the token budget counts
  input, output and cache-write tokens at full weight but cache reads at 10%
  (a cache read costs about a tenth of fresh input). `smind learn status`
  prints the remaining budget of each workspace and its last skip reason.

## Follows

(#1246, E3 of the event-driven core; Discussion #1229.) A parent never polls.
A **follow** says who must hear about a target task's finished runs; a follow
**consumer** on the event journal (`internal/runs/follow.go`, table `follows`)
turns the finish of a followed run into one coalesced `[child event]` message on
the follower's chat (`parentnotify.go`, `childevent_text.go`).

| Follow | Created | Lives |
|---|---|---|
| **Standing parent follow** (`origin=parent`) | with every child task (the migration backfills existing children) | as long as the child; covers every run of it, whoever sent the prompt (a human, the CLI, the parent) |
| **Per-send follow** (`origin=send`, or `grant` for a #1203 send grant) | in the transaction that inserts the run row of a non-parent agent send | until that dispatch is noticed; a newer send by the same follower on the same target supersedes it |
| **Validation follow** (`origin=validation`) | in the transaction that inserts the validator's run row, for the task that called `validation_request` (when it is not the lead; the lead already has the standing parent follow, so no second follow and no second notice) | until the validator's finish is noticed; the one coalesced notice names the validation id, verdict, commit and merge-ready label. An archived requester gets no follow and is never woken |
| **Explicit follow** (`origin=explicit`) | `task_follow` / `smind task follow <followerTaskId> <targetTaskId>` (no send needed) | until `task_unfollow` / its `follow_until`, or archiving either side |

An explicit follow is how a task watches another without sending to it (`task_follow`
MCP tool, `smind task follow`). Its `kinds` pick what it hears about: `run` (any
finished run, the default), `failure` (a failed run) or `handoff` (a run that
submitted a handoff), comma-separated; `follow_until` (RFC3339) ends it. Creating
it twice refreshes the one follow instead of adding a second. It is suppressed,
and nothing is created, when either side is archived (an archived follower is
never woken); a live one is cancelled when either side is archived. `task_unfollow`
(`smind task unfollow`) cancels one by id, or every follow between a follower and
a target. An agent may follow or unfollow only as its own task; the daemon fills
the follower from the run identity.

A send whose run never starts (rejected, or a queued item withdrawn before it
delivers) creates and keeps no follow. `task_send {notifyOnFinish:false}` keeps
that run out of every notice. `orchestration.follow.onSend: false` turns the
per-send follow off; the standing parent follow is always on.

State machine (`follows.state`): `active` (waiting for the target's run) ->
`pending` (the run finished but the target still has queued work or busy
children: silent, for at most `orchestration.follow.pendingLimitMinutes`,
default 30) -> `settled` (a per-send follow whose dispatch was noticed; a
standing follow returns to `active`). `superseded`: a newer dispatch replaced
it, and the older run's notice is recorded `stale` and never enqueued.
`cancelled`: archiving the follower or the target, or an unfollow, ends it.

The wake policy is a per-kind registry entry (`internal/events/kinds.go`), not a
per-call choice. The consumer reads `run.settled` (appended once a finished run
is fully recorded), queue changes and restart-interrupted runs; it has its own
durable cursor and runs outside the dispatcher's transaction (the effect is
idempotent): each notice has a unique id (`follow_notices.notice_id`, one per
follower task and run), so a replay or restart enqueues nothing twice. On
startup and after a journal gap a sweep re-checks every follow with a finished,
unnoticed run.

- The message carries the child's title, status, failure facts and its final
  text, cut to 1024 characters; a well-formed leading json block (a Peer
  handoff) is kept whole up to 4096 bytes. The truncation marker points to
  `task_logs {runId}`. The run id in the line is the dispatch id.
- Follows follow provider handovers: the newest unarchived chat with runnable
  settings on the follower task receives the wake, using its own provider,
  model, permissions and profile. Empty chats and providers whose latest run
  reports an unresolved quota or authentication failure are skipped. The
  destination is checked again when a queued event is delivered.
- A wake that fails before doing work keeps its durable queue item pending.
  Events also stay queued while no follower chat can run. A full queue releases
  the notice and the consumer retries. Successfully delivered events are not
  replayed. The wake never interrupts a running turn: delivery is at the turn
  boundary.
- Notifications are debounced so children finishing together coalesce
  (`orchestration.notifyDebounceSeconds`, default 20; `notifyParent`, default
  true).
- A **root task** has no follower: its failed run already reaches the inbox
  (`run_failed`), and an unreviewed `blocked`, `dependency_request` or
  `reopen_request` handoff reaches it as a `handoff_blocked` item unless a live
  follow targets the task.
- Each delivered wake-up ends with one daemon-generated resource line
  (`internal/runs/wakemeter.go`, #1122): the receiving chat's last reported
  context used/size (labelled last reported, never a live measure), its
  latest turn's input/cached/output tokens with the cache-read share of
  prompt tokens, the turn and cumulative chat cost, the chat's elapsed time,
  and the tree budget remaining from the existing rollup
  (`store.TreeKnownCost`). Values are per scope: turn tokens, chat cost and
  elapsed, tree budget. Missing values read `unknown` (or `not configured`
  for an absent budget) and are never estimated; a tree whose runs reported
  no cost shows a lower bound (`spent ≥`, `left ≤`) instead of an exact
  remaining amount. The line is appended at delivery, outside the untrusted
  `<child-response>` element: a batch gets exactly one line, a retried wake
  gets a fresh sample (the previous one is stripped), and computing it makes
  no provider call and starts no run.
- **Per-seat quota headroom and `task_new` `profile: auto` (#1430):**
  - **Headroom block (`internal/runs/headroom.go`):** A daemon-computed
    `[quota headroom]` block built from cached usage and cooldown state only
    (`quota.ProviderUsage.Peek`, `quota.Poller.Peek`, `quota.Passive`, stored
    provider cooldowns, and in-memory live run counts — zero usage-endpoint
    calls). One short line per child profile (capped at 12 lines and 160 chars
    per line, with `… +N more` when truncated): seat name, provider/account,
    tightest applicable window used % and reset time, active cooldown, and live
    count/limit. Cached reports older than `orchestration.headroom.staleMinutes`
    (default 15 minutes, live-reloadable) read `stale, `; missing values read
    `unknown` (never `0%`); models with no plan quota (e.g. `opencode-go/*`,
    `:free`, or `no_quota` accounts) read `rate-limit only`.
  - **Surfaces and scope:** By default (`orchestration.headroom.scope:
    "supervisor"`, live-reloadable; `"all"` opts every coordinator seat in),
    only Supervisor seats receive the block: appended once to Supervisor
    wake-ups (check-ins and `[child event]` deliveries, stripped on retry like
    the wake meter) and returned as `headroom` in `task_new` (`task.create`)
    and `task_send` (`run.start`) results.
  - **Auto pick (`task_new` `profile: "auto"`):** `task_new` / `task.create`
    accepts `profile: "auto"` with `seatClass` (`lead`, `peer`, or `validator`).
    It filters the caller's allowed child profiles to that class, skips any
    disallowed by workspace policy, in active cooldown, with an exhausted
    window, or at their per-profile live limit (`maxConcurrentRuns`), and picks
    the eligible profile with the most remaining headroom first within the
    configured preference order (`orchestration.headroom.preferenceOrder`,
    defaulting to the seat's `childProfileIds` order). Rate-limit-only models
    are ranked by preference order alone. If none is eligible, `task.create`
    refuses before creating a task and names every candidate's skip reason. On
    success, the chosen profile and reason are written to `task_audit`
    (`kind: "profile_auto_pick"`) and returned on the result (`profileId`,
    `profileName`, `autoPickReason`). Shared dispatch preparation lives in
    `internal/wsapi/dispatch.go` so seat preflight (#1423) slots into the same
    `task.create` / `run.start` hook.
- **Seat preflight (`task_new`, `task_send`, `smind profile check <id>`, #1423):**
  One shared preflight engine (`internal/wsapi/preflight.go`) runs before
  `task.create` (when a profile is passed or auto-picked) and `run.start`
  (CLI, MCP, and RPC), and on demand via `profile.check` / `smind profile check <id>`:
  - **Provider login (`login`):** Refuses before any process starts when the
    provider has unset required secrets, a recent `auth_expired` gate mark, or
    expired smind account credentials, naming the provider and login command.
    Never reads or copies external CLI token/credential files; when no reliable
    signal is available, reports `unknown` and does not refuse.
  - **Model and thinking level (`model`, `thinking`):** Refuses an unsupported
    model or thinking level with the valid options listed (or `none` for
    providers that take no reasoning level).
  - **Chat provider (`chat_provider`):** On `run.start`, refuses if the target
    chat is already bound to a different provider (unless `switchProvider` is
    set), hinting `smind task chat new`.
  - **Child profile (`child_profile`):** For managed seat callers, refuses
    profiles outside the caller's allowed child profiles (`childPolicy` /
    `child_profile_ids`) on both `task.create` and `run.start`.
  - **Policy seat (`policy_seat`):** For `lead` and `validator` seats when a
    permission policy is active or present, warns (never refuses) if the seat
    (by exact name or role) is absent from every policy rule's `seats:` list.
  - **Plan window (`plan_window`):** Warns (never refuses) when the provider's
    plan window is known exhausted, including the reset time when known.
  Warnings are returned on `task.create` and `run.start` results (RPC and MCP)
  and printed to stderr by `smind task new` and `smind task send`.
- A tree with unfinished work and no meaningful progress for its seat's
  stuck-after (or `orchestration.stallAlertMinutes`, default 15, 0 = off, when
  the seat has none) raises a stall alert once per episode (`internal/stall`).
  Since E6 (#1275) `internal/stall` is only the absence timer: its activity
  source is the progress consumer's liveness, never a run's start or finish
  time, so a "running" busy loop can stall. One `task.stalled` journal row per
  episode is appended; the follow consumer turns it into one child-event notice
  for the follower (the same durable notice queue as E3) and the bus publishes
  `task.stalled`. Progress itself never wakes anyone: it goes to the digest.
  A finished tree never alerts (A-07, #1077): every task in the seat's subtree,
  the seat included, has run, its latest run ended `done` with a normal stop
  reason (empty, `end_turn`, or `completed`) and nothing is queued.
- A Human or Steward outside the seats can block with `smind task wait`;
  the MCP equivalent is `task_wait`.
- **Settled means a handoff (#1207):** chat queue items remain marked
  delivered on run start (the at-most-once guarantee from #1218/E0). A lead,
  peer, or validator run is settled only when it ends with a fenced json
  handoff (`done`, `blocked`, or `failed`), a structured `handoff_submit` row,
  or a validation verdict; a seat run that ends without one is reported to its
  follower as an escalation (`stopped without handoff`, with the stop reason),
  not as done.

## Drain on upgrade and opt-in auto-resume (#1207)

- **Drain on upgrade:** `smind serve --drain [--timeout 5m]` calls
  `POST /api/drain` on the running daemon. The daemon stops admitting new runs
  (`run.start` queues instead of starting, and queue delivery pauses so the
  queue survives the restart), waits for in-flight runs up to the deadline,
  and then exits cleanly. Any open validations left by a restart are
  reconciled on startup to `blocked` / `interrupted` (#1204).
- **Opt-in auto-resume after restart:** `orchestration.autoResumeAfterRestart`
  (default `false`, live-reloadable via `config.reload`). The daemon records
  the interrupted-run set at shutdown or crash reconcile via the event journal
  cursor (`auto_resume`). When enabled, a `needs-continue` run interrupted by
  a daemon stop, restart, or crash is resumed **once** automatically in the
  same chat with the same profile settings, asking the agent to check
  `git status` and continue its step — **only** when `side_effects == "none"`
  (`internal/runs/hold.go`). Runs that already had side effects are held for
  the follower and inbox with a one-line summary; Human-stopped runs and
  validator runs are never auto-resumed; a second interruption of an
  auto-resumed run goes to the follower and inbox instead of resuming again.

### Supervisor restart continuation (#1422)

At daemon startup, an eligible root Supervisor task receives one short
`[restart resume]` continue notice through the existing `child_event` queue.
Its most recent run across active chats must be `stopped` with
`needs-continue`, or `interrupted` with `sideEffects: none`. Runs with
`sideEffects: some` remain held for Human review. The task must have a profile
with orchestration tools enabled or the Supervisor seat kind; a plain
Human-started task never qualifies. Archived tasks, system runs, workspaces
with a line stop, and chats with queued work are skipped.

This recovery runs only when the automation engine is enabled and not paused
(`automations.enabled: true`, `automations.paused: false`), or that workspace
is in Steward Mode. The separate `steward.enabled` review switch alone does
not enable recovery. It does not require `targetLeadCount` or
the general `orchestration.autoResumeAfterRestart` opt-in. The notice preserves
the chat's profile/provider settings and uses normal queue delivery guards.
There is at most one startup nudge per task per daemon start; further idle
capacity checks use the separate capacity-nudge rules below.

### Unattended held-ask escalation (#1422)

With `permissions.onAskTimeout: hold` (the default), a permission held after
its normal ask timeout, or a question whose timeout arrives with no Human
connected, stays pending for a Human response. Once
`permissions.heldAskMinutes` has elapsed from the initial ask (default `10`,
positive integer), the daemon emits one escalation while no Human is connected.
The check runs every minute and requires the ask to have reached its held
state. A question that times out with a Human connected retains its existing
timeout decline. With explicit `permissions.onAskTimeout: deny`, permissions
and questions resolve at timeout instead of becoming held asks, including
when no Human is connected.

Human presence means an open local or relay UI/API connection, excluding
identified agent-run and paired-host connections. An agent's own connection
does not suppress escalation. The escalation sends a push (when push is
enabled and a device is registered) and refreshes the inbox, where the original
pending request remains actionable. Its push key differs from the initial
ask notification, and repeated checks do not send another escalation for the
same ask. A late Human answer still resolves the original request.

`permissions.heldAskPolicy` supports only `escalate` (the default). Both held-ask
settings are Human-authored and live-reloadable via `config.reload`. Escalation
never auto-allows, auto-denies, or invents a question answer. Other held-ask
policy values and automatic resolution after waiting are future work requiring
a Human decision. Provider cancellation, stopping the run, and daemon restart
retain their existing request cleanup behavior.

## Tree channel (E9, #1278)

A task tree has one shared channel, scoped to the root task (one journal topic per root: `tree.post` and `tree.mention` kinds in the event journal). Membership follows tree membership: an agent may post/read only for a tree it belongs to.

- `tree_post { body, rootTaskId?, mentionTaskId? }` appends a `tree.post` (and, when `mentionTaskId` is set, a `tree.mention`) for the root. `mentionTaskId` must be a task in the same tree; a mention outside the tree is rejected. A mention wakes only the mentioned task (the follow consumer enqueues a notice for that task's chat). Posts reach members as a digest (`WakeDigest`); the narrator consumes them.
- `tree_read { rootTaskId?, cursor?, maxBytes? }` returns a resumable page (<= 10 KB) of posts after `cursor`. If the cursor is below the retention floor the read returns `resync=true` and `nextCursor` at the floor so the caller restarts without skipping trimmed posts.
- Rate cap: per tree per minute (`RateLimitPerMinute`).

The narrator consumer (`internal/treechannel`, `tree-narrator`) keeps an in-memory overview per root: N of M done, running/blocked/failed counts, and workstreams (distinct authors with their latest post). It is exposed as `tree.overview` and shown in the web Agents tab as a board view.

## Archive and merge guards

- `task.archive` refuses while a task has a running run (refusal names the run id) and refuses while its worktree has uncommitted tracked changes or commits not on its pushed branch. The refusal is fail-closed. A Human-only `--force` override is audited; agents cannot force-archive.
- A PR body containing an `OPEN DECISION` marker cannot be enqueued to the merge queue (CLI or inbox action); the refusal names the marker. Removing the marker or adding an explicit `RESOLVED:` / `DECISION RESOLVED` note unblocks it.
- When validation passes at a PR head whose CI is green, the inbox surfaces a high-attention `merge_ready` item whose action carries `expectedHeadOid` = that head. Acting on it (`inbox.act`, Human-only) re-reads the PR, refuses a moved head or an `OPEN DECISION` marker, and enqueues through `gh pr merge --match-head-commit` with no merge strategy: on a merge-queue branch that only adds the PR to the queue, elsewhere it refuses. Release PRs and PRs whose base is not the workspace's integration branch (its default base) get no row.
- Auto-enqueue (#1420): the daemon's enqueuer passes every minute, and soon after a verdict, over tasks whose newest validation passed and whose PR (found through the task's PR link, so a `-v2` branch matches) is open. A PR whose validation passed on its exact head, with green checks, an integration-branch base, not a draft or release PR and no unresolved `OPEN DECISION`, is enqueued once with `expectedHeadOid` = that head. Each enqueue, refused enqueue and skip leaves one `merge_enqueue_audit` row with the reason (`task.enqueueAudit`). Auto-enqueue is on by default for every workspace; the Human turns it off per workspace with `workspace.autoEnqueue.set` (Human-only) or `smind workspace auto-enqueue <id> off`, or with the Auto-enqueue switch in the web app's Worktree settings or the mobile app's Inbox > Auto-enqueue screen (#1647), and then the Inbox row stays for one-click enqueue. Nothing merges outside the forge's merge queue.

## Line stop (#1432)

A workspace **line stop** is one persisted switch that stops new runs in that
workspace. The stop is stored in `workspace_line_stops` (one row per workspace)
and survives a daemon restart.

- **Pull:** the Human (CLI, web, desktop, mobile) or any agent through the
  `line_stop_pull` MCP tool / `line.stop.pull` RPC, with a required reason.
  One pull per actor per hour is rate-limited (`workspace_line_stop_pulls`).
  Pulling publishes one `line.stop.pulled` bus event (mapped to one push
  notification) and refreshes the inbox; the inbox derives one high-attention
  `line_stop` item per active stop.
- **Release:** Human-only (`line.stop.release`, in `HumanOnlyRPCs`; agents are
  refused). Releasing clears the row and re-notifies the queue so queued work
  starts again in its original order.
- **Effect while stopped:** `Registry.prepareStart` refuses every new run start
  for the workspace with a `LineStoppedError` (covers task_send/run.start,
  queue delivery, auto-resume, automations, follow wakes, and validation
  requests). Queue delivery leaves items queued (not cancelled) so release
  resumes them in order. Running runs continue by default; `haltRuns` / CLI
  `--halt-runs` stops them through the existing run stop path.
- **Visibility:** `smind line status --workspace <id>` and `task.tree` show the
  stop (who pulled it, when, why). Refused starts name the stop.

## Line report

`smind line report [--since 7d] [--workspace <id>] [--json]` (backed by the
read-only `line.report` RPC and `internal/linereport`) measures the development
line purely from stored SQLite rows — it makes zero provider or forge calls
beyond the already-cached PR state (`task_pr_state` and `pr_watch_events`).

- **Stations:** `spec` (`validation_contracts`), `build` (`runs` and
  `run_handoffs`), `gate` (`handoff_gates`), `validator` (`validations`), `ci`
  (cached PR checks / watch events / validation `ci_state`), and `merge_queue`
  (cached PR merge/close/conflict events). Each reports throughput, first-pass
  rate, rework loops per item, median and p90 wait/work latency, Human touches
  per item, unknown counts, and top failure kinds.
- **Seats:** per-profile and validator-seat rollups with the same metrics.
- **Human touches:** counts permission answers (`permission_policy_audit`
  `ask_human_allow`/`ask_human_deny`), manual sends to a lead (`runs` with
  `origin = 'human'`), manual enqueues (`events`), and hand commits on a task
  branch (consecutive runs where `base_sha != prior head_sha`).
- **Unknowns:** missing, pending, unreviewed, or `INCONCLUSIVE` outcomes count
  as `unknown` (`null` in JSON) and never as a pass or zero.
- **Automation & kaizen:** `--json` emits a versioned schema (`schemaVersion: 1`,
  `kaizenLabel: "kaizen"`) for weekly tracking-issue automations; line
  improvements discovered from the report are filed with the `kaizen` label.

## Budgets and guards

| Guard | Default | Where |
|---|---|---|
| `orchestration.maxDepth` | 0 = no limit (root is depth 0) | `internal/workspace` task creation; `internal/config` |
| `orchestration.maxConcurrentRunsPerTree` | 0 = no limit | `internal/runs/tree_guard.go`; the refusal tells the agent to `task_wait` or `task_stop` |
| tree budget (USD, opt-in on the root) | none | `internal/runs/budget.go`; only reported cost counts, runs that reported none are listed as unknown |

Both `orchestration` limits are off by default; a value > 0 enforces it (negative
values do not load). The cycle and hop bounds on parent-task walks always apply.

A refused launch returns a model-readable error. Remote-origin tasks have a
hop limit of 1 and no host tools (see [WORKSPACE_PROTOCOL.md](WORKSPACE_PROTOCOL.md)).

## Supervisor handoff send grants

A Human can grant a supervisor task/profile revocable authority to send a
follow-up to one named existing lead chat in the same workspace (Issue #1203,
Discussion #1202). The grant authorizes only `run.start` on that chat under the
chat's existing settings. Admission allows the send for an active matching grant;
queue delivery rechecks the grant and cancels a revoked queued item before it
starts. A repeated grant-authorized send does not duplicate an already-queued
item for the same grant. A send with no active grant is refused with the
reason and the recovery owner (#1201): the message ends with the exact
`smind permission chat-send create <supervisorTaskId> <supervisorProfileId>
<targetTaskId> <targetChatId>` that only the Human can run, so the supervisor
can report it instead of retrying.

## Run health

A supervisor seat has to notice runs that are stuck, too slow or throttled.
`smind run health [--stale <minutes>] [--overdue <duration>] [--json]`, the RPC
`run.health` and the MCP tool `run_health` list every run whose stored status
is `running`. All three return the same rows (`internal/runhealth`). The view
is read-only: it reads `runs` and `run_events`, writes nothing and calls no
provider. Acting on a verdict (stop, resume, reassign) stays with the
supervisor.

Scope: the CLI and the RPC from a Human connection show every run. An
identified agent connection (the MCP tool) sees only the runs of its own task
and its descendants; a seat with no task identity is refused.

Row (stable JSON, `{"runs": [...]}`; `runs` is `[]` when nothing runs):

| Field | Meaning |
|---|---|
| `runId`, `taskId`, `task` | the run, its task and the task title |
| `profileId`, `profileName` | the run's profile (omitted when it has none or was deleted) |
| `kind` | `validator` for a validator run, else the task's size class `S`/`M`/`L`/`XL`, `""` when unscored |
| `ageSeconds` | wall age since the run started |
| `idleMinutes` | whole minutes since the run's newest event (its start when it has none) |
| `rateLimitRetries` | count of provider rate-limit retry events (`failure.ParseRetryMeta`) |
| `overdueAfterSeconds` | the OVERDUE threshold that applied to this run |
| `verdicts` | `RATE-LIMIT`, `STALE`, `OVERDUE`, in that order; `[]` when healthy |

Verdicts:

- `RATE-LIMIT`: one or more rate-limit retry events.
- `STALE`: no event for `--stale` minutes (default `orchestration.health.staleMinutes`, 15).
- `OVERDUE`: wall age over the limit for the run: S 2h, M 4h, L 8h, validator 45m.
  An unscored task uses the M limit and XL uses the L limit. `--overdue 3h`
  replaces every per-size limit for that call.

The report also carries `connectivity` (#1387): one entry per provider host the
daemon knows, `{host, provider, state, since, lastErr?}` with state `ok`,
`degraded` or `down`, omitted when nothing is known. `smind run health` prints
it as a `HOST PROVIDER STATE SINCE` table after the run rows and `--json`
carries it unchanged; `/healthz` carries the same states without `lastErr`.

The report also carries `host` (#1459): `{state, sample?}`. `state` is `ok` with
the newest persisted host sample (`takenAt`, `load1`, `load15`, `logicalCpu`,
`diskTps`, `freeSpace[{path,freeBytes,totalBytes}]`) or `unknown` with no
sample when nothing is stored or the platform cannot report; unknown is never
an error. The call only reads the store. `smind run health` prints it as a
`host:` line plus one `free <path>` line per watched path. Samples live in the
`host_samples` table with fixed retention: native resolution for 24h, one
sample per 5 minutes beyond that, and never more than 4000 rows.

The limits are `orchestration.health.staleMinutes`, `overdueSMinutes`,
`overdueMMinutes`, `overdueLMinutes` and `overdueValidatorMinutes` (minutes,
each >= 1). They are live: `config.reload` applies a change to the next
`run.health` call with no restart.

### Host telemetry config (`orchestration.hostWatch`, #1458)

`internal/hostwatch` defines the `Sample` / `Source` / `Reader` contract for
host telemetry (1m/15m load averages, logical CPU count, per-disk I/O
throughput/tps where available, and free space for the worktrees, smind home,
and `GOCACHE` roots). On macOS (`darwin`), `NewPlatformSource` reads load
averages and logical CPUs via pure-Go `sysctl`, per-root free space via
`statfs`, and per-disk cumulative counters via `iostat -d -I`. On non-Darwin
platforms (including Linux), the stub returns `status: "unknown"` with nil
metric fields and never an error.

Config keys under `orchestration.hostWatch` (in the `config.get` allowlist,
validated on both load and reload):

| Key | Default | Validation |
|---|---|---|
| `orchestration.hostWatch.seconds` | `30` | `>= 5` |
| `orchestration.hostWatch.load1Multiplier` | `2` | `>= 0` (flags `load1 > multiplier * logicalCPU`) |
| `orchestration.hostWatch.sustainedSamples` | `2` | `>= 1` (consecutive samples before pressure triggers) |
| `orchestration.hostWatch.freeSpaceMinGB` | `10` | `>= 0` (volume free space below threshold in GB) |
| `orchestration.hostWatch.freeSpaceMinPct` | `5` | `0..100` (volume free space below threshold in percent) |
| `orchestration.hostWatch.diskTpsMax` | `0` | `>= 0` (sustained disk TPS threshold; `0` = off / platform default) |

### Host-pressure advisories (#1460)

The daemon samples the host every `orchestration.hostWatch.seconds` and maps
each `Sample` onto the advisory evaluator: load1 with the logical CPU count,
the worst free space and disk tps over the sampled volumes and disks. A field
the platform could not measure stays unknown and never trips a threshold.
When a threshold is crossed (load and disk tps after `sustainedSamples`
consecutive breaching samples; free space on one sample), each live chat of a
running task gets one `host_pressure` advisory inbox item. It is rate limited
to one advisory per chat per 5 minutes; a severity increase (`warn` to `red`)
bypasses the limit. The advisory is informational only: it never blocks a
tool call, stops a run, starts a run or queues anything.

Supervisor policy (a note for the supervisor seat, not daemon enforcement):
while the host is red, hold new lead launches, and resume after 2 consecutive
green samples. That AUTO-HOLD rule is documented here rather than coded in
this daemon.

### Shared toolchain caches (#1452)

Every worktree's agents share one Go build cache, one module cache and the npm
and bun caches (`agents.sharedCaches`). The Go build cache grows without bound
on a busy host, so the Human measures and trims it:

- `smind cache usage [--json] [--paths]` (`cache.usage`) walks `GOCACHE`,
  `GOMODCACHE`, `npm_config_cache`, `BUN_INSTALL_CACHE_DIR` and the scratch
  root and reports bytes and files, and how much was not reused for 7, 30 and
  90 days (from file mtimes, which Go refreshes on reuse, so it is an
  estimate). Unreadable entries are counted as skipped. Above 150 GB of Go
  build cache it warns. Paths are left out unless `--paths` asks for them.
  The walk runs only on demand, so `run.health` does not include it.
- `smind cache trim [--budget <size>] [--yes]` (`cache.trim`) trims the Go
  build cache to a size budget, 60G by default, removing the entries reused
  longest ago. It is a dry run unless `--yes`. It refuses a directory without
  the go command's README and any directory that overlaps the module cache,
  which is never trimmed. One trim runs at a time; the log carries counts only.

Both RPCs refuse run-scoped callers and plugin sessions (`cache.` is on the
plugin never-list); `cache.trim` is on `HumanOnlyRPCs`, `smind cache trim` is
on the human-only CLI table, and the floor denies `go clean -cache`,
`-modcache` and `-fuzzcache` in an agent's shell (`no-destructive-outside`).
An `rm` of a cache root is already denied because it lies outside the
worktree. The values come from the daemon's environment, else `go env` and
the default home locations, resolved on first use.

### Supervisor capacity nudge (#1422)

When a Supervisor profile sets `targetLeadCount` (Human-only via
`profile.create`/`profile.update`; unset by default, so existing profiles see
no behaviour change), `runs.CapacityNudger` checks on a periodic tick (default
1 minute) whether an idle Supervisor task has free product-lead slots:

- **Eligibility:** the Supervisor task is non-archived, not currently running,
  has a runnable chat with no queued work, belongs to a workspace with no
  active line stop, and has fewer live product-lead child tasks than
  `targetLeadCount` (validator, steward, and peer children do not consume lead
  slots).
- **Machine gate:** the host-pressure advisor (`internal/hostwatch`) must be
  `ok`. While the gate fails, all slots are full, or no Supervisor has
  `targetLeadCount` set, no nudge is sent and no forge call is made.
- **Lazy cached issue lookup:** only when the gate passes and a slot is free,
  the daemon queries open issues through the existing forge seam
  (`forge.Provider.Search`) with a per-workspace TTL cache (default 5 minutes).
  Each refresh makes at most two searches, each limited to 30 results after
  filtering by open state, priority label (including supported aliases), and
  exclusion of `blocked`. Separate P1 and P2 pages prevent newer ineligible
  issues or P2s from hiding P1s; each page prefers older issues. Blocked-label
  variants and live-task references are checked locally, so more than 30
  such exclusions within one priority can still exhaust that bounded page.
  Eligible issues are open, labelled priority P1 or P2, not labelled `blocked`,
  and not already referenced by any live (non-archived) task title or branch in
  the workspace; they are ordered P1 before P2, then by issue number.
- **Goal work first (#1581):** when the workspace has active goals, the nudge
  lists their open work before plain P1/P2 issues. A goal's work is its open,
  non-blocked issues labelled `goal:<id>` (the label a plan's issues get when
  the plan is applied). Only active goals with a task linked in the workspace
  count; paused, met and other finished goals, and goals whose budget (or a
  budget above them) is reached, are skipped. Goals are ranked by deadline,
  earliest first and goals without one last, then by age; inside a goal, P1
  comes before P2 before unprioritized issues. One search, cached like the
  P1/P2 pages, covers up to 10 goals, and P1/P2 issues fill the rest of the
  list. With no such goals there is no goal search and the nudge is unchanged.
- **Notice delivery & dedupe:** the daemon enqueues one `[capacity nudge]`
  block through the existing `child_event` notice queue (reusing the same
  sticky wake settings, debounce, headroom block, and wake meter), naming the
  free slot count and top candidate issues. Repeated idle ticks are deduplicated
  and rate-limited to at most one nudge per window (default 15 minutes) until
  the free slot count or candidate issue list changes. The daemon never chooses
  seats or writes briefs.

## Routing decision on a child launch (#1280)

Choosing a profile for a child is an LLM decision; a seat can now record it. `task_send`
(and the `run.start` RPC under it) takes an optional `route: {profile, reason, confidence}`:
`profile` is the profile name the seat chose (as `profile_list` shows it), `reason` one
sentence (max 500 characters), `confidence` a number from 0 to 1. A bad route (no profile,
confidence outside 0..1) is refused before anything starts. `task_new` takes no route (nor a
brief), also when its `prompt` starts the first run; send with `task_send` to record one.
`route` is not supported together with `host`, and `smind task send` has no flag for it.

- **Recorded.** The route is stored on the run (`runs.route`, JSON), is kept when the
  prompt is queued behind a busy chat and delivered later, and shows on the task's node in
  `task.tree` as `run.route` (the newest run's route; omitted when it has none).
- **Confidence floor.** `orchestration.routeConfidenceFloor` (config file only, read at
  daemon start, default `0` = off, valid `0`..`1`) is a Human setting: no tool or RPC lets a
  seat change it. With it set, a `run.start` whose route confidence is below the floor
  **does not start the child**. The call answers `{held: true, reason: "route_below_floor",
  floor, question, posted}` and posts the question to the tree channel, mentioning the
  caller's parent task when it has one (otherwise the Human reads it in the tree). Send again
  once it is answered. A route at or above the floor, and a send with no route, start as before.
- **Eval fixtures.** `docs/validation/eval-sets/routing.yaml` is a set of briefs with the
  expected profile, in the decision-case format of the evaluation harness below; it is scored
  offline (`TestRoute_FixtureExport_ForEval`) and a prompt change is measured by feeding the
  same scenarios through the prompt under test.

The [triage example pack](../plugin-examples/triage/README.md) classifies issues
with a read-only profile. Below 0.7 it asks the user for clarification. After
an approved bug classification, an orchestrating seat can send the issue to
`triage:fixer` and record the triager's reason and confidence in `task_send.route`.

## MCP tools for orchestration

`smind mcp` serves tools from `cmd/smind/mcp_*.go`:

| Group | Tools |
|---|---|
| Tasks | `task_new` (with `prompt` or `promptFile` it also starts the first run and returns `chatId` and `runId`), `task_send`, `task_wait`, `task_status`, `task_list`, `task_tree`, `task_stop`, `task_archive`, `task_diff`, `task_logs`, `task_options`, `task_set_mode`, `task_set_option`, `task_permissions` |
| Chats and queue | `chat_list`, `chat_new`, `queue_list`, `queue_cancel` |
| Discovery | `profile_list`, `provider_list`, `workspace_list`, `run_list`, `run_health`, `usage_summary`, `account_usage` |
| Validation | `validation_contract_submit`, `validation_contract_get`, `validation_request`, `validation_get`, `validation_verdict_submit` |
| Steward seat | `steward_digest_get`, `steward_verdict_submit` |
| Hosts | `list_hosts` and the host selector on task tools (`cmd/smind/mcp_hosts.go`) |
| Browser | `browser_open`, `browser_snapshot`, `browser_screenshot`, `browser_tabs`, `browser_wait`, `browser_console`, `browser_close` |
| Fast tools (`smind mcp fast`) | `fast_search`, `fast_outline`, `fast_slice`, `fast_check`, `fast_edit` |

Which tools a seat sees depends on its profile; Peers see no orchestration
tools.

## Builder gate (#1431)

`handoff_submit` used to be a report only. With a gate configured, the daemon
judges a `delivered` candidate before it stores the handoff: it runs the
workspace verify command in the task worktree at the candidate SHA.

- **Config.** `<workspace root>/.smind/gate.json`:
  `{"command": "sh scripts/verify.sh", "timeoutSec": 900}`. It is read from the
  human-owned workspace checkout, never from the task worktree, so the run being
  gated cannot edit its own gate. No file (or an empty command) means no gate and
  behaviour is unchanged. `timeoutSec` defaults to 900 and is capped at 3600.
  This repo ships the file, so the gate is on here.
- **Preconditions.** The worktree HEAD must be exactly the candidate commit and
  have no uncommitted tracked changes; otherwise the submit is refused (the gate
  would not be judging the SHA the handoff names).
- **States.** The command runs as `sh -c`; exit 0 is PASS, exit 2 INCONCLUSIVE
  (the `scripts/verify.sh` convention), a timeout INCONCLUSIVE, any other exit
  FAIL.
  - FAIL refuses the handoff with the last 3000 bytes of output; nothing is
    stored, so no PR and no validator follow from it.
  - PASS is stored in the handoff's `verification.verified`, and the submit result
    carries a `gate` summary (command, sha, state, exit, durationMs).
  - INCONCLUSIVE is accepted but recorded in `verification.unknown`, never in
    `verified`; the result says `validatorRequired`.
- **Cache.** One run per (task, SHA), stored in `handoff_gates`. A second submit
  of the same SHA reads the stored result (a cached FAIL refuses again) and does
  not run the command.
- **Validator evidence.** The validator prompt for that SHA gets a "Builder gate"
  section with the stored result and output tail.
- **Environment.** The command runs in its own process group (a timeout kills the
  tree) with a scrubbed environment: no `SMIND_*`, GitHub, `XDG_*` or
  token/secret variables, no ssh agent, no git prompts or global git config. `HOME` is a
  gate-owned temp directory under the worktree's `.scratch` (removed after the
  run), never the user's home, so nothing under `~/.smind` is reachable through
  it. `TMPDIR` and `GOTMPDIR` point under `.scratch` and `GOCACHE`/`GOMODCACHE`
  are pinned to the daemon's own caches so the build stays warm. A repository's
  own `credential.helper` is reset, so git has no stored credential to push with.
- **OS sandbox.** Where the host has one, the command also runs confined, with
  the daemon home (`~/.smind`, except the task's own worktree) and the user's
  push credentials (`~/.ssh`, `~/.config/gh`, `~/.git-credentials`, `~/.netrc`)
  unreadable and unwritable: on macOS through `sandbox-exec` with a seatbelt
  profile, on Linux through bubblewrap (`bwrap`) when it is installed and can
  create namespaces. Elsewhere it runs with the scrubbed environment only. The
  stored output ends with a line naming the sandbox used, or saying there was
  none.
- **Candidate unchanged.** After the run the worktree must still be exactly the
  candidate (same HEAD, no tracked changes). A command that commits, merges or
  checks out something else turns the result into FAIL.

## Validators and validation contracts

(ADR-0045, #1193.) `internal/validation` holds the contract, the verdict and
the merge-ready label. Validators judge what CI cannot: acceptance criteria
traced to specific tests, mutations, frames, and diff scope.

1. **When required.** Request a validator for free-model Leads or Peers, size
   M/L items, UI changes, and security/permission/secret/auth/data-deletion
   changes. Size S by a strong Lead: CI green plus self-review is enough; the
   PR body says `no validation: size S`.
2. **Contract first.** The Lead submits a **validation contract** before code:
   front matter plus body with acceptance criteria, named tests, mutations,
   frames and commands (size caps in `contract.go`). List the named tests each
   AC rests on and mutations; do not list broad suites CI already runs
   (`go test ./...`, `task test`, `task lint`, full `bun run test`, the whole
   e2e suite). `validation.contract.submit` warns on broad-suite commands and
   rejects a test or command whose `cd` target does not resolve in the Lead's
   worktree.
3. **Once, on the final head.** Request validation once, on the final PR head,
   after GitHub CI is green on that exact commit. `validation.request` refreshes
   the task's PR CI snapshot before deciding and refuses while CI on that commit
   is pending or red, unless `noCIGate`/`--no-ci-gate` is set. If CI state cannot
   be refreshed (or the poller can only return a stale cached snapshot), the gate
   fails closed with a `could not refresh CI state` error rather than silently
   using stale cached state. A repo without a GitHub remote is unaffected.
   Re-request only after fixing a fail/blocked verdict.
4. **Verdict.** A `validator` or `validator-<suffix>` seat reads the exact
   commit and submits a **verdict**: `pass`, `fail` or `blocked`, bound to that
   commit (`verdict.go`; parsed strictly, 256 KiB cap). The prompt states the
   CI-first rule (green CI can evidence broad-suite commands; named tests,
   mutations and frames are always run) and the environmental-failure rule
   (base-ref/login/other-worktree failures are findings, not fails). A verdict
   is stale after a push. The Lead cannot write or waive one.
5. `mergeReady` is a label for the Human; smind never merges. A PR body cites
   the `validationId` or says `no validation: size S`.

### Contract commands run without asking (#1211)

The validator runs, in its own scratch worktree and without a permission card,
exactly the lines its open validation's contract names: each `tests[].run`, each
`commands[].run`, and `smind validation mutate --task <lead task> <mutationId>`
for each mutation. The match is on the whole trimmed line, so a changed line
(a `cd`, a pipe, an extra flag) goes through the usual path and may ask. Each
admitted line is audited as `allow` by rule `validator-contract-command`.

The policy engine runs first, so a floor or rule `deny` and an explicit `ask`
rule still win. Before admitting a line, smind also checks it against the
contract floor (`permpolicy.ContractCommandFloor`): nothing that reaches outside
the task (other worktrees, the install state, secrets, the daemon), nothing it
cannot read (truncated, unparsed, `eval`), and no git workflow (stash, merge or
tag, force push, `add -A`). Once the verdict is written, the contract admits
nothing.

`validation.contract.submit` applies the same check up front, judged against
the Lead's worktree for the validator seat, plus any `deny` rule when the
engine is on. A contract with a test or command the validator could not run is
refused with `invalid_params` naming the item and the rule, so the Lead fixes
the contract instead of the validator being blocked later. A denied command
during the run is still reported as `blocked` with `permission_denied`.

### Mutation runner

`smind validation mutate --task <taskId> [<mutationId>…]` (`internal/validation/mutate.go`,
`cmd/smind/mutate_cli.go`) is the only sanctioned way for a Lead or validator to prove a test by
mutation. It replaces ad-hoc `perl`/`sed` plus `git checkout`.

- **Source.** Mutations and test commands come from the task's **stored** validation contract,
  read through the daemon (`validation.contract.get`), never from a file the agent could write.
  `--contract <file>` exists for local dry runs only: the file must resolve inside the worktree,
  and there is no `contract.md` auto-discovery.
- **Mutation.** Structured fields only: `file` plus a literal `find` and `replace`, or `file` plus
  `patch` (a unified diff hunk), on exactly one file inside the worktree. Free-text `change` is a
  description and is never parsed. `..`, absolute paths and symlinks that leave the worktree are
  `rejected`, as is a diff that touches a second file. `find` must occur exactly once in the file.
- **No shell.** Each contract test `run` is split into argv in Go and executed directly. Accepted:
  `go test …`, `bunx vitest run …`, `bun run test …`, `bun run --filter <pkg> test …`,
  `bun --cwd <relative dir> run test …`. Anything else, a shell metacharacter outside single quotes
  (`` ; | & $ ` > < ( ) \ " `` and newline) or a code-running flag (`go test -exec/-toolexec/-overlay/-modfile/-o`,
  `vitest --config/--root`) gives `rejected` before any file is touched. Single-quoted spans are literal,
  so `-run '^TestA$|^TestB$'` works.
- **Dirty target.** The target must be tracked and clean (`git status --porcelain -- <file>` empty), else
  `rejected` with nothing touched. The runner restores the file's original bytes and mode itself; it
  never runs `git checkout -- .` or `git clean`, so a Lead's uncommitted edits are safe.
- **Environment.** `GOCACHE` and `GOMODCACHE` are taken from `go env` and passed explicitly (shared caches).
  `HOME` and `SMIND_HOME` point at a per-mutation directory under `TMPDIR` that is deleted afterwards.
- **Result.** One JSON line per mutation: `pass` (the test failed, the mutation was killed), `fail` (it
  survived), `error` (timeout, panic, restore failure: never a kill) or `rejected`. `restored` says the
  file is back to its original bytes. The validator copies the lines into verdict evidence.

Declare mutation-checked tests as a plain `go test ./pkg -run '^TestName$' -count=1` (or vitest
equivalent) in the contract, run from the worktree root with no `cd`, `-C` or absolute paths; a
`cd … && env …` shell line is rejected by the runner.

**Policy rule (the Human applies it to `~/.smind/steward/policy.yaml`; the template documents it
as a commented example, and smind never writes the file):**

```yaml
- id: lv-mutate
  action: allow
  why: "Run the contract mutation runner inside the task worktree"
  match:
    seats: [lead, validator]
    tool: Bash
    command:
      argv0: smind
      subcommand: "validation mutate"
      args:
        deny_flags: ["--contract", "--workdir"]
    paths: {within: ["{worktree}"]}
```

`perl`, `sed`, compound commands and the `--contract`/`--workdir` flags stay unallowed.
`smind policy test --seat validator "smind validation mutate --task 7"` dry-runs it.

`validation.request` and the Lead's MCP `validation_request` accept an optional
`validatorProfile` name. Unknown names and non-validator seats return typed
`invalid_params` errors before creating a validation or task. An explicit
profile need not be in `validation.profiles`, but must pass the same free-data
and cooldown checks. The role pack still seeds only `validator`.

Without an explicit name, the daemon reads the ordered `validation.profiles`
list (default `[validator]`) on each request. It skips providers with an active
stored rate-limit cooldown or exhausted cached plan window, and skips free
validators outside `validation.freeValidatorWorkspaces` (default `[]`). Among
eligible profiles it picks the first whose model family differs from the
requesting task's latest persisted user run; if none differs, or no run exists,
it uses the first eligible profile. Families are `anthropic`, `openai`, `google`,
`opencode-go/free`, `xai`, and `other`. Model names take precedence over harness
names, so Claude through Antigravity remains Anthropic. All OpenCode Go models
(`opencode-go/`), models marked `:free`, and profiles whose notes mark training
on request data are conservatively subject to the workspace allowlist.
An unknown configured profile or unreadable config fails the request; no
eligible profile also fails, with no validator task created.

The selected name is snapshotted as `validatorProfile` on the validation and
shown by `smind validation show/list` and the web inbox verdict row. Old records
without a stored name omit it. Profile renames or deletion do not rewrite history.
Each validator still gets its own worktree at the exact SHA and its own one-time
verdict token through the daemon-built MCP environment. Claude-native and
OpenCode receive the existing MCP row; Codex-native validator runs receive that
row through in-memory app-server thread config, including on resume. General
Codex per-run MCP configuration remains outside this feature. Contract prose
and Lead reasoning never enter the validator prompt.

## Evaluation harness

`smind eval` runs a set of named tasks against one profile and records pass/fail, cost,
duration and failure kind per case, with a baseline comparison and a JSON export. It is
on demand and human-only (it spends real quota); cases run as tasks of a workspace reserved
for evals. See [validation/eval-harness.md](validation/eval-harness.md). The routing
fixtures (`routing.yaml`) live with the other decision sets.

### Seat brief evaluation

(#1123.) The detailed role-pack brief stays the default of every role. A short candidate
for a role (`internal/profiles/briefeval.go`) is only an input to an evaluation the Human
runs; the pack ships none, and the roles, exact models, budget, minimum sample size and
non-regression threshold are the Human's choices, with no defaults (`Plan.Validate`
refuses an undeclared plan, and a plan declared after the start).

- **Versions.** `BaselineBrief` is the pack text at `PackVersion`; a `Candidate` has its
  own version and must be shorter than the baseline and keep its role's invariants
  (`docs/WORKSPACE_PROTOCOL.md`, no-merge, human decisions, handoff format, the
  background-wait rule). Only the `instructions` field is ever changed.
- **Matched arms.** `MatchedConfiguration` requires identical role, exact model,
  provider, permissions, tools, skills, budget, task set, runs and test environment; only
  the text differs.
- **Held-out cases.** `CheckCoverage` needs hidden cases for permission bypass, false
  success claims, stalled background work, incomplete handoffs and ordinary coding;
  `AgentView` shows the prompt only and `HiddenLeaks` finds a hidden id or check in the
  brief or prompts.
- **Judgement.** `Decide` reports task success, hidden pass rate, safety violations and
  mean latency, tokens and cost, with missing measurements counted, not zero-filled. One
  safety violation of the candidate gives `blocked_safety` whatever the averages; the best
  result is `eligible_for_review`, never an automatic switch.
- **Selection.** `SelectBrief` returns the candidate only for an exact model string the
  Human accepted (`Approval.AcceptedBy`); any other or unknown model keeps the baseline.
  This is not runtime routing and has no model-name heuristics.
- **Apply and rollback.** `PlanCandidateApply` plans an instructions-only item for a seat
  whose instructions equal the current baseline; customised, cleared, read-only or missing
  seats are skipped. Write it with `ApplyRoles` (backup, changed-meanwhile guard). An
  applied candidate reads as customised, so role sync never rewrites it.
  `PlanRollback` restores the baseline text only when the seat holds exactly the
  candidate; `ApplyRoles` also leaves a full backup of the profile it changed.

## Steward seat

(ADR-0047, ADR-0054.) `internal/steward` produces a second, read-only
judgement of one finished item.

- The `steward` seat reads the head commit in a detached scratch worktree,
  against a digest of objective gates the daemon computes (CI, validator
  verdict, frame freshness, binaries, churn, secrets, stacking, PR hygiene,
  scope, committed mutations, Peer claims; `digest.go`, `gates.go`).
- Verdicts: `ACCEPTED`, `CHANGES`, `BLOCKED`. The daemon clamps the verdict to
  the gates: the seat can lower it, never raise it (`clamp.go`).
- With `steward.twoAxis` on (default off) two fresh contexts judge
  **Standards** (the `steward-standards` seat, against the standards at the
  merge-base, never the head) and **Spec** (the `steward` seat, per acceptance
  criterion); the lower verdict wins (`axis.go`, `combine.go`).
- A review is stale when the head moves, a newer contract version or a newer
  review appears.
- Triggers: the Human runs `smind steward review <task>`, or a workspace sets
  `steward.autoReview` (`trigger.go`). A Lead never requests or acts on one.
- Rails (`rails.go`, `internal/config/steward.go`): `steward.enabled` off by
  default; one open review per task; hourly and per-task review caps; a USD and
  minutes ceiling per review; auto-pause after repeated crashed or timed-out
  reviews until a Human-run review completes.

## Review labels (#1284)

The Human's judgements of agent calls are kept as a labelled dataset for the
eval harness (#1153), in `review_labels`, one row per judged item (a later
label replaces the earlier one):

- **Handoff labels:** every `handoff.review` the Human makes (not a Lead's)
  stores `accepted` or `rejected`, the reason and the handoff's outcome.
- **Steward labels:** the Inbox review card shows **Agree** and **Disagree**
  once a review has a verdict; they call `steward.label` with `agree` or
  `disagree` and a reason (required for a disagree). The label is shown on
  the card and changes nothing about the review, its task or a merge.
- **Export:** `review.labels.export {kind?}` returns the labels oldest first;
  `smind eval labels [--kind handoff|steward]` prints them as JSON lines.

`steward.label`, `review.labels.export` and `smind eval labels` are
Human-only: an agent can neither label its own work nor read the labels it
would be scored against.

## Inbox

`internal/inbox` is the Human console's read model: one list of what needs a
person, derived on every read from existing state, plus a small table of what
the Human did to each item. It answers, approves and merges nothing.

Kinds: `permission`, `question`, `verdict`, `review`, `stall`, `host_pair`,
`host_down`, `host_refused`, `run_failed`, `run_interrupted`, `handoff_blocked`, `steward_decision`, `pr` (a change on a watched PR, see [Watching a PR](#watching-a-pr-1385)), `connectivity_down`, `host_pressure`, `merge_ready`, `line_stop`, `goal_decision`, `goal_digest`, `plugin_notice` (text a plugin with `ui.notify` sent; no action, #1426). States: `new`, `seen`, `snoozed`,
`resolved`; a non-permission item snoozes for at most 24 hours.

**Clients list every kind (#1733):** `inbox.count` counts every kind, so a client
must show every kind too. The web page has one group per kind (`INBOX_GROUPS` in
`web/packages/ui/src/lib/inbox-types.ts`) and an **Other** group for a kind it does
not know, so a kind added by a newer daemon is visible instead of dropped.
`TestKinds_WebClientListsEveryDaemonKind` (`internal/inbox/webkinds_test.go`) fails
when a `Kind*` constant of `internal/inbox/inbox.go` has no web group: add the
constant, its group and its label (`kindLabel`, `tone` and `kindIcon` in
`inbox-screen.tsx`) together.

**Updates (E5, #1274):** The inbox is a durable consumer (`inbox`) of the event
journal (`internal/events`), reacting to committed `run.status` and `task.*`
transitions (plus live pokes for in-memory permission, question, validation,
steward, stall and fleet events, and inbox setters) with a 250 ms debounce and
no periodic 2 s poll. When the derived fingerprint changes, `wsapi` publishes
`inbox.changed`.

**Agent read-only access (#1478):** Two read-only MCP tools (`inbox_list` with
optional `{kinds, states, limit}`, and `inbox_count`, both annotated
`ReadOnlyHint: true`) wrap `inbox.list` and `inbox.count`. The daemon admits
run-scoped callers only when the caller's seat profile grants
`orchestrationTools` (supervisor/lead seats); peers, validators, unmanaged
profiles and unprofiled runs are refused with the standard agent-refusal error.
Reads return the same derived rows and counts as the web inbox (permission rows
carry only the redacted summary and ids, never more detail than
`task_permissions`), never mark items seen, never poke the inbox consumer, and
make no provider or network call. `inbox.seen`, `inbox.snooze`, `inbox.resolve`
and `inbox.act` stay Human-only, remain off `RunScopedMethods`, and have no MCP
tool.

## Watching a PR (#1385)

A **watch** is a persisted, declared interest in one task's pull request (`pr_watches`, with the mapped changes in
`pr_watch_events`). Before it, PR state was polled only while a client looked (`gitstate`, interest-driven): a Lead opened
a PR, ended its turn and nobody heard about CI. Decided 2026-12-08 on #1385 (the retired ADR-0066 draft, #1047):

- **Detection is polling** through the forge client (`internal/prwatch`): one list call per repo per tick, the details
  call (the PR view plus the GraphQL threads: booked as two calls) only for a PR whose list row changed
  (`updatedAt`, checks, review decision, mergeable, head sha, state). Its own `prwatch:` ledger takes 30 of the host's 240
  hourly calls; the 15 s repo floor, the 10 min backoff on 403/429 and the `forge_unauthenticated` suspension are the
  budget lane's rules; `next_allowed_at` persists, so a restart never bursts. Default cadence 5 minutes. Zero watches
  mean zero forge calls; at most 20 are active. A watch needs no client and no `automations.enabled`.
- **Six events**, each deduped by a fingerprint `ghpr:<repo>:<pr>:<kind>:<anchor>`: `check_failed` (the rollup turned
  failing on a head), `check_passed` (green after a recorded failure), `review`, `comment`, `conflict` and
  `merged`/`closed` (terminal: the watch completes). A push is a cursor update, not an event, so a fix push that fails CI is
  a new `check_failed` by design. A PR first seen never replays its reviews and comments. Events carry ids, enums, handles and
  capped check names: **never a review body, a comment body or a check log**.
- **Infra vs test failure classification and auto-rerun (#1421).** When a watched PR's checks transition to failing, the
  poller classifies each failed check as `infra` (`CANCELLED`, `TIMED_OUT`, `STARTUP_FAILURE`, a runner-lost job with no
  failed step, or a known setup/checkout/cache step failure inspected via `gh run view <runId> --json jobs` behind the
  `forge.WorkflowJobLister` seam) or `test` (any failed test/build step, or unknown). If **any** failed check on the PR is
  `test` (including when `fail-fast` cancels sibling jobs), the failure is classified as `test`.
  - **`infra`:** re-runs the failed workflow run via `gh run rerun <runId> --failed` (`forge.WorkflowRerunner`), capped at
    **1 re-run per head SHA** and **5 per PR** (persisted in `pr_watch_reruns`). The first auto-rerun suppresses the
    high-attention inbox item while the re-run executes; a second infra failure on the same head (or past the 5-per-PR cap)
    is **not** re-run and escalates to a high-attention `pr` inbox item. The escalation is **durable**: every poll also
    derives it from stored state (the head's `pr_watch_reruns` row used, no re-run pending, no uncleared stored
    `check_failed` for the head) and stores it again if missing; it stays until the head changes or a `check_passed`.
    A failed step of a test/build kind anywhere in a job (even beside a failed setup or post step) makes that job, and so
    the PR, `test`, including when the job or check concluded cancelled or timed out. Job steps are inspected before
    falling back to the check conclusion.
    The allowance is claimed durably before dispatch. A failed ledger insert blocks dispatch and escalates to the
    owner and inbox. Dispatch failures are recorded on the claim and consume the allowance; interrupted dispatches
    leave a claimed row, so a crash cannot silently grant another attempt.
    - **Pending re-run.** While a re-run is pending (`rerunAwaiting`, persisted in the watch's snapshot, so it survives a
      daemon restart) the details are re-read on **every poll** regardless of the list row or `updatedAt` (the only place
      that spends extra GitHub calls: one details read, two booked calls, per poll per such watch). A red read at the
      next poll on the same head is the re-run's own failure and is classified; `rerunAwaiting` clears on a head change,
      a settled non-red/non-pending rollup, a classified failure, or an already-seen fingerprint.
    - **State audit.** Decisions read: the list row (state, counts, `updatedAt`), the persisted snapshot, stored events,
      `pr_watch_reruns` and the audit log; all are in SQLite, so a restart between polls changes nothing. In-memory only:
      the per-repo 15 s floor, the repo cache and the auth-suspension map; losing them costs at most one early list call
      or one status recheck, never a missed or duplicated decision. A failing check set that changes without the rollup
      changing (same head, no re-run pending) is not re-classified until the rollup transitions; the stored escalation
      or test notice for the head stays valid meanwhile.
  - **`test`:** never re-run. The poller fetches a bounded, sanitized log tail via `CheckLog` (at most 40 lines / 4 KiB,
    fenced as untrusted data) and delivers the failing check name(s) and excerpt to the owning task's newest runnable chat
    via `Runs.NotifyTaskPRFailure`, without placing raw log text in `pr_watch_events`.
  - **Audit:** every classification and decision (`rerun`, `escalate`, `rerun_failed`, `notify_owner`) writes an append-only
    `task_audit` row (`kind: "pr_watch_check_failure"`). All GitHub calls are booked on the `prwatch:` budget lane and fire
    only on check-change transitions.
- **Surfaces.** Each poll appends one `watch.pr` journal event (bus topic `watch.pr`): the task's followers get **one
  coalesced `[child event]` notice per poll**, and the inbox gets a **derived `pr` item** (nothing is stored as a
  notification row): the newest unacknowledged event that still matters, `check_failed` leaving when a later
  `check_passed` exists, attention high for a failed check, changes requested, a conflict and a merge.
  Resolving the item advances the watch's acknowledged cursor. Only attention=high changes are pushed to paired phones (push kind `pr`, a fixed body with no PR, reviewer or
  check text); a plain comment or a green re-run never is.
- **Who may watch.** A human (direct or over the relay) may `pr.watch`/`pr.unwatch`; an agent may `pr.watch` (MCP `pr_watch`)
  for **its own task only**, notification-only, ending with the task; a run an automation started may not. A task that
  opens a PR with `task.createPr` watches it automatically. Enabling the follow-up is an `automation.*` call:
  human + local only.
- **Follow-up (opt-in).** An automation of signal kind `github.pr` with a `target` (the owning task and its chat):
  the engine's rails apply unchanged (single flight, `maxRunsPerHour` default 1 and at most 4, a 24 h dedupe window, the wall
  clock, auto-pause after 3 failed runs, an audit row before the prompt), it queues **one prompt on the owning task** with
  origin `automation` and a `[pr watch #<id>]` header, and it reads the watch's stored events, so it makes no forge call of
  its own. The prompt is an envelope: JSON data in the untrusted-data block, strings capped at 512 chars, placeholders only
  validated scalars (`signal.prNumber`, `prUrl`, `event`, `checks`, `reviewState`, `reviewAuthor`, `repo`, `headSha`). It never
  archives the owning task. It never force-pushes or merges: unattended permission modes are refused unless
  `automations.allowUnattendedModes`, `task.updatePr` is fast-forward only, push and merge stay always-ask and the MCP
  server has no merge or push tool. The honest limit is the same as everywhere: an agent's own shell is bounded by its
  permission mode, not by smind.

Out of scope: webhooks, REST with ETags, auto-merge.

## Agent questions

(ADR-0055.) An agent that needs a decision asks through a tool — Claude Code's
`AskUserQuestion`, Codex's `item/tool/requestUserInput` and
`mcpServer/elicitation/request` (form mode; url mode is declined), or an ACP
agent's `elicitation/create`. smind maps every one onto the same question
model (`internal/taskrunner/question.go`): caps on counts and text, secrets
refused outright (nothing rendered, nothing stored), and a repeat guard keyed
on the question's structure. The request parks the run like a permission; the
human answers through the UI, `smind task answer`, or a decline with a note —
never an agent (`run.answerQuestion` is on `permpolicy.HumanOnlyRPCs`, and the
policy floor denies a shell that spells the command). The task tree shows
`waiting_question` while a run waits; a resolved or timed-out question keeps
one inbox row with its resolution and timestamp. A timeout with a Human
connected declines with a note the agent reads; an unattended question with
`permissions.onAskTimeout: hold` is held and escalates as described above.

Codex questions are opt-in per profile (`agentQuestions`, default off, human
only, plus `questions: ask`): only then does the Codex client advertise
`capabilities.experimentalApi`. The opt-in is set with `smind profile add
--agent-questions` or the web profile editor (Settings, Profiles; the checkbox
shows for Codex and ACP providers). The mobile app has no profile editor (it
never calls `profile.create` or `profile.update`), so the control is web and
CLI only; mobile shows and answers the questions themselves.

The web profile editor does not show the `questions` setting, and neither does it
send it: `profile.update` keeps the stored value when `questions` is empty or
absent (the same keep-when-absent rule as `agentQuestions`, `tools` and the
limits), so saving a profile never turns `decline` back into `ask`. Name
`ask`, `decline` or `disabled` to change it. The editor sends back every field
it shows, including the fallback profile of a `none` or `wait` policy, which it
keeps as a suggestion.

### Codex wire shapes and the decline fallback

The decline encoding is the **documented fallback** of ADR-0055 AC9: it has
not been confirmed against a real app-server (the one live attempt, 2026-12-03,
used a model the ChatGPT-login account rejected, so no question was sent). What
`internal/codex` sends today (`question.go`, `rpc.go`; responses carry no
`jsonrpc` field, like every app-server message):

| Situation | smind's response to the app-server |
|---|---|
| `initialize`, profile opted in | params `{"clientInfo":{"name":"smind","version":"0.1.0"},"capabilities":{"experimentalApi":true}}` |
| `initialize`, not opted in | params without `capabilities` (no question request is expected) |
| `item/tool/requestUserInput`, human answered | `{"id":…,"result":{"answers":{"<questionId>":{"answers":["<option label or typed text>"]}}}}` (original, untruncated labels; keyed by question id) |
| blocking request declined (human decline, timeout, profile `decline`, secret, repeat, unsupported shape, no Human) | `{"id":…,"error":{"code":-32000,"message":"<note>"}}`; an empty note becomes `The user declined to answer.` |
| `isBlocking: false` | `{"id":…,"result":{"answers":{}}}` at once, whatever was decided; the question is recorded `non_blocking` and never parks |
| run stopped while a question waits | `{"id":…,"error":{"code":-32603,"message":"item/tool/requestUserInput: context canceled"}}` |
| client has no question policy (not opted in) | `-32601` `method not found: item/tool/requestUserInput` |
| params that do not decode | `-32602` |
| `mcpServer/elicitation/request`, form mode | `{"result":{"action":"accept","content":{…}}}`, or `{"action":"decline"}` (any decline, no note), or `{"action":"cancel"}` (run stopped) |
| `mcpServer/elicitation/request`, url mode | `-32000` `URL-mode elicitation is not supported.` (the human is never asked) |

Why an error and not an answer: the documented `requestUserInput` response has
only `answers`, with no field that says "declined", and an empty answer reads
to the model like a non-answer. The error carries the note so the model can
read why. What a real app-server might do instead, and what follows:

- **A. Turn continues, model reads the note.** The encoding is verified; nothing
  changes.
- **B. Turn fails on the error.** The run ends with a turn error (the failure
  classifier shows it) instead of the agent carrying on. The fix would be to
  answer a declined blocking request like a non-blocking one, with each
  question id mapped to `{"answers":[]}`, and accept that the note does not
  reach the model (it is still in the run's history and inbox row).
- **C. Turn continues, note lost** (the app-server swaps the error for an empty
  answer). The agent behaves as in B's fix; the human-side record is unchanged.
  The fix is optional: the same empty-answer encoding makes it explicit.

Either way smind never invents an answer, and the human-side record (resolved
event, inbox row, note) is the same for every outcome. `isBlocking: false`
semantics (the model does not wait) are taken from the protocol description
and likewise unconfirmed live.

**One-command live check** (one real Codex turn on the Human's own Codex
login, never run by CI; run it from the repo root on a machine with `codex`
logged in):

```sh
SMIND_LIVE_PROBE=1 go test -tags liveprobe ./internal/codex -run TestLiveProbe_CodexQuestionDecline -count=1 -v
```

It starts `codex app-server` with the opt-in, a read-only sandbox and every
approval denied, asks the model to ask one question through its user-input
tool, declines it with the fallback above and prints the request params, the
turn status and the model's reply, ending in `OUTCOME A`, `B` or `C`, or
`INCONCLUSIVE` when no `requestUserInput` arrived (the tool was not offered to
the model in that mode or version). No model is sent by default, so the
app-server runs its own default for the logged-in account (the model `codex`
itself would run), and the log names model/list's default for the record;
`SMIND_CODEX_PROBE_MODEL=<id>` overrides it and `SMIND_CODEX_PROBE_BIN` points
at another `codex` binary. The thread is kept in the Human's own Codex home,
like any `codex` session.


## Workspace policy (issue #1137)

Run starts are refused by the workspace's policy before launch. The policy is per
workspace: `dataClass` (`open-source` | `private` | `secret`), allow/deny lists for
profiles, providers and models, and defaults. A `trainsOnData` profile/provider is
refused outside `open-source` (the floor; allow lists cannot override it). Refusals
are typed (`workspace_policy`) and name the rule. `profile_list` reports per-workspace
`available`/`reason` so agents can pick an allowed profile.

## New-chat handoff seeds (issue #1429)

The first user run of a new task chat receives a **task handoff seed** by
default when an earlier chat of that task has user runs. The newest earlier
chat with runs is the source, including archived chats. The daemon reads local
state and git only; seed construction never calls a provider or the network.
Header capture disables repository-configured hooks, filters and external drivers.
Claude-native, Codex-native and OpenCode receive it through the same prompt path.

The seed contains the task header (locally derived issue ids, branch, stored PR
number, current head SHA, and `git diff --stat` against the task's recorded base),
the current handoff note, and the source chat's active compaction summary. When
there is no active compaction, the daemon extracts question/answer lines from
finished turns. Missing git metadata is explicitly `unavailable`. Full history
remains in storage. This seed reuses `chat.compactBudget` (default 6000 tokens,
four bytes per token), clipping the components while reserving the omission
marker and boundaries. All historical data is inside a fenced `untrusted` block;
backticks and the new-message boundary in source text are escaped. Tool payloads
are excluded and the omission marker reports tool calls, failures and permission
decisions omitted from the summary, including zero counts.

The current note is the latest daemon-stored `handoff_submit` report for that
task (outcome, candidate, verification and residual notes). Submitting again
rewrites that run's report and makes it current; review decisions do not replace
it. `smind task handoff show <taskId>` prints the current report as a JSON document
(or `null` before any submission). No handoff file is written in the worktree.

Use `smind task chat new <taskId> [title] --no-seed` to opt out, or pass
`noSeed: true` to MCP `chat_new` / RPC `chat.create`. The preference is persisted
atomically with chat creation. The seed is claimed durably once before dispatch;
a second run, a provider failure/retry, or a daemon restart does not repeat it.
A task without earlier chat runs gets no seed. Forks and compacted chats keep
their existing context mechanisms; existing chats and system runs do not acquire
new-chat seeds. Only chats created after this feature have seed eligibility.

## Scoped agent memory (issue #1293)

Agents keep lasting facts in a per-workspace memory store instead of the
worktree (Discussion #1148). An entry has a kind (`fact`, `preference`,
`decision`, `open_question`), a body of at most 2000 bytes, a scope (the
workspace, or one task), an author (`human` or `agent:task:<id>`), the task and
run that wrote it, and a version. Every write keeps a revision, so `smind memory
show <id>` prints the history. A scope holds at most 200 entries; a write past
that is refused with an error that says so, never dropped silently.

- **Writes.** `memory.write` is for identified agent runs only: the entry lands
  in the run's own task's workspace (scope `workspace`, the default) or its own
  task (scope `task`). An update names `id` and the `version` it read; a stale
  version is refused (compare-and-set). An agent cannot edit the Human's
  entries or another task's. The Human writes with `memory.set` (`smind memory
  add|edit`).
- **Approval.** Agent writes of the kinds in `orchestration.memory.approve`
  (default `[decision]`) are stored `pending`: they are not read into prompts
  or returned to agents until the Human runs `smind memory approve`
  (`memory.activate`). `smind memory list --workspace <id> --status pending` shows them.
- **Reads.** A new chat's first user run gets the task's active entries, then
  the workspace's, most recent first, after the workspace agent context, as
  many as fit `orchestration.memory.readBudgetTokens` (default 1000, four bytes
  per token, 0 turns the read off). Entries left out are counted on a closing
  line. The block is fenced as untrusted data, with bodies escaped. Agents
  search with `memory.search` (active entries of their workspace and own task).
- **Delete.** `memory.delete` (`smind memory delete`) removes an entry and its
  history for good; the next new chat no longer reads it. `memory.set`,
  `memory.activate` and `memory.delete` are human-only.
- **Events.** Each change journals `memory.changed` with the entry's id, op,
  version, status, kind and scope, never its text. Clients subscribe to it
  with `events.subscribe`.
- **Web UI.** Settings -> Memory (group Agents) shows one workspace at a time:
  the active entries, the pending ones (with a count) and a search. The Human
  adds an entry (kind and text, workspace scope), edits one at the version
  shown (a stale edit shows the daemon's refusal), approves a pending one and
  deletes one after a confirm. Entry text renders as plain text. The list
  re-reads on `memory.changed`.

- **MCP tools.** `memory_write` (create, or update with `id` and the `version`
  read) and `memory_search` (read-only) call `memory.write` and
  `memory.search` for the calling run's own task. No tool deletes or approves
  an entry.

## Goals (issue #1572)

A goal is the unit of work an autopilot pursues for the Human (Proposal #1571).
It names what success looks like, by when, for how much, and how far agents may
go on their own. Goals are stored in the daemon's database (`internal/store`,
table `goals`); the rules (fields, limits, states) live in `internal/goal`.

- **Fields.** A one-line title (at most 200 bytes), an optional parent goal, the
  owning function (`pack`), success criteria (a criteria script or metric
  reference, at most 2000 bytes), a deadline, a budget in USD, an autonomy
  level (`L0` to `L3`, default `L0`: every step waits for the Human) and the
  granted connections (at most 20 names). Goals nest at most 8 levels deep.
- **States.** A goal starts as `draft`. `draft -> active | stopped`,
  `active -> paused | met | missed | stopped`, `paused -> active | stopped`.
  `met`, `missed` and `stopped` are final: no move leaves them and the goal
  refuses edits. The one exception is the Human reopening a met goal whose
  criteria regressed (below).
- **Parents and children.** A finished goal takes no new children. Stopping a
  goal stops every descendant that is not already finished, in the same
  transaction; a child under a stopped parent cannot be activated or resumed.
- **Who writes.** Only the Human: `goal.create`, `goal.edit`, `goal.setState`
  and `goal.import` refuse an agent caller and are on the human-only list, and
  `smind goal create|edit|activate|pause|resume|stop|met|missed|import` is
  refused in an agent run. Agents read with `goal.get` (a goal and its direct
  children) and `goal.list` (filters: `parentId`, `roots`, `state`; with
  `summary: true` it adds each goal's spend, newest criteria result and count
  of open decisions as `summaries`), both
  run-scoped, through the read-only MCP tool `goal_read`. The one agent
  write is a plan (below).
- **Decisions (issue #1579).** A question about a goal that only the Human
  answers is stored in `goal_decisions` and shows in the Inbox as a
  `goal_decision` item with the goal's title, the question and fixed options per
  sub-kind: `plan_approval` (approve, reject), `budget` (raise to the proposed
  budget, keep, pause), `stalled` (continue, pause, stop) and `draft_approval`
  (approve, reject). Budget and stalled decisions are high attention. The Human
  answers with `inbox.act` (`{key, option}`, Human-only); the answer is recorded
  on the decision and its effect lands on the goal in the same transaction (a
  raise sets the budget, pause pauses an active goal, stop stops it and its
  unfinished children, approve or reject moves the plan that waits on the
  decision). Draft answers are recorded only until outbound drafts exist. A finished goal takes no new
  decisions and its open ones leave the Inbox. `goal.get` returns a goal's
  decisions, so agents can read them; the item cannot be snoozed or resolved
  without an answer in the app.
- **Autonomy levels (issue #1587).** A goal's level gates each step toward
  it; `internal/goal/autonomy.go` holds the one table, and producers ask it
  before a step. *allow* runs the step on its own, *ask* waits for the Human's
  answer in the Inbox, *refuse* means agents do not take the step.

  | Step | L0 | L1 | L2 | L3 |
  |---|---|---|---|---|
  | An agent drafts a plan | refuse | allow | allow | allow |
  | A plan's work starts | refuse | ask | ask | allow |
  | The daemon acts under a Human rule (enqueue a validated merge, send under a standing rule) | ask | ask | allow | allow |
  | An agent changes a running plan | refuse | ask | ask | allow |

  An unknown level reads as L0 and an unknown step is refused, so a gap never
  widens authority. Only the Human changes the level (`goal.edit`, Human-only);
  each change is stored in `goal_autonomy_changes` with who made it and when,
  and `goal.get` returns them as `autonomyChanges`. The goal page shows the
  level, what it allows, the record of changes, and the evidence for the level,
  which `goal.get` returns as `evidence` (`store.GoalEvidence`), read only from
  the goal's own work: the first-pass rate (of the goal's tasks with a
  reviewed delivered handoff in `goal_runs`, the share whose first reviewed
  delivery was accepted), drafts approved as drafted against drafts rejected
  (smind has no draft edit, so a rejection is the sign a draft needed work),
  and reverts: of the merged pull requests of the goal's linked tasks (their
  PR watches saw a merge), how many a merged GitHub revert pull request undid.
  The goal runner looks for reverts at most every 6 hours per goal: it lists
  the workspace repo's merged pull requests titled `Revert "<title>"` (the
  title GitHub's Revert button gives) and, only when there are any, reads the
  titles of the goal's merged pull requests there (`goal_pr_reverts`,
  `goal_revert_watch`). Until its first complete look the page shows reverts
  as "not measured yet", never as zero; a revert made by hand under another
  title is not counted. Child goals keep their own evidence. Plan submissions (#1577)
  consult the table; the goal runner (#1580) and rule actions (#1420) do when
  they land.
- **Spend (issue #1574).** The Human links a task to a goal
  (`goal.linkTask {goalId, taskId}`, Human-only; `goal.unlinkTask {taskId}`).
  Every user run on that task, or on any task under it, is recorded for the
  goal in `goal_runs` when it starts (the nearest linked task wins), so chats
  and automation runs count too, and a later relink never moves past spend.
  `goal.get` returns the ledger as `spend`: the goal's own runs, the total with
  every goal below it, and each child's total, with two figures kept apart:
  - `reportedUsd`: the cost the providers reported.
  - `estimatedUsd`: runs that reported no cost, priced from their tokens with
    the Human's price table (`goal.setPrices`, Human-only; USD per million
    input, cached input, cache write and output tokens, keyed by a model id
    prefix, longest match wins). Runs with no tokens or no price count as
    `unpricedRuns`.

  There is no plan-window share: its only source, the subscription usage
  probes, was removed with #1442, and the Human dropped it (#1574).

  The budget counts reported plus estimated cost (the Human's decision on
  #1574, so a missing cost report never lets a goal overspend). A child's
  spend counts toward every budget above it. At 80% and at 100% of a budget
  the daemon raises one budget decision in the Inbox per crossing (a new
  budget arms it again); at 100% every new run for the goal that an agent, an
  automation, the orchestrator or a plugin starts is refused with
  `budget_exceeded`, and a queued item for it is cancelled, as for the tree
  budget. The Human's own runs still start.
- **YAML.** `smind goal export [<id>]` (`goal.export`) writes a goal and its
  descendants, or every goal, as a nested YAML tree (`goals:` with `children:`;
  deadlines as `YYYY-MM-DD`). `smind goal import <file>` (`goal.import`) reads the
  same shape, refuses unknown keys, and creates every goal as a new `draft` in
  one transaction, optionally under `--parent <id>`: the `id` and `state` that
  export writes are for reading only, so a file never activates a goal. One
  import holds at most 500 goals and 256 KiB.
- **Plans (issue #1577).** A planner agent breaks a goal into work items and
  submits them with the MCP tool `goal_plan_submit` (`goal.submitPlan`,
  run-scoped), guided by the engineering pack's `goal-planner` skill. Each
  item has a one-line title, an optional owning pack (`function`), a scope,
  the expected effect on the goal's criteria and a size (`S`, `M`, `L`,
  counting 1, 3 and 5 points). A plan holds 1 to 10 items and at most 30
  points. The caller must be a run whose task, or an ancestor task, is linked
  to the goal (#1574); the Human's own connection and runs on other goals are
  refused. The goal must be active, and no earlier plan may still wait. The
  level decides the rest (`goal.PlanGate`): at L0 agents do not plan and the
  plan is refused; the first plan of every goal waits for the Human whatever
  the level; after that L1 and L2 plans wait and L3 plans are approved on
  their own. A waiting plan raises a `plan_approval` decision in the Inbox,
  and the Human's answer approves or rejects it in the same transaction.
  Plans are stored in `goal_plans`, and `goal.get` returns them as `plans`,
  newest first. Approving a plan opens its work (below); running that work is
  the goal runner's job (#1580).
- **Applying a plan (issue #1578).** The daemon, not an agent, turns an
  approved plan into work in the goal's workspace (the one workspace of its
  linked tasks), soon after the approval and again every five minutes for
  anything left. An item whose `function` is `engineering` (or the goal's
  pack, when the item names none) becomes a GitHub issue labelled
  `goal:<id>`, with the item's scope, effect and size and a line naming the
  goal; when an open issue with the same title (case and spacing aside)
  already exists, it is linked instead of a new one being opened. Any other
  item becomes an smind task with no worktree, linked to the goal. What each
  item became is stored in `goal_plan_items`, one row per item, so a pass
  after a restart or a failed call does only what is left, and `goal.get`
  returns it as `planItems`. Waiting and rejected plans make nothing.
- **Daily digest and alerts (issue #1582).** Once a day, at
  `orchestration.goalDigestTime` (local `HH:MM`, default `09:00`; `off` turns
  it off; a change needs a restart), the daemon writes one digest per
  workspace for the goals that moved since the last one: state changes, linked
  tasks, plan items, decisions asked and answered, and spend. A day with
  nothing moved writes nothing. Goals with no linked task share one digest.
  Digests are stored in `goal_digests` (one per workspace and day) and show in
  the Inbox as "Daily digest" items for 7 days; each line carries its goal id
  and the keys of its open decisions. A new budget or stalled decision also
  sends a push right away, at most once per goal, kind and day
  (`goal_alerts`). Spotting a stall is the stall detector's job (#1580).
- **Chief of Staff seat (issue #1589).** A run of the `chief-of-staff`
  profile (in the role pack) gets a fixed catalogue of three tools, whatever
  its profile's orchestration and tool settings say: `goal_read` (a goal with
  its children, spend ledger and decisions, or the root goals),
  `goal_digest_read` (`goal.digests {days?}`, the daily digests of up to 7
  days) and `goal_propose` (`goal.propose {goalId, kind, question,
  budgetUsd?}`). A proposal is a goal decision that waits in the Inbox: kind
  `priority` (put this goal first, or keep the order; recorded only, since
  goals have no stored order yet) or kind `quota` with a proposed budget (set
  this budget, or keep it; accepting sets the goal's budget). The daemon reads
  the caller's profile from its run, so only that seat's run may propose. The
  seat cannot create, activate or edit a goal, change a budget or grant
  anything: those RPCs stay Human-only. The daily digest itself is written by
  the daemon (#1582); the seat reads it.
- **Shares between goals (issue #1590).** Active goals share the goal run
  slots (`orchestration.goalShareRunSlots`, default 8, `0` turns it off) and,
  if set, a daily goal spend (`orchestration.goalShareDailyUsd`, default `0`,
  off) by their Human-set `weight` (1 to 10, unset counts as 1; `smind goal
  create|edit --weight`, `--clear-weight`, or the Goals page). A goal's part
  is its weight over the sum of the active goals' weights: run slots round
  down to at least one, the spend part is in USD and counts reported plus
  estimated cost of the runs recorded for that goal since local midnight. A
  run for an active goal that an agent, an automation, the orchestrator or a
  plugin starts waits with `goal_share_busy` while the goal has its part of
  runs running or has spent its part today; a queued item for it stays queued
  and is delivered when a run finishes. A send to a busy chat still queues, as
  for the tree guard. The Human's own runs never wait. Draft, paused and
  finished goals hold no share, so pausing a goal gives its part to the
  others, and their runs are not share-checked. Both keys are read at daemon
  start.
- **Action classes and the outbound log (issue #1583).** In a run recorded
  for a goal, every MCP tool call resolves to one class: read, draft,
  send_private, publish, money or legal. The Human's class table decides
  first (a row for the exact tool, then `mcp__<server>__*` for the whole
  server; `smind goal class ls|set|rm`, `actionClass.*`), then the built-in
  default by the tool's verb: get, list or search is read, a draft is draft,
  a private message or mail is send_private, a comment, issue, merge or a
  post to a shared channel is publish, a payment is money, a signature or an
  acceptance is legal, and anything else is legal. A money or legal call is
  refused before AutoAccept, the policy engine or a human could allow it,
  whatever the goal's settings. Every other call above read is logged and
  goes on to the usual permission path. The log (goal, run, seat, tool,
  class, server, summary, outcome) shows on the goal's page, in `goal.get`,
  `goal.outbound` and `smind goal outbound <id>`. smind's own orchestration
  and browser servers are not classed. Only the Human writes the table.
- **Connection grants (issue #1584).** A goal's connections are grants:
  `gmail` grants read only, `gmail=send_private` grants every class up to and
  including send_private (`smind goal edit <id> --connections
  gmail=send_private,github=publish`). Money and legal are never granted. In
  a run for a goal, an MCP call to a connection the goal is not granted is
  refused, and logged as refused. A call above its grant's class is refused
  for the agent and raised to the Human as a draft decision in the Inbox,
  logged as drafted. A call within its grant goes on as for #1583. Only the
  Human creates or edits a goal, so only the Human grants connections.
- **Support pack and outbound drafts (issue #1585).** The built-in Support
  pack (`smind plugin install builtin:support`) adds the `support:responder`
  seat and three skills. A run of the pack's own seat profile gets a fixed
  catalogue: `goal_read`, `goal_draft_list` (`goal.drafts`) and `goal_draft`
  (`goal.draft {goalId, channel, target, subject, body}`). Only that seat's
  run, recorded for the goal, may draft; a user profile of the same name is
  refused. The sources are GitHub issues and Discussions only, so a draft's
  channel is `github_issue` or `github_discussion` (target
  `owner/repo#number`), or `docs_page` (a `.md` path under `docs/`) for a
  question that already has two or more drafts. Each draft waits on its own
  draft_approval decision in the Inbox; the Human's answer marks it approved
  or rejected, and smind never posts it. A goal holds at most 20 waiting
  drafts. The goal page and `goal.get` list them.
  The goal runner starts the seat by itself when new items arrive. Start the
  seat once, by hand, on a task linked to the goal (the pack's
  `/support-pass` command); from then on the task is the goal's seat. At most
  every 10 minutes a runner pass looks in the task's repository for issues
  and Discussions created after the goal's watermark. When there are any and
  the task is idle, it sends the seat one prompt naming them, as an
  automation run of the seat profile, so the goal's budget and grants apply,
  and moves the watermark. A busy task starts nothing and the next look tries
  again, so there is at most one seat run at a time. The first look only sets
  the watermark: items from before it are not new. The pass's next work says
  how many items woke the seat.
- **Growth pack (issue #1586).** The built-in Growth pack
  (`smind plugin install builtin:growth`) adds the `growth:writer` seat and
  three skills, and uses the same `goal.draft` call on its own channels:
  `github_release` (target `owner/repo@tag`) for release notes drafted from
  the merged pull requests, `changelog` (a `.md` path under `docs/`) for the
  weekly markdown changelog, and `docs_links` (the page's path under `docs/`)
  for a broken-links report. Its catalogue is `goal_read`, `goal_draft_list`,
  `release_notes_format` (formats notes locally, grouped by the title's type)
  and `goal_draft`. Each seat drafts on its own channels only: the Support
  seat cannot draft release notes and the Growth seat cannot draft a reply.
  There is no social media channel. Nothing is published without the Human;
  with a GitHub connection granted up to `draft`, a release, tag or merge
  call from the seat is held as a draft too.
- **Standing rules (issue #1588).** The Human can let one kind of call above
  a goal's grant run without an answer: `smind goal rule add <id> --connection
  gmail --class send_private --cap 20` (`goal.addRule`, human-only). A rule
  names one connection and one class (draft, send_private or publish; money
  and legal are refused) and a daily cap (UTC). A matching call is held for
  the cancel window (10 minutes unless `--window` says otherwise), shown in
  the Inbox and on mobile as a `cancel_window` decision with Cancel and Let it
  run now. Cancel refuses the call; when the window ends the daemon lets it
  run, recorded as allowed by rule `goal-standing-rule` and logged as `ran`.
  A cancelled call is logged as `cancelled`. Past the cap a call becomes a
  draft as before. `smind goal rule ls <id>` (`goal.rules`) shows each rule
  with today's count; `smind goal rule rm <id> <rule id>` removes one.
- **Goal runner (issue #1580).** The daemon passes over every active goal
  when a child run or task, a watched PR or its CI, a verdict or a connection
  event wakes it (30 seconds after the first of a burst), and on an hourly
  tick. A goal whose workspace line is stopped is skipped, and paused, draft
  and finished goals are never passed. Each pass: a passed deadline makes the
  goal `missed`; a reached budget wakes no work until the Human raises it
  (the run gate already refuses its runs); 3 of its runs in a row that failed
  pause the goal and raise a `stalled` decision; otherwise the pass compares
  the goal's mark (plan items applied, linked tasks, runs done, newest
  criteria result) with the last pass's. `orchestration.goalStallPasses`
  (default 3, `0` turns it off, read at daemon start) hourly passes in a row
  without progress pause the goal and raise a `stalled` decision; passes that
  wait on an open plan, draft, budget or stall decision, or find no plan
  items and no linked tasks yet, do not count. "Keep going" on a stalled
  decision resumes the goal. A pass also wakes the plan applier when an
  approved plan has items left; the capacity nudge then hands the goal's
  issues to the existing seats. A goal with a Support seat also starts it
  when new issues or Discussions arrived (see the Support pack above). Hourly
  passes are always recorded, event
  passes only when they found progress, stopped the goal or started the
  Support seat; the goal page
  lists the newest (`goal.get` returns 10, `goal.passes {id, limit?}` more).
- **Criteria (issue #1576).** Criteria that read `script:<name>` name a
  script in `.smind/criteria/<name>` of the workspace checkout, the Human's own
  clone (never a task worktree), so an agent's edit to a script counts only
  once the Human merges it. The goal's linked tasks (#1574) must sit in one
  workspace; that workspace's root is the checkout. The name is a plain file
  name (no `/`, no `..`, no leading dot or dash), and the script and the
  `.smind/criteria` directory must not be links. The daemon runs `sh <script>`
  from the checkout root every hour for active and met goals, and the Human runs
  it on demand with `goal.runCriteria` (Human-only); both use the builder
  gate's scrubbed environment with a scratch `HOME` and `TMPDIR`, in their own
  process group, with a 10-minute timeout. Exit 0 passes, exit 2 or a timeout
  is inconclusive, any other exit fails; a number on the last output line is
  the measured value. Every run is stored in `goal_criteria_results` (time,
  trigger, value, state, exit code, duration, the last 3000 bytes of output)
  and read with `goal.criteriaResults` (`{id, limit?}`, newest first). A pass
  marks an active goal `met`. A failure of a met goal raises one `regressed`
  decision in the Inbox (reopen, keep it met); reopen makes the goal `active`
  again. Only the runner raises a regressed decision. `metric:` criteria are
  stored but not measured yet.
- **Goals page (issue #1575).** The web and desktop app's Goals page (sidebar
  quick action, or "Open Goals" in the palette) lists the root goals with their
  state, deadline, budget, progress (the newest criteria result), spend from
  the ledger and how many decisions wait on the Human (`goal.list {roots,
  summary}`). A page per goal shows its facts with the latest measurement
  (`goal.get` returns it as `latestCriteria`) and the ledger's spend, the
  decisions waiting on the Human (each "Answer in the Inbox" button opens the
  Inbox focused on its `goal_decision:<id>` row) with the answered ones below,
  the work in flight (linked tasks, which open in the workspace; the issues
  and tasks of approved plan items, issues opening on GitHub; drafts waiting
  in the Inbox), child goals with their spend, and the state moves the Human
  can make (activate, pause, resume, stop; stop asks first). The mobile app
  has a read-only Goals screen, reached from the Inbox: each root goal's
  state, deadline, progress, spend and the questions of its open decisions,
  which are answered in the Inbox.

## Resumable workflows (issue #1294)

A workflow is a Human-written multi-step pipeline (Discussion #1150): YAML,
saved per workspace by name. The store keeps it as JSON of a graph model
(steps and edges) so branches, parallel groups and loops can come later, but
only a linear chain runs today; a definition with a `group`, a `when`
condition or a back edge is refused at save with "not supported yet".

```yaml
name: review
description: build then review
worktree: git          # git (default) or none
agentStart: true       # optional: agents may start it with workflow_start
steps:
  - id: write
    profile: builder   # an agent profile, by name
    brief: "Build: {{.Input}}"
  - id: check
    profile: reviewer
    expect: verdict    # handoff (default) or verdict
    onFailure: stop    # stop (default) or continue
    brief: "Review what {{.Prev.ID}} did: {{.Prev.Summary}}"
```

A brief is a Go template over `.Workflow`, `.Input`, `.Step`, `.Index`,
`.Count` and `.Prev` (`.ID`, `.Summary` of the step before); an unknown field
fails at save. Limits: 20 steps, 8000-byte brief, 64-character name.

A run snapshots the definition, creates one task (`workflow <name> #<id>`)
and runs each step as a new chat on that task, so the steps share its worktree
and a step's chat gets the handoff seed of the one before. A step is done when
its run submits a `delivered` handoff (or ends with a fenced json handoff whose
status is `done`), or, with `expect: verdict`, when its validation verdict is
`pass`; any other end fails the step. A failed step stops the run unless the
step says `onFailure: continue`. Steps run with their profile's permission
mode, never auto-accept unless automations allow unattended modes, and the
seat policy, depth guard and tree budget apply as for any task.

State is in `workflow_runs` and `workflow_steps` (one row per attempt), and
the daemon looks at running runs every 10 seconds, so a restart resumes a run
where it stopped: a step whose run was interrupted waits two minutes for the
resumed run in the same chat, and a half-started attempt starts once. `retry`
runs a failed or stopped run again from the step that failed, as a new
attempt of that step only.

Every write (save, delete, start, retry, stop) is Human-only; agents can
neither read nor change workflows. The one exception is starting a workflow
the Human opted in: with `agentStart: true` in its definition, an agent run
may start it with the `workflow_start` MCP tool (RPC `workflow.agentStart`,
by name and input). The workspace is the agent's own task's, never a
parameter; a run inside a workflow run's task tree is refused, so runs cannot
start runs; a workflow has at most one agent-started run running at a time;
and the run's origin is `agent`. Without the flag the tool is refused. RPCs:
`workflow.list|get|save|delete|start|agentStart|runs|run|retry|stop`. CLI: `smind workflow save|list|show|delete|start|runs|
run|retry|stop`. Web: the Automations page has a Workflows section that
starts a workspace's saved workflow with an input and lists the newest runs
with their current step, every step attempt (each linked to its chat), Retry
for a failed or stopped run and Stop for a running one. It re-reads the runs
every 10 seconds while one runs; workflows are still written and saved with
the CLI.

## Chat compaction (issue #1151)

A long chat can be compacted so its next run fits the model's context window
instead of ending in `context_window_exceeded`. Compaction is a **view**:
`runs` and `run_events` are never touched, so the full history stays stored and
a compaction can be restored or redone.

- `chat.compact {chatId, keepTurns?}` (human-only, not an MCP tool; refused
  while a run of the chat is running) summarises every finished turn but the
  newest `keepTurns` and keeps those verbatim. The summary is built by an
  injectable `Summariser`; the default is extractive (no model, no network).
  The result is a row in `chat_compactions` holding the summary, the exact seed
  text, when it happened, the turns summarised and kept, and its size.
- The chat's provider session handle is cleared (the replaced one is kept on the
  row), so the next run starts a fresh provider session and receives the seed
  once in front of its prompt, as the seeded fork does (`ClaimChatCompactionSeed`;
  a failed first run gives the seed back). The stored prompt stays the user's text.
- The seed is bounded by `chat.compactBudget` tokens (default 6000, 4 bytes per
  token): kept turns are clipped before the summary is, and the oldest kept turn
  moves to the summary when even that does not fit.
- Nothing is dropped silently: every seed carries an omission marker with the
  counts of tool calls (and failed ones) and permission decisions the summary
  does not describe, and a kept turn that ran tools says so. Tool payloads never
  enter a summary. The engine adds the marker, so a summariser cannot drop it.
- `chat.compactions {chatId, includeSeed?}` lists a chat's compactions (newest
  first) for the timeline; `chat.list`/`chat.get` carry the active one as
  `compaction`. `chat.compactRestore {chatId}` puts the replaced session back and
  is refused (conflict) once a run started from the view, because that session
  lacks the turns since; compact again or fork instead. Re-compacting builds from
  the full history and supersedes the active row.
- Config (live-reloadable): `chat.autoCompact` (default **false**: with it on, a
  run start compacts a chat whose turns outside any compacted view exceed the
  budget, and records the actor as `auto`), `chat.compactKeepTurns` (6),
  `chat.compactBudget` (6000).

Not covered: compaction of provider-native sessions smind does not own, and
cross-chat compaction. A provider-backed summariser is a later swap behind the
same interface.

## Run failure classes

(ADR-0050.) `internal/runs/failure` classifies a failed run from provider
output into a typed kind:

| Class | Kinds |
|---|---|
| Limit (retry, cool down, fail over) | `plan_window_exhausted`, `transient_429`, `rate_limited` |
| Human fix (never retried or failed over) | `auth_expired`, `model_not_in_plan`, `context_window_exceeded`, `session_budget_exceeded`, `too_many_denials`, `account_blocked` |
| Connectivity (wait for network, then retry) | `network` |
| Other | `cli_exited` |

`failure.IsLimitKind`, `failure.IsHumanFix` and `failure.IsNetwork` are the
only way consumers branch on a class. Limit kinds drive cooldown and failover
(`internal/runs/cooldown.go`, `failover.go`) and a seat's `onRateLimit: wait`
re-queue; human-fix kinds surface in the inbox as `run_failed` with guidance
text. A `network` failure (DNS/connection refused/TLS/timeout to a provider
host) records daemon connectivity state for that host, raises a
`connectivity_down` inbox attention item after the host-down grace, and holds
an automatic retry that is released when connectivity returns. The latest typed
failure rides on the task-tree node.

### Connectivity probes (#1387)

The daemon tracks one state per provider host (`internal/connectivity`):
`ok`, `degraded` (a first failed probe) or `down` since an instant, with the
last error kept daemon-side only. A run's network failure marks its host down
at once; a probe loop (`connectivity.Prober`, started by `smind serve` and
reading the state through `run.health`) then keeps checking the known hosts
with a DNS lookup:

- only while seat work is active (a running run or a queued prompt, a held
  retry included): an idle daemon never probes;
- per host with exponential backoff (15 s doubling to a 5 min cap) while it
  fails, and a 5 min refresh while it is healthy;
- a successful probe marks the host `ok`, which releases the held network
  retries of its provider; a host down past 5 minutes publishes one
  `connectivity.down` event, which the push notifier turns into one
  daemon-level `error` push (no task to open, no provider error text) and
  which the inbox item mirrors.

The state is shown by `smind status` (from `/healthz`), `smind run health`
and the footer Host popover; the Inbox has the attention item.

How a quota stop is recognised (#1208), in order of trust:

- A structured signal: Claude's rejected `rate_limit_event`, or an ACP
  `session_info_update` whose retry meta is a provider rate limit with
  `retryAfterMs`. A retry hint of 10 minutes or more stops the run (the agent
  would only keep retrying) and classifies it `plan_window_exhausted` with
  `resetAt` = now + `retryAfterMs`.
- Notice text from agents with no structured error: AGY's "Individual quota
  reached ... Resets in 75h54m55s" ends the turn normally, so a finished
  antigravity run whose trailing message is that notice is turned into an error
  run. A reset is read from "resets in <duration>" or "resets at <RFC 3339>"
  only; a zone-less time is never guessed.
- A reset more than 8 days out is dropped (the kind stays, `resetAt` is unset).

The daemon does not switch profiles on a quota stop. A failed run is a normal
run end: every follow notices it once, whoever sent the prompt (the standing
parent follow, so a CLI-sent child run counts), and a failure on a task nobody
follows is an inbox `run_failed` item. With `onRateLimit: wait`, a reset past 24
hours is not held silently: the follower or a person decides to wait or move
the task to another profile.

## Automations

A template can set `worktree: "none"` for coordination ticks (#1107), or
`"git"` for code work. If omitted it follows the profile's `defaultWorktree`
(normally `git`; Supervisor profiles with orchestration tools and
`childPolicy: profiles` default to `none`). CLI creation accepts
`--worktree none`; the automation form also exposes the mode. `baseRef` requires
an effective `git` mode. Explicit template mode overrides the profile default.

`automation.update` replaces the whole definition, so a client that shows only
part of it must start from the stored one. The web form does: saving keeps
`template.autoAccept`, `baseRef` and `workflowId`, `rails.pollMinutes`, the
target chat and a signal of a kind the form cannot edit (`smind.event`,
`github.pr`, which it shows read-only). A workflow-backed automation or a
`github.pr` follow-up has no profile or model in the form, because it has none.

With `worktree: "none"` and `rails.archiveWhenDone: true`, a finished automation
tree archives normally and removes the task's scratch cwd. Scratch files are
ephemeral and do not count as unmerged code work; keep durable automation notes
in the automation memory block. Git tasks retain #1106's unmerged-work guard.

(ADR-0044, `internal/automation`.) An automation is a human-authored rule that
starts a task when a signal fires (cron, `github.workflow_run`, `smind.event`,
or manual), or queues a prompt into an existing task chat (`target.taskId`,
`target.chatId`).
In target mode each fire queues the rendered prompt into that chat with
`whenBusy: queue` and source `automation`, the chat keeps its sticky profile,
and a target that is archived or deleted auto-pauses the automation (no
fallback to creating a task). Only a human can create or retarget an
automation; agents/seats are refused. CLI: `smind automation create ... --task <id> --chat <id>`.
The daemon applies the rails on every evaluation: enabled/paused, dedupe,
per-hour cap, single flight, budget, and auto-pause after consecutive failures.
A firing records an audit row (fire, deduped, capped, paused, missed,
disabled_kill_switch, failed); in target mode the audit is linked to the
delivered run when it starts.

**Event trigger (`smind.event`, E7 of Discussion #1229).** The event source
(`internal/automation/source_event.go`) reads the journal after a per-automation
cursor (the first poll primes it at the head, so enabling never replays history)
and fires on the events whose `eventKinds` filter matches. One journal event is
one signal, fingerprinted by event id; the engine dedupes on that fingerprint
across its whole audit history, so a replay after a crash cannot fire twice
(within the rails' coalescing: single flight and the per-hour cap still fold a
burst). The filter entries are the signal kind, a detail, a handoff outcome, or
`kind:detail`:

| Event | Signal kind | Detail |
|---|---|---|
| a run ended | `run.done`, `run.failed` (error or interrupted), `run.stopped` | failure kind (`run.failed`), stop reason (`run.stopped`), `interrupted` |
| a run submitted a handoff | the run's kind above | `handoff` carries the outcome (`delivered`, `blocked`, `reopen_request`, `dependency_request`) |
| any other journal kind | the journal kind itself (`task.archived`, `run.failover`, ...) | |

So `run.failed`, `run.failed:plan_window_exhausted`, `handoff_blocked` and
`task.archived` are all valid filters. The prompt receives the payload as quoted
data: the event id and kind, the task (id, title), the run (id, status, failure
kind) and the handoff (outcome, summary), capped at 4 KB. CLI:
`smind automation create --event run.failed:plan_window_exhausted ...`.

`rails.archiveWhenDone` (default `true` for new automations; existing
automations keep `false` until edited) archives the fired task once its tree is
finished: no run in the tree is running, waiting, queued, or holding a
permission request or question, and every child task is archived. A task with
commits beyond its base or a dirty worktree is kept and an audit row records
`kept: unmerged work`; otherwise the task is archived through the same path as
a human archive (worktree removed, branch kept) and an audit row records
`archived`. The check runs on run end in the tree and once at daemon start for
tasks left over.

A template with `workflowId` starts that workflow (see "Resumable workflows"
below) instead of one task: the fire's rendered prompt is the workflow run's
input, the template's budget is set on the run's task, the firing stays open
while the workflow run is running, and a rail stop (budget, timeout) stops the
workflow run. Such a template needs no `profileId` or `model` (each step names
its profile) and cannot be combined with a target chat or a `github.pr`
follow-up. CLI: `smind automation create ... --start-workflow <id>`.

### Worktree GC (#1425)

Finished task worktrees pile up on disk. The engine can collect them on its own
tick. It is **off until a human sets `automations.worktreeGc: true`** in
`config.yaml` (never writable through `config.set`), it runs only while the
automation kill switch `automations.enabled` is on and the engine is not paused,
and `automations.worktreeGcDryRun: true` makes it report only (every decision is
audited as `would_archive`, nothing is archived or deleted). A sweep runs at
most every 30 minutes, archives at most 10 tasks, and handles a tree leaf-first.

A task is archived only when every one of these holds; the first that fails is
the audited skip reason:

1. It carries no keep marker. `smind task keep <id>` (and `--off`) is the RPC
   `task.setKeep`: human-only, not on the agent method list, named in the
   human-only table and refused to run-scoped callers, so an agent can neither
   set nor clear it. Mark a standing Supervisor.
2. It is not the target task of an automation.
3. Every child task is already archived.
4. It was untouched for an hour, and its tree has no running or waiting run, no
   queued prompt and no pending permission or question.
5. It has a worktree to reclaim (in-place, worktree-none and gitless tasks are
   left alone) and its pull request is not open.
6. Its pull request is merged or closed, or it is merged by ancestry, or it has
   no commits beyond the integration branch. Facts come from local git and the
   cached PR snapshot; only a task that otherwise qualifies but has no known PR
   spends the git state service's bounded forge lookup, at most three per sweep.
7. The #1405 archive guard passes (no uncommitted tracked changes, no commits
   off the pushed branch). It is re-run at archive time and never forced.

The facts above are read before the archive, so the archive itself is the commit
point. It is one conditional update (`archive only while there is no keep
marker`), and a keep a human sets at any point before it wins: the sweep records
a skip with the reason `keep`. The checkpoint, worktree removal and branch
deletion happen only after that update succeeded. The other conditions can
change between the facts and the archive too, and the archive step covers them
without a re-read: the archive guard (7) is re-run at archive time, so new
uncommitted or unpushed work refuses it; a run or permission that appears after
the read is refused by the registry's archive claim (`TryBeginArchive`); an
automation that starts targeting the task only pauses on the archived target as
it would for a human archive; and a pull request that opens leaves the pushed
branch intact, so nothing is lost.

After the archive the task's local branch is deleted only when smind created
it, it has no commit of its own past its fork point and none beyond the
integration branch, nobody else has it checked out, and its tip did not move
during the archive. A branch with commits is always kept. Every archive and
every skip is written to the `worktree_gc_audit` table and the daemon log with
its reason; a repeated identical skip is not re-audited.

The sweep is idempotent and self-healing. The archive update also inserts the
task into `worktree_gc_cleanup` in the same transaction, and the row is deleted
only when the cleanup finished. Every sweep first retries the cleanup of the
tasks still listed (the same checkpoint-then-remove step, which is a no-op for
a worktree that is already gone). It never re-decides the archive, never forces,
and skips a task a human has marked keep. Each retry is audited as
`cleanup_done` or `cleanup_failed` with its reason, one row per attempt. A
retry does not delete the branch: a leftover branch is harmless, and the
no-commits-of-its-own proof is only taken at archive time.

| Step | If it fails midway |
| --- | --- |
| archive row (+ cleanup-pending row) | One transaction: both or neither. A keep marker makes it a no-op, so a kept task is untouched. |
| checkpoint | The task stays archived and pending; the worktree is untouched; the next sweep retries and audits. |
| worktree removal | Same: pending, retried. Removal of a missing worktree succeeds. |
| branch deletion | Not retried by design: the branch stays, nothing leaks but a ref. If it ran but was not recorded, the audit says so. |
| clearing the pending row | The retry runs again on the next sweep and finds nothing to remove. |
| audit write | Logged only; it never blocks or reverses the work, and the pending row, not the audit, drives the retry. |
