---
title: CLI reference
description: Every smind command, with the usage text the binary prints.
summary: "This page lists every command of the smind binary, the daemon and command line of sMind, with the usage text the binary prints. It is for people who script or operate smind from a terminal."
order: 10
---

# CLI reference

The `smind` binary is the daemon and the command line. Most commands talk to a
running daemon (start one with `smind serve`). Set `SMIND_HOME` to use another
home directory than `~/.smind`.

## Command summary

This block is generated from `smind --help`. Do not edit it by hand: run
`task docs:cli` to refresh it.

<!-- BEGIN GENERATED: smind --help -->
```text
sMind is the Spacing Mind daemon and CLI.

Usage:
  smind serve [--drain [--timeout <duration>]]            start the daemon (or drain in-flight runs and stop for upgrade)

  smind stop                                              ask the running daemon to shut down gracefully
  smind status                                            which daemon (address, home, config) the CLI talks to

  smind config get [path]                                 show the settable keys as stored (server.*, providers.<id>.defaultModel,
                                                           fleet.enabled, plugins.enabled, learning.enabled, automations.enabled|paused)
  smind config set <path> <value>                         change one (comments kept; fleet.enabled and learning.enabled
                                                           need a restart). Refused inside an agent run; get is allowed
  smind config unset <path>                               restore its default (also refused inside an agent run)
  smind set-password [--password-stdin]                   set the password remote clients log in with
                                                           (bcrypt hash in config.yaml; needed to listen beyond localhost)
  smind user list|add|remove|set-role|token               manage optional users and roles (read-only, operator, admin, service-account)
  smind service install|uninstall|status|start|stop|restart [--system]
                                                           run the daemon under systemd (Linux) or launchd (macOS)
  smind service install [--system] [--home <dir>] [--path <PATH>] [--no-start]
  smind service logs [-f] [-n <lines>]                    tail the daemon's own log (daemon.log)

  smind relay [--listen <addr>] [--data-dir <dir>]        start the self-hostable E2EE relay
  smind relay host new|ls|rm|rotate [<id>]                manage relay hosts (prints a relay:// URL once)
  smind host add|ls|rm|invite|approve|reject|enable-reverse|disable-reverse|rename|test|route|audit   pair and manage connected hosts (needs fleet.enabled)
  smind identity reset [--yes]                            give this copy a new relay and host identity, forget pairings
                                                           (daemon stopped; backs up to identity-backups/; humans only)

  smind workspace create <repoPath> <name> <policy>       register a workspace
  smind workspace ls                                      list workspaces
  smind workspace setup show|set|clear <workspaceId>      worktree setup/teardown scripts
  smind workspace readiness [workspaceId] [--json]        check whether a repo is ready for agents
                                                           [--setup-file F|-] [--teardown-file F|-]
  smind workspace ssh <workspaceId> [set <target>|clear]  run a workspace's tasks on a Linux SSH target without a remote daemon

  smind account add [--base-url <url>] <provider> <label> < credential
                                                           register an API-key account (key from stdin)
  smind account ls                                        list accounts
  smind account rm <id>                                    remove an account
  smind account test <provider>                           check whether a provider looks ready to run
  smind account usage [--refresh] [--json]               plan usage windows from CLI sources

  smind space create <workspaceId> <title>                create a space within a workspace
  smind space ls <workspaceId>                             list a workspace's spaces

  smind task new <workspaceId> <title> [--space <id>]     create a task, optionally scoped to a space
      [--no-worktree] [--profile <id>]                       use scratch cwd, or select a profile’s default worktree mode
      [--ssh-target <target>] [--ssh-claude <cmd>]           run this task on a Linux SSH target
      [--budget <usd>]                                     cap the reported cost of its task tree (root tasks only)
  smind task budget <taskId> [<usd> | --clear]            show, set or clear a root task's tree budget (humans only)
  smind task keep <taskId> [--off]                        never garbage-collect this task's worktree (humans only)
  smind task ls <workspaceId>                              list a workspace's tasks
  smind task tree <workspaceId> | --task <taskId> [--json]  show the task hierarchy with run state, permissions and cost
  smind task send <taskId> <provider> <prompt>            start a run, stream it (Ctrl+C to detach)
                                                           [--chat <chatId>] [--mode <permissionMode>] [--auto-accept]
  smind task runs <taskId> [--chat <chatId>]              list a task's runs, optionally per chat
  smind task chat ls <taskId> [--all]                     list a task's chats (ID, title, provider, archived)
  smind task handoff show <taskId>                        print current handoff note
  smind task chat new <taskId> [title] [--no-seed]        create a chat
  smind task chat fork <chatId> --at <runId> [--seeded]    fork a chat at a finished turn
  smind turn undo <runId> [--dry-run] [--confirm-shared]  restore the files one turn changed (humans only)
  smind task chat rename <chatId> <title>                 rename a chat
  smind task chat archive <chatId>                        archive a chat
  smind task mode <runId> [--auto-accept on|off] [<mode>]  change a live run's permission mode or auto-accept (humans only)
  smind task attach <runId>                                stream a run (Ctrl+C to detach)
  smind task logs <runId> [-f|--follow] [--tail N]        show (or follow) a run's history
  smind task stop <runId>                                  stop a running run
  smind task archive <taskId> [--delete-branch] [--force]  archive a task (shows what it puts at risk first)
  smind task follow <followerTaskId> <targetTaskId>      hear about a task's finished runs without sending to it
      [--kinds run|failure|handoff] [--until <RFC3339>] [--chat <chatId>]
  smind task unfollow <followId> | <followerTaskId> <targetTaskId>  cancel an explicit follow
  smind line status|stop|release --workspace <id>          workspace line stop (pull/refuse new runs; release is human-only)
  smind line report [--since 7d] [--workspace <id>] [--json]
                                                           per-station first-pass rate, rework, wait/work latency and Human touches (read-only)
                                                           stop: --reason <reason> [--halt-runs]
  smind memory list|show|add|edit|approve|delete           review the scoped agent memory (edit/approve/delete are human-only)
  smind knowledge search|rebuild|status                    query, rebuild, or inspect a workspace's knowledge search index
  smind company show|set|clear                             the Human's company profile new chats start with (set/clear are human-only)
  smind goal ls|show|create|edit|stop|export|import        the Human's goals; agents read them, every write is human-only

  smind profile add <name> <provider> [--mode <permissionMode>] [--auto-accept]
      [--thinking-level=<level>] [--model=<model>] [--code-mode=true|false|default]
      [--notes=<text>]                                    create an agent profile
  smind profile ls                                         list agent profiles
  smind profile rm <id>                                    remove an agent profile
  smind profile seed roles [--check | --diff [seat[.field]] | --apply
      [--backup-dir <dir>] [--take <seat>[.<field>]]... [--dry-run]]
                                                           create the missing role-pack seats; --check, --diff
                                                           and --apply sync their fields with the pack

  smind usage [--since <RFC3339>] [--until <RFC3339>]     token usage per run, provider, model, or task
      [--scope runs|all] [--by workspace|task|chat|run|provider|model]

  smind scratch usage|clean [--json]                      scratch disk usage (task temp dirs), or delete closed tasks' scratch

  smind cache usage [--json] [--paths]                    toolchain cache sizes (Go build and module caches, npm, bun, scratch)
  smind cache trim [--budget <size>] [--yes] [--json]     trim the Go build cache to a budget (default 60G; dry run without --yes)

  smind tools [ls|enable|disable] [<id>...]               optional tool sets (goals, memory, validation, ...); all off by default
  smind plugin install <source>                           install a plugin DISABLED and show what it would run
                                                           (a directory, git+<url>@<40-hex sha>, <archive>#sha256=<hash>, or builtin:<name>)
  smind plugin link <dir>                                 use a directory in place (development; never copied or deleted)
  smind plugin list|show|enable|disable|remove|update|reload|logs
                                                           manage plugins (humans only, local only; run "smind plugin" for flags)

  smind automation list|show|create|enable|disable|resume|fire|audit|memory|delete
                                                           signal -> task rules (humans only, local only; run "smind automation" for flags)
  smind workflow save|list|show|delete|start|runs|run|retry|stop
                                                           resumable multi-step pipelines (writes are human-only; run "smind workflow" for flags)
  smind validation contract submit|show, list|show        write a validation contract before code; read validator verdicts
                                                           (run "smind validation" for flags; smind never merges)
  smind eval run|scheduled|ls|show|compare                 agent eval sets; run and scheduled are live actions (humans only; run "smind eval" for flags)

  smind skill ls [--target claude|agents|codex|all]       bundled orchestration skills x targets (installed/modified/missing)
  smind skill install [--target ...] [--force] [name...]  install the bundled skills (explicit; no daemon needed)
  smind skill uninstall [--target ...] [name...]          remove only the files smind installed

  smind learn status|ls|show|approve|reject|pin|unpin|disable|enable|archive|restore|delete|undo|reflect|curate|mode|forget
                                                           manage learned skills and proposals (humans only; run "smind learn" for flags)

  smind policy init|show|test|audit                       permission policy engine: write the template, show rules, explain a command, list decisions
                                                           (humans only; the engine is off until steward.policy.enabled; run "smind policy" for flags)

  smind guardrail show|set|clear|hits|allow|revoke         opt-in content guardrail on prompts and smind tool results
                                                           (set, clear, allow and revoke are for humans; run "smind guardrail" for flags)

  smind permission show --reveal [--index N] <requestId> | --run <runId> --call <toolCallId>
                                                           print one redacted heredoc body elided from a permission card or tool call (humans only)

  smind browser <status|enable|disable|allow add <host>|allow rm <host>|clear> --workspace <id>
                                                           the per-workspace agent browser switch and allowlist (humans only;
                                                           only as strong as the local principal: a local connection that
                                                           does not identify itself counts as the human)

  smind steward review|list|show|cancel                    ask for a read-only review of a task's head commit; read reviews (humans only; run "smind steward" for flags)

  smind push test [<device id prefix>]                    send a test notification to phones registered for push

  smind cooldown ls                                       list providers cooling down after a rate limit
  smind cooldown clear <provider>                         I reset my quota: clear a provider cooldown, retry held runs now (humans only)

  smind run health [--stale <minutes>] [--overdue <duration>] [--json]
                                                           running runs that are stale, overdue or rate-limited (read-only)
  smind runs efficiency <run-id|--profile <id|name>> [--json]
                                                           per-run or per-profile/provider efficiency summary (turns, TTFT, tool splits, cache)
  smind runs prune [--dry-run]                            delete detailed history of finished runs older than runs.historyRetentionDays (humans only)
  smind db compact                                        shrink smind.db after pruning (holds the write lock; humans only)
  smind doctor [--json]                                   check provider session retention (read-only; never edits a CLI setting)
  smind debug memory [--json]                             the running daemon's memory: Go heap, RSS/footprint, run history cache (local only)

  smind model suggest [--kind quick|default|deep] [--free] [--json]   rank models using cached quota
  smind provider update <id> [--models a,b] [--add-models a,b]   edit an instance in config.yaml: its model list, extra models, disallowed tools
      [--disallow T,U] [--inherit-claude-config=true|false]     (humans only; applied live; keys stay on the Providers settings)

  smind update [--check] [--version <v>] [--force]        update this binary to the latest release (SHA-256 verified)
      [--dry-run] [--json]                                 --check only reports; refuses while runs are active unless --force
  smind update --from-source <ref> [--repo <path>]        build a git ref and install it (humans only): back up the binary and DB,
      [--app] [--drain-timeout <duration>]                 drain, swap, restart from a login shell, roll back if unhealthy

Every subcommand except "serve", "skill", "config", "set-password", "user" and "update" talks to a locally running daemon over its
WebSocket API, authenticating with the token the daemon itself wrote to
~/.smind/token (override the home directory with $SMIND_HOME).
```
<!-- END GENERATED: smind --help -->

