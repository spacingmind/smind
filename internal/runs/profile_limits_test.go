package runs

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner"
)

// profile_limits_test.go -- the per-profile limits of ADR-0027 R5 and the
// handoff-aware dispositions of R6 (#1068), driven end to end against the
// fake agents: the daemon-side budget stop on a reported cost, the honest
// "not enforced" field for a budget that never fired, the caller-subtree
// concurrency cap's atomic admission, and the unreported/needs-continue
// dispositions of a contract run.

func f64(v float64) *float64 { return &v }
func i64p(v int64) *int64    { return &v }

// startWithProfile starts a run on task with the given profile, failing on
// any error.
func startWithProfile(t *testing.T, e *treeGuardEnv, taskID int64, profileID int64, opts ...StartOption) string {
	t.Helper()
	all := append([]StartOption{WithProfile(profileID)}, opts...)
	runID, err := e.reg.Start(context.Background(), e.wm, e.runner, taskID, 0, taskrunner.ProviderGLM, "hi", taskrunner.PermissionSettings{}, "", all...)
	if err != nil {
		t.Fatalf("Start(task %d, profile %d) error = %v", taskID, profileID, err)
	}
	return runID
}

// TestRun_BudgetStopsRunAtUsageEvent pins the daemon-side budget stop
// (#1068): a GLM run whose profile caps its budget is stopped at the first
// usage event whose REPORTED cost exceeds the cap -- status done (no new
// status), stop reason budget_exceeded, disposition needs-continue -- even
// though the agent itself was hanging, so the daemon's stop is what ended
// it. The stop reason reaches the persisted row.
func TestRun_BudgetStopsRunAtUsageEvent(t *testing.T) {
	t.Parallel()
	e := newTreeGuardEnv(t, 1, false)
	// The scenario reports a 0.5 USD usage_update mid-run and then hangs:
	// only the daemon's budget stop can end the run.
	e.writeScenario(t, e.tasks[0].ID, "usage-hang cost=0.5 size=1000 used=10")
	prof, err := e.st.CreateAgentProfile(store.AgentProfile{Name: "capped", Provider: "glm", BudgetUSD: f64(0.10)})
	if err != nil {
		t.Fatalf("CreateAgentProfile() error = %v", err)
	}

	runID := startWithProfile(t, e, e.tasks[0].ID, prof.ID)
	status := waitForStatus(t, e.reg, runID, StatusDone, 15*time.Second)

	if status.StopReason != StopReasonBudgetExceeded {
		t.Fatalf("stop reason = %q, want budget_exceeded", status.StopReason)
	}
	if status.Disposition != DispositionNeedsContinue {
		t.Fatalf("disposition = %q, want needs-continue", status.Disposition)
	}
	if status.Err != "" {
		t.Fatalf("the budget stop ended as an error: %q", status.Err)
	}
	if status.Limits == nil || status.Limits.BudgetUSD == nil || *status.Limits.BudgetUSD != 0.10 {
		t.Fatalf("run limits = %+v, want the profile's 0.10 budget", status.Limits)
	}
	// The persisted row says the same thing (survives a restart).
	row, err := e.st.GetRun(runID)
	if err != nil {
		t.Fatalf("GetRun() error = %v", err)
	}
	if row.StopReason != StopReasonBudgetExceeded || row.Status != string(StatusDone) {
		t.Fatalf("persisted row = {%s, %q}, want {done, budget_exceeded}", row.Status, row.StopReason)
	}
}

// TestRecord_DoneDoesNotOverwriteDaemonStopReason pins the race fix for
// #1368: when the daemon has already set a terminal stop reason (here
// budget_exceeded) and the agent's Done event arrives afterwards (the
// runner select can race ctx cancellation vs Done send), record() must
// keep the first terminal reason and its evidence.
func TestRecord_DoneDoesNotOverwriteDaemonStopReason(t *testing.T) {
	t.Parallel()
	e := newTreeGuardEnv(t, 1, false)

	r := &run{
		id:         "run-budget-race",
		status:     StatusRunning,
		stopReason: StopReasonBudgetExceeded,
	}
	e.reg.record(r, taskrunner.Event{Type: taskrunner.EventTypeDone, StopReason: "end_turn"})

	r.mu.Lock()
	got := r.stopReason
	r.mu.Unlock()
	if got != StopReasonBudgetExceeded {
		t.Fatalf("stop reason = %q, want %q (agent Done must not overwrite a daemon-set stop reason)", got, StopReasonBudgetExceeded)
	}
}

