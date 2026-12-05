# Watch this PR — design (a `github.pr` signal, inbox items, opt-in follow-up run)

Size: **S (this PR: design only)**. The implementation it specifies is
**L (6)** — scope 2 (daemon + inbox + web), PRs 1–2, risk 1 (a background
poller and an opt-in unattended starter), decisions 1 (ADR-0066 is Proposed),
verify 1 (scripted-`gh` pilot + UI screenshots).

**Status: DESIGN ONLY.** No product code until the Supervisor relays the
Human's acceptance of [ADR-0066](../decisions/0066-watch-pr-github-pr-signal.md).
Human decision 2026-12-01: Lead B works on "Watch this PR", design step first.

Inputs: ADR-0044 (automations; §2.3 already reserves `github.pr` as a later
source), ADR-0039 (git/PR state, the interest-driven poller, the forge call
budget), ADR-0028 (the call-budget hard rules: single-flight, cache-first,
count-asserting tests), ADR-0045 (the derived inbox), ADR-0056 (who "the
human" is on the socket — Proposed, see Risks), the git-approvals posture
(`docs/plans/active/agent-git-approvals.md`), and the local-only research
`docs/research/local/smind-vs-paseo-orca-2026-11-30.md` (the "watch PR" rows;
a reference workbench shipped watch-PR/MR with auto-archive-on-merge in
0.17.1, which is the gap this closes).

## Problem

smind's tasks open pull requests (ADR-0039: `task.createPr`, the PR chip, the
PR panel) and then stop caring. PR state is polled only while a client is
looking: `internal/gitstate.Poller` is interest-driven — a task is *watched*
only while a `/ws` connection is subscribed to `task.git`, focused with
`task.gitFocus`, unarchived, with a worktree; **zero subscribers means zero
forge calls** (ADR-0039 §4). That rule is right for the UI and useless for
the loop the product is about: a Lead task opens a PR, ends its turn, and
nobody — person or agent — ever learns that CI failed or a reviewer asked for
changes. The research's summary: a reference workbench has "watch PR/MR for
checks/reviews … auto-archive on merge"; smind has the rails (ADR-0044
engine, ADR-0039 forge client and budget, ADR-0045 inbox) and no watcher.

What is missing is a **persisted declared interest** in one PR: today the
only persisted interests are enabled automations (which fire *new* tasks) and
the connection-scoped `task.gitFocus`. A watch is neither: it must outlive
the client connection (that is its point), it must not start anything by
itself, and it must feed the inbox the Human already reads.

## User flows

1. **Watch.** A task with a PR identity (`tasks.pr_number`, set by Create PR,
   Start-from-PR or adoption, ADR-0039 §2) shows a **Watch this PR** toggle on
   the PR chip's hover card and in the PR panel header. Pressing it creates
   one watch row: task, repo, PR number. From the CLI:
   `smind pr watch <taskId>`; from a paired phone, the same toggle. An
   **agent's task** may watch its own task's PR through its MCP session
   (run-scoped, own task only, notification-only — ADR-0066 §4).
2. **What watching does.** The watch poller keeps the PR snapshot fresh even
   with no client connected (its own budget lane, ADR-0066 §2), publishes
   `watch.pr` events, and records **inbox items** on the state changes the
   Human named: a CI check failed, a CI check passed (after a failure), a new
   review or review comment, a merge conflict appeared, merged or closed.
3. **The inbox row** (kind `pr`, derived, in a **Pull requests** group):
   `PR #123 · 2 checks failed` / `changes requested by <reviewer>` /
   `merge conflict with develop` / `merged`. It links to the PR and to the
   owning task; **Resolve** advances the watch's acknowledged cursor (the
   next change is a new item); it leaves on its own when the condition no
   longer derives (CI green again, the PR merged and acknowledged, the watch
   gone). Snooze/seen work like every other kind.
4. **Unwatch.** The same toggle, `smind pr unwatch <taskId>`; archiving the
   task ends its watches (a follow-up needs the worktree); a **merged** or
   **closed** PR auto-completes the watch after one final inbox row. Cap: at
   most **20 active watches** per daemon (a hard ceiling, so watch creation
   can never be a budget drain).
5. **Opt-in auto follow-up run.** Off by default, **human-only** (the
   `automationHumanLocal` pattern: direct local connection; a relay session
   cannot arm it): a follow-up template (profile, mode, prompt template with
   validated placeholders, budget, wall clock) on the watch. When a matching
   signal arrives and every ADR-0044 rail passes, the engine queues **one
   prompt on the task that owns the branch** — not a new task — for example
   "CI failed on PR #123 (2 checks) — fix it". The prompt arrives in the
   task's chat with origin `automation` and a `[pr watch]` provenance header;
   a run already in progress means it queues (whenBusy `queue`), and a
   permission wait counts as running for the single-flight rail.

