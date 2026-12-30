# Permissions and safety

What decides whether an agent's action runs, who may answer, and which
hardening the daemon applies. Related: [orchestration.md](orchestration.md),
[workspaces.md](workspaces.md), [remote-access.md](remote-access.md),
[architecture.md](architecture.md), [glossary.md](glossary.md).

Principle: smind never decides by itself that a tool call is safe. The
provider's own permission mode is the boundary; smind's deterministic policy
can only deny or defer to a person (ADR-0019).

The one deliberate exception is Steward Mode, a per-workspace choice you make: the Steward seat then answers asks that stay inside the task worktree, never one a floor or a Human-only scope covers. It also answers a Supervisor seat's own `smind task`/`smind validation` orchestration commands and read-only `gh pr|issue` queries from fixed allowlists, never `smind stop|serve`, `task approve|deny` or permission grants. See [modes.md](modes.md).

## Permission modes

A run has one provider-scoped `permissionMode` string. Its value is one of the
provider's own mode ids, and the provider defines what it means
(`internal/taskrunner/modes.go`, `acp_modes.go`):

| Provider | Modes |
|---|---|
| Claude (native) | the CLI's `--permission-mode` values (`default`, `acceptEdits`, `plan`, `auto`, `bypassPermissions`) |
| Codex | its own presets (for example `auto`, `full-access`) |
| ACP agents | whatever the agent advertises at session start, applied with its set-mode call |

The daemon serves each provider's catalog (`ModeInfo` with id, label,
description, `autoApproves`); clients do not hard-code modes. A mode the
provider treats as auto-approving is flagged `AutoApproves`, and an
orchestrating agent may not pick one on its own unless the Human turned the
`full-auto` set on ([tools.md](tools.md)). Modes switch mid-session
(`task_set_mode`, `smind task` CLI, the web composer).

## Permission requests

When a provider asks to run a tool, the registry (`internal/runs/registry.go`)
parks a pending request, publishes `permission.pending`, records
`permission_request` / `permission_resolved`, and resolves on:

- a human answer (`run.respondPermission`; `smind task approve|deny`; the
  inbox `permission` item),