### task chat fork

`smind task chat fork <chatId> --at <runId> [--seeded]` creates a new chat of
the same task that continues from the end of a finished turn of that chat; the
parent chat is never touched. The default native fork continues the provider's
own session and is offered for Claude chats; `--seeded` works for any provider
but is labelled lossy, because the new session starts from a condensed account
of the earlier turns: the agent knows what was said, not what it did. A fork is
refused while the chat has a running run.

### cooldown

After a rate limit the daemon holds a provider cooldown until the parsed
reset time and keeps `--on-rate-limit=wait` retries waiting until then.
`smind cooldown ls` shows which providers are still cooling down and when
they reset. When you reset your quota by hand, `smind cooldown clear
<provider>` clears the cooldown and retries the held runs now (humans only).

### runs prune

`smind runs prune --dry-run` shows what a retention pass would remove right
now, and both the dry run and the pass report two things: the events of runs
that are deleted whole (runs finished before summaries existed, and runs the
daemon could not convert), and the large tool output of skeleton runs removed
while their summaries stay; `smind runs prune` does it. Only finished runs
older than `runs.historyRetentionDays` are touched, and only those of archived
tasks (a task you have not archived keeps its full history). The run itself,
its cost, its failure reason and its final answer always stay; a run deleted
whole shows a note when opened, and a pruned run's full history can still be
read from the provider's own session while that file exists. The daemon also
runs a pass on its own every day. Humans only: agents and relay phones cannot
call it.

