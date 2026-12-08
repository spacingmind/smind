---
v: 1
milestone: "go test races 1367"
base: "origin/develop"
planRef: "https://github.com/spacingmind/smind/issues/1367"
acs:
  - id: EVENTS-ORDER
    text: "TestJournal_TransitionCostsAtMostTwoWrites drives its three journal steps in a fixed order (run create before run status before task status), so it no longer depends on Go's random map iteration order, and passes 200 repetitions."
    covers:
      tests: [TestJournal_TransitionCostsAtMostTwoWrites]
      mutations: [M_EVENTS_ORDER]
  - id: SETTLED-WAIT
    text: "The runs test helpers wait for the run.settled journal row, not only the in-memory terminal status, before evaluating follows, because UnnoticedRunsForFollow only counts settled runs. The three tests the issue names pass 50 repetitions under -race."
    covers:
      tests: [TestParentNotify_OptOutAndKillSwitch, TestFollow_Explicit_StandingUntilExpiry, TestFollow_ParentDispatch_EquivalentToChildEvent]
      mutations: [M_SETTLED_ROW]
  - id: RESOLVER-SLACK
    text: "Resolver and fleet tests whose fake lookup is immediate use a 5 s Addrs wait bound, so a delayed lookup goroutine on a loaded runner cannot make Addrs fail closed. The two tests that measure the bound keep a short wait only in the measured section, and the resolver/fleet tests pass 20 repetitions on one CPU."
    covers:
      tests: [TestResolverDoesNotWaitForAPendingLookupWhenAnAnswerExists, ResolverFleetRepeated]
      mutations: [M_JOIN_WAIT]
  - id: DIFF-REVIEW
    text: "Review every changed file: internal/events/events_test.go, internal/runs/follow_test.go, internal/runs/parentnotify_test.go, internal/wsapi/browser_deny_test.go, internal/wsapi/browser_resolve_test.go and this contract. Test-only: no production code changed and no assertion weakened (the measured waits stay short; the hang bounds stay 1 s / 2 s)."
    covers:
      commands: [DIFF]
tests:
  - name: TestJournal_TransitionCostsAtMostTwoWrites
    run: "go test ./internal/events -run '^TestJournal_TransitionCostsAtMostTwoWrites$' -count=200"
    timeoutSec: 300
  - name: TestParentNotify_OptOutAndKillSwitch
    run: "go test ./internal/runs -run '^TestParentNotify_OptOutAndKillSwitch$' -count=50 -race -timeout 20m"
    timeoutSec: 900
  - name: TestFollow_Explicit_StandingUntilExpiry
    run: "go test ./internal/runs -run '^TestFollow_Explicit_StandingUntilExpiry$' -count=50 -race -timeout 20m"
    timeoutSec: 1200
  - name: TestFollow_ParentDispatch_EquivalentToChildEvent
    run: "go test ./internal/runs -run '^TestFollow_ParentDispatch_EquivalentToChildEvent$' -count=50 -race -timeout 20m"
    timeoutSec: 1200
  - name: TestResolverDoesNotWaitForAPendingLookupWhenAnAnswerExists
    run: "go test ./internal/wsapi -run '^TestResolverDoesNotWaitForAPendingLookupWhenAnAnswerExists$' -count=20 -cpu 1"
    timeoutSec: 600
  - name: ResolverFleetRepeated
    run: "go test ./internal/wsapi -run 'TestResolver|TestFleetPeer' -count=20 -cpu 1"
    timeoutSec: 900
