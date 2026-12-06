---
v: 1
milestone: "Event-driven E5 — push and inbox as durable journal consumers (#1274)"
base: origin/develop
planRef: "#1274"
acs:
  - id: AC1
    text: "Push is a durable journal consumer (cursor 'push') with an additive push_outbox migration and restart-safe dedupe on a notification key; a pending notification survives a daemon restart and is delivered exactly once."
    covers: { tests: [TestPush_DedupeSurvivesRestart], mutations: [M1] }
  - id: AC2
    text: "A second push notifier sharing the same push_outbox suppresses duplicate notifications for the same notification key (dedupe is keyed on the notification key, never per notifier)."
    covers: { tests: [TestPush_SecondNotifierSameKey_NoDuplicate], mutations: [M2] }
  - id: AC3
    text: "The inbox is a durable journal consumer (cursor 'inbox') that updates on matching committed events and drops the 2 s periodic poll."
    covers: { tests: [TestInbox_UpdatesWithoutPolling], mutations: [M3] }
  - id: AC4
    text: "Living docs (docs/remote-access.md, docs/orchestration.md, docs/architecture.md) document push notification sources, restart-safe outbox dedupe, and the event-driven inbox without the 2 s poll."
    covers: { commands: [C1, C2] }
  - id: AC5
    text: "Diff review covers EVERY PR file (read each line by line, one-line finding per file). Full file list is in body section 'Diff review files (all 19)'."
    covers: { commands: [C3] }
tests:
  - { name: TestPush_DedupeSurvivesRestart, run: "go test ./internal/push -run '^TestPush_DedupeSurvivesRestart$' -count=1", timeoutSec: 120 }
  - { name: TestPush_SecondNotifierSameKey_NoDuplicate, run: "go test ./internal/push -run '^TestPush_SecondNotifierSameKey_NoDuplicate$' -count=1", timeoutSec: 120 }
  - { name: TestInbox_UpdatesWithoutPolling, run: "go test ./internal/wsapi -run '^TestInbox_UpdatesWithoutPolling$' -count=1", timeoutSec: 300 }
mutations:
  - id: M1
    file: internal/push/notifier.go
    change: "Use in-memory dedupe only by bypassing the durable push_outbox in Notifier.Notify."
    find: '	if n.d.Outbox != nil && in.Key != "" {'
    replace: '	if false && n.d.Outbox != nil && in.Key != "" {'
    expectFail: [TestPush_DedupeSurvivesRestart]
  - id: M2
    file: internal/push/notifier.go
    change: "Key push_outbox deduplication per notifier instance instead of on the shared notification key."
    find: |
      func (n *Notifier) outboxDedupeKey(key string) string {
      	return key
      }
    replace: |
      func (n *Notifier) outboxDedupeKey(key string) string {
      	return n.id + ":" + key
      }
    expectFail: [TestPush_SecondNotifierSameKey_NoDuplicate]
  - id: M3
    file: internal/wsapi/inbox.go
    change: "Restore the 2 s periodic inbox poll."
    find: "	inboxPollPeriod time.Duration = 0"
    replace: "	inboxPollPeriod = 2 * time.Second"
    expectFail: [TestInbox_UpdatesWithoutPolling]
commands:
  - { id: C1, run: "grep -n 'push_outbox' docs/remote-access.md", timeoutSec: 30 }
  - { id: C2, run: "grep -n 'no periodic 2 s poll' docs/orchestration.md", timeoutSec: 30 }
  - { id: C3, run: "gh pr diff 1315 --name-only", timeoutSec: 30 }
writeScope:
  paths:
    - cmd/smind
    - internal/events
    - internal/push
    - internal/store
    - internal/wsapi
    - internal/crash
    - docs
limits:
  budgetUsd: 1
  maxMinutes: 60
---

#1274 (E5 of Discussion #1229, Part of #1225). No UI changes (no frames). Broad test suites are covered by CI.

Validator instructions (required):
- Run ONLY the named tests above (never whole packages / never `go test ./...` / never `task test`). Use the exact run commands as written. If TestInbox hangs on the real home walk, export a clean HOME and TMPDIR in your shell before running the commands (e.g. `export HOME=$(mktemp -d) TMPDIR=$(mktemp -d)`).
- For AC5 diff review, read EVERY file listed below line by line (not just `git diff --stat`). For each file give a one-line finding confirming the change is correct and in-scope (or flag any issue). Do not skip any file; a verdict that skipped part of the diff is not merge-ready.
- Mutations are literal find/replace on the head commit; each `find` occurs once. Apply one at a time, run only its `expectFail` test(s), confirm the named test fails, then revert before the next mutation.

## Diff review files (all 19)

1. `cmd/smind/push_wiring.go`
2. `cmd/smind/serve.go`
3. `docs/architecture.md`
4. `docs/orchestration.md`
5. `docs/plans/active/1274-e5-push-inbox-consumers.contract.md`
6. `docs/remote-access.md`
7. `internal/crash/coverage_test.go`
8. `internal/push/consumer.go`
9. `internal/push/notifier.go`
10. `internal/push/outbox.go`
11. `internal/push/outbox_test.go`
12. `internal/store/migrate.go`
13. `internal/store/schema.sql`
14. `internal/wsapi/fleet_host.go`
15. `internal/wsapi/inbox.go`
16. `internal/wsapi/inbox_perf_test.go`
17. `internal/wsapi/inbox_test.go`
18. `internal/wsapi/server.go`
19. `internal/wsapi/task_tree.go`
