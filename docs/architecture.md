# Architecture

smind is one Go daemon (`cmd/smind`, default `127.0.0.1:4648`) that serves the API, the model proxy and the embedded web UI
from a single binary (ADR-0001). Every client, local or remote, talks to that daemon over one WebSocket API.

```
 web UI / desktop / mobile / CLI / MCP
              |  WebSocket (/ws)  -- direct, or bridged through the relay
              v
        smind daemon (cmd/smind)
   server -> wsapi -> runs / workspace / routing / fleet
              |
         SQLite (smind.db, WAL)
```

## The daemon

| Piece | Path | Role |
|---|---|---|
| Entrypoint | `cmd/smind` | `serve` runs the daemon; the other subcommands (`task`, `account`, `profile`, `relay`, `host`, `mcp`, `provider`, `config`, `doctor`, …) are thin clients of a running daemon |
| HTTP server | `internal/server` | `/healthz`, `/api/token`, `/api/login`, `/api/shutdown`, `/api/drain`, `/ws` and the embedded UI |
| Embedded UI | `internal/server/dist` | the built web bundle, embedded with `//go:embed`, served on `/` |
| WebSocket API | `internal/wsapi` | JSON RPC and server-pushed events (below) |
| Config | `internal/config` | `$SMIND_HOME/config.yaml` (default `~/.smind`); listen address, relay, fleet and limits |
| Auth | `internal/auth` | token and password session auth for HTTP and `/ws` |

`server.listen` defaults to loopback. A non-loopback address (LAN, Tailscale, `0.0.0.0`) is an explicit opt-in validated in
`internal/config`.

## Domain model

Workspace → Space → Task → Chat → Run. Tables live in `internal/store/schema.sql`.