// TestRun_BudgetBreachStickyAcrossTurnEndInterleavings deterministically forces
// the bad interleavings between the usage-event budget check and turn end
// (#1336) through the real forwardEvent -> checkRunBudget -> record -> finish
// pipeline, with no sleeps and no dependence on CPU scheduling:
//   - usage over budget followed by a racing Done{end_turn} (when the runner's
//     select sends Done even after ctx cancellation);
//   - Done{end_turn} recorded before the over-budget usage event;
//   - usage over budget with a racing Done{end_turn} and RunPrompt returning
//     context.Canceled.
func TestRun_BudgetBreachStickyAcrossTurnEndInterleavings(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name      string
		events    []taskrunner.Event
		finishErr error
	}{
		{
			name: "usage over budget then racing end_turn",
			events: []taskrunner.Event{
				{Type: taskrunner.EventTypeUsage, Usage: &taskrunner.Usage{Source: taskrunner.UsageSourceACPUsageUpdate, CostUSD: f64(0.50)}},
				{Type: taskrunner.EventTypeDone, StopReason: "end_turn"},
			},
		},
		{
			name: "end_turn before usage over budget",
			events: []taskrunner.Event{
				{Type: taskrunner.EventTypeDone, StopReason: "end_turn"},
				{Type: taskrunner.EventTypeUsage, Usage: &taskrunner.Usage{Source: taskrunner.UsageSourceACPUsageUpdate, CostUSD: f64(0.50)}},
			},
		},
		{
			name: "usage over budget then racing end_turn with context canceled",
			events: []taskrunner.Event{
				{Type: taskrunner.EventTypeUsage, Usage: &taskrunner.Usage{Source: taskrunner.UsageSourceACPUsageUpdate, CostUSD: f64(0.50)}},
				{Type: taskrunner.EventTypeDone, StopReason: "end_turn"},
			},
			finishErr: context.Canceled,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			e := newTreeGuardEnv(t, 1, false)
			chat, err := e.wm.CreateChat(e.tasks[0].ID, "budget-race")
			if err != nil {
				t.Fatalf("CreateChat() error = %v", err)
			}
			prof, err := e.st.CreateAgentProfile(store.AgentProfile{Name: "capped", Provider: "glm", BudgetUSD: f64(0.10)})
			if err != nil {
				t.Fatalf("CreateAgentProfile() error = %v", err)
			}

			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			now := time.Now()
			r := &run{
				id:          "run-budget-sticky",
				taskID:      e.tasks[0].ID,
				chatID:      chat.ID,
				provider:    taskrunner.ProviderGLM,
				prompt:      "hi",
				profileID:   prof.ID,
				limits:      &RunLimits{BudgetUSD: f64(0.10)},
				contract:    true,
				startedAt:   now,
				ctx:         ctx,
				cancel:      cancel,
				closedCh:    make(chan struct{}),
				status:      StatusRunning,
				subscribers: make(map[int]*subQueue),
			}
			if _, err := e.st.CreateRun(store.Run{
				ID: r.id, TaskID: r.taskID, ChatID: r.chatID, Provider: string(r.provider),
				Prompt: r.prompt, Status: string(StatusRunning), StartedAt: r.startedAt, ProfileID: r.profileID,
			}); err != nil {
				t.Fatalf("CreateRun() error = %v", err)
			}
			e.reg.mu.Lock()
			e.reg.runs[r.id] = r
			e.reg.mu.Unlock()

			for _, ev := range tc.events {
				e.reg.forwardEvent(r, ev)
			}
			if ctx.Err() == nil {
				t.Fatal("budget breach did not cancel the run context")
			}
			e.reg.finish(r, tc.finishErr)

			_, status, err := e.reg.History(r.id)
			if err != nil {
				t.Fatalf("History() error = %v", err)
			}
			if status.Status != StatusDone {
				t.Fatalf("status = %q, want %q", status.Status, StatusDone)
			}
			if status.StopReason != StopReasonBudgetExceeded {
				t.Fatalf("stop reason = %q, want %q", status.StopReason, StopReasonBudgetExceeded)
			}
			if status.Disposition != DispositionNeedsContinue {
				t.Fatalf("disposition = %q, want %q", status.Disposition, DispositionNeedsContinue)
			}
			if status.Err != "" {
				t.Fatalf("err = %q, want empty", status.Err)
			}

			row, err := e.st.GetRun(r.id)
			if err != nil {
				t.Fatalf("GetRun() error = %v", err)
			}
			if row.Status != string(StatusDone) || row.StopReason != StopReasonBudgetExceeded {
				t.Fatalf("persisted row = {%s, %q}, want {done, budget_exceeded}", row.Status, row.StopReason)
			}
		})
	}
}

