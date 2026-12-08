---
v: 1
milestone: "Watch a PR: github.pr signal, inbox pr items, opt-in follow-up (#1385)"
base: origin/develop
planRef: docs/orchestration.md
acs:
  - id: AC1
    text: "A watch is persisted: zero watches give zero forge calls, a watch polls with no client connected, and at most 20 watches are active."
    covers: { tests: [TestWatchPoller_NoWatchesNoCalls, TestWatchPoller_PollsWithoutClients, TestWatchStore_CapAndLifecycle], mutations: [M1] }
  - id: AC2
    text: "One list call per repo per tick; the details call is spent only on a coarse change."
    covers: { tests: [TestWatchPoller_CallsPerTick], mutations: [M2] }
  - id: AC3
    text: "Exactly six events map (check failed, check passed after a failure, new review, new review comment, conflict appeared, merged/closed), each deduped by fingerprint; re-polls produce nothing."
    covers: { tests: [TestWatchSource_EventMapping, TestWatchSource_DedupeFingerprints], mutations: [M3, M4] }
  - id: AC4
    text: "The budget lane holds: its own prwatch ledger, a 15 s repo floor, a 10 min backoff on 403/429, a suspend on forge_unauthenticated, and no burst after a restart."
    covers: { tests: [TestWatchPoller_BudgetFloorBackoff, TestWatchPoller_RestartSafe], mutations: [M5, M6, M7] }
  - id: AC5
    text: "A derived inbox pr item appears and leaves (green again, watch ended); resolve advances the acknowledged cursor; it is readable over the relay."
    covers: { tests: [TestWatchInbox_DerivesAndLeaves, TestWatchInbox_ResolveAdvancesCursor], mutations: [M8, M9] }
  - id: AC6
    text: "Authority: no watch RPC on RunScopedMethods except the own-task watch, no follow-up or merge tool in MCP, a relay session may watch but not arm a follow-up, an automation-origin task cannot watch."
    covers: { tests: [TestWatchAuthority_WhoMayDoWhat, TestWatchAuthority_MCPCatalogue], mutations: [M10] }
  - id: AC7
    text: "The follow-up obeys the ADR-0044 rails: single flight, hourly cap, dedupe window, wall clock, auto-pause after 3 failed runs, audit row before the prompt, origin automation with a [pr watch] header on the owning task."
    covers: { tests: [TestWatchFollowUp_Rails, TestWatchFollowUp_AutoPause, TestWatchFollowUp_OriginAuthority], mutations: [M11, M12, M13] }
  - id: AC8
    text: "The prompt is an envelope, not a channel: signal text is JSON data in the untrusted envelope, strings capped at 512 chars, review bodies and check logs never enter the prompt, events or audit (a poisoned review body is fed)."
    covers: { tests: [TestWatchFollowUp_Envelope], mutations: [M14] }
  - id: AC9
    text: "A follow-up never force-pushes or merges: unattended template modes are refused for github.pr, task.updatePr stays fast-forward only, and the MCP catalogue has no merge/push tool."
    covers: { tests: [TestWatchFollowUp_NeverMerges], mutations: [M15] }
  - id: AC10
    text: "Auto-watch: task.createPr creates a notification watch for the task, and the task's followers receive the six events as one coalesced notice."
    covers: { tests: [TestWatch_CreatePrAutoWatches, TestWatch_EventsReachFollowers], mutations: [M16, M17] }
  - id: AC11
    text: "Live pilot on an isolated daemon with a scripted gh: watch a PR, a failing check, a review comment, then the merge; check the inbox rows, the queued prompt and the watch completing."
    covers: { commands: [C3] }
  - id: AC12
    text: "UI: a watch toggle on the PR chip hover card and the PR panel, an inbox Pull requests group, and the follow-up form showing its rails; light and dark at 1280 and 390."
    visual: true
    visualReason: "New toggle, inbox group and form: layout, theme pairs and the 390 px sheet can only be judged from frames."
    covers: { tests: [PrWatch_Toggle, PrWatch_InboxGroup, PrWatch_FollowUpForm], frames: [F1, F2, F3, F4] }
  - id: AC13
    text: "Living docs: orchestration.md, automations.md, the inbox doc and git-and-prs.md describe watches, the github.pr signal and the follow-up."
    covers: { commands: [C1] }
  - id: AC14
    text: "Diff review covers EVERY changed file (read each line by line, one-line finding per file); the list is the output of command C2."
    covers: { commands: [C2] }