- **Workspace** — a project folder (a git repo, or a plain folder without a worktree, ADR-0063). Code in `internal/workspace`.
- **Space** — a grouping of tasks inside a workspace.
- **Task** — a unit of agent work; tasks form trees (`internal/tasktree`) with a per-tree budget.
- **Chat** — a conversation inside a task; a task can hold several, and a chat can be forked.
- **Run** — one agent turn: its status, usage, stop reason and structured events (`run_events`), driven by `internal/runs`.
  `runs.carry_mode` records how its provider session began (`native`, `summary` or `none`, #1147) and
  `runs.carried_seed` the summary text it was given, if any.
- **Agent profile** — a named launch configuration (provider, model, prompt, permissions) stored in `agent_profiles`
  (`internal/profiles`).
- **Chat compaction** — `chat_compactions` (#1151): one row per compaction of a chat (summary, the seed text delivered
  once to the next run, turns summarised and kept, size, omitted counts, the replaced `agent_session`, and
  `seed_used_at` / `restored_at` / `superseded_at`). A view over the chat's history: `runs` and `run_events` are never
  touched, and rows cascade with the chat. See [orchestration.md](orchestration.md#chat-compaction-issue-1151).

## Store

`internal/store` owns `smind.db`, a SQLite database opened through the pure-Go driver. Every connection runs
`journal_mode=WAL` and `synchronous=NORMAL`, `busy_timeout(5000)`, `foreign_keys(1)` and `_txlock=immediate` (ADR-0034).
A clean shutdown checkpoints the WAL. A database on a network filesystem keeps the rollback journal and logs a warning;
`SMIND_SQLITE_JOURNAL=delete|wal` forces either mode. Schema changes are additive and applied at open
(`internal/store/migrate.go`), including the per-workspace SQLite FTS5
knowledge index (`knowledge_chunks`, `knowledge_chunks_fts`,
`knowledge_index_state`; see `docs/workspaces.md`). Never copy `smind.db` alone while the daemon runs: back it up with `VACUUM INTO` or the
sqlite3 `.backup` command (see `docs/homelab.md`).

## WebSocket API

`GET /ws` upgrades to a WebSocket served by `internal/wsapi`. The same connection code runs over a browser socket and over a
relay-bridged data channel through the `Transport` interface in `internal/wsapi/conn.go`.

- **Requests** carry an `id` and a method; responses carry the same `id` with `result` or `error`.
  A handler may stream events correlated to its request before the terminal response.
- **Events** are notification messages with no `id`: `{"event": {"topic", "seq", "payload"}}`. A client calls
  `events.subscribe` / `events.unsubscribe` with topic names (`task.status`, `run.status`, `permission.pending`, lifecycle
  topics for tasks, chats and profiles, and more) (ADR-0005, ADR-0009).
- **Per-connection caps** (#1374): heavy reads (`task.diff`, `task.fileDiff`, `task.files`, `run.logs`, `task.searchIndex`,
  `file.read`) run at most 4 at a time per connection and identical in-flight (method, params) requests share one
  computation. `task.diff`, `task.fileDiff` and `run.logs` cut their result at 8 MB and set `truncated: true`; `file.read`
  refuses a file over the read cap with `too_large`. Each write has a 10 s deadline: a peer that stops reading is
  disconnected. Run and terminal attach queues are bounded (512 events / 1 MiB); on overflow the backlog is dropped and the
  consumer gets a `resync` event to refetch.
- **One row per event** (#1722): `run.attach` / `task.prompt` (live frames, `runEventFrame`) and `run.logs`
  (`toRunLogEvent`) send the same row for the same recorded event, so a note a run records mid-turn (a session that
  could not be resumed, a failover, a browser grant) shows up live and not only after a reload. A session note is a
  `chunk` whose text is its own blockquote paragraph on both wires; clients that print or concatenate chunks
  (`smind task send`, `smind task wait`, the web and native timelines) show it inline. `done` is the one row a stream
  never sends: it ends with the terminal result. `TestRunEventFrameMatchesRunLogEvent` fails when an event type is
  handled by only one of the two.
- **Delivery** is live-only on the wire (no payload replay), and a client can resume from the journal: see "Client resume"
  below, which replaces the ADR-0005 live-only rule for journaled topics. Each connection has a bounded queue (256); overflow drops the oldest event and emits a
  synthetic `event.dropped` so the client refetches. With the default `events.busFromJournal: false`, `seq` is per connection
  and a client re-derives state with list RPCs after a reconnect. With the flag on, see "Live bus from the journal" below:
  `seq` is the journal seq and overflow sends `resync`. With the flag off, or on an older daemon, a client that reconnects
  re-reads everything (the pre-E2 behaviour).
- **Principals**: some methods (grants, links, secrets) are human-only and refused to agent callers
  (`internal/permpolicy`, `internal/wsapi`).
- **Content guardrail** (#1155, off by default): with a run's tool-result guardrail on, `conn.dispatch` passes each
  run-scoped result through `toolGuard.check`, which redacts matched strings or answers with an error, records a
  `guardrail_hits` row and notes it on the run. Outbound prompts are checked in `runs.Registry.registerAndDrive`. See
  [permissions-and-safety.md](permissions-and-safety.md#content-guardrails-issue-1155-off-by-default).

## Event journal (E0 of the event-driven core)

Follows (E3), a consumer of this journal, and the `smind.event` automation source (E7), which reads it
through a per-automation cursor, are described in [orchestration.md](orchestration.md#follows) and
[orchestration.md](orchestration.md#automations).


Every committed run, task, space, workspace and chat state transition also appends one row to the `events` table
(`internal/events`, `internal/store/journal.go`), so a later reader can see a change the live bus missed. In this stage the
journal is **dual-written beside the notifier hooks** and nothing reads it to feed the bus: the wsapi topics, payloads and
timing are unchanged (the bus is fed from the journal in E1).

- **What is journaled**: the kinds in `internal/events/kinds.go` (`run.status`, `run.failover`, `task.status|created|updated|
  archived|deleted`, `chat.created|updated|archived|queueUpdated`, `workspace.created|deleted`, `space.created|deleted`).
  Each kind carries its wake policy (`wake`, `digest` or `silent`) and the wsapi topic it will publish on. A row has a global
  `seq`, a ULID `id`, the workspace/task/run/chat ids and a JSON payload of at most 2 KB (ids and the changed value; readers
  re-read the tables). Hidden system tasks are not journaled, as the notifiers drop them. Permission and question prompts have
  no committed state yet and join in a later stage.
- **Outbox rule**: the store method that commits the change appends the journal row in the **same transaction**
  (`writeJournaled`). A rollback removes both; a crash after the commit leaves both. A transition costs its own write plus one
  journal insert, in one commit.
- **Dispatcher**: one reader goroutine reads `seq > cursor` for each registered consumer, woken by a non-blocking commit signal
  (a channel of one) and a 5 s fallback timer. A consumer's cursor (`event_consumers`) advances in the **same transaction** as
  the consumer's effect, so a crash redelivers exactly the uncommitted batch. Durable consumers registered in E5 (#1274):
  `push` (`push_outbox`, restart-safe dedupe) and `inbox` (event-driven `inbox.changed` without the 2 s poll). The
  `smind.event` automation source (E7, #1276) reads the journal too, but through one cursor per automation
  (`automations.poll_cursor`) rather than a dispatcher consumer, so each automation sees each event once.
- **Retention**: events are kept for `events.retentionDays` (default 7) and at most `events.maxRows` (default 50000); the
  dispatcher prunes at start and hourly. A consumer whose cursor falls below the retention floor gets
  `ErrResyncRequired` (or its `ResyncRequired` hook) and is never skipped silently.
- **Queue delivery (#1218)**: a run started from a chat queue item records `runs.queue_item_id`. Redelivery marks the item
  delivered when a run already carries it, and daemon start reconciles any such item, so one queued prompt never runs twice.

## Live bus from the journal (E1)

`events.busFromJournal` (default `false`, live-reloadable with `config.reload`) changes where live events come from. Off, the
notifier hooks of the domain packages publish straight to the bus, as before. On:

- **Where events come from.** The topics of the journal's kinds (`run.status|failover`, `task.*`, `chat.*`, `workspace.*`,
  `space.*`) are published by a dispatcher consumer (`wsapi.bus`, its own cursor) from committed journal rows. The notifier
  hooks stay in place but skip those topics, so each transition reaches a connection once. The consumer publishes after the
  cursor commit, so a crash in that gap skips the batch for the live bus only (the journal still has it).
- **Payloads are rebuilt, not replayed.** A journal row is ids plus one scalar. The consumer re-reads the current tables and
  builds the same wire payload the notifier would (same builders, same filters: purpose runs and hidden system tasks are
  dropped). Topic names and payloads are byte-identical to the off path; intermediate states collapse to the latest state
  (several `run.status` rows of one run in a batch publish once). So **resume (E2) means invalidate and refetch by id**, not
  payload replay.
- **What `seq` means.** A journaled event carries its journal `seq`: global, increasing across topics, not per connection. An
  event with no journal row (`permission.pending`, `question.*`, `profile.*`, `account.*`, `provider.updated`, ...) still
  publishes directly and carries `seq: 0`, meaning live-only and not resumable, until a later stage journals it.
- **Overflow** sends `{"topic": "resync", "seq": N, "payload": {"seq": N, "count": C}}` instead of `event.dropped`, where `N`
  is the last journal seq written to that connection (resume after it). Clients still dispatch `resync` as `event.dropped` to
  their refetch listeners and also resubscribe from `N` (see "Client resume").
- **Flipping the flag** at runtime starts the consumer at the journal head (older rows are never replayed) and, when turning off,
  first drains the rows committed while on. A transition committed in the instant of a flip can be seen by neither path or
  both; clients refetch on the `config.updated` event that follows a reload.

## Client resume (E2)

Client resume replaces the ADR-0005 live-only rule for journaled topics: a client that slept or lost its socket asks the
daemon what it missed instead of refetching everything. ADRs stay frozen; this section is the current rule.

- **Request.** `events.subscribe {topics, afterSeq?}`. The answer is `{topics, journal, seq}`: `journal` says the connection's
  `seq` values are journal seqs (the flag is on), `seq` is the journal head at subscribe time. Both are absent or false on the
  per-connection-counter path, where `afterSeq` is ignored and the client falls back to a full re-read.
- **Resume, not replay.** Because payloads are rebuilt from the tables (E1), the daemon does not replay payloads. When
  `retention floor <= afterSeq <= head` it queues ONE notification in order with the live events:
  `{"topic": "resume", "seq": head, "payload": {"fromSeq", "seq", "changes": [{topic, workspaceId?, taskId?, runId?, chatId?, spaceId?}]}}`.
  `changes` lists, by id and de-duplicated, the journal rows after `afterSeq` that match the subscribed topics.
- **Resync.** `afterSeq` below the floor (pruned rows), above the head (a replaced database) or more than 5000 rows behind gets
  `resync {seq: head, count: 0, reason: "floor" | "tooMany"}` instead.
- **Client.** The web client keeps the last applied journal seq per daemon (per query cache). On a reconnect it sends
  `afterSeq`; the cache refetches only the keys the `changes` touch (`web/packages/ui/src/lib/query/resume.ts`), plus the keys
  of topics that are not journaled yet (`seq: 0`, live-only until E4), which cannot be resumed and re-read their own keys. A
  `resync` with a reason re-reads the keys every journaled topic feeds. There is no blanket invalidate. A hole in the seq
  stream is not a loss signal (filtered and coalesced rows never reach a connection); loss is `resync` or a reconnect.
- **Relay.** The relay carries frames opaque, so `afterSeq` and the `resume`/`resync` notifications pass through unchanged;
  `RelayConnection` also tracks the last seq and resubscribes with `afterSeq` after its own reconnect, and `RelaySocket`
  forwards `resume` and the `resync` meta to the UI's `WsClient`.

## Clients

| Client | Path | Notes |
|---|---|---|
| Web UI | `web/packages/ui` | React + Vite, bun workspace in `web/`; embedded in the daemon, also built for the hosted web client |
| Relay clients | `web/packages/relay-client`, `web/packages/relay-web` | browser-side relay transport and E2EE; see `docs/remote-access.md` |
| Desktop | `desktop/` | Tauri shell that bundles the UI and can supervise a local daemon (`desktop/src-tauri`, `desktop/daemon-client`) |
| Native macOS (trial, #1720) | `macos/` | SwiftUI/AppKit app beside the Tauri one, with the same features, for a daemon on the same Mac or elsewhere; see `macos/README.md` |
| Mobile | `mobile/` | Expo app, Expo Router screens in `mobile/app`, reaches a daemon through the relay |
| CLI | `cmd/smind` | subcommands call the daemon API |
| MCP server | `cmd/smind` (`smind mcp`) | exposes task, run, review and host tools to agents |

## Agents and providers

A run launches an agent through a provider runner (Claude, Codex, or an ACP agent over `internal/acp`). The provider
registry, API-key accounts and CLI usage windows are in `docs/providers.md`. Permission requests pass through the policy engine
(`internal/permpolicy`) before they reach a human.

On a Linux host with `runs.memoryMax`/`runs.swapMax` set (off by default, #1141), `internal/memscope` starts each run turn's
agent process, and each terminal's shell, through `systemd-run --user --scope` with those caps, so a runaway run is killed
alone (`memory_limit`) instead of the host's OOM killer taking the daemon. How to enable it is in `docs/homelab.md`.

## Relay

`internal/relay` lets a phone or browser reach a daemon that has no public address: an outbound daemon link, device admission
and pairing, and end-to-end encryption the relay cannot read. It is documented in `docs/remote-access.md`.

## Fleet: connected hosts (ADR-0048, off by default)

With `fleet.enabled: false` (the default) none of this exists at run time: no host key, no `fleet.*` method, no table
row. The schema is created by migration either way, so enabling later never reopens the store.

- **Host key** (`internal/fleet/identity`): an Ed25519 seed in `$SMIND_HOME/fleet/host-key`, mode 0600 through
  `internal/securefile`, created lazily the first time fleet is enabled. It is separate from the relay's X25519 key and from
  device keys. `hostId = base32(SHA-256(pub))[:26]`, the same derivation as a device id. A missing file is created; an
  unreadable, corrupt or group/world-readable one stops fleet and is never regenerated or chmodded.
- **Registry** (`internal/fleet/registry`): one pairing creates one host row and two directed links, each an *outbound*
  record (may I call this peer) or an *inbound* record (may it call me, plus the grant I hold for it). The initiator's
  outbound is on and its inbound is off; the responder's inbound is on only after a human approves with at least one write
  workspace. The default reverse grant is read-only with 0 agents, 0 wall seconds and $0. A grant is validated on every
  write; no peer-facing method can write one.
- **Tables** (`internal/store`): `fleet_hosts`, `fleet_links`, `fleet_audit` (one row per cross-host call on each end, 30-day
  retention), `fleet_watches` (durable finish watches), `fleet_idem` (idempotency keys), `fleet_remote_tasks` (caller-side
  mirrors, cache only), plus `tasks.origin_host`, `tasks.origin_trace` and `runs.origin_host` (empty for local work). No table
  models a mesh: a mesh is the reverse toggle on every pair.
- **Write path** (`internal/fleet/serve`, `internal/wsapi/fleet_write.go`): `fleet.task.create|send|stop` and
  `fleet.run.wait` run behind provenance, grant and audit, then ownership (`tasks.origin_host` must be the caller), an
  idempotency lookup (24 h), the per-origin budget (live runs, 24 h cost and wall seconds, counted per origin host across trace
  ids) and a backend that starts the run with the `remote` source (never auto-accept; the policy floor and rules decide every
  request). A sweeper stops remote runs past the grant's wall limit with `stop_reason=wall_limit`. A non-refusal error never
  reaches the peer verbatim, because it can carry a local path.
- **Run watch (E8, #1277)** (`internal/fleet/watch`, `fleet.run.watch`): a fleet link watches a remote run by subscribing to
  the peer's journal with `afterSeq` (the E2 contract) instead of the 500 ms poll. The server returns when a `run.status`
  journal change for the run is observed, on timeout, or on `resync` when `afterSeq` is below the retention floor. The watcher
  persists the journal seq cursor in `fleet_watches.cursor`, resumes from it after a link drop, and does an explicit resync
  (reset cursor, re-read status) on a `resync` response. The hello handshake bumps `fleetV` to 2 and advertises
  `fleet.journal.watch`; an older peer (v1) is accepted and the watcher falls back to the v1 `fleet.run.wait` long poll. A
  remote finish is delivered once to the local follower as a child event with host provenance (`NotifyRemoteChild`).
- **Host targets (#1142)** (`internal/wsapi/fleet_remote_targets.go`, `remote.targets`): the client's "Runs on" picker
  asks which approved hosts a new task may be created on. A host is offered only when its link is connected and its own
  `fleet.info` limits (the grant it holds for this host) include `create`; otherwise the row carries `host_unavailable`
  or `not_granted` and a display reason. It is local-only like every `remote.*` method and not run-scoped. A person's
  `remote.write` create may name `parentTaskId`, an existing local task, so the mirror is filed under it and shows in
  the tree; a run's create is always filed under its own task and is refused a `parentTaskId`.
- **Projects on a host (#1142)** (`fleet.workspace.create`, grant op `project`): a grant may name `project` with
  `projectRoots`, absolute folders on the callee (at most 16, clean, approval refused without one; no default grant names
  the op). The caller sends only a root, which must equal one of them exactly, and one folder name; the callee makes the
  folder directly under that root through the same new-folder path as "Add project", registers it as a workspace and adds
  it to the grant's write and read workspaces, so the caller can then create tasks there. It is idempotent like the other
  writes, audited, and returns no path or OS error text beyond "the folder exists" or "could not be made". `fleet.info`
  limits carry the roots only when the op is granted, `remote.targets` passes them on, and the caller's `remote.write
  {op: "project", root, name, git}` is refused for an agent run: adding a project is the person's act from "Add project".
- **Config** (`fleet.*`, `internal/config`): the switch and the limits. Only a human edit of `config.yaml` changes them; there
  is no environment override.

## Daemon identity and copied images (issue #1140)

`internal/daemonid` owns the list of files that make up a daemon's identity: `relay-keypair.json`, `fleet/host-key`,
`relay-connect.json` (the relay enrolment), `relay-devices.json`, `push-registrations.json`, `fleet-secrets` and the
`instance-id` record, plus the connected-host rows in `smind.db` (`fleet_hosts`, `fleet_links`, `fleet_watches`,
`fleet_idem`, `fleet_remote_tasks`; `fleet_audit` is history and stays).

- **Instance id.** `instance.id`, overridden by `SMIND_INSTANCE_ID`. `smind serve` checks it right after opening the store,
  before anything reads an identity file. Empty: nothing happens. No record yet: the id is written to `instance-id` and
  nothing else changes. Same id: nothing changes. Different id: a reset.
- **Reset.** Copies every present identity file (and a JSON dump of the connected-host rows) into
  `identity-backups/<UTC stamp>/`, writes a new relay key pair and host key into a staging folder (each only if the home
  had one, so a daemon without the fleet never grows a host key), then swaps them in, removes the other identity files and
  clears the connected-host rows. Any failure puts the backed-up files back, removes the backup folder and leaves the
  record unchanged: the daemon logs an error, keeps serving the old identity and tries again at the next start. Only the
  newest five backup folders are kept.
- **`smind identity reset [--yes]`** runs the same reset by hand. It is human-only (`internal/permpolicy` table), refuses
  while a daemon answers `/healthz` on the configured port (or when that cannot be told), asks the human to type `reset`
  unless `--yes` is given, and records the configured instance id when one is set.

## Run tracing (issue #1152)

Structured tracing is opt-in (`tracing.enabled`, default false). `internal/trace` defines a small `Tracer`/`Span` interface with a zero-alloc no-op implementation and a JSONL file exporter (OTLP/HTTP-JSON export is opt-in over `net/http` when `tracing.otlpEndpoint` is set). The interface is shaped so an OpenTelemetry-backed tracer can be swapped in later without touching call sites.

When enabled, each run creates one trace (trace id derived from the run id, no schema change) and records spans for the run, model turn, tool calls, permission waits, and git provenance operations. Span attributes carry safe metadata (provider, model, tool name, status) and never include secrets or prompt text unless explicitly enabled (`tracing.capturePrompts`). Traces are written to `$SMIND_HOME/traces/<runID>.jsonl` and pruned by age/count.

## wsapi request log (issue #1415)

Each dispatched wsapi call writes one JSON line to `$SMIND_HOME/logs/wsapi-requests.jsonl`. The log is enabled by default (`logging.requests: true` in config) and is bounded by size rotation (10 MB per file, 3 files total, active file included).

Fields per line:

- `time` — RFC3339Nano UTC timestamp when dispatch started.
- `method` — the wsapi method name.
- `duration_ms` — wall-clock dispatch duration in milliseconds.
- `outcome` — `ok`, `error`, `panic`, `not_found`, or `gated`.
- `run_id` — the caller run id when the connection is run-scoped; omitted otherwise.

The line never contains request params, result payloads, or any other payload bytes. Writes go through a bounded in-memory queue drained by a single writer goroutine: a full queue drops the line and counts the drop, and a write error never fails or slows the request. On daemon shutdown the queue is flushed before the log is closed.

## Office mode: documents as deliverables (ADR-0049)

Agents' files are first-class results on every transport. Nothing here changes a prompt, tool, permission or store schema.

- **Binary-safe reads** (`internal/files/binary.go`, `internal/wsapi/files_binary.go`): `file.stat` classifies a file from its
  first bytes; `file.readRange` returns one base64 chunk up to the transport ceiling (`daemon.info.files`: 4 MiB direct,
  512 KiB over the relay, 50 MiB per file). Errors never carry an absolute path.
- **PDF preview** (`web/packages/ui/src/components/pdf-preview/`): a PDF is read in chunks and handed by `postMessage` to a
  separate viewer page in a sandboxed `<iframe>` with no network access.
- **Interface mode**: `coding` or `office` is a client-only preference stored in the browser and never sent to the daemon. In
  office mode tool cards collapse to one plain line.
- **Deliverable cards**: after a run, files the run wrote (and workspace-relative paths in the final message) that exist, have
  an allow-listed extension and were written during the run get a card (at most 6 per run). A card opens nothing by itself.
- **Open in app** (`desktop/src-tauri/src/open_path.rs`): the desktop command canonicalises the path, requires a regular file
  inside the workspace root with an allow-listed extension, and opens it without a shell.

## Import boundaries (issue #1411)

`internal/hygiene/import_boundaries_test.go` enforces, via an AST scan of non-test
sources, that load-bearing packages do not grow dependencies on the transport
layer. The forbidden edges (each with a written reason) are:

- `internal/steward` must not import `internal/wsapi` or `internal/server`
- `internal/permpolicy` must not import `internal/wsapi` or `internal/server`
- `internal/validation` must not import `internal/wsapi` or `internal/server`

Existing violations are recorded in
`internal/hygiene/testdata/import-boundaries-baseline.txt` and that baseline can
only shrink: a new edge fails the test naming the edge to remove.

## Plugin engines.smind check

A plugin manifest's `engines.smind` range is checked against the running daemon
version (`internal/plugins/manifest.go`, `semver.go`). `dev` and unparseable
builds skip the check. A `-dev` prerelease build (`x.y.z-dev+sha`, what
develop deploys produce) is compared by its release core `x.y.z`, so
`>=0.15.0` accepts `0.26.0-dev+sha`; any other prerelease keeps the npm rule
(`>=0.14.0` does not match `0.15.0-rc.1`). A plugin installed from
`builtin:*` ships inside the binary and skips the check entirely.