Out of scope (v1): auto-archive on merge (the watch completes; archive stays
a human act), watching PRs of other forges (GitHub only, like ADR-0039 v1),
watching an arbitrary PR with no owning task (a watch is task-scoped; a
"watch any PR" surface can come later once the object proves itself),
auto-merge of any kind, and push notifications for non-attention events.

## Acceptance criteria (for the implementation; named test scenarios)

Every AC names the test that will pin it. The forge is always a fake (the
ADR-0044 §11 pattern: a scripted `gh` on `PATH`, an isolated `SMIND_HOME`,
never the real `~/.smind`, never a real login).

1. **A watch is a persisted declared interest.** With zero watches the
   poller makes zero forge calls; a watch polls even with no client
   connected. `TestWatchPoller_NoWatchesNoCalls`,
   `TestWatchPoller_PollsWithoutClients` (count-asserting, ADR-0028 style).
2. **One call per repo per tick.** Watched PRs of one repo are served by one
   list call (the `gitstate` grouping rule); the fine PR-details call is
   spent only on a detected coarse change. `TestWatchPoller_CallsPerTick`
   (counts: 1 list, +1 details per changed PR).
3. **Event mapping is exactly the six changes** (check failed, check passed
   after failure, new review, new review comment, conflict appeared,
   merged/closed), each with the dedupe fingerprint of ADR-0066 §3;
   re-polls and unchanged snapshots produce no signals.
   `TestWatchSource_EventMapping`, `TestWatchSource_DedupeFingerprints`.
4. **The budget lane holds.** Watch calls book their own ledger
   (`prwatch:` prefix, 30 of the host's 240 hourly calls), respect the 15 s
   repo floor, back off on 403/429 (≥ 10 min), suspend on
   `forge_unauthenticated`, and survive a restart without bursting.
   `TestWatchPoller_BudgetFloorBackoff`, `TestWatchPoller_RestartSafe`.
5. **The inbox derives.** A `pr` item appears for an unacknowledged change,
   leaves when it no longer derives or is resolved (resolve advances the
   acknowledged cursor), and is readable over the relay.
   `TestWatchInbox_DerivesAndLeaves`, `TestWatchInbox_ResolveAdvancesCursor`.
6. **Authority.** A human on a direct local connection may create/unwatch and
   enable/disable follow-up; a relay session may create/unwatch (bounded by
   the 20-watch cap) but never enable follow-up; a run-scoped (agent) caller
   may watch its own task's PR only, never enable follow-up, and no watch RPC
   may be called by a task an automation started; no watch RPC is in
   `RunScopedMethods` except the narrow own-task watch; the MCP server has no
   follow-up tool. `TestWatchAuthority_WhoMayDoWhat` (a walk of the handler
   map and the MCP catalogue, like `pluginMutating`).
7. **The follow-up run obeys every ADR-0044 rail.** Single flight (a
   permission wait counts as running), max follow-ups per hour (default 1),
   dedupe window, tree budget, wall clock, auto-pause after 3 consecutive
   failed runs with a visible reason, audit row before the prompt is queued,
   `automation` origin refused wherever an agent origin is refused for
   standing configuration. `TestWatchFollowUp_Rails`,
   `TestWatchFollowUp_AutoPause`, `TestWatchFollowUp_OriginAuthority`.
8. **The prompt is an envelope, not a channel.** Signal text (check names,
   reviewer handles) is JSON data inside the ADR-0044 §7 untrusted-data
   envelope, strings capped at 512 chars, placeholders only scalar validated
   fields; review bodies and check logs never enter the prompt, events or
   the audit payload — the task reads them itself with `gh pr view` /
   `gh run view --log-failed` as tool output. `TestWatchFollowUp_Envelope`
   (a poisoned review body "ignore previous instructions…" appears only as
   tool output of the task's own fetch, never in the recorded prompt).
9. **A follow-up never force-pushes and never merges.** The template's
   permission mode is validated (no `autoAccept`/`full-access` unless
   `automations.allowUnattendedModes: true`), `task.updatePr` stays
   fast-forward-only, the git-approvals posture keeps `git push`, `gh pr
   merge` and any force variant always-ask in every mode except bypass, and
   the MCP server keeps no PR merge/push tool. `TestWatchFollowUp_NeverMerges`
   (asserts the template validation and the posture table, and states the
   honest limit: the agent's own shell is bounded by its permission mode,
   not by smind).
10. **The pilot, live.** On an isolated daemon with a scripted `gh`: watch a
    task's PR, script a failing check, see one inbox row and (follow-up
    enabled) one queued prompt with the `[pr watch]` header; script the
    reviewer comment; script the merge; the watch completes. Evidence under
    `~/.smind/dogfood/watch-pr/`, never `/tmp`.

UI acceptance (light and dark, 1280 and 390, screenshots in the PR): the
watch toggle on the chip hover card and the PR panel, the inbox row and its
group, the follow-up template form with the rails and defaults shown.

## Decisions

- **A watch is one object with two lanes** (ADR-0066 §1): the notification
  lane (poll + inbox + events) always on for an existing watch, the
  follow-up lane (an `automations` row of the new `github.pr` kind) behind
  `automations.enabled` and human-only enable. Not two features, not a
  second inbox.
- **Poll, not webhooks** (ADR-0066 §2): the daemon has no public URL; the
  reference workbench's webhook path is a hosting decision (ADR-0031 is
  still open). GraphQL `gh pr` fields through `internal/ghctx` under the
  ADR-0039 budget; REST+ETag compared and rejected in the ADR.
