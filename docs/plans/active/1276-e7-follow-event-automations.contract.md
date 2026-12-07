---
v: 1
milestone: "E7 explicit task_follow and smind.event automations (#1276)"
base: origin/develop
planRef: docs/orchestration.md
acs:
  - id: AC1
    text: "task_follow / task_unfollow exist as MCP tools and CLI verbs; task.follow creates an explicit standing follow (origin=explicit) with kinds and follow_until, refreshing one follow instead of duplicating, and task.unfollow cancels it."
    covers: { tests: [TestFollow_Explicit_CreateRefreshes, TestTaskFollow_CreateAndCancel], mutations: [M1] }
  - id: AC2
    text: "An explicit standing follow keeps noticing the target's runs until follow_until passes; the next evaluation then cancels it and enqueues nothing."
    covers: { tests: [TestFollow_Explicit_StandingUntilExpiry], mutations: [M2] }
  - id: AC3
    text: "An explicit follow is suppressed (nothing created, a reason returned) when the follower is archived."
    covers: { tests: [TestFollow_Explicit_ArchivedFollowerSuppressed], mutations: [M3] }
  - id: AC4
    text: "smind.event fires on journal events matching its kind filter: a bare kind matches any detail, kind:detail narrows it, a handoff outcome matches, and a later matching event fires again."
    covers: { tests: [TestAutomation_EventSignal_KindFilter], mutations: [M4] }
  - id: AC5
    text: "One journal event fires an automation at most once, deduped by event id across the audit history even when the cursor is rewound (a replay); with the dedupe window at 0 only the event-id dedupe can catch it."
    covers: { tests: [TestAutomation_EventSignal_DedupeByEventId], mutations: [M5] }
  - id: AC6
    text: "The automation's prompt carries the event payload (task, run, kind, failure kind, handoff outcome and summary) as quoted data, capped at 4 KB."
    covers: { tests: [TestAutomation_EventSignal_PayloadInPrompt, TestEventPayload_Capped], mutations: [M6, M7] }
  - id: AC7
    text: "A smind.event definition needs 1-10 well-formed eventKinds; an empty or malformed filter is refused."
    covers: { tests: [TestEventDef_ValidatesFilter], mutations: [M8] }
  - id: AC8
    text: "Living docs: docs/orchestration.md documents explicit follows and the smind.event trigger, and public-docs/automations.md documents the event signal, its dedupe and the 4 KB payload."
    covers: { commands: [C1] }
  - id: AC9
    text: "Diff review covers EVERY changed file (read each line by line, one-line finding per file). The full list is in the body section 'Diff review files'."
    covers: { commands: [C2] }
tests:
  - { name: TestFollow_Explicit_StandingUntilExpiry, run: "go test ./internal/runs -run '^TestFollow_Explicit_StandingUntilExpiry$' -count=1", timeoutSec: 600 }
  - { name: TestFollow_Explicit_ArchivedFollowerSuppressed, run: "go test ./internal/store -run '^TestFollow_Explicit_ArchivedFollowerSuppressed$' -count=1", timeoutSec: 600 }
  - { name: TestFollow_Explicit_CreateRefreshes, run: "go test ./internal/store -run '^TestFollow_Explicit_CreateRefreshes$' -count=1", timeoutSec: 600 }
  - { name: TestAutomation_EventSignal_DedupeByEventId, run: "go test ./internal/automation -run '^TestAutomation_EventSignal_DedupeByEventId$' -count=1", timeoutSec: 600 }
  - { name: TestAutomation_EventSignal_KindFilter, run: "go test ./internal/automation -run '^TestAutomation_EventSignal_KindFilter$' -count=1", timeoutSec: 600 }
  - { name: TestAutomation_EventSignal_PayloadInPrompt, run: "go test ./internal/automation -run '^TestAutomation_EventSignal_PayloadInPrompt$' -count=1", timeoutSec: 600 }
  - { name: TestEventPayload_Capped, run: "go test ./internal/automation -run '^TestEventPayload_Capped$' -count=1", timeoutSec: 600 }
  - { name: TestEventDef_ValidatesFilter, run: "go test ./internal/automation -run '^TestEventDef_ValidatesFilter$' -count=1", timeoutSec: 600 }
  - { name: TestTaskFollow_CreateAndCancel, run: "go test ./internal/wsapi -run '^TestTaskFollow_CreateAndCancel$' -count=1", timeoutSec: 600 }
