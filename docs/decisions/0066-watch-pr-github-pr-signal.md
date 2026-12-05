# 0066: Watch a pull request — a `github.pr` signal feeding the inbox and an opt-in follow-up run (amendment to ADR-0044)

## Status

**Proposed. Not accepted. No code.** Written 2026-12-01 for the Human to decide. Design step of
[the watch-pr plan](../plans/active/watch-pr.md); nothing is implemented until the Supervisor relays acceptance.

Amends [ADR-0044](0044-automations.md) (automations): its §2.3 already reserves `github.pr` as a later source; this record
specifies it, and extends the automation target with "a prompt on the task that owns the branch". ADR-0044 itself is not edited
while this is Proposed; on acceptance it gets the same kind of one-line amendment note ADR-0062 left in it.

Builds on [ADR-0039](0039-git-pr-state.md) (git/PR state, the forge client, the interest-driven poller and the call budget),
[ADR-0028](0028-account-usage-windows.md) (the call-budget hard rules: single-flight, cache-first, persisted state,
count-asserting tests), [ADR-0045](0045-validator-and-inbox.md) (the derived inbox), [ADR-0056](0056-human-only-rpc-principal.md)
(who "the human" is on the socket — itself Proposed; see [§4](#4-authority-who-may-watch-and-who-may-arm-a-run)), and the git-approvals
posture in [the git-approvals plan](../plans/active/agent-git-approvals.md). The competitive facts are local-only research (the 2026-11-30
competitor study under `docs/research/local/`, never committed; the "watch PR" rows): a reference workbench shipped watch-PR/MR for
checks, reviews and comments with auto-archive-on-merge in 0.17.1; smind has PR panels and checks and no watcher.

## Context

- **A task's PR is forgotten the moment it is opened.** The PR identity is stored (`tasks.pr_number` & co., set by Create PR,
  Start-from-PR or adoption, ADR-0039 §2), and the PR panel and the `task.git` topic are live — but only while a client is
  looking. `internal/gitstate.Poller` is interest-driven: a task is polled only while a `/ws` connection is subscribed to
  `task.git` (and focused with `task.gitFocus`); **zero subscribers means zero forge calls** (ADR-0039 §4). A Lead opens a PR,
  ends its turn, and nobody learns that CI failed.
- **The rails for an unattended starter exist and are proven.** ADR-0044's engine (internal/automation) polls a human-enabled
  signal source under a call budget, applies dedupe, caps, single flight, auto-pause and an audit trail, and starts tasks with
  origin `automation`. Its `github.workflow_run` source already books a 60-of-240 hourly share of the forge budget through a
  separate ledger and respects the 15 s per-repo floor, 10-minute rate-limit backoff and `forge_unauthenticated` suspension.
- **The inbox is derived, never stored.** ADR-0045: items derive on read from real state; only the Human's seen/snooze/resolve
  is stored. A "watch" must fit that model or it becomes a second notification system.
- **The trust posture is settled.** Signal text is untrusted data in a capped JSON envelope (ADR-0044 §7); logs and bodies are
  fetched by the task itself as tool output. Git side effects are gated by the git-approvals posture: `git push`, `gh pr merge`
  and force variants are always-ask in every permission mode except bypass, the MCP server has no PR create/merge/push tool, and
  `task.updatePr` is fast-forward only.

What is missing is the object between them: a **persisted declared interest in one PR** that polls without a client, records
inbox items, and — only where a human armed it — starts one follow-up run on the task that owns the branch.

## Decision

### 1. The object: a watch, with two lanes

A **watch** is one row, task-scoped:

```
pr_watches {
  id            integer
  task_id       integer    -- the task that owns the branch (its pr_number/pr_repo identity)
  workspace_id  integer
  repo          text       -- owner/name, derived from the task's origin, never typed by a client
  pr_number     integer
  created_by    text       -- "human", "relay:<device>", "run:<runId>"
  created_at, updated_at
  -- notification lane
  observed      text       -- last PR snapshot JSON (the gitstate shape: state, checks rollup, review decision, mergeable, head sha)
  cursor        text       -- newest event fingerprint seen
  acknowledged  text       -- newest fingerprint the Human resolved/acted on (inbox derivation compares against this)
  -- poll state (ADR-0028 discipline: restart-safe, no bursts)
  next_allowed_at, consecutive_failures, last_error_code
  -- follow-up lane (an automations row of the new github.pr kind; null while notification-only)
  automation_id integer null
  status        text       -- "active" | "completed" (merged/closed) | "ended" (task archived or unwatched)
}
```

Two lanes, one poller:

- **Notification lane (always on for an active watch).** Poll, publish `watch.pr` events, derive inbox items. Starts nothing.
- **Follow-up lane (opt-in, human-armed).** The watch's `automation_id` names an `automations` row with
  `signal.kind = "github.pr"` and a template whose new field `target` is `task` (the owning task) instead of the implicit
  "new root task" of ADR-0044 §4. Firing queues **one prompt on that task's chat** — the same queue a human's follow-up
  message uses, `whenBusy: queue` — with run origin `automation` and a `[pr watch #<id>]` provenance header on the delivered
  prompt, so the recipient (a Human reading the chat, or an agent task continuing its own work) sees where it came from.

**Lifecycle.** A watch is created on a task that has a PR identity, and ends by: unwatch (human or creator), task archive (a
follow-up needs the worktree; the watch ends, not pauses), or the PR reaching `merged`/`closed` (one final inbox row, then
`completed`). **Hard cap: 20 active watches per daemon** — watch creation can never become a budget drain or a persistence
channel. An agent-created watch is additionally own-task and notification-only ([§4](#4-authority-who-may-watch-and-who-may-arm-a-run)).

Why one object and not "an automation with a PR filter": the notification lane must work with `automations.enabled` off (a
watch is the Human's own declared interest; the thing that switch guards is *starting agents unattended*, and a watch that
only informs starts nothing), while the follow-up lane must sit behind that switch and its human-local enable. Two lanes on one
row keeps one poll loop, one snapshot, one inbox derivation, and one audit family.

### 2. Detection: poll, webhooks, or conditional requests — compared

The constraint is ADR-0044 §2.2's: the daemon listens on loopback, behind a password/E2EE relay or a private network; nothing
reaches it from github.com. The honest options:

| | Latency | Cost | New surface | Fits smind |
|---|---|---|---|---|
| **A. Poll, GraphQL through `internal/ghctx`** (recommended) | one poll interval (default 5 min) | budgeted calls through the existing client, auth and error codes | none | yes: same client, same budget table, works behind NAT and the relay |
| **B. Webhook** | seconds | one delivery per event | a public HTTPS URL, a shared secret, HMAC verification, a new unauthenticated listener, a hosting decision (ADR-0031 still open) | no, in v1; deferred exactly as ADR-0044 deferred it |
| **C. Poll, REST + ETag conditional requests** (`gh api` with `If-None-Match`) | same as A | 304 responses are free (REST) | a second call path beside the GraphQL `gh pr` one; reviews, comments and check rollups live on different REST endpoints, so several conditional calls replace one GraphQL call | the plumbing cost is real and the win is rate-limit points we do not lack at 12 calls/hour |

**Decision: A.** The poll is a new daemon component (a new internal package, house style: injected `Now`, store, forge
provider, event sink; a `Tick()` unit-tested with a fake clock; a thin `Run(ctx, period)` started from `cmd/smind`) — the same
shape as `internal/gitstate.Poller` and the automation engine. It is the only network caller for watches; the follow-up lane's
`github.pr` Source (registered with the ADR-0044 engine) reads the watch poller's snapshot and makes **no forge call of its
own** (asserted by the count tests).

**How one tick polls.** Watched PRs are grouped by repo exactly as `gitstate` groups tasks: **one list call per repo per tick**
(`gh pr list --state open --limit 100 --json number,url,title,state,isDraft,headRefName,headRefOid,baseRefName,isCrossRepository,mergeable,reviewDecision,statusCheckRollup`
— the OpenPRs field set, `prFields` in `internal/ghctx`; the repo's interval is the shortest among its watches). The list carries
the coarse state of every watched PR of that repo. **Only a PR whose coarse state changed** costs one fine call (`gh pr view <n>`
with the reviews and comment fields, the PRDetails path, bounds already enforced by `internal/forge`), which resolves
new-review/new-comment events. A PR absent from the open list costs one final `PR` call to learn merged/closed, then the watch
completes. N watched PRs in one repo cost one call per tick however many there are.

**Budget lane.** Watch calls book their own ledger prefix (`prwatch:`) in the `forge_budget` family, with a ceiling of **30 of
the host's 240 hourly calls** (a third lane, so a noisy watch set can starve neither the `gitstate` PR poller nor the
automations' 60). Rules inherited verbatim from ADR-0039 §4 / ADR-0028: 15 s per-repo floor; single-flight per (host, repo)
(lists) and per PR (details); a call over floor or budget is **not queued and retried** — the snapshot is served with the
existing `stale` vocabulary; backoff doubling on failure (cap 5 min); `forge_rate_limited` (403/429) sets `next_allowed_at`
≥ 10 min or the reported reset; `forge_unauthenticated` suspends the host until `forge.status` sees it authenticated again;
`next_allowed_at` and the failure count persist, start-up is jittered and never bursts; every call has a context deadline; and
the tests **count calls**.

**Cadence.** Default **5 minutes** per watch (the ADR-0044 poll default; floor 2 minutes, set per watch by the Human, capped by
the budget lane). While the owning task has a run in progress, the watch keeps its cadence — CI finishing during a fix run is
exactly the event the single-flight rail will hold until the run ends.

**ADR-0039 "no call without a declared interest":** a watch is the declared interest, persisted. Zero watches = zero calls
(the poller's ticker runs but finds no rows). No client connection is required and none is consulted.

### 3. Events, dedupe keys and the signal payload

A signal is a **transition**, not a snapshot. The PR fields and the fingerprints (the ADR-0044 §6.2 shape, `kind:repo:pr:anchor`):

| Event | Detected from | Fingerprint | Notes |
|---|---|---|---|
| `check_failed` | checks rollup `pending`→`failure` (or `success`→`failure`) | `ghpr:<repo>:<pr>:checks:<headSha>:failure` | re-run of the same head sha that fails again is deduped; a fix push (new head sha) that fails is a new signal, by design |
| `check_passed` | rollup `failure`→`success` | `ghpr:<repo>:<pr>:checks:<headSha>:success` | only after a failure was recorded (the inbox row's "green again" is what clears the failed row) |
| `review` | review decision change, or a new review (fine call) | `ghpr:<repo>:<pr>:review:<reviewId>` | review id is stable per review |
| `comment` | a new review comment or issue-style PR comment (fine call) | `ghpr:<repo>:<pr>:comment:<commentId>` | bodies never enter the payload |
| `conflict` | `mergeable` → `CONFLICTING` | `ghpr:<repo>:<pr>:conflict:<headSha>` | one per head sha |
| `merged` / `closed` | state change (final `PR` call) | `ghpr:<repo>:<pr>:state:<merged\|closed>` | terminal: one inbox row, the watch completes |

A new head sha (a push to the PR) is a **cursor update, not a signal**. Polls that return an unchanged snapshot emit nothing.
Dedupe window default **24 h** (ADR-0044's CI number); terminal states need no window (the fingerprint is unique).

**Signal payload** (data for the template, ADR-0044 §7's envelope): `{repo, prNumber, prUrl, event, headSha, baseRef, checks:
"the failed checks' names, comma-joined, capped", reviewState, reviewAuthor, mergeable}` — every string cleaned and capped at
512 chars, JSON-encoded so it cannot close the envelope; placeholders are scalar validated fields only
(`signal.repo`, `signal.prNumber`, `signal.prUrl`, `signal.event`, `signal.headSha`, `signal.checks`, `signal.reviewState`).
Review bodies, comment bodies and check logs **never** enter the payload, the events, or the audit row: the task reads them
itself (`gh pr view`, `gh run view --log-failed`) as tool output, exactly as the ADR-0044 pilot does for workflow logs.

### 4. Authority: who may watch, and who may arm a run

Written against today's rule (local unidentified connection = the human; relay session = a paired device; run-scoped = agent);
if [ADR-0056](0056-human-only-rpc-principal.md) changes the principal, this table follows it and nothing else moves.

| Caller | `pr.watch` / `pr.unwatch` / list | follow-up enable/disable/edit | why |
|---|---|---|---|
| human, direct local | yes | yes | the arm-er of an unattended starter, ADR-0044 §5's posture |
| relay session (phone) | yes (bounded by the 20-watch cap) | **no** | a watch informs; arming a run accelerates. Same brake/accelerator split as ADR-0044 Q8 |
| run-scoped (agent) | **own task's PR only** | **no** | an agent may declare interest in its own PR and nothing else: not persistence (dies with the task), not a budget drain (cap), never a run |
| a task an automation started | **no** | no | the ADR-0044 refusal list for standing configuration, applied to the `automation` origin |

Concretely: the watch RPCs are new (`pr.watch {taskId}`, `pr.unwatch {taskId}`, `pr.watches`, `pr.watchAudit {id}`); follow-up
enable goes through the existing `automation.*` human-local handlers (the watch's automation row is an automation); **no watch
RPC is added to `RunScopedMethods` except the narrow own-task watch**, the MCP server gains exactly one tool (watch own task's
PR, notification-only) and no follow-up tool, and a test walks the handler map and the MCP catalogue the way `pluginMutating`
does. The follow-up template is validated at enable time exactly as ADR-0044 §5.5 validates templates, including the
unattended-mode refusal (no `autoAccept`/`full-access` unless `automations.allowUnattendedModes: true`, default false).

### 5. The follow-up run: rails, and what it may never do

The follow-up lane is ADR-0044's engine with one different Starter: **queue a prompt on the owning task** (its chat, its
worktree, its branch, its PR identity — all already there; a new root task would re-derive all three and split the history)
instead of creating a task. Every rail is the engine's, with watch-specific defaults:

- **Single flight**: at most one run this watch started is in flight; `waiting_permission` counts as running; a signal that
  arrives meanwhile is recorded `capped (running)`. The owning task being busy with a *human* or agent run is not the watch's
  business — the prompt queues (whenBusy `queue`) — but the hourly cap bounds how many can pile up.
- **`maxRunsPerHour` default 1** (ceiling 4): a CI-fix loop on one PR should run at most once an hour.
- **Dedupe** by the fingerprints above; audit row written **before** the prompt is queued (a crash leaves a visible fire row,
  never a silent loss — ADR-0044 §3's rule, kept).
- **Budget**: the follow-up template's `budgetUsd` is charged against the **owning task's tree budget** (it is the tree the run
  lands in; ADR-0041 A5's admission rules apply unchanged, honest limit stated there: the tree budget refuses launches, it does
  not kill the Lead's own run — the wall clock is the hard stop, default 45 min).
- **Auto-pause** after 3 consecutive failed follow-up runs, visible reason, human `resume` only (ADR-0044 §6.3).
- **Audit**: the `automation_audit` row gains a nullable `watch_id`; every signal evaluation is recorded (fire, deduped,
  capped, paused, failed), payload capped at 4 KiB, same 90-day retention and housekeeping.

**What a follow-up run may do:** read the PR (its own `gh pr view`, `gh run view --log-failed`), reproduce, commit, push the
task branch (a fast-forward `task.updatePr`, or its own `git push` under its permission mode), open or update its PR, comment,
and report. **What it may never do:**

1. **Never force-push.** `task.updatePr` is fast-forward-only by construction; the git-approvals posture makes
   `push --force`/`-f`/`--force-with-lease` always-ask in every mode except bypass; the template validation refuses
   bypass-equivalent modes unless the Human set the file-only `automations.allowUnattendedModes` opt-in.
2. **Never merge.** `gh pr merge` is always-ask in every mode except bypass; the MCP server has no merge tool; smind itself
   merges nothing (WORKSPACE_PROTOCOL: a Lead never merges).
3. **Never approve itself or touch standing configuration.** The `automation` origin is refused wherever an agent origin is
   refused (`refuseRunScoped`-style checks, the seat policy, the tree budget admission, human-only RPCs); a permission request
   raised by a follow-up run waits for a human exactly like any other run and blocks further firings while it waits.
4. **No auto-approval by smind, ever** (ADR-0044 §4, unchanged).

Honest limit, stated so nobody assumes more: the boundary is the permission mode, as everywhere in smind. An agent's own shell
can still reach `git push --force` or `gh pr merge` if its mode lets Bash through without asking; the always-ask posture, the
template-mode validation and the `[pr watch]` provenance header are the rails, not a sandbox. ADR-0044 said the same about
permission modes and it stays true here.

### 6. Inbox, events, storage, surfaces

- **Inbox**: a new derived kind `pr` (ADR-0045's model — nothing stored but the Human's seen/snooze/resolve). The inbox
  service gains a watches provider that reads `pr_watches` and the observed/acknowledged cursors. An item derives while the
  newest unacknowledged change is present; **resolve advances the acknowledged cursor**; an item leaves on its own when it no
  longer derives (CI green again — the `check_passed` event clears the failed row; merged and acknowledged; watch ended).
  Attention: high for `check_failed`, `review` with `changes_requested`, `conflict` and `merged` (a merge decision is the
  Human's); the rest normal. The web groups it under a new **Pull requests** group; the phone shows the same rows.
- **Events**: `watch.pr` (`{watchId, taskId, prNumber, event, headSha}` — ids and enums, no text), registered in
  `knownTopics`. Push (ADR-0040) only for attention=high events; a green re-run or a plain comment is never pushed.
- **Storage**: the `pr_watches` table above, `automation_audit.watch_id`, nothing else. `pr_watches` rows for ended watches are
  kept (audit lineage) and pruned with the audit retention.
- **CLI**: `smind pr watch <taskId>`, `smind pr unwatch <taskId>`, `smind pr watches`, `smind pr watch-audit <taskId>`;
  follow-up enable rides `smind automation enable` on the watch's automation row. `--json` everywhere.
- **Web**: the Watch toggle on the PR chip's hover card and the PR panel header (state, cadence, stale reason); the inbox row;
  the follow-up form (template, rails with defaults, the unattended-mode refusal surfaced) on the watch's own small panel.
  Light and dark, 1280 and 390, screenshots in the PR.
- **Phone**: watch/unwatch (bounded), the inbox rows, the `merged` push. No follow-up anything from a relay session.

## What we are NOT doing

- No webhook listener, no inbound port, no new unauthenticated surface (B above, deferred with ADR-0044 §2.2's reasoning).
- No forge but GitHub (ADR-0039's v1 shape; the wire stays forge-neutral so a second forge is an implementation, not a
  redesign).
- No auto-archive on merge, no auto-merge, no auto-push of any kind: the watch informs and (opt-in) asks the owning task to
  work; the merge and archive decisions stay human.
- No watching arbitrary PRs without an owning task in v1 (the object is task-scoped; widening it is a later, small decision).
- No review bodies, comment bodies or log lines in prompts, events or the audit payload — ever.
- No agent-armed, relay-armed or automation-armed follow-up; no watch RPC for a task an automation started.
- No second notification system: the inbox is the surface; the watch adds a derived kind, not a stored queue.

## Consequences

- One new poller component and one new store table (+ one nullable audit column); the automation engine gains a source kind
  and a target variant; the inbox gains a derived kind and a provider; two events; a handful of RPCs and CLI commands; one
  narrow MCP tool.
- A third forge-budget lane (`prwatch:`, 30 of 240) beside `gitstate` and `automations:`.
- The `automations` template model gains `target: task` (the fire path fans out to "new root task" and "prompt on task");
  every authority check that already special-cases the `automation` origin covers the new target unchanged.
- The follow-up depends on the owning task staying live: archiving ends watches, and that is a visible, audited end, not data
  loss (the PR identity and the audit rows remain).
- Nothing runs and nothing is polled until a human or an agent task creates a watch; the follow-up lane additionally needs
  `automations.enabled` and a human-local enable.

## Questions for the Human

Five real decisions; the recommendation binds if you accept "as recommended". The short form is also in the plan's
"Decisions for the Human".

### 1. Detection

- (a) **Poll via the forge client** (GraphQL `gh pr` fields, one list call per repo per tick, fine call on change), 5-minute
  default, own 30-of-240 budget lane.
- (b) Webhooks now (public URL, secret, new listener).
- (c) REST + ETag conditional requests (free 304s, several calls per PR, new plumbing).

*Recommendation:* **(a).** No hosting decision, no new surface, behind NAT and the relay, same client and error codes; 12 calls
an hour per repo is far inside the budget. (c) buys rate-limit points we do not lack; (b) is ADR-0044 §2.2's deferred case.

### 2. Does the notification lane need `automations.enabled`?

- (a) **No**: a watch is a persisted declared interest; zero watches = zero calls; the 20-watch cap and the 30-of-240 lane
  bound it. Only the follow-up lane (runs) sits behind the ADR-0044 switch.
- (b) Yes: any background forge polling counts as an automation and needs the global switch.

*Recommendation:* **(a).** The switch's job (ADR-0044 §5.4) is to guard unattended agent starters, and the notification lane
starts nothing; requiring it would make the inbox feature unusable without arming the scary one. (b) is defensible if you want
one switch for every background poller — say so and the watch turns into pure automations.

### 3. Who may create a watch, from where

- (a) **Humans local and over the relay, plus an agent's own task** (MCP tool, own task, notification-only, dies with the
  task); follow-up enable local-human-only.
- (b) Local humans only (the phone watches nothing).
- (c) Anyone including agents on any task's PR.

*Recommendation:* **(a).** The phone watching its PRs is half the value; the agent case is the Lead-opens-PR-and-waits loop;
(b) wastes the relay, and (c) is persistence and budget exposure — refused.

### 4. Follow-up target

- (a) **A prompt queued on the owning task** (origin `automation`, `[pr watch]` header, whenBusy queue, tree budget of that
  task).
- (b) A new root task, ADR-0044's shape.
- (c) Both, per template.

*Recommendation:* **(a).** The worktree, branch, PR identity and conversation are already on the owning task; a new task
re-derives them and splits history. (c) is scope creep until someone needs it.

### 5. Inbox shape

- (a) **A derived `pr` kind**: resolve advances the acknowledged cursor; items that stop deriving leave on their own; push only
  attention=high.
- (b) Stored notification rows (a queue that can drift, restart-lose or duplicate — exactly what ADR-0045 deleted).
- (c) No inbox rows; push notifications only.

*Recommendation:* **(a).** It is ADR-0045's model applied to a new source; (b) reintroduces the drift class; (c) loses the
web surface and the badge.