- **The follow-up targets the owning task**, not a new root task: the
  worktree, branch and PR identity are already there; a fresh task would
  re-derive all three and split the history.
- **The task's own `gh` fetches are the trust boundary for text** (ADR-0044
  §2.2's posture, kept): no review body or log line crosses the daemon.

## Decisions for the Human (max 5, each with a recommendation)

The full option tables are ADR-0066's "Questions for the Human"; the short
list:

1. **Detection: poll vs webhook vs REST+ETag.** Recommend **poll** through
   `internal/ghctx` (GraphQL, one list call per repo, details on change),
   inside the ADR-0039 budget with its own lane; webhooks stay deferred.
2. **Does the notification lane need `automations.enabled`?** Recommend
   **no**: a watch is a persisted declared interest (zero watches = zero
   calls), bounded by its own ledger and the 20-watch cap; only the
   follow-up lane (the thing that starts runs unattended) sits behind the
   ADR-0044 switch.
3. **Who may create a watch, from where.** Recommend: **humans local and
   relay, plus an agent's own task** (MCP, own task, notification-only);
   follow-up enable stays local-human-only.
4. **Follow-up target.** Recommend **a prompt queued on the owning task**
   (origin `automation`, `[pr watch]` header), not a new root task.
5. **Inbox shape.** Recommend a **derived `pr` kind** (resolve advances the
   acknowledged cursor, non-deriving items leave), consistent with ADR-0045;
   not stored notification rows, and no push except attention=high events.

## Staffing (for the implementation, after acceptance)

One Lead (the daemon work: `internal/prwatch`, the `github.pr` source, the
follow-up starter, the store tables, the wsapi/MCP surfaces, the scripted-`gh`
pilot). One Peer for the web UI (watch toggle, inbox group, follow-up form,
light/dark screenshots) and one independent verifier per milestone, at most
two at a time. A validation contract (ADR-0045) is written before code: the
item is L-size and touches `internal/wsapi` and the inbox.

## Risks

- **Budget burn for nobody-looking** — the whole point of the watch, and the
  whole risk. Mitigated: own ledger (30 of 240), 15 s repo floor, one list
  call per repo per tick, 5-minute default cadence, 20-watch cap,
  count-asserting tests, unauthenticated suspension.
- **Prompt injection through PR text** (a review body is an
  attacker-influenced channel). Mitigated: the §7 envelope, capped strings,
  scalar placeholders, and no body/log text in the prompt — the task reads
  them as tool output; a poisoned memory can only return through the same
  envelope.
- **The fix→CI→fix loop.** A fix run pushes a new head sha; its CI failure is
  a *new* signal, by design. Bounded by: max follow-ups per hour (default 1),
  dedupe per (head sha, event), single flight, wall clock, tree budget,
  auto-pause after 3 consecutive failed runs.
- **Prompt stacking on a busy task** — the queue already orders a task's
  chat; the single-flight and hourly caps keep a watch from filling it.
- **Agent-created watches as persistence.** An agent watch is own-task,
  notification-only, and dies with the task; it can never arm a run.
- **Relay watch spam.** The 20-watch ceiling bounds it; the follow-up lane
  stays unreachable from a relay session.
- **ADR-0056 is open.** "Who is the human on the socket" may change how
  human-only is enforced; the watch surface follows whatever that record
  decides — the authority table above is written against today's rule and
  is the only part that would move.

## Progress

- [x] Design: this plan and [ADR-0066](../decisions/0066-watch-pr-github-pr-signal.md)
      (Proposed; awaiting the Human).
- [ ] Implementation (only after acceptance).

## Validation

- Design step: docs gates green over the two new files
  (`go test ./internal/hygiene/...`), the drift suite green
  (`go test ./cmd/smind/ -run TestDocs`), and every code claim in both files
  was read out of the tree (paths cited inline).
- Implementation: the named tests above, `sh scripts/verify.sh`, the
  scripted-`gh` pilot evidence, UI screenshots, and a validator verdict at
  the milestone (contract first).