// TestRun_UnreportedUsageShownAsNotEnforced pins the honest half of the
// budget (#1068, ADR-0020): a capped run that never reports a cost is
// never estimated and never stopped -- and says so, as a field a client
// reads (limits.notEnforced), not a log line. A capped turn on glm (the
// per-run --max-turns flag) reports nothing; a capped turn on codex-native
// reports neither (the provider has no flag smind can pass, so max_turns is
// not enforced either).
func TestRun_UnreportedUsageShownAsNotEnforced(t *testing.T) {
	t.Parallel()

	t.Run("budget without a reported cost", func(t *testing.T) {
		t.Parallel()
		e := newTreeGuardEnv(t, 1, false)
		// Token usage only: the "usage" script reports no cost, so the
		// budget can never fire.
		e.writeScenario(t, e.tasks[0].ID, "usage in=100 out=10")
		prof, err := e.st.CreateAgentProfile(store.AgentProfile{Name: "capped", Provider: "glm", BudgetUSD: f64(0.5)})
		if err != nil {
			t.Fatalf("CreateAgentProfile() error = %v", err)
		}
		runID := startWithProfile(t, e, e.tasks[0].ID, prof.ID)
		status := waitForStatus(t, e.reg, runID, StatusDone, 15*time.Second)

		if status.StopReason == StopReasonBudgetExceeded {
			t.Fatal("a run that reported no cost was stopped for its budget; unreported usage must never stop anything")
		}
		if status.Limits == nil || status.Limits.BudgetUSD == nil {
			t.Fatalf("run limits = %+v, want the budget recorded", status.Limits)
		}
		if !hasString(status.Limits.NotEnforced, NotEnforcedBudget) {
			t.Fatalf("limits.notEnforced = %v, want [%q]: the budget could not fire because no cost was reported", status.Limits.NotEnforced, NotEnforcedBudget)
		}
	})

	t.Run("glm turn cap is enforced, never marked not enforced", func(t *testing.T) {
		t.Parallel()
		e := newTreeGuardEnv(t, 1, false)
		e.writeScenario(t, e.tasks[0].ID, "") // the default reply, not the env's "hang"
		prof, err := e.st.CreateAgentProfile(store.AgentProfile{Name: "capped", Provider: "glm", MaxTurns: i64p(9)})
		if err != nil {
			t.Fatalf("CreateAgentProfile() error = %v", err)
		}
		runID := startWithProfile(t, e, e.tasks[0].ID, prof.ID)
		status := waitForStatus(t, e.reg, runID, StatusDone, 15*time.Second)
		if status.Limits == nil || status.Limits.MaxTurns != 9 {
			t.Fatalf("run limits = %+v, want the turn cap recorded", status.Limits)
		}
		if hasString(status.Limits.NotEnforced, NotEnforcedMaxTurns) {
			t.Fatalf("glm's per-run flag enforces the cap; notEnforced = %v", status.Limits.NotEnforced)
		}
	})

	t.Run("codex caps are reported not enforced", func(t *testing.T) {
		t.Parallel()
		wm, st := newTestWorkspaceManager(t)
		task := newTestTask(t, wm, "")
		runner := taskrunner.New(wm, taskrunner.WithCodexCommand([]string{fakeCodexAgentPath}))
		reg := newTestRegistry(t, st)
		reg.SetStarter(wm, runner)
		prof, err := st.CreateAgentProfile(store.AgentProfile{Name: "codex-capped", Provider: "codex-native", MaxTurns: i64p(9), BudgetUSD: f64(0.5)})
		if err != nil {
			t.Fatalf("CreateAgentProfile() error = %v", err)
		}
		runID, err := reg.Start(context.Background(), wm, runner, task.ID, 0, taskrunner.ProviderCodexNative, "hi", taskrunner.PermissionSettings{}, "", WithProfile(prof.ID))
		if err != nil {
			t.Fatalf("Start() error = %v", err)
		}
		status := waitForStatus(t, reg, runID, StatusDone, 15*time.Second)
		if status.Limits == nil {
			t.Fatal("run limits = nil, want the caps recorded")
		}
		if !hasString(status.Limits.NotEnforced, NotEnforcedMaxTurns) || !hasString(status.Limits.NotEnforced, NotEnforcedBudget) {
			t.Fatalf("limits.notEnforced = %v, want both max_turns and budget_usd (codex enforces neither)", status.Limits.NotEnforced)
		}
	})
}