### Provider session retention

`smind doctor` checks how long Claude Code and Codex keep their own session
files. smind can rebuild a finished run's full history from those files, but
the CLI may delete them. smind keeps its own summaries; its copies of large
tool output are removed after `runs.historyRetentionDays` (default 30, 0 =
never). After that, the provider's session is the only source of the full
history, and a CLI that deletes sessions sooner makes it disappear.

`smind doctor` is read-only. It never edits a Claude Code or Codex setting or
file; when a change would help it prints a `fix:` line for you to apply
yourself. With `--json` it prints the findings and the session counts as JSON.

- Claude Code deletes transcripts after `cleanupPeriodDays` days of inactivity
  (default 30, minimum 1). The setting lives in `settings.json` in the config
  directory (`$CLAUDE_CONFIG_DIR`, or `~/.claude`); `settings.local.json` there
  overrides it. Provider instances keep their own directory under the smind
  home. Project settings inside a repository and a managed policy file can
  also set it; `smind doctor` does not check those.
- Codex has no automatic session expiry: sessions stay until you delete them
  with `codex delete`. Archived sessions (in `archived_sessions/`) can still be
  read by smind.

Each finding starts with its level. `[warn]` means the CLI deletes sessions
no later than smind drops its own copies, so older runs lose their full
history; `[info]` is context; `[ok]` needs no action. A warning still exits
with status 0. If the daemon is running, the last line counts how many of
smind's runs still have a provider session that can be read. Sessions that are
already deleted cannot be restored: change the setting, then run `smind doctor`
again.