mutations:
  - id: M_EVENTS_ORDER
    file: internal/events/events_test.go
    find: |2-
      		{"run create", func() error {
      			_, err := s.CreateRun(store.Run{ID: "r1", TaskID: task.ID, Provider: "glm", Prompt: "p", Status: "running", StartedAt: now})
      			return err
      		}},
      		{"run status", func() error { _, err := s.UpdateRunStatus("r1", "done", &now, "end_turn", ""); return err }},
    replace: |2-
      		{"run status", func() error { _, err := s.UpdateRunStatus("r1", "done", &now, "end_turn", ""); return err }},
      		{"run create", func() error {
      			_, err := s.CreateRun(store.Run{ID: "r1", TaskID: task.ID, Provider: "glm", Prompt: "p", Status: "running", StartedAt: now})
      			return err
      		}},
    expectFail: [TestJournal_TransitionCostsAtMostTwoWrites]
  - id: M_SETTLED_ROW
    file: internal/store/follows.go
    find: "ev.kind = 'run.settled' AND ev.run_id = runs.id"
    replace: "ev.kind = 'run.settled.never' AND ev.run_id = runs.id"
    expectFail: [TestParentNotify_OptOutAndKillSwitch]
  - id: M_JOIN_WAIT
    file: internal/wsapi/browser_resolve.go
    find: "if st := r.state[name]; st == nil || !st.have {"
    replace: "if st := r.state[name]; true || st == nil || !st.have {"
    expectFail: [TestResolverDoesNotWaitForAPendingLookupWhenAnAnswerExists]
frames: []
commands:
  - id: DIFF
    run: "git diff --name-only origin/develop"
    timeoutSec: 60
  - id: VET
    run: "go vet ./internal/events ./internal/runs ./internal/wsapi"
    timeoutSec: 300
  - id: FMT
    run: "gofmt -l internal/events/events_test.go internal/runs/follow_test.go internal/runs/parentnotify_test.go internal/wsapi/browser_deny_test.go internal/wsapi/browser_resolve_test.go"
    timeoutSec: 60
writeScope:
  paths: [internal/events/events_test.go, internal/runs/follow_test.go, internal/runs/parentnotify_test.go, internal/wsapi/browser_deny_test.go, internal/wsapi/browser_resolve_test.go, docs/validation/1367-go-test-races.contract.md]
limits: { budgetUsd: 1.5, maxMinutes: 60 }
---

Size: M (4): scope 1, PRs 1, risk 1 (tests only, concurrency), decisions 0, verification 2.

Spec: issue #1367, Part of #1225. Three test-side races found by an audit of
develop be719cb12: a map-ordered step list in the events journal test, a follow
evaluation that runs before the run.settled row in the runs helpers, and
sub-second resolver wait bounds used as scheduling deadlines in the browser
tests. No production behaviour changes: the audit found no real bug behind
them.

The three fixes, at the cause:
- events: the steps are an ordered slice of {name, fn}, so run status always
  follows the run create it updates.
- runs: waitSettled polls the events table for the run.settled row of the run
  before evalFollows, in childRun, sendAs and the two inline evaluations of
  TestParentNotify_SupervisorHearsOnceAfterLeadSettles.
- wsapi: schedulerWait (5 s) is the Addrs wait bound wherever the fake lookup
  is immediate; TestResolverDoesNotWaitForAPendingLookupWhenAnAnswerExists and
  TestResolverHungLookupDoesNotBlockTheCallPath keep a 50 ms wait only for the
  calls whose elapsed time they measure. In the deny-source hang check the
  first read keeps the generous bound and the measured loop tightens it back.

Decisions for the Human: none. The issue's wsapi proof command
`go test ./internal/wsapi -run 'Browser' -count=20 -cpu 1` selects the
browser-call/host tests, which never touch nameResolver; the changed resolver
and fleet tests are selected by `-run 'TestResolver|TestFleetPeer'` with the
same flags, and that is the line in this contract.

Local note: on this shared worktrees root a Go test process can exit FAIL from
the testutil home guard's "protected worktree root changed" when sibling
agent worktrees change during the run; the named tests' own PASS lines are the
evidence (CI runs in an isolated checkout). This is the same environmental
caveat recorded in the 1308 and 1208 contracts.

Local proof (Lead, run once on the head commit):
- TestJournal_TransitionCostsAtMostTwoWrites: PASS (200/200).
- The three runs tests at -count=50 -race together: PASS (50/50 each).
- ResolverFleetRepeated at -count=20 -cpu 1: PASS (20/20 for each of 20 tests).
- M_EVENTS_ORDER: killed (FAIL: run status: get run "r1": sql: no rows in result set).
- M_SETTLED_ROW: killed (FAIL: kill switch: run not claimed).
- M_JOIN_WAIT: killed (FAIL: a call that joined a pending lookup waited 1.002029041s although an answer exists).
- VET: PASS. FMT: PASS (no files listed).
