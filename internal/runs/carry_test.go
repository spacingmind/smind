package runs

import (
	"context"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner"
)

// newCarryTestEnv is newQueuedTestEnv with a second fake ACP provider (kimi),
// so a chat can switch provider between turns.
func newCarryTestEnv(t *testing.T) *queuedTestEnv {
	t.Helper()
	e := newQueuedTestEnv(t, "")
	e.runner = taskrunner.New(e.wm,
		taskrunner.WithSessionStore(taskrunner.NewChatSessionStore(e.st)),
		taskrunner.WithACPCommand(taskrunner.ProviderGLM, []string{fakeACPAgentPath}),
		taskrunner.WithACPCommand(taskrunner.ProviderKimi, []string{fakeACPAgentPath}))
	e.reg.SetStarter(e.wm, e.runner)
	return e
}

// carryOf runs prompt on chatID with provider to the end and returns the run's
// recorded carry, from the store row and from the registry's summary.
func (e *queuedTestEnv) carryOf(t *testing.T, chatID int64, provider taskrunner.Provider, prompt string, opts ...StartOption) (string, string) {
	t.Helper()
	runID, err := e.reg.Start(context.Background(), e.wm, e.runner, e.task.ID, chatID, provider, prompt, taskrunner.PermissionSettings{}, "", opts...)
	if err != nil {
		t.Fatalf("Start(%s, %q) error = %v", provider, prompt, err)
	}
	st := waitForStatus(t, e.reg, runID, StatusDone, 10*time.Second)
	row, err := e.st.GetRun(runID)
	if err != nil {
		t.Fatal(err)
	}
	if st.Carry != row.CarryMode {
		t.Fatalf("run %s: registry carry %q, stored %q", runID, st.Carry, row.CarryMode)
	}
	return runID, row.CarryMode
}

// #1147 / #1295: the turn after a provider switch carries a bounded seeded
// summary when prior turns exist and the target provider has no saved session,
// resumes natively when switching back to a provider with a saved session, and
// records native resume on subsequent same-provider turns.
func TestRunCarry_ProviderSwitchStartsFresh(t *testing.T) {
	t.Parallel()
	e := newCarryTestEnv(t)
	chat, err := e.st.CreateChatWithSeed(e.task.ID, "c", true)
	if err != nil {
		t.Fatal(err)
	}
	if _, mode := e.carryOf(t, chat.ID, taskrunner.ProviderGLM, "first"); mode != store.RunCarryNone {
		t.Fatalf("first turn carry = %q, want %q", mode, store.RunCarryNone)
	}
	if _, mode := e.carryOf(t, chat.ID, taskrunner.ProviderGLM, "second"); mode != store.RunCarryNative {
		t.Fatalf("same-provider turn carry = %q, want %q", mode, store.RunCarryNative)
	}
	runID, mode := e.carryOf(t, chat.ID, taskrunner.ProviderKimi, "third", WithSwitchProvider())
	if mode != store.RunCarrySummary {
		t.Fatalf("turn after the switch carry = %q, want %q", mode, store.RunCarrySummary)
	}
	if seed, err := e.st.GetRunCarriedSeed(runID); err != nil || seed == "" {
		t.Fatalf("carried seed after the switch = %q, %v; want non-empty seed", seed, err)
	}
	if _, mode := e.carryOf(t, chat.ID, taskrunner.ProviderKimi, "fourth"); mode != store.RunCarryNative {
		t.Fatalf("turn after that carry = %q, want %q", mode, store.RunCarryNative)
	}
	// Switching back to GLM resumes GLM's saved session handle natively.
	if _, mode := e.carryOf(t, chat.ID, taskrunner.ProviderGLM, "fifth", WithSwitchProvider()); mode != store.RunCarryNative {
		t.Fatalf("switch back to glm carry = %q, want %q", mode, store.RunCarryNative)
	}
}

// #1147: a fresh session given a summary records the summary mode and the
// exact text the agent was given, which the persisted summary also reports.
func TestRunCarry_SeededTurnRecordsTheSummary(t *testing.T) {
	t.Parallel()
	e := newCarryTestEnv(t)
	parent, err := e.st.CreateChat(e.task.ID, "parent")
	if err != nil {
		t.Fatal(err)
	}
	child, err := e.st.CreateChat(e.task.ID, "child")
	if err != nil {
		t.Fatal(err)
	}
	const seed = "SEED-MARKER earlier turns\n\n"
	if err := e.st.InsertChatFork(store.ChatFork{ChatID: child.ID, ParentChatID: parent.ID, ForkedAtRunID: "x", Mode: store.ChatForkModeSeeded, Seed: seed}); err != nil {
		t.Fatal(err)
	}
	runID, mode := e.carryOf(t, child.ID, taskrunner.ProviderGLM, "go on")
	if mode != store.RunCarrySummary {
		t.Fatalf("seeded turn carry = %q, want %q", mode, store.RunCarrySummary)
	}
	if got, err := e.st.GetRunCarriedSeed(runID); err != nil || got != seed {
		t.Fatalf("carried seed = %q, %v; want %q", got, err, seed)
	}
	row, err := e.st.GetRun(runID)
	if err != nil {
		t.Fatal(err)
	}
	if got := e.reg.summaryFromRow(row).Carry; got != store.RunCarrySummary {
		t.Fatalf("persisted summary carry = %q, want %q", got, store.RunCarrySummary)
	}
	if _, mode := e.carryOf(t, child.ID, taskrunner.ProviderGLM, "next"); mode != store.RunCarryNative {
		t.Fatalf("next turn carry = %q, want %q", mode, store.RunCarryNative)
	}
}