### db compact

Pruning frees space inside `smind.db` that the daemon reuses, but the file
itself keeps its size. `smind db compact` rewrites it once to hand the space
back to the disk and switches the file to a mode where later passes shrink it
by themselves. It holds the write lock for the whole rewrite (minutes for a
large file), needs free disk of about 1.2 times the file size, and is refused
while any run is running. It never runs on its own.

### debug memory

`smind debug memory` asks the running daemon how much memory it uses and
prints the Go heap, the process size (resident set and, on macOS, the
footprint Activity Monitor shows), and how much finished-run history is kept in
memory against `runs.historyBudgetMB`. Add `--json` for a machine-readable
form. It works only from the same machine; agents and relay phones cannot call
it. For a heap profile, set `debug.pprof: true` (see
[Configuration](configuration.md)), restart the daemon, then:

```sh
curl -H "Authorization: Bearer $(cat ~/.smind/token)" \
  http://127.0.0.1:4648/debug/pprof/heap -o heap.pb.gz
go tool pprof -sample_index=inuse_space heap.pb.gz
```

### provider update

`smind provider update <id>` edits one custom instance in config.yaml:
`--models a,b` replaces its model list, `--add-models a,b` adds models to the
provider's own catalog, `--disallow T,U` names tools the instance may not
call, and `--inherit-claude-config=true|false` shares ~/.claude instead of a
private config directory. An explicitly empty value (`--models ""`) removes
the field; a flag left out leaves it alone (humans only; the daemon applies
the change live, and keys are edited on the Providers settings page).

## Relay

This block is generated from `smind relay --help`.