func hasString(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}

// TestConcurrency_CallerSubtreeLimitAtomic pins the caller-profile
// concurrency cap (#1068, ADR-0027's "rooted at the caller's task"): 32
// concurrent starts on the caller's child tasks, with the caller's profile
// capping its subtree at 2, admit exactly 2 -- the same atomicity proof as
// TestTreeGuard_ConcurrentStartsAdmitExactlyLimit, through the tree guard's
// own critical section, rejecting with the same TreeBusyError. A start on
// the caller's own task is not a child launch and is never capped by it.
func TestConcurrency_CallerSubtreeLimitAtomic(t *testing.T) {
	t.Parallel()
	e := newTreeGuardEnv(t, 8, false)

	const n = 32
	const limit = 2
	// 4 bound chats per child task: the per-chat busy guard can never be
	// the reason for a rejection.
	chats := make([][]int64, len(e.tasks))
	for i, task := range e.tasks {
		chats[i] = e.newBoundChats(t, task.ID, n/len(e.tasks))
	}

	var wg sync.WaitGroup
	var mu sync.Mutex
	var succeeded, busy int
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			task := e.tasks[i%len(e.tasks)].ID
			chat := chats[i%len(e.tasks)][i/len(e.tasks)]
			_, err := e.reg.Start(context.Background(), e.wm, e.runner, task, chat, taskrunner.ProviderGLM, "hi", taskrunner.PermissionSettings{}, "",
				WithCallerSubtree(e.root.ID, limit))
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				succeeded++
			default:
				if _, ok := asTreeBusy(err); ok {
					busy++
				} else {
					t.Errorf("Start error = %v, want nil or *TreeBusyError", err)
				}
			}
		}(i)
	}
	wg.Wait()
	if succeeded != limit || busy != n-limit {
		t.Fatalf("concurrent Starts under a caller-subtree cap of %d: %d succeeded, %d TreeBusyError, want exactly %d and %d", limit, succeeded, busy, limit, n-limit)
	}

	// The caller's own task is not in its own subtree: a start there is
	// admitted even with the subtree full.
	ownChat, err := e.wm.CreateChat(e.root.ID, "own")
	if err != nil {
		t.Fatalf("CreateChat(root) error = %v", err)
	}
	if _, err := e.reg.Start(context.Background(), e.wm, e.runner, e.root.ID, ownChat.ID, taskrunner.ProviderGLM, "hi", taskrunner.PermissionSettings{}, "",
		WithCallerSubtree(e.root.ID, limit)); err != nil {
		t.Fatalf("Start on the caller's own task error = %v, want nil (not a child launch)", err)
	}
}

// TestDisposition_ContractRunWithoutHandoffIsUnreported pins R6 (#1068):
// a contract run (its profile carries a seat contract or any per-run limit)
// that ends done with no handoff row reports disposition "unreported"; a
// legacy profile keeps today's empty disposition exactly; and submitting
// the handoff clears it.
func TestDisposition_ContractRunWithoutHandoffIsUnreported(t *testing.T) {
	t.Parallel()
	e := newTreeGuardEnv(t, 1, false)
	orch := true
	contractProf, err := e.st.CreateAgentProfile(store.AgentProfile{Name: "seat", Provider: "glm", OrchestrationTools: &orch})
	if err != nil {
		t.Fatalf("CreateAgentProfile() error = %v", err)
	}
	legacyProf, err := e.st.CreateAgentProfile(store.AgentProfile{Name: "plain", Provider: "glm"})
	if err != nil {
		t.Fatalf("CreateAgentProfile() error = %v", err)
	}
	e.writeScenario(t, e.tasks[0].ID, "") // the default reply, not the env's "hang"

	contractRun := startWithProfile(t, e, e.tasks[0].ID, contractProf.ID)
	status := waitForStatus(t, e.reg, contractRun, StatusDone, 15*time.Second)
	if status.Disposition != DispositionUnreported {
		t.Fatalf("contract run disposition = %q, want unreported", status.Disposition)
	}

	// The handoff clears it: the run reported.
	if err := e.reg.SubmitHandoff(store.RunHandoff{
		RunID: contractRun, TaskID: e.tasks[0].ID, Outcome: store.HandoffDelivered,
		Summary: "done", ResidualRisk: "none", Ownership: "gives up",
	}); err != nil {
		t.Fatalf("SubmitHandoff() error = %v", err)
	}
	if status := waitForStatus(t, e.reg, contractRun, StatusDone, 5*time.Second); status.Disposition != "" {
		t.Fatalf("contract run with a handoff disposition = %q, want none", status.Disposition)
	}

	// A legacy profile is not a contract run: today's disposition stands.
	legacyRun := startWithProfile(t, e, e.tasks[0].ID, legacyProf.ID)
	status = waitForStatus(t, e.reg, legacyRun, StatusDone, 15*time.Second)
	if status.Disposition != "" {
		t.Fatalf("legacy run disposition = %q, want none (an unmanaged profile keeps today's dispositions)", status.Disposition)
	}
}