tests:
  - { name: TestWatchPoller_NoWatchesNoCalls, run: "go test ./internal/prwatch -run '^TestWatchPoller_NoWatchesNoCalls$' -count=1", timeoutSec: 600 }
  - { name: TestWatchPoller_PollsWithoutClients, run: "go test ./internal/prwatch -run '^TestWatchPoller_PollsWithoutClients$' -count=1", timeoutSec: 600 }
  - { name: TestWatchStore_CapAndLifecycle, run: "go test ./internal/store -run '^TestWatchStore_CapAndLifecycle$' -count=1", timeoutSec: 600 }
  - { name: TestWatchPoller_CallsPerTick, run: "go test ./internal/prwatch -run '^TestWatchPoller_CallsPerTick$' -count=1", timeoutSec: 600 }
  - { name: TestWatchSource_EventMapping, run: "go test ./internal/prwatch -run '^TestWatchSource_EventMapping$' -count=1", timeoutSec: 600 }
  - { name: TestWatchSource_DedupeFingerprints, run: "go test ./internal/prwatch -run '^TestWatchSource_DedupeFingerprints$' -count=1", timeoutSec: 600 }
  - { name: TestWatchPoller_BudgetFloorBackoff, run: "go test ./internal/prwatch -run '^TestWatchPoller_BudgetFloorBackoff$' -count=1", timeoutSec: 600 }
  - { name: TestWatchPoller_RestartSafe, run: "go test ./internal/prwatch -run '^TestWatchPoller_RestartSafe$' -count=1", timeoutSec: 600 }
  - { name: TestWatchInbox_DerivesAndLeaves, run: "go test ./internal/prwatch -run '^TestWatchInbox_DerivesAndLeaves$' -count=1", timeoutSec: 600 }
  - { name: TestWatchInbox_ResolveAdvancesCursor, run: "go test ./internal/prwatch -run '^TestWatchInbox_ResolveAdvancesCursor$' -count=1", timeoutSec: 600 }
  - { name: TestWatchAuthority_WhoMayDoWhat, run: "go test ./internal/wsapi -run '^TestWatchAuthority_WhoMayDoWhat$' -count=1", timeoutSec: 600 }
  - { name: TestWatchAuthority_MCPCatalogue, run: "go test ./cmd/smind -run '^TestWatchAuthority_MCPCatalogue$' -count=1", timeoutSec: 600 }
  - { name: TestWatchFollowUp_Rails, run: "go test ./internal/automation -run '^TestWatchFollowUp_Rails$' -count=1", timeoutSec: 600 }
  - { name: TestWatchFollowUp_AutoPause, run: "go test ./internal/automation -run '^TestWatchFollowUp_AutoPause$' -count=1", timeoutSec: 600 }
  - { name: TestWatchFollowUp_OriginAuthority, run: "go test ./internal/automation -run '^TestWatchFollowUp_OriginAuthority$' -count=1", timeoutSec: 600 }
  - { name: TestWatchFollowUp_Envelope, run: "go test ./internal/automation -run '^TestWatchFollowUp_Envelope$' -count=1", timeoutSec: 600 }
  - { name: TestWatchFollowUp_NeverMerges, run: "go test ./internal/automation -run '^TestWatchFollowUp_NeverMerges$' -count=1", timeoutSec: 600 }
  - { name: TestWatch_CreatePrAutoWatches, run: "go test ./internal/wsapi -run '^TestWatch_CreatePrAutoWatches$' -count=1", timeoutSec: 600 }
  - { name: TestWatch_EventsReachFollowers, run: "go test ./internal/runs -run '^TestWatch_EventsReachFollowers$' -count=1", timeoutSec: 600 }
  - { name: PrWatch_Toggle, run: "bun --cwd web/packages/ui run test src/components/pr-watch/pr-watch.test.tsx -t 'PrWatch_Toggle'", timeoutSec: 900 }
  - { name: PrWatch_InboxGroup, run: "bun --cwd web/packages/ui run test src/components/pr-watch/pr-watch.test.tsx -t 'PrWatch_InboxGroup'", timeoutSec: 900 }
  - { name: PrWatch_FollowUpForm, run: "bun --cwd web/packages/ui run test src/components/pr-watch/pr-watch.test.tsx -t 'PrWatch_FollowUpForm'", timeoutSec: 900 }