<!-- BEGIN GENERATED: smind relay --help -->
```text
smind relay — self-hostable E2EE relay server

Usage:
  smind relay [--listen <addr>] [--grpc-web-listen <addr>] [--listen-mux <addr> [--mux-h2c]]
              [--data-dir <dir>] [--max-devices-per-host <n>] [--max-stream-duration <duration>]
              [--open-enrolment] [--trusted-proxy-cidr <cidr>] [--max-hosts <n>]
              [--enrol-per-ip-hour <n>] [--enrol-per-ip-day <n>] [--max-concurrent-per-ip <n>]
              [--unused-host-ttl <duration>] [--idle-host-ttl <duration>]
              [--allowed-origin <origin>] [--no-default-web-origin]
              [--tls-cert <pem> --tls-key <pem>]           start the relay server (default 16 devices per relay host,
                                                           60m max stream duration); --listen-mux serves gRPC,
                                                           grpc-web, and /healthz on one TLS/h2 (or --mux-h2c behind
                                                           a TLS-terminating proxy) listener; --open-enrolment turns
                                                           on the Enrol RPC (off by default); --trusted-proxy-cidr
                                                           (or SMIND_RELAY_TRUSTED_PROXY_CIDRS) names proxies whose
                                                           forwarded client-IP headers are trusted;
                                                           with --tls-cert/--tls-key it serves your CA certificate
                                                           (e.g. Let's Encrypt) instead of a self-signed one
                                                           --allowed-origin <origin> accepts one more browser origin
                                                           on the grpc-web listener (repeatable; the comma-separated
                                                           SMIND_RELAY_ALLOWED_ORIGINS environment variable does the
                                                           same for containers); browsers are otherwise accepted
                                                           only from https://app.spacingmind.com
                                                           --no-default-web-origin drops that default origin,
                                                           leaving only the ones you allowed
  smind relay host new <id> [--method grpc|socket]        enroll a relay host and print a relay:// URL (default method grpc)
  smind relay host ls                                     list enrolled relay hosts
  smind relay host rm <id>                                remove a relay host
  smind relay host rotate <id> [--method grpc|socket]     issue a new secret as a relay:// URL (the old one stops admitting)
  smind relay ban ls [--data-dir <dir>]                   list banned IPs, CIDRs, and relay host ids
  smind relay ban add <ip|cidr|host-id> [--data-dir <dir>]
                                                           ban an IP, CIDR, or relay host id
  smind relay ban rm <ip|cidr|host-id> [--data-dir <dir>] remove an IP, CIDR, or relay host id from the ban list
  smind relay connect [--relay <addr>] [--fingerprint <hex>] [--yes]
                                                           enrol this daemon on a relay with open enrolment (default
                                                           relay.spacingmind.com:443); requires a daemon password and
                                                           consent (--yes skips the prompt)
  smind relay connect [--fingerprint <hex>] <relay-url>   paste one relay:// URL (method=grpc or method=socket; omitted means grpc)
  smind relay connect [--fingerprint <hex>] <address> <host-id> <secret>
                                                           configure this daemon to use a relay
  smind relay offer [--desktop | --web] [--window <duration>] [--max-devices <n>] [--qr] [--png <file> [--force]]
                                                           print a pairing link (and QR code) for a mobile device or the desktop app
                                                           and open a pairing window (default 10m, 1 new device)
  smind relay devices ls [--pending]                      list paired devices (and those awaiting approval)
  smind relay devices approve <id>                        approve a pending device
  smind relay devices revoke <id>                         revoke a device (it is disconnected and cannot return)
  smind relay devices rename <id> <label>                 change a device's label

Device ids accept any unique prefix. With the daemon running, "relay devices"
and "relay offer" go through it; otherwise they edit the device registry file
directly and the change applies when the daemon next starts.

Trusting the relay's certificate: "relay connect" first verifies it like a web
browser would (public CA, matching host name, not expired); if that works nothing
is pinned. Otherwise (a self-signed relay, the default) it shows the certificate
fingerprint and asks you to confirm it, or takes --fingerprint <hex>; it never
pins a certificate silently.

The public host is desktop-only for now. Mobile is not supported on it.
A relay:// URL writes method=grpc or method=socket. No port means 443. The
port is the port of that transport. Choosing WebSocket does not build a
mobile app; it only records method=socket and dials the existing WebSocket.

A relay host is one daemon's mailbox on a relay: a host id plus an admission
secret. ("smind relay workspace ..." is the deprecated name for "smind relay
host ...".) Host changes take effect when the relay restarts.

"smind relay offer --desktop" carries the native gRPC address for a second desktop,
including relay.spacingmind.com:443. Mobile and browser offers still refuse there.

"smind relay offer" prints the pairing link on stdout; on a terminal, or with
--qr, it also draws a QR code on stderr, and --png writes one to a file. Treat
the link like a password: anyone with it can reach this daemon through the
relay; to revoke it, run "smind relay host rotate". Traffic is end-to-end
encrypted; the relay cannot read your code or messages.

The relay is a dumb pipe: it authenticates relay hosts (SCRAM-style
challenge-response) and forwards opaque ciphertext between the daemon and
paired mobile devices. It never sees plaintext. Data lives under
$SMIND_HOME/relay (default ~/.smind/relay): a self-signed TLS
certificate (pin its fingerprint, printed at startup, at pairing time)
and the relay host secret hashes.

"smind relay connect"/"smind relay offer" are the OTHER side: they make
this daemon a client of some relay (self-hosted or not), so "smind serve"
dials out to it in the background and a paired mobile device can reach
this daemon's workspaces through it.

Connecting registers this daemon once with the relay; every paired client sees all of this daemon's workspaces, spaces and tasks; nothing is created in smind.
```
<!-- END GENERATED: smind relay --help -->