- the timeout (5 minutes by default). What happens next is
  `permissions.onAskTimeout` (live-reloadable):
  - `hold` (the default): the request is **held**. It is not answered, the run
    stays blocked on it and shows as waiting on the Human (`PermissionHeld` on
    the run status, `running (waiting on the Human: permission held)` in
    `smind task runs`, a timeline note and the parent's child event), and `smind task approve|deny`, the web
    card or a Supervisor with a grant still resolve it later, as a normal human
    answer. A held request counts in `expiredPermissions`. The browser gate
    keeps its own short timeout and always denies at it.
  - `deny`: the old behaviour. Resolution `timeout`, a deny that is never
    reported as a human denial: claude-native gets a "timed out, not a human
    denial" message; ACP and Codex only take an option, so for them the run log
    and the run's `expiredPermissions` count carry the fact,
- provider cancellation or run stop.

A run that ends after a denied, timed-out or provider-abandoned permission says
so: when its stop reason is `cancelled`, the run's error text carries the cause
(`cancelled: permission "git ls-tree origin/develop" timed out after 5m0s`),
which `smind task runs`, the run row in the UI and the parent's child event show.
A provider cancellation or deadline error also retains the cause when the
provider abandons its request without emitting a stop event.
The permission cause stays visible even when the provider also reports a generic
failure class; its existing recovery actions remain available.
A later allowed request clears the cause.

Visibility: a pending request sends one `permission.pending` event, which the
web card and the push notifier consume (push is deduplicated per request id).
In deny mode an expired request leaves the pending views; a held request stays
pending until answered or cancelled. The run status
(`ExpiredPermissions`, `LastPermissionExpiredAt`), `task.tree`
(`run.expiredPermissions`, kept for an hour), `smind task permissions` and the
`task_permissions` tool list it as expired: a seat that keeps timing out shows.

A remote run never auto-accepts. A system run (one with a purpose, such as a
probe) is rejected at once.

### Policy engine

`internal/permpolicy` is a pure, deterministic function: `Decide(Request,
Policy)`, no model and no network. Outcomes are `allow`, `deny`, `ask`;
anything it cannot fully parse or resolve is `ask`.

- **Floor** (`floor.go`): compiled-in deny rules that no policy file can
  override. Ids: `no-stash`, `no-force-push`, `no-merge`, `no-install-state`,
  `no-secrets`, `no-destructive-outside`, `no-curl-sh`, `no-real-home-tests`,
  `no-add-all`, `no-self-approve`, `no-catastrophic`, and the host floor ids of
  "Auto-accept never leaves the worktree" below. The floor runs over every
  segment of a shell command, even when the command did not fully parse.
- **A deny does not end the run.** A floor or rule deny only refuses that one
  call: the command never runs. Claude Code and Codex hand the refusal back to
  the agent and keep working. An ACP agent such as OpenCode ends its turn
  `cancelled` after a rejected permission; smind then resumes the chat with a
  message naming the rule and its reason, so the agent can pick another way.
  Each continuation also repeats the original delivered task prompt and latest
  user message, so a provider without session resume (or a failed resume)
  retains the goal when starting fresh.
  Each run counts denies per rule: the third deny by the same rule
  (`MaxPolicyDeniesPerRule`) cancels the run with that rule in its end cause
  (`cancelled: policy rule no-secrets denied 3 tool calls ...`). That cap stays
  reached even if another rule denies a call before the turn ends. Grok keeps its
  old behaviour (no resume). Tests: `TestPolicyDeny_*` in `internal/runs`.
- **Policy file** (`load.go`): rules with `allow` / `deny` / `ask`, capped in
  size and list length; an invalid file runs as floor + ask, never partially.
  A Bash `allow` always counts as mutating and needs a path scope.
- **Saved grants** (`grantable.go`, `internal/runs/grants.go`): a person may
  save an allow for an `ask` in classes (`readonly` inspection, no opt-in; `runner`, commands that run
  project-defined code such as make or go test, only with an explicit opt-in on
  that grant). The daemon picks the class from compiled lists. Creating and revoking grants is human-only.
- **Audit**: each decision writes a redacted audit row (`engine.go`). Steward
  Mode adds its own decisions to the same append-only table: `steward_allow` /
  `steward_deny` for an answered ask, `steward_error` when the Steward failed
  and the ask went to you, `steward_override` when you overrode an answer, and
  `steward_skip` (one per ask) with the reason an ask was not handed to the
  Steward: the scope refusal with the offending segment, a rule that asked,
  the hourly cap, or an earlier override. `smind policy audit --decision
  steward_skip` lists them; the Inbox and `smind task permissions` show the
  same reason on the request.

Read-only shell commands (`grep`, `rg`, `ls`, `cat`, `head`, `tail`, `wc`,
and `find` without execution, deletion or file-output actions) can use path
globs. Policy and Steward Mode share expansion against each segment's cwd,
including after `cd`. Each directory and match must resolve inside the task
worktree before traversal continues; symlinks and absolute paths cannot escape.
Parent traversal (`..`), unsupported or unmatched patterns, and resolution
failures defer to the Human. Variables and command substitutions remain
dynamic, as do globs on write commands, wrappers or redirected commands.
Quoted or escaped glob characters name literal paths.

Known search-pattern values (`--include`, `--exclude`, `--exclude-dir`,
`--glob`, `--iglob`, `--regexp`, `-e`, and ripgrep's `-g`) and git commit
`-m` / `--message` text are not paths. An unquoted glob in a separate flag
value still needs confinement because shell expansion can produce additional
operands. File-valued options remain paths. Expanded paths undergo the normal
`paths.within` and secret/install-state floor checks; a literal protected
prefix such as `~/.smind/*` is denied without listing that directory. The
audit includes expanded paths within its existing eight-path limit. These
checks inspect the filesystem at decision time; they are not an OS sandbox
against files changing before command execution.

The floor protects the install state, not the task's own working space: the
task worktree and the run's own scratch dir (`<smind home>/scratch/<task id>`,
the run's `TMPDIR`) are exempt for reads and writes. The task id comes from the
run context, never from the command, so another task's scratch dir stays
denied, and a `..` segment or a symlink that resolves out of the own scratch
dir is judged where it lands. `config.yaml`, `smind.db`, keys, tokens and
binaries under the smind home are still denied. The audit row carries `own
scratch dir ...: allowed by the floor` for the exemption and `floor
no-install-state: ...` for a deny, so `smind policy audit` tells them apart.
Put temporary files in the worktree's `.scratch/` (not committed) or in the
task scratch dir (`$TMPDIR`); never in another task's scratch dir or the rest
of the smind home.

### A Lead pushes its own branch

A routine `git push origin <task branch>` by a Lead needs no human once the
Human opts in with the `lead-push-own-branch` rule from `smind policy init`
(ADR-0047 §2; the rule is the Human's, smind never writes the policy file).
Set `seats:` to `[lead]`: a seat entry is a role (`lead`, `peer`, `validator`,
`supervisor`, `steward`) or an exact profile name. A role matches every profile named
`<role>` or `<role>-*` (`lead`, `lead-agy`, `lead-oc-iceman`); a name matches only that
profile. The two are one OR test, so neither "wins" and rule order still never matters;
a role never widens a floor, which runs first for every seat. The rule is
narrow: `git push origin <the task's own branch>` only, with the shell inside
the task worktree. It does not cover another branch, `develop`/`main`/`master`,
tags, `--force`, `--force-with-lease`, `--delete`, another remote, `git -C`, or a
`cd` out of the worktree; those stay `ask`, and the
floor still denies force pushes and pushes to protected branches. A profile whose name
starts with neither a role nor a listed name still asks. Seat preflight (#1423,
`internal/wsapi/preflight.go`) checks `steward/policy.yaml`'s `seats:` lists for
`lead` and `validator` profiles on `task.create`, `run.start` (`task_new` /
`task_send`), and `smind profile check <id>`: if a seat is absent from every
policy rule, preflight returns a warning (never refuses) that commands will ask
a human. The policy file stays human-edited.

The shorthand forms of that same push are resolved before matching (#1344):
`git push`, `git push origin HEAD` and `git push -u origin HEAD` are judged as
`git push origin <branch>`, where `<branch>` is the checked-out branch
(`git symbolic-ref --short HEAD`). A bare push also needs its upstream to be
`origin/<branch>` (`git rev-parse --abbrev-ref @{u}`) and the repository's push
configuration to leave that destination alone (no configured `origin` refspec
list, mirror, tag option, follow-tags, `matching` default or another push
remote); a HEAD refspec names origin itself, so only the branch is read.
The flags `-q`, `--quiet`, `-v`, `--verbose`, `-u`, `--set-upstream` and
`--porcelain` do not change the target and are dropped before matching, so
`git push -q origin <task branch>` is allowed like the plain form; any other
flag leaves the segment to the rules as written: `--delete`, `--mirror`, `--all`,
`--tags`, `--follow-tags`, `--prune`, force flags, `+refspec`, `:refspec`, other
branches and renaming refspecs are never allowed, with or without a benign flag
(pinned by `TestPolicyPush_WideningFlags_NeverAllowed`). A word the shell expands
(`git push origin $b`) is never resolved by the engine and stays `ask`.
Resolution runs read-only git with a short timeout, and only when the segment's
directory is inside the task worktree: a `cd` out of it never decides what git
reads. Anything else, a detached HEAD, a missing upstream or any git error stays
`ask` - an error is never an allow. The force floor runs first, on the command
as written, so `--force`, `-f`, `--force-with-lease` and a `+refspec` are still
denied. The audit row records the command as judged, with the resolved target.

### ACP requests: command and path extraction

An ACP permission request (Antigravity, OpenCode and the other built-in ACP providers)
reaches the engine with the command or path read from the tool call's `rawInput`:
`command` or `CommandLine` for a shell call (kind `execute`, or an empty kind with a
command key), `path`, `filePath`, `TargetFile` or `AbsolutePath` for a file write. A
compound command goes through the same parser as every other shell request, and the
floors judge it first. When nothing can be extracted the request still asks (fail
closed) and `smind policy audit` shows the reason (`no command in the tool call` or
`no path in the tool call`).

For partial permission requests, the ACP client recovers omitted `rawInput` and
`kind` from tool-call events with the same session and `toolCallId`. Explicit
request fields take precedence; another call or session cannot supply input.
Only active calls are retained, and prompt completion clears the cache.
The engine judges the full raw command, independently of the permission card's
2,048-byte display limit. This applies equally to OpenCode and native Claude
seats, including floors that match commands after that display limit. Policy
input stays in daemon-only fields. If only a visibly shortened title (ending in
`…` or `...`) is available for an execute call, the request still asks with
`command truncated by provider`; the run log keeps the visible text.

### Redirects

The shell splitter classifies each redirect as `fd-dup` (`2>&1`, `1>&2`,
`>&2`), `/dev/null` (`>/dev/null`, `2>/dev/null`, `&>/dev/null`, or
`< /dev/null`), `file` (a real path), or a heredoc/here-string. Only a file
redirect adds a write path to the segment.

- A segment whose only redirects are fd-dup or `/dev/null` is evaluated like the
  same segment without them, so rules match commands such as
  `go test ./... 2>&1 | tail`.
- A file redirect inside `{worktree}` is a write path inside the worktree. A
  file redirect outside the worktree asks, and the floor still applies.
- Heredocs (`<<EOF`) and here-strings are unchanged: they are not auto-allowed.

### Seat floor

A daemon-owned seat (a task started with a seat profile, such as the
validator or steward seat) resolves requests through its own floor function
before the policy engine and before auto-accept
(`internal/runs/seat_source.go`, `applySeatFloor`). It never parks a request
and writes no policy audit rows; an allow the provider offered no
allow-once option for becomes a deny.

### Validator contract commands

(#1211.) A validator task with an open validation runs the exact test,
command and mutation lines of its contract without asking, after the policy
engine (a `deny` or an explicit `ask` rule still wins) and only when
`permpolicy.ContractCommandFloor` finds nothing outside the task, nothing
unreadable and no git workflow. Each such allow is audited with rule
`validator-contract-command`. `validation.contract.submit` refuses a contract
whose lines would fail that check. See
[orchestration](orchestration.md#contract-commands-run-without-asking-1211).

## Auto-accept never leaves the worktree

(#1259.) Auto-accept (the ACP `autoAccept` toggle, a provider's synthetic
auto-accept mode such as opencode `build+auto-accept` or Antigravity
`full-access`, and claude-native `bypassPermissions`) speeds up routine work
inside the task worktree. It never approves an action that reaches outside the
task, whatever the seat (lead, peer, validator, supervisor) or provider.

One function decides: `permpolicy.AutoAcceptFloor`
(`internal/permpolicy/floor_smind.go`). It is the policy engine's own floor
(`CheckFloor`, `CheckFloorPaths`) plus the host floor ids below, pure and
compiled in, so it works with the engine on or off. `runPermissionDecider.decide`
calls it before the auto-accept shortcut (`internal/runs/autoaccept_floor.go`).
A compound command is split, and a hit in any segment is a hit.

Script arguments are program text, not paths. When the engine resolves the
paths of a segment for `paths.within`, it skips the code of `perl` (`-e`/`-E`,
also attached as in `-0pi -e`) and of `sed` (`-e`/`--expression`, or the first
bare word when no `-e`/`-f` is given). A `sed -f`/`--file` script file is a path
and is checked like any other. The model is deliberately minimal: any other
flag keeps its words as paths, so a miss can only over-ask. File operands such
as `file.go` in `perl -0pi -e 's/a/b/' file.go` are still checked against
`paths.within`, so an operand outside the worktree still asks or is denied by
the floor. The script's content is not constrained by the DSL (and the floor
reads it with its own, unchanged rules); a rule that allows `perl` or `sed` is
therefore only as safe as the files it scopes them to.

| Id | What it stops |
|---|---|
| `no-destructive-outside` | writing, moving or removing files outside the task worktree (the OS temp dir stays writable), and `go clean -cache`, `-modcache` or `-fuzzcache`, which empty caches every worktree shares (`go clean -testcache` passes; the Human trims with `smind cache trim`) |
| `no-install-state` | `~/.smind`, other install state, `kill`/`pkill`/`launchctl` of the daemon |
| `no-replace-binary` | writing to `~/.local/bin` or a file named `smind` outside the worktree, `go install`, `smind update` (`smind update --from-source` is on the human-only CLI table, so it is denied as `no-self-approve` first) |
| `no-daemon-control` | `smind stop`, `serve`, `restart`, `start`, `uninstall`. A throwaway daemon bound with `SMIND_HOME=<elsewhere>` in the same command is not stopped |
| `no-smind-config` | `smind config`, `profile`, `permission`, `policy`, `set-password` and `workspace policy` changes (read verbs pass) |

Under auto-accept it also asks when it cannot judge the request: a truncated or
invisible command, a part of the command that does not parse, `eval`, a write
tool with no path.

What a hit does:

- Engine off: the request parks for the Human like any other. Its
  `permission_request` carries the floor id and reason (`detail.policy`), and a
  `policy_audit` row records the seat, task, run and the redacted command with
  decision `ask` (`smind policy audit`).
- Engine on: a floor hit is a deny, as it always was, audited by the engine.
- claude-native: the CLI decides when to ask, so `permissions.ask` rules for the
  host floor ride on `--settings` in every mode, `bypassPermissions` included
  (`ClaudeHostFloorAskRules`). The decider never auto-approves what the CLI
  escalates. The list includes host-touching installs (`playwright install`,
  `npm install -g`, `brew install`, `pip install`, `go install`, `cargo install`,
  `uv tool install`, ...); in-worktree `bun install` / `npm ci` stay allowed.

No seat is exempt. A supervisor's documented rights are RPCs (chat-send
grants, `task_*`), not shell commands; they never include stopping or starting
the daemon or replacing the binary.

Limits: the floor reads commands, it is not a sandbox. A script the agent wrote
and runs later, a program that runs text from its own source, and a provider
mode where the CLI never asks the daemon (Codex `full-access`) are not seen.

Schema guard: the database carries a schema generation (`PRAGMA user_version`,
`store.SchemaVersion`). `store.Open` refuses a database stamped newer than the
binary knows (`ErrSchemaTooNew`) before it touches it, so an older daemon, such
as the desktop app's bundled one, exits with a clear message instead of running
on a newer database. Binaries built before this guard do not stamp or check.

## Agent questions reach the human

(ADR-0055.) A question an agent asks (Claude's ask-user tool, Codex's
user-input request, an MCP or ACP elicitation) is a first-class **question
request**, not a permission card. `internal/runs/question.go` parks it like a
permission request (same timeout and cancellation cases) but carries a
structured answer.

- Only a human answers: `run.answerQuestion` is human-only, no MCP tool answers.
- Nothing invents an answer. A timeout, a policy, a refusal and a repeat are all
  declines with a note the agent reads.
- Repeat guard: an identical question within 10 minutes, or more than 3
  questions within it, is declined at once.
- A profile's `questions` policy is `ask`, `decline` or `disabled`.
- Secrets are refused, not collected.
- The question shows as an inbox `question` item ([orchestration.md](orchestration.md)).

## Chat send grants (supervisor handoff)

A Human may issue a revocable, same-workspace send grant that binds one supervisor
task/profile to one named target task/chat. The grant authorizes only a
`run.start` follow-up on that chat. The caller must not pick settings: admission
rejects `profileId`/permission-mode/auto-accept/model/thinking-level overrides
and `whenBusy=interrupt|steer`, and requires the target `chatId`. The daemon
resolves the follow-up's settings from the chat's inherited human-authored
profile, or (if none) the chat's most recent run, and records that profile; if
neither exists the send is rejected. Admission allows the send only for an
active matching grant; delivery rechecks the grant before a queued item starts
and cancels it if the grant was revoked. Repeated grant-authorized sends while
the same grant already has a queued item do not duplicate pending work. The
grant does not authorize stop, archive, permission answers, reparenting, or
profile changes.

Human entry points (human-only):
- CLI: `smind permission chat-send create <supervisorTaskId> <supervisorProfileId> <targetTaskId> <targetChatId>`
- CLI: `smind permission chat-send list <targetChatId>`
- CLI: `smind permission chat-send revoke <id>`
- WS API: `chat.sendGrant.create`, `chat.sendGrant.list`, `chat.sendGrant.revoke`.

## Human-only and loopback-only RPCs

The daemon decides who is calling from the connection:

| Connection | Principal |
|---|---|
| local, sent `session.identify` with a run id (`smind mcp serve` does this) | run-scoped: only `RunScopedMethods` |
| local, did not identify | treated as the human |
| relay-served device, or an authenticated web session | its own principal, not local |

`permpolicy.HumanOnlyRPCs` (`internal/permpolicy/humanonly.go`) lists the
methods only a human may call: answering permissions and questions, saved
grants, `inbox.resolve`, heredoc reveals, host and device pairing,
workspace clone, browser settings, `config.set`, `config.reload`, `workspace.policy.set`, `workspace.agentContext.set`, the company profile (`company.profile.set`), writing goals and moving them between states (`goal.create`, `goal.edit`, `goal.setState`, `goal.import`), running a goal's criteria script (`goal.runCriteria`), linking tasks to goals and setting the goal price table (`goal.linkTask`, `goal.unlinkTask`, `goal.setPrices`), releasing a workspace line stop (`line.stop.release`), turning a workspace's merge-queue auto-enqueue on or off (`workspace.autoEnqueue.set`), editing, approving and deleting agent memory (`memory.set`, `memory.activate`, `memory.delete`), trimming the shared Go build cache (`cache.trim`; `cache.usage` also refuses agents), labelling a steward verdict and exporting the review labels (`steward.label`, `review.labels.export`, `smind eval labels`), the Tailscale listener
switch (`daemon.tailscale.set`) and `daemon.setPassword`. Handlers refuse a run-scoped
caller (`refuseAgent`, `refuseRunScoped` in `internal/wsapi`), a test keeps
these methods off `RunScopedMethods`, and the floor rule `no-self-approve`
denies a shell command that names one next to a transport.

Loopback-only: the `server.*` config keys (port, listen address, hostnames)
are returned by `config.get` only to a loopback connection
(`internal/config/allowlist.go`, `LoopbackOnly`), and `config.set`,
`daemon.tailscale.set` and `daemon.setPassword` accept only a direct
loopback, not-proxy-forwarded connection (ADR-0062; every attempt, allowed
or refused, is audited). One accepted exception reaches further
(proposals discussion #1083): the Tailscale listener that
`daemon.tailscale.set` opens is the only non-loopback listener that runs
without a password — only on an address inside the Tailscale ranges
(`100.64.0.0/10`, `fd7a:115c:a1e0::/48`), only while the switch is on, with
the token endpoint serving tailnet peers and Settings warning with a
one-click password while it is ([remote-access.md](remote-access.md)).

Known gap: an agent with a shell runs as the same OS user, can read the daemon
token and can open the socket without identifying, so it counts as the human.
The floor and the CLI's agent-run marker narrow this; they do not close it.
Not built: a per-action human proof (typed password or second-channel
confirmation) for human-only calls (ADR-0056 is a proposal).

## Git hardening

`internal/gitsafe` closes the doors by which repository configuration (which
an agent can edit through the worktree) makes git run a program:

- Human mode (`Args`, `Env`): keeps repo config working but neutralises
  textconv, external diff and fsmonitor.
- Stripped mode (`stripped.go`): used for any git call the daemon starts
  itself; additionally disables hooks, filters, merge drivers, credential
  helpers, askpass, ssh commands, signing programs and pack programs.
  The config scan behind it (`scancache.go`) is cached per directory: the raw
  scan output is reused only while the stat (size, mtime) of the git dir's
  `config`, `config.worktree` and `HEAD`, the common dir's, the global/system
  files and every origin the scan reported is unchanged, for at most 5 s, with
  one in-flight scan per directory. A file written within 2 s of the scan is
  never cached, and a directory with `.gitmodules`, a relative dir or an
  unresolvable git dir always runs the real scan. The overrides are derived
  from the (cached or fresh) raw output by the same code, so decisions are
  identical to an uncached scan.

Claude runs also get git deny rules written into their settings
(`internal/taskrunner/claude_git_settings.go`, `gitrules.go`).

## Secrets

- `internal/securefile` writes secret-holding files (auth token, relay keys,
  MCP configs with credentials) readable only by the current user: mode 0600
  on Unix, a protected DACL on Windows.
- Provider secrets live in the daemon store, resolved at launch
  (`internal/store/provider_secrets.go`, `internal/taskrunner/provider_secrets.go`).
- `internal/secretdeny` builds Claude permission rules that keep built-in tools
  and obvious shell readers away from the daemon's own secrets under one
  `SMIND_HOME`. It is a cheap provider-side defence, not a boundary.
- `internal/learning/redact` redacts audit rows and stored text.
- The `no-secrets` floor rule refuses environment dumps and secret reads.

## Content guardrails (issue #1155, off by default)

An opt-in check on what an agent is sent and on what smind's own tools hand
back to it, in `internal/guardrail`. Detectors are fixed patterns:

- `secrets`: private key blocks, AWS access key ids, GitHub tokens, `sk-` API
  keys, Google API keys, Slack tokens, JWTs.
- `pii`: email addresses, card numbers that pass the Luhn check, US SSNs.
- `injection`: "ignore previous instructions" and its variants, role
  overrides ("you are now an unrestricted ..."), fake system turns
  ("System prompt:", `<system>`), and asks to hide something from the user.

The setting is per workspace or per agent profile (`guardrail_settings`); a
profile's row replaces its workspace's for runs on that profile, and no row
means off. Prompts and tool results have separate modes, `off`, `redact` or
`block`; turning one on with no detectors named gives the recommended set,
`secrets` and `injection` (PII is opt-in, since an email address in a commit
is rarely a leak).

- **Prompts.** `runs.Registry` checks the prompt of every ordinary run once,
  before the run row is stored or the provider starts, on every start path
  (direct, queued delivery, failover). `redact` replaces each match with
  `[redacted by guardrail: <kind>]` and records a session note in the run's
  timeline; `block` refuses the start with the findings and hit ids. System
  runs (compaction, steward, probes) are not checked. A prompt waiting in a
  chat's queue is checked when it is delivered, so the queue row keeps the
  text as typed until then.
- **Tool results.** wsapi checks every result a run-scoped connection (the
  agent's `smind mcp serve` tools) gets back, with the config the run
  resolved at launch: `redact` rewrites the matched strings inside the JSON,
  `block` answers with an error. Either leaves a session note on the run.
  Tools the provider runs itself (its file reads, shell, web fetch) never pass
  through smind and are not checked.
- **Audit.** Each finding is a `guardrail_hits` row: workspace, task, run,
  direction, source (the RPC method or the run's origin), detector, kind,
  location (line and column, or a JSON path), action, and a hash of the
  matched text. The text itself is never stored or repeated in a note or an
  error.
- **Exceptions.** `smind guardrail allow <hitId> [--reason ...]` lets the
  exact string a hit matched through in that hit's workspace, recorded with
  who and why; `smind guardrail revoke <id>` ends it and keeps the row.
- **Cost when off.** With both modes off the prompt is never scanned, and a
  tool result is returned without being encoded twice: the only work is the
  settings read at launch.

`guardrail.set`, `guardrail.allow` and `guardrail.revoke` are on
`HumanOnlyRPCs`, and no `guardrail.*` method is on `RunScopedMethods`, so an
agent can neither turn its guardrail off nor allow what it was blocked on.
It is a heuristic, not a boundary: a detector misses what it has no pattern
for.

## Workspace policy (issue #1137)

Run starts are refused by the workspace's policy at one enforcement point
(`runs.Registry`, every start path). The policy is stored per workspace:
`dataClass`, allow/deny lists for profiles/providers/models, and defaults. A
`trainsOnData` profile/provider is refused outside `open-source` (the floor;
allow lists cannot override it). `workspace.policy.set` and the CLI
`set|clear` are human-only (same gate as `config.set`); agents and run-scoped
callers are refused. MCP `profile_list` reports availability and reason so
agents can pick an allowed profile instead of retrying a refusal.

## Optional users and roles (issue #1299)

Multi-user access control is **opt-in and off by default** (`auth.enabled: false`
in `config.yaml`). When off, single-user behaviour is completely unchanged: no
role checks run, `daemon.info` omits user/role fields, and permission approvals
record no user actor.

When enabled (`auth.enabled: true`, restart required; `internal/auth/roles.go`,
`internal/config/auth.go`), each entry under `auth.users` has a `name`, a
`role`, and a bcrypt `passwordHash` and/or SHA-256 `tokenHash`:

| Role | Allowed surface | Refused |
|---|---|---|
| `read-only` | Read/observation RPCs (`*.list`, `*.get`, `run.logs`, `daemon.info`, `events.subscribe`, `policy.audit`, etc.) | Sending prompts (`run.start`, `task.prompt`), approving/denying permissions, mutating tasks/workspaces/terminals, admin |
| `service-account` | Read-only + automation ops (`task.create`, `task.prompt`, `run.start`, `run.stop`, `workflow.run/start/stop`, `automation.fire`, `tree.post`) | Password login (token-only), permission approvals (`run.respondPermission`, `run.answerPermission`, `run.answerQuestion`), grants, terminals, admin |
| `operator` | Read-only + automation ops + day-to-day task/run/chat/terminal/inbox ops and permission approvals | Daemon/config/provider/account/plugin/profile/policy administration (`config.set`, `daemon.setPassword`, `account.add`, `provider.setSecret`, `workspace.policy.set`, `workspace.delete`, `POST /api/shutdown`, `POST /api/drain`) |
| `admin` | Full access, composed with existing `local`/`strictLocal`, human-only, and permission policy floors | Never weakens existing floors |

- **Enforcement (`internal/wsapi/roles.go`)**: Every registered wsapi handler is
  classified in `methodAccessTable` (pinned by `TestRoleTable_CoversAllHandlers`);
  unlisted methods fail closed to `admin`. Roles compose with—and never
  replace—the human-only RPC table and policy floor.
- **Authentication (`internal/server/direct.go`)**: Human users may log in via
  `POST /api/login` with `{"username", "password"}` for an expiring session
  token, or present a bearer token (`Authorization: Bearer <token>` or
  `smind.bearer.<token>`). Service accounts authenticate with bearer tokens
  only. `GET /api/token` is refused while `auth.enabled` is true.
- **CLI (`cmd/smind/user.go`, `cmd/smind/client.go`)**: Manage users with
  `smind user list|add|remove|set-role|token` (human-only; refused inside agent
  runs by `permpolicy.HumanOnlyCLI`, like `smind update --from-source` and
  `smind cache trim`). Setting `SMIND_TOKEN` authenticates CLI
  commands as that user and enforces role checks on both local-only and
  daemon-backed commands.
- **Approval attribution**: Permission approvals (`run.respondPermission`,
  `run.answerPermission`, saved grants, inbox actions) attribute the decision to
  `user:<name>` on `permission_resolved` events (`run.logs` and live stream),
  `permission_policy_audit.actor`, and grant audit rows.
- **Scope**: No per-user data isolation in this issue; all authenticated users
  share the daemon's workspaces and tasks within their role's capabilities.

## Network and process guards

- WebSocket origin: the upgrader keeps the default same-origin check (a
  request with an `Origin` must match its `Host`); clients offer the `smind`
  subprotocol and a session token as `smind.bearer.<token>`, never in the URL
  (`internal/wsapi/server.go`).
- `internal/shimguard` refuses to spawn a Windows batch shim with an argument
  `cmd.exe` would reinterpret.
- `internal/gate` derives, per provider and model, why a picker row cannot
  run now and the way out; one derivation serves the picker, the non-human
  send guard and the MCP text.
- `internal/realpath` resolves symlinks and junctions (used by the policy's path checks, tested in `internal/permpolicy`).
- **Claude Code Mode kill switch (#1105, #1224)**: Claude Code's experimental Code Mode (`CLAUDE_CODE_EXPERIMENTAL_CODE_MODE=1`)
  executes model-written JavaScript via a `REPL` tool whose auto-mode classifier reviews scripts rather than individual inner
  calls and whose JS/file/MCP calls run outside the shell sandbox. smind explicitly pins `CLAUDE_CODE_EXPERIMENTAL_CODE_MODE=0`
  in the inline `--settings` passed to every `claude-native` run (`internal/taskrunner/claude_git_settings.go`) and in the
  process environment of isolated Claude runs (`internal/taskrunner/isolated.go`), and excludes the variable from the Claude
  launch-env allowlist (`internal/config/provider_env_kinds.go`). Because Claude Code treats a `0` in any layer as an
  override over `1` elsewhere, a user's global `~/.claude/settings.json` or shell opt-in cannot silently alter permission
  prompts or `secretdeny` behaviour in smind-launched runs. Anthropic's CLI `REPL` remains forced off.
- **smind-owned Code Mode (`smind-code`, #1695)**: Profiles can opt into smind's own sandboxed Code Mode (PTC) MCP server
  (`codeMode: true`, off by default) across Claude Agent SDK, Codex, OpenCode, and ACP while keeping
  `CLAUDE_CODE_EXPERIMENTAL_CODE_MODE=0` pinned. `smind mcp code` exposes `code_run`, backed by a fresh per-call pure-Go
  `goja` VM (`internal/codemode`) with no `fs`, `process`, `require`, or network access. Every inner call (`search`, `read`,
  `outline`, `list`, `edit`, `check`) is checked against the worktree root (symlink-resolved), `secretdeny`/permission floor,
  and `permpolicy` under its real tool name (`Read`, `Edit`, `Bash` allow-only), returning generic `refused by the permission policy`
  errors without leaking rule IDs. Output, return values, and errors are scrubbed via `internal/learning/redact` (and guardrail
  when enabled), and capped at 15 s default / 60 s max (enforced via `vm.Interrupt` and subprocess cancellation), 100 host
  calls per script, and 64 KiB combined output. The server name `smind-code` is reserved across all runs.

Unverified: the relay's admission and E2EE checks are not described here; see
[remote-access.md](remote-access.md).

## Agent browser isolation (#1055)

The daemon keeps browser access off by default. Only a local human with the
required role can change workspace settings, clear data or stop a session.
The optional persistent Chromium profile lives in
`$SMIND_HOME/browser/profile-ws-<workspace ID>`. Runs in that workspace
can use its logins. Ephemeral sessions use fresh directories and remove them
on close. See [Agent browser controls](ui.md#agent-browser-controls-1055).

The desktop publishes its loopback proxy port and PID under the local
daemon home's `listeners/` before serving the UI. The daemon's live deny
list reserves the proxy even without a registered preview. Its listener
cache refreshes after 500 ms. An allowlist entry cannot override a reserved
endpoint. A desktop and a daemon using different homes do not share these
listener records.

The macOS child webview has no Tauri IPC handler or app capability. The native
fixture uses an isolated, nonpersistent store. A persistent child requires
a workspace-specific WebKit store on macOS 14 or later. Initial and subsequent
navigations require the same policy callback. New windows also go through
the policy and are always denied to avoid unmanaged popups. Run the hostile
page fixture from `desktop/src-tauri` in a macOS GUI session with
`SMIND_BROWSER_FIXTURE=1 cargo test --locked --test browser_host_fixture`.

Production host registration and connection of the daemon policy to the
child are pending [the trusted transport decision](https://github.com/spacingmind/smind/discussions/1688).
The broker reserves one action at a time for a local desktop host. Losing
that host cancels the assigned action without retrying it in Chromium.
Windows still refuses the per-run pipe. A same-user process can inherit a
chosen parent's job, so Job Object membership alone cannot authenticate it.