mutations:
  - id: M1
    file: internal/store/pr_watches.go
    change: "the 20-watch cap is raised"
    find: "const MaxActivePRWatches = 20"
    replace: "const MaxActivePRWatches = 2000"
    expectFail: [TestWatchStore_CapAndLifecycle]
  - id: M2
    file: internal/prwatch/poller.go
    change: "the details call is spent on every PR every tick"
    find: "if !terminal && coarseChanged(prev, cur) {"
    replace: "if !terminal {"
    expectFail: [TestWatchPoller_CallsPerTick]
  - id: M3
    file: internal/prwatch/events.go
    change: "a steady failing rollup re-emits check_failed on every poll"
    find: "if cur.Checks != nil && cs == forge.ChecksFailure && prevChecks != forge.ChecksFailure {"
    replace: "if cur.Checks != nil && cs == forge.ChecksFailure {"
    expectFail: [TestWatchSource_EventMapping]
  - id: M4
    file: internal/store/pr_watches.go
    change: "events are no longer deduped by fingerprint"
    find: "INSERT OR IGNORE INTO pr_watch_events"
    replace: "INSERT INTO pr_watch_events"
    expectFail: [TestWatchSource_DedupeFingerprints]
  - id: M5
    file: internal/prwatch/poller.go
    change: "the 15 s repo floor is gone"
    find: "repoFloor           = 15 * time.Second"
    replace: "repoFloor           = 0 * time.Second"
    expectFail: [TestWatchPoller_BudgetFloorBackoff]
  - id: M6
    file: internal/prwatch/poller.go
    change: "a rate limit backs off one second instead of ten minutes"
    find: "rateLimitBackoff    = 10 * time.Minute"
    replace: "rateLimitBackoff    = time.Second"
    expectFail: [TestWatchPoller_BudgetFloorBackoff]
  - id: M7
    file: internal/prwatch/poller.go
    change: "the persisted next_allowed_at is ignored after a restart"
    find: "if w.NextAllowedAt != nil && now.Before(*w.NextAllowedAt) {"
    replace: "if false && w.NextAllowedAt != nil && now.Before(*w.NextAllowedAt) {"
    expectFail: [TestWatchPoller_RestartSafe]
  - id: M8
    file: internal/prwatch/inbox.go
    change: "acknowledged events still derive"
    find: "if ev.ID <= w.AckedEventID {"
    replace: "if false && ev.ID <= w.AckedEventID {"
    expectFail: [TestWatchInbox_ResolveAdvancesCursor]
  - id: M9
    file: internal/prwatch/inbox.go
    change: "a green re-run no longer clears the failed row"
    find: "if ev.Event == EvCheckFailed && laterPass(evs, ev) {"
    replace: "if false {"
    expectFail: [TestWatchInbox_DerivesAndLeaves]
  - id: M10
    file: internal/wsapi/pr_watch.go
    change: "an agent may watch any task's PR"
    find: "if id.taskID != p.TaskID {"
    replace: "if false && id.taskID != p.TaskID {"
    expectFail: [TestWatchAuthority_WhoMayDoWhat]
  - id: M11
    file: internal/automation/engine.go
    change: "the hourly follow-up cap is skipped"
    find: "if err == nil && n >= d.Rails.MaxRunsPerHour {"
    replace: "if false && err == nil && n >= d.Rails.MaxRunsPerHour {"
    expectFail: [TestWatchFollowUp_Rails]
  - id: M12
    file: internal/automation/engine.go
    change: "the auto-pause after repeated failures never trips"
    find: "if n >= limit && a.Status != store.AutomationPaused {"
    replace: "if false && n >= limit && a.Status != store.AutomationPaused {"
    expectFail: [TestWatchFollowUp_AutoPause]
  - id: M13
    file: internal/automation/source_pr.go
    change: "the [pr watch] provenance header is dropped"
    find: 'const prWatchHeader = "[pr watch #"'
    replace: 'const prWatchHeader = "["'
    expectFail: [TestWatchFollowUp_OriginAuthority]
  - id: M14
    file: internal/automation/prompt.go
    change: "signal strings are no longer capped at 512 chars"
    find: "const maxSignalString = 512"
    replace: "const maxSignalString = 512000"
    expectFail: [TestWatchFollowUp_Envelope]
  - id: M15
    file: internal/automation/types.go
    change: "full-access is no longer an unattended mode"
    find: 'unattendedModes = map[string]bool{"full-access": true,'
    replace: 'unattendedModes = map[string]bool{"full-access": false,'
    expectFail: [TestWatchFollowUp_NeverMerges]
  - id: M16
    file: internal/wsapi/pr_handlers.go
    change: "task.createPr no longer creates the watch"
    find: "h.autoWatch(p.TaskID)"
    replace: "_ = p.TaskID"
    expectFail: [TestWatch_CreatePrAutoWatches]
  - id: M17
    file: internal/runs/follow.go
    change: "watch.pr events no longer reach followers"
    find: "if e.Kind == events.KindWatchPR {"
    replace: 'if e.Kind == "watch.pr.disabled" {'
    expectFail: [TestWatch_EventsReachFollowers]
