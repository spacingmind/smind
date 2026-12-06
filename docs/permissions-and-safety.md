# Permissions and safety

What decides whether an agent's action runs, who may answer, and which
hardening the daemon applies. Related: [orchestration.md](orchestration.md),
[workspaces.md](workspaces.md), [remote-access.md](remote-access.md),
[architecture.md](architecture.md), [glossary.md](glossary.md).

Principle: smind never decides by itself that a tool call is safe. The
provider's own permission mode is the boundary; smind's deterministic policy
can only deny or defer to a person (ADR-0019).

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
orchestrating agent may not pick one on its own. Modes switch mid-session
(`task_set_mode`, `smind task` CLI, the web composer).

## Permission requests

When a provider asks to run a tool, the registry (`internal/runs/registry.go`)
parks a pending request, publishes `permission.pending`, records
`permission_request` / `permission_resolved`, and resolves on:

- a human answer (`run.respondPermission`; `smind task approve|deny`; the
  inbox `permission` item),
- the timeout (5 minutes by default; resolution `timeout`, a deny that is never
  reported as a human denial: claude-native gets a "timed out, not a human
  denial" message; ACP and Codex only take an option, so for them the run log
  and the run's `expiredPermissions` count carry the fact),
- provider cancellation or run stop.

Visibility: a pending request sends one `permission.pending` event, which the
web card and the push notifier consume (push is deduplicated per request id).
After a request expires it leaves the pending views, so the run status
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
  `no-add-all`, `no-self-approve`, `no-catastrophic`. The floor runs over every
  segment of a shell command, even when the command did not fully parse.
- **Policy file** (`load.go`): rules with `allow` / `deny` / `ask`, capped in
  size and list length; an invalid file runs as floor + ask, never partially.
  A Bash `allow` always counts as mutating and needs a path scope.
- **Saved grants** (`grantable.go`, `internal/runs/grants.go`): a person may
  save an allow for an `ask` in classes (`readonly` inspection, no opt-in; `runner`, commands that run
  project-defined code such as make or go test, only with an explicit opt-in on
  that grant). The daemon picks the class from compiled lists. Creating and revoking grants is human-only.
- **Audit**: each decision writes a redacted audit row (`engine.go`).

### A Lead pushes its own branch

A routine `git push origin <task branch>` by a Lead needs no human once the
Human opts in with the `lead-push-own-branch` rule from `smind policy init`
(ADR-0047 §2; the rule is the Human's, smind never writes the policy file).
Set `seats:` to the exact names of the Lead profiles you run. The rule is
narrow: `git push origin <the task's own branch>` only, with the shell inside
the task worktree. It does not cover another branch, `develop`/`main`/`master`,
tags, `--force`, `--force-with-lease`, `--delete`, a bare `git push`, `HEAD`,
another remote, `git -C`, or a `cd` out of the worktree; those stay `ask`, and the
floor still denies force pushes and pushes to protected branches. Seat names are matched
exactly, so a Lead profile missing from `seats:` still asks.

### Seat floor

A daemon-owned seat (a task started with a seat profile, such as the
validator or steward seat) resolves requests through its own floor function
before the policy engine and before auto-accept
(`internal/runs/seat_source.go`, `applySeatFloor`). It never parks a request
and writes no policy audit rows; an allow the provider offered no
allow-once option for becomes a deny.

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
workspace clone, browser settings, `config.set`, `config.reload`, `workspace.policy.set`, the Tailscale listener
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

## Workspace policy (issue #1137)

Run starts are refused by the workspace's policy at one enforcement point
(`runs.Registry`, every start path). The policy is stored per workspace:
`dataClass`, allow/deny lists for profiles/providers/models, and defaults. A
`trainsOnData` profile/provider is refused outside `open-source` (the floor;
allow lists cannot override it). `workspace.policy.set` and the CLI
`set|clear` are human-only (same gate as `config.set`); agents and run-scoped
callers are refused. MCP `profile_list` reports availability and reason so
agents can pick an allowed profile instead of retrying a refusal.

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

Unverified: the relay's admission and E2EE checks are not described here; see
[remote-access.md](remote-access.md).