### Pair another desktop over a native gRPC relay

After `smind relay connect '<relay:// link from the operator>'`, restart the
daemon if needed and run `smind relay offer --desktop`. For the public relay,
the connection link uses `relay.spacingmind.com:443` and `method=grpc` (port 443
may be omitted in the connection link). Keep the operator’s secret and pinned
fingerprint intact.

Paste the offer into **Settings → Connections** on the second, updated desktop
app and confirm its relay address, daemon key and certificate setting. The
hosting desktop can also create the offer with **Paired devices → Pair a
desktop app**. `--desktop` cannot be combined with `--web` or `--web-url`.

Desktop offers carry the configured native host:port and `method=grpc`, including
on any 443 relay. Older desktop offers with gRPC-web URLs still parse. Mobile
(default) and browser (`--web`) offers keep refusing on the public host with the
existing desktop-only message; self-hosted relays with a WebSocket listener
keep their mobile/browser flow. The approval window and link-secret precautions
are the same for all devices. See [Mobile and relay pairing](mobile-and-relay.md#pair-a-second-desktop-through-the-public-relay).


## Commands the summary leaves out

These commands exist but are not in the summary above. The usage lines are the
ones the binary prints when you run a command with the wrong arguments.

```sh
smind task wait <runId|item:ID> [--timeout <duration>]
smind task permissions <runId>
smind task approve <runId> [requestId] [optionId]
smind task deny <runId> [requestId]
smind task options <runId>
smind task set-option <runId> <configId> <value>
smind task queue ls --chat <chatId>
smind task queue cancel <itemId>
smind profile edit <id> [--name=..] [--provider=..] [every `profile add` flag]
smind profile seed roles [--check | --diff [seat[.field]] | --apply [--backup-dir <dir>] [--take <seat>[.<field>]]... [--dry-run]]
smind mcp serve
smind mcp fast
smind mcp add <name> <stdio|http|sse> [--command <cmd>] [--arg <value>]... [--url <url>] [--env <KEY=VALUE>]... [--header <KEY=VALUE>]...
smind mcp ls
smind mcp rm <id>
smind mcp enable <id>
smind mcp disable <id>
smind relay connect [--fingerprint <hex>] <relay-url>
smind relay connect [--fingerprint <hex>] <address> <host-id> <secret>
smind relay offer [--desktop | --web] [--window <duration>] [--max-devices <n>] [--qr] [--png <file> [--force]]
smind relay devices ls [--pending]
smind relay devices approve <id>
smind relay devices revoke <id>
smind relay devices rename <id> <label>
```

### profile seed roles

`smind profile seed roles` creates the seats the standard role pack defines,
and only the missing ones: a profile you already have or edited is kept as is.
`--check` reports, per seat and per field, whether the stored value is
current, stale (an earlier release's text: safe to update) or customised
(yours), and exits 10 when a seat has an update available. `--diff` (optionally
filtered to one seat or one field) shows the differences. `--apply` updates the
stale prompt fields of untouched seats after saving a backup of every profile
it writes (under the smind home by default; `--backup-dir` chooses where), and
`--dry-run` shows what would change without writing. Customised fields and
capability fields (model, permission mode, rate-limit behaviour) change only
with an explicit `--take <seat>[.<field>]`. A field you cleared (an empty
value) counts as customised, so `--apply` never fills it unasked. The backup is
fsynced but not written atomically: a crash can leave a partial file, and no
write to a profile starts before every backup is on disk. A backup directory
that is itself a symlink is refused, and a second `--apply` in the same second
fails before writing anything (run it again). `--apply` exits 1 when a profile
changed since the check (it is skipped) or a write failed.

### task wait

`smind task wait <runId|item:ID>` blocks until the run is terminal and reports
the outcome in its exit code:

| Code | Meaning |
| --- | --- |
| 0 | The run finished. |
| 1 | Any other error. |
| 3 | The run was stopped. |
| 4 | The run finished at a cap and needs **Continue**. |
| 5 | `--timeout` expired; the run keeps going. |
| 6 | The run failed on a rate-limit class (`plan_window_exhausted`, `transient_429`, `rate_limited`). |
| 7 | The run failed with something a human must fix (`auth_expired`, `model_not_in_plan`). |

### host

`smind host add|ls|rm|invite|approve|reject|enable-reverse|disable-reverse|rename|test|route|audit`
pairs and manages connected hosts. Needs `fleet.enabled: true` and the daemon
running. `<host>` is a host id or its alias. See [Connected hosts](hosts.md).

### cache

`smind cache usage [--json] [--paths]` shows how big the toolchain caches every
worktree shares are (the Go build and module caches, npm, bun and the scratch
root), with how much of each was not reused for 30 and 90 days. It warns when
the Go build cache is above 150 GB. Paths are shown only with `--paths`.

`smind cache trim [--budget <size>] [--yes]` trims the Go build cache down to a
size budget (60G by default), removing the entries reused longest ago. Without
`--yes` it only shows what it would remove. The module cache is never touched.
Only a person can trim: an agent run is refused, and `go clean -cache`,
`-modcache` and `-fuzzcache` are denied in an agent's shell.

### scratch

`smind scratch usage [--json]` shows scratch disk usage (task temp dirs);
`smind scratch clean [--json]` deletes closed tasks' scratch.

### steward

`smind steward review <taskId> [--sha <40 hex>]` asks for a read-only review
of the task's head commit; `steward list`, `show` and `cancel` read and stop
reviews. A review is advice: smind never merges.

### policy

`smind policy init` writes the commented policy template (never overwrites),
`show` prints the engine switch and rules, `test "<command>"` explains what
the engine would decide per segment, and `audit` lists recent decisions. The
engine is off until `steward.policy.enabled` is true. Humans only.

### permission

Permission cards and tool calls show a command's heredoc bodies elided as
`<<TAG [heredoc N bytes]`. `smind permission show --reveal [--index N]
<requestId>` prints one body of a still-pending permission request;
`smind permission show --reveal [--index N] --run <runId> --call <toolCallId>`
prints one from a recorded tool call, live or finished. Secrets in the body
are redacted, each reveal is audited without its content, and it is humans
only.

### push test

`smind push test [<device id prefix>]` sends a test notification to phones
registered for push. It exits 0 only if every phone was sent to.

### update

`smind update [--check] [--version <v>] [--force] [--dry-run] [--json]`
updates the binary to the latest release (SHA-256 verified). `--check` only
reports; it refuses while runs are active unless `--force`.

`smind update --from-source <ref> [--repo <path>] [--app] [--drain-timeout <duration>]`
installs a development build. It resolves the ref in the repository (the
checkout you run it from, or `--repo`), checks it out in a separate build
worktree under the smind home and builds it with `task build`. A failed
build changes nothing. It then backs up the installed binary and the
database (a consistent copy) under the smind home's `backups` folder, drains
the daemon, swaps the binary and starts the daemon again: through the
service manager when one runs it, otherwise detached from a login shell so
it gets your usual environment. If the daemon does not report the new
version, or `smind status` fails, it restores the previous binary and
starts it again. `--app` (macOS) also rebuilds and installs the desktop app,
unless the app is open. Only a person can run it: agent runs are refused.