frames:
  - { id: F1, surface: "PR chip hover card", state: "Watch this PR toggle off and on", viewport: [1280, 800], theme: [light, dark], harness: "isolated daemon, scripted gh" }
  - { id: F2, surface: "PR panel header", state: "watching, cadence and stale reason shown", viewport: [1280, 800], theme: [light, dark], harness: "isolated daemon, scripted gh" }
  - { id: F3, surface: "inbox", state: "Pull requests group with check-failed and merged rows", viewport: [1280, 800], theme: [light, dark], harness: "isolated daemon, scripted gh" }
  - { id: F4, surface: "follow-up form", state: "rails with defaults, unattended-mode refusal at 1280 and 390", viewport: [390, 844], theme: [light, dark], harness: "isolated daemon, scripted gh" }
commands:
  - { id: C1, run: "grep -q github.pr public-docs/automations.md && grep -q Watching docs/orchestration.md && grep -q Watch public-docs/git-and-prs.md", timeoutSec: 30 }
  - { id: C2, run: "git diff --name-only origin/develop...HEAD", timeoutSec: 30 }
  - { id: C3, run: "go test ./internal/prwatch -run '^TestWatchPilot_ScriptedGh$' -count=1", timeoutSec: 600 }
writeScope:
  paths:
    - cmd/smind
    - internal/prwatch
    - internal/automation
    - internal/inbox
    - internal/runs
    - internal/events
    - internal/store
    - internal/wsapi
    - internal/permpolicy
    - web
    - docs
    - public-docs
limits: { budgetUsd: 4, maxMinutes: 120 }
---

# #1385 watch a PR (Part of #1225)

Persisted PR watches, a `github.pr` signal, a derived inbox `pr` kind and an opt-in follow-up on the owning task.

Validator instructions (required):
- Run ONLY the named tests above (never whole packages, never `go test ./...`, never `task test`). Use the exact run commands as written.
- For AC14 read EVERY file of command C2 line by line, one-line finding per file.
- Mutations are literal find/replace on the head commit, each `find` occurring exactly once; apply one at a time, run only its `expectFail` test(s), confirm the failure, then revert.
- Frames: the Lead captured them under /Volumes/SN7100/Coding/.local/tmp/1385-frames/ (light and dark, 1280 and 390).

## Diff review files

Command C2 is the source of truth.

## AC trace

Store (`pr_watches`, `pr_watch_events`, cap 20) -> `internal/prwatch` poller (one list call per repo, details on coarse change, `prwatch:` ledger) -> event mapping + fingerprint dedupe -> `watch.pr` journal/bus event (followers notice, coalesced) and the derived inbox `pr` kind -> `github.pr` automation source + `target` on the owning task -> wsapi `pr.watch` / `pr.unwatch` / `pr.watches`, MCP `pr_watch` (own task) -> web (toggle, inbox group, follow-up form).