mutations:
  - id: M1
    file: internal/store/follows.go
    change: "an explicit follow is stored with the send origin"
    find: "followerTaskID, followerChatID, targetTaskID, FollowOriginExplicit, norm, FollowActive"
    replace: "followerTaskID, followerChatID, targetTaskID, FollowOriginSend, norm, FollowActive"
    expectFail: [TestFollow_Explicit_CreateRefreshes]
  - id: M2
    file: internal/runs/follow.go
    change: "an expired explicit follow is never cancelled and keeps noticing"
    find: "if f.FollowUntil != nil && !now.Before(*f.FollowUntil) {"
    replace: "if false && f.FollowUntil != nil && !now.Before(*f.FollowUntil) {"
    expectFail: [TestFollow_Explicit_StandingUntilExpiry]
  - id: M3
    file: internal/store/follows.go
    change: "an archived follower is followed anyway"
    find: "if follower.ArchivedAt != nil {"
    replace: "if false && follower.ArchivedAt != nil {"
    expectFail: [TestFollow_Explicit_ArchivedFollowerSuppressed]
  - id: M4
    file: internal/automation/source_event.go
    change: "every event matches every filter"
    find: "case f == kind:"
    replace: "case true:"
    expectFail: [TestAutomation_EventSignal_KindFilter]
  - id: M5
    file: internal/automation/engine.go
    change: "event signals fall back to the time-window dedupe (0 here), so a replay fires twice"
    find: "case sig.Kind == KindEvent:"
    replace: "case false && sig.Kind == KindEvent:"
    expectFail: [TestAutomation_EventSignal_DedupeByEventId]
  - id: M6
    file: internal/automation/source_event.go
    change: "the 4 KB cap does nothing"
    find: "for eventPayloadSize(p) > max {"
    replace: "for false && eventPayloadSize(p) > max {"
    expectFail: [TestEventPayload_Capped]
  - id: M7
    file: internal/automation/source_event.go
    change: "the handoff summary is left out of the payload"
    find: 'payload["handoffSummary"] = h.Summary'
    replace: '_ = h.Summary'
    expectFail: [TestAutomation_EventSignal_PayloadInPrompt]
  - id: M8
    file: internal/automation/types.go
    change: "an empty eventKinds filter is accepted"
    find: "if len(d.Signal.EventKinds) == 0 {"
    replace: "if false && len(d.Signal.EventKinds) == 0 {"
    expectFail: [TestEventDef_ValidatesFilter]
commands:
  - { id: C1, run: "grep -q 'task_follow' docs/orchestration.md && grep -q 'smind.event' docs/orchestration.md && grep -q 'smind.event' public-docs/automations.md && grep -q 'task follow' public-docs/cli-reference.md", timeoutSec: 30 }
  - { id: C2, run: "git diff --name-only origin/develop...HEAD", timeoutSec: 30 }
writeScope:
  paths:
    - cmd/smind
    - internal/automation
    - internal/runs
    - internal/store
    - internal/wsapi
    - docs
    - public-docs
limits: { budgetUsd: 3, maxMinutes: 90 }
---

# #1276 (E7 of Discussion #1229, Part of #1225)

Explicit follows and event-triggered automations. No UI changes (no frames).

Validator instructions (required):
- Run ONLY the named tests above (never whole packages, never `go test ./...`, never `task test`). Use the exact run commands as written.
- For AC9 diff review, read EVERY file in the list below line by line (not just `git diff --stat`) and give a one-line finding per file.
- Mutations are literal find/replace on the head commit, each `find` occurring exactly once. Apply one at a time, run only its `expectFail` test(s), confirm the named test fails, then revert before the next.

## Diff review files

Filled at the head commit by `git diff --name-only origin/develop...HEAD`; the command C2 is the source of truth.

## AC trace

Explicit follow (AC1-AC3): store `CreateExplicitFollow` (origin, kinds normalisation, refresh, archive suppression) -> wsapi `task.follow` / `task.unfollow` -> MCP `task_follow` / `task_unfollow` and CLI `smind task follow|unfollow` -> the runs follow consumer's `follow_until` expiry and kinds filter.

Event automations (AC4-AC7): `KindEvent` + `EventKinds` in `internal/automation/types.go` -> `EventSource` reading the journal after `automations.poll_cursor` -> the engine's event-id dedupe -> `BuildPrompt` carrying the sanitized event payload (4 KB cap) -> `wireAutomations` registers the source -> CLI `--event`.

Docs (AC8): `docs/orchestration.md` (Follows table + event trigger), `public-docs/automations.md`, `docs/architecture.md` (journal readers), `public-docs/cli-reference.md`.

## Live scenario

Sandbox daemon (`SMIND_HOME` under the worktree's `.scratch/`), a target chat, an enabled `smind.event` automation on `run.failed:plan_window_exhausted`, one seeded failed run with that failure kind: the queued prompt lands in the target chat exactly once, and a replay of the journal adds nothing. Recorded in the PR body.
