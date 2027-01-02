package runs

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner"
	"github.com/spacingmind/smind/internal/toolsets"
)

func onlySets(ids ...string) func(string) bool {
	return func(id string) bool { return slices.Contains(ids, id) }
}

// A registry nobody wired has the optional workflows and keeps the protections.
func TestToolOn_UnwiredRegistryKeepsProtections(t *testing.T) {
	t.Parallel()
	reg := &Registry{}
	guards := []string{toolsets.FullAuto, toolsets.AnyWorkspace, toolsets.AutoContinue, toolsets.PermissionAnswers, toolsets.Workspaces, toolsets.Terminals}
	for _, s := range toolsets.All() {
		if want := !slices.Contains(guards, s.ID); reg.ToolOn(s.ID) != want {
			t.Errorf("ToolOn(%s) = %v, want %v", s.ID, !want, want)
		}
	}
}

func TestFullAuto_OnlyAgentsMayAutoApprove(t *testing.T) {
	t.Parallel()
	e := newQueuedTestEnv(t, "hang")
	runID := e.startRun(t, "hi")
	chatID := e.chatIDOf(t, runID)
	t.Cleanup(func() { _ = e.reg.Stop(runID) })
	send := func(source string, perm taskrunner.PermissionSettings) error {
		_, err := e.reg.StartWhenBusy(context.Background(), e.wm, e.runner, e.task.ID, chatID, taskrunner.ProviderGLM, "x", perm, "", WhenBusyQueue, source, 0, 0)
		return err
	}
	bypass := taskrunner.PermissionSettings{Mode: "bypass_permissions"}
	accept := taskrunner.PermissionSettings{AutoAccept: true}
	agents := []string{store.ChatQueueSourceAgent, store.ChatQueueSourceOrchestrator}

	e.reg.SetToolSwitch(onlySets())
	for _, source := range agents {
		for _, perm := range []taskrunner.PermissionSettings{bypass, accept} {
			if err := send(source, perm); err == nil || !strings.Contains(err.Error(), "smind tools enable full-auto") {
				t.Errorf("off: %s %+v = %v, want a refusal that names the switch", source, perm, err)
			}
		}
	}

	e.reg.SetToolSwitch(onlySets(toolsets.FullAuto))
	for _, source := range agents {
		for _, perm := range []taskrunner.PermissionSettings{bypass, accept} {
			if err := send(source, perm); err != nil {
				t.Errorf("on: %s %+v = %v, want it accepted", source, perm, err)
			}
		}
	}
	for _, source := range []string{store.PluginSource("demo"), store.ChatQueueSourceRemote, store.ChatQueueSourceAutomation} {
		if err := send(source, bypass); err == nil || !strings.Contains(err.Error(), "auto-approving") {
			t.Errorf("on: %s = %v, want it still refused", source, err)
		}
	}
}

// With auto-continue on an interrupted run that may have changed things holds
// nothing: queued prompts go out and an agent may continue the task.
func TestAutoContinue_NothingWaitsForAHuman(t *testing.T) {
	t.Parallel()
	e := newQueuedTestEnv(t, "")
	item, chatID := e.enqueueHeld(t, "next", nil)
	reg, _ := e.seedInterrupted(t, "r-int", shellCall)
	reg.DeliverQueued()
	e.assertStillQueued(t, item.ID)

	reg.SetToolSwitch(onlySets(toolsets.AutoContinue))
	items, err := reg.ListChatQueue(chatID)
	if err != nil || len(items) != 1 || items[0].HeldFor != nil {
		t.Fatalf("queue = %+v, %v; want one item that is not held", items, err)
	}
	out, err := reg.StartWhenBusy(context.Background(), e.wm, e.runner, e.task.ID, chatID, taskrunner.ProviderGLM, "continue", taskrunner.PermissionSettings{}, "", WhenBusyReject, store.ChatQueueSourceAgent, 0, 0)
	if err != nil {
		t.Fatalf("agent send = %v, want it started", err)
	}
	waitForStatus(t, reg, out.RunID, StatusDone, 5*time.Second)
	got := pollItem(t, e.st, item.ID, store.ChatQueueStatusDelivered, 5*time.Second)
	waitForStatus(t, reg, *got.RunID, StatusDone, 5*time.Second)
}