// TestDisposition_TurnLimitOverridesDeliveredClaim pins R6's precedence
// (#1068): a turn-limit stop stays needs-continue even when a handoff row
// claims the work was delivered -- the cap reason wins over any claim.
func TestDisposition_TurnLimitOverridesDeliveredClaim(t *testing.T) {
	t.Parallel()
	e := newTreeGuardEnv(t, 1, false)
	// The fake agent ends its turn with the CLI's max-turn stop reason.
	e.writeScenario(t, e.tasks[0].ID, "stop max_turn_requests")
	orch := true
	prof, err := e.st.CreateAgentProfile(store.AgentProfile{Name: "seat", Provider: "glm", OrchestrationTools: &orch, MaxTurns: i64p(1)})
	if err != nil {
		t.Fatalf("CreateAgentProfile() error = %v", err)
	}

	runID := startWithProfile(t, e, e.tasks[0].ID, prof.ID)
	status := waitForStatus(t, e.reg, runID, StatusDone, 15*time.Second)
	if status.StopReason != "max_turn_requests" {
		t.Fatalf("stop reason = %q, want max_turn_requests", status.StopReason)
	}
	if status.Disposition != DispositionNeedsContinue {
		t.Fatalf("disposition before the handoff = %q, want needs-continue", status.Disposition)
	}

	// The run claims delivered anyway: the cap still wins.
	if err := e.reg.SubmitHandoff(store.RunHandoff{
		RunID: runID, TaskID: e.tasks[0].ID, Outcome: store.HandoffDelivered,
		Summary: "claims done", ResidualRisk: "none", Ownership: "gives up",
		Candidate: store.HandoffCandidate{Commit: "0000000000000000000000000000000000000000", Base: "0000000000000000000000000000000000000000"},
	}); err != nil {
		t.Fatalf("SubmitHandoff() error = %v", err)
	}
	status = waitForStatus(t, e.reg, runID, StatusDone, 5*time.Second)
	if status.Disposition != DispositionNeedsContinue {
		t.Fatalf("disposition after a delivered claim = %q, want needs-continue (a cap stop overrides any claim)", status.Disposition)
	}
	if status.Handoff == nil || status.Handoff.Outcome != store.HandoffDelivered {
		t.Fatalf("handoff view = %+v, want the delivered claim recorded (it does not change the disposition)", status.Handoff)
	}
}

// TestCallerSubtreeCapFlowsThroughTheQueue pins the queue half of the
// caller-subtree cap (#1068): StartWhenBusy's immediate path (the one every
// run.start goes through) applies the cap exactly as Start does, refusing
// with TreeBusyError while the caller's subtree is at its limit.
func TestCallerSubtreeCapFlowsThroughTheQueue(t *testing.T) {
	t.Parallel()
	e := newTreeGuardEnv(t, 2, false)
	// Two live child runs fill the caller's subtree cap of 2.
	e.startOnNewChat(t, e.tasks[0].ID)
	e.startOnNewChat(t, e.tasks[1].ID)

	// A third child chat is idle: the send goes through StartWhenBusy's
	// immediate path, which must refuse with TreeBusyError.
	third, err := e.wm.CreateChat(e.tasks[0].ID, "third")
	if err != nil {
		t.Fatalf("CreateChat() error = %v", err)
	}
	_, err = e.reg.StartWhenBusy(context.Background(), e.wm, e.runner, e.tasks[0].ID, third.ID, taskrunner.ProviderGLM, "hi", taskrunner.PermissionSettings{}, "",
		WhenBusyReject, store.ChatQueueSourceHuman, 0, 0, WithCallerSubtree(e.root.ID, 2))
	if _, ok := asTreeBusy(err); !ok {
		t.Fatalf("StartWhenBusy under a full caller subtree error = %v, want *TreeBusyError", err)
	}
}
