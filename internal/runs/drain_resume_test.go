package runs

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/config"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner"
)

// TestDrain_RejectsNewRunsKeepsQueue verifies that during a drain, run.start
// (StartWhenBusy) queues instead of starting a new run even on an idle chat,
// and the queued item survives the restart and is delivered afterwards (#1207).
func TestDrain_RejectsNewRunsKeepsQueue(t *testing.T) {
	t.Parallel()
	e := newQueuedTestEnv(t, "")
	chat, err := e.wm.DefaultChat(e.task.ID)
	if err != nil {
		t.Fatalf("DefaultChat: %v", err)
	}

	e.reg.BeginDrain()
	out, err := e.reg.StartWhenBusy(
		context.Background(), e.wm, e.runner,
		e.task.ID, chat.ID, taskrunner.ProviderGLM, "queued during drain",
		taskrunner.PermissionSettings{}, "", WhenBusyReject,
		store.ChatQueueSourceHuman, 0, 0,
	)
	if err != nil {
		t.Fatalf("StartWhenBusy during drain error = %v, want queued", err)
	}
	if !out.Queued || out.QueueItemID == 0 {
		t.Fatalf("StartWhenBusy during drain = %+v, want Queued=true with QueueItemID", out)
	}
	if out.RunID != "" {
		t.Fatalf("StartWhenBusy during drain started run %q, want empty RunID", out.RunID)
	}
	e.assertStillQueued(t, out.QueueItemID)
	if n := e.runCount(t, chat.ID); n != 0 {
		t.Fatalf("runs started during drain = %d, want 0", n)
	}

	// Simulate daemon restart: a fresh registry over the same store delivers
	// the surviving queued item.
	reg2 := newTestRegistry(t, e.st)
	reg2.SetStarter(e.wm, e.runner)
	reg2.DeliverQueued()

	got := pollItem(t, e.st, out.QueueItemID, store.ChatQueueStatusDelivered, 5*time.Second)
	if got.RunID == nil || *got.RunID == "" {
		t.Fatalf("delivered item has empty RunID")
	}
	waitForStatus(t, reg2, *got.RunID, StatusDone, 5*time.Second)
}

// TestDrain_WaitsForInFlight verifies that Drain waits for an in-flight run to
// finish before returning nil, and returns context.DeadlineExceeded when the
// deadline expires while a run is still active (#1207).
func TestDrain_WaitsForInFlight(t *testing.T) {
	t.Parallel()
	e := newQueuedTestEnv(t, "hold")
	chat, err := e.wm.DefaultChat(e.task.ID)
	if err != nil {
		t.Fatalf("DefaultChat: %v", err)
	}

	out, err := e.reg.StartWhenBusy(
		context.Background(), e.wm, e.runner,
		e.task.ID, chat.ID, taskrunner.ProviderGLM, "in flight",
		taskrunner.PermissionSettings{}, "", WhenBusyReject,
		store.ChatQueueSourceHuman, 0, 0,
	)
	if err != nil {
		t.Fatalf("StartWhenBusy: %v", err)
	}
	// Wait until the fake agent is actually running (hold scenario waits for release).
	wt := *e.task.WorktreePath
	releaseFile := filepath.Join(wt, "release")

	// 1. Short deadline expires while the run is still held.
	shortCtx, shortCancel := context.WithTimeout(context.Background(), 80*time.Millisecond)
	defer shortCancel()
	if err := e.reg.Drain(shortCtx); err == nil {
		t.Fatalf("Drain with short timeout returned nil while run %s is still held", out.RunID)
	}

	// 2. Release the run while a longer Drain is waiting: Drain returns nil
	//    only after the run finishes.
	drainDone := make(chan error, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		drainDone <- e.reg.Drain(ctx)
	}()

	time.Sleep(30 * time.Millisecond)
	select {
	case err := <-drainDone:
		t.Fatalf("Drain returned early (%v) before in-flight run was released", err)
	default:
	}

	if err := os.WriteFile(releaseFile, []byte("go"), 0o600); err != nil {
		t.Fatalf("write release file: %v", err)
	}

	select {
	case err := <-drainDone:
		if err != nil {
			t.Fatalf("Drain after release returned error = %v, want nil", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatalf("Drain did not return after in-flight run finished")
	}

	_, st, err := e.reg.History(out.RunID)
	if err != nil {
		t.Fatalf("History: %v", err)
	}
	if st.Status != StatusDone {
		t.Fatalf("in-flight run status = %q, want done", st.Status)
	}
}

// seedResumableSession stamps a stored agent session and provider on chatID so
// restartStopReason classifies an interrupted run as StopReasonDaemonRestart.
func seedResumableSession(t *testing.T, st *store.Store, chatID int64) {
	t.Helper()
	if _, err := st.BindChatProvider(chatID, "glm"); err != nil {
		t.Fatalf("BindChatProvider: %v", err)
	}
	if _, err := st.SetChatAgentSession(chatID, `{"id":"sess-1"}`); err != nil {
		t.Fatalf("SetChatAgentSession: %v", err)
	}
}

// TestRestart_AutoResumeOffByDefault verifies that orchestration.autoResumeAfterRestart
// defaults to false and an interrupted no-side-effects run is NOT resumed when
// the opt-in is off (#1207).
func TestRestart_AutoResumeOffByDefault(t *testing.T) {
	t.Parallel()
	if config.Default().Orchestration.AutoResumeAfterRestart {
		t.Fatalf("config.Default().Orchestration.AutoResumeAfterRestart = true, want false (opt-in)")
	}
	e := newQueuedTestEnv(t, "")
	chat, err := e.wm.DefaultChat(e.task.ID)
	if err != nil {
		t.Fatalf("DefaultChat: %v", err)
	}
	seedResumableSession(t, e.st, chat.ID)
	reg2, _ := e.seedInterrupted(t, "r-int-off", toolEv("1", "Read", "success", ""))

	if reg2.AutoResumeAfterRestart() {
		t.Fatalf("new Registry AutoResumeAfterRestart() = true, want false")
	}
	resumed := reg2.ResumeInterruptedRuns()
	if len(resumed) != 0 {
		t.Fatalf("ResumeInterruptedRuns() = %v, want none when default off", resumed)
	}
	if n := e.runCount(t, chat.ID); n != 1 {
		t.Fatalf("runs on chat = %d, want 1 (no auto-resume)", n)
	}
}

// TestRestart_InterruptedRun_ResumedOnceAutomatically verifies that when
// autoResumeAfterRestart is ON, a needs-continue interrupted run with no side
// effects is resumed ONCE in the same chat with the same profile settings and
// the restart prompt (#1207).
func TestRestart_InterruptedRun_ResumedOnceAutomatically(t *testing.T) {
	t.Parallel()
	e := newQueuedTestEnv(t, "")
	chat, err := e.wm.DefaultChat(e.task.ID)
	if err != nil {
		t.Fatalf("DefaultChat: %v", err)
	}
	seedResumableSession(t, e.st, chat.ID)
	prof, err := e.st.CreateAgentProfile(store.AgentProfile{
		Name: "lead-test", Provider: "glm", PermissionMode: "default",
	})
	if err != nil {
		t.Fatalf("CreateAgentProfile: %v", err)
	}
	if _, err := e.st.CreateRun(store.Run{
		ID: "r-int-ok", TaskID: e.task.ID, ChatID: chat.ID,
		Provider: "glm", Prompt: "original work", Status: "running",
		ProfileID: prof.ID, Origin: store.ChatQueueSourceHuman,
		StartedAt: time.Now().UTC().Add(-time.Minute),
	}); err != nil {
		t.Fatalf("CreateRun: %v", err)
	}
	for i, row := range eventRows(t, toolEv("1", "Read", "success", "")) {
		if _, err := e.st.AppendRunEvent("r-int-ok", int64(i), row.EventData); err != nil {
			t.Fatalf("AppendRunEvent: %v", err)
		}
	}

	reg2 := newTestRegistry(t, e.st)
	reg2.SetStarter(e.wm, e.runner)
	reg2.SetAutoResumeAfterRestart(true)

	resumed := reg2.ResumeInterruptedRuns()
	if len(resumed) != 1 {
		t.Fatalf("ResumeInterruptedRuns() = %v, want 1 resumed run", resumed)
	}
	waitForStatus(t, reg2, resumed[0], StatusDone, 5*time.Second)

	got, err := e.st.GetRun(resumed[0])
	if err != nil {
		t.Fatalf("GetRun(%s): %v", resumed[0], err)
	}
	if got.ChatID != chat.ID {
		t.Fatalf("resumed run chatID = %d, want %d", got.ChatID, chat.ID)
	}
	if got.ProfileID != prof.ID {
		t.Fatalf("resumed run profileID = %d, want %d", got.ProfileID, prof.ID)
	}
	if got.Origin != store.ChatQueueSourceAutoResume {
		t.Fatalf("resumed run origin = %q, want %q", got.Origin, store.ChatQueueSourceAutoResume)
	}
	if got.FailoverOf != "r-int-ok" {
		t.Fatalf("resumed run failoverOf = %q, want r-int-ok", got.FailoverOf)
	}
	if !strings.Contains(got.Prompt, "git status") || !strings.Contains(strings.ToLower(got.Prompt), "daemon restarted") {
		t.Fatalf("resumed run prompt = %q, want mention of daemon restarted and git status", got.Prompt)
	}

	// Calling ResumeInterruptedRuns a second time must be a no-op (cursor consumed).
	if again := reg2.ResumeInterruptedRuns(); len(again) != 0 {
		t.Fatalf("second ResumeInterruptedRuns() = %v, want empty", again)
	}
}

// TestRestart_InterruptedRunWithSideEffects_HeldForFollower verifies that an
// interrupted run that already had side effects is NOT auto-resumed even when
// autoResumeAfterRestart is ON; it is held and goes to the follower with a
// one-line summary (#1207).
func TestRestart_InterruptedRunWithSideEffects_HeldForFollower(t *testing.T) {
	t.Parallel()
	e := newNotifyEnv(t)
	child := e.newChild(t, e.task.ID, "side-effect child")
	childChat := e.chatOf(t, child.ID)
	seedResumableSession(t, e.st, childChat)

	if _, err := e.st.CreateRun(store.Run{
		ID: "r-se-1", TaskID: child.ID, ChatID: childChat,
		Provider: "glm", Prompt: "push changes", Status: "running",
		ReplyChatID: e.parentChat.ID, Origin: store.ChatQueueSourceAgent,
		StartedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatalf("CreateRun: %v", err)
	}
	for i, row := range eventRows(t, shellCall) {
		if _, err := e.st.AppendRunEvent("r-se-1", int64(i), row.EventData); err != nil {
			t.Fatalf("AppendRunEvent: %v", err)
		}
	}

	reg2 := newTestRegistry(t, e.st)
	reg2.SetStarter(e.wm, e.runner)
	reg2.SetNotifyDebounce(0)
	reg2.SetAutoResumeAfterRestart(true)

	if resumed := reg2.ResumeInterruptedRuns(); len(resumed) != 0 {
		t.Fatalf("ResumeInterruptedRuns() = %v, want none for run with side effects", resumed)
	}
	if _, held := reg2.chatHeldForHuman(childChat); !held {
		t.Fatalf("chatHeldForHuman(%d) = false, want true", childChat)
	}
	reg2.NotifyPendingChildren()

	evs := e.events(t, e.parentChat.ID)
	if len(evs) != 1 {
		t.Fatalf("parent child_event count = %d, want 1", len(evs))
	}
	if !strings.Contains(evs[0].Prompt, "may have changed things") {
		t.Fatalf("follower notification = %q, want side-effects summary", evs[0].Prompt)
	}
}

// TestRestart_HumanStoppedRun_NotResumed verifies that a run stopped by a
// Human (StatusStopped, StopReason == "") is NOT auto-resumed after a restart
// even when autoResumeAfterRestart is ON (#1207).
func TestRestart_HumanStoppedRun_NotResumed(t *testing.T) {
	t.Parallel()
	e := newQueuedTestEnv(t, "")
	chat, err := e.wm.DefaultChat(e.task.ID)
	if err != nil {
		t.Fatalf("DefaultChat: %v", err)
	}
	seedResumableSession(t, e.st, chat.ID)

	now := time.Now().UTC()
	if _, err := e.st.CreateRun(store.Run{
		ID: "r-human-stop", TaskID: e.task.ID, ChatID: chat.ID,
		Provider: "glm", Prompt: "stopped by human", Status: "running",
		Origin: store.ChatQueueSourceHuman, StartedAt: now.Add(-time.Minute),
	}); err != nil {
		t.Fatalf("CreateRun: %v", err)
	}
	// Human stop writes status=stopped with empty stop_reason.
	if _, err := e.st.UpdateRunStatus("r-human-stop", string(StatusStopped), &now, "", ""); err != nil {
		t.Fatalf("UpdateRunStatus: %v", err)
	}
	_ = e.st.UpdateRunSideEffects("r-human-stop", store.SideEffectsNone)

	reg2 := newTestRegistry(t, e.st)
	reg2.SetStarter(e.wm, e.runner)
	reg2.SetAutoResumeAfterRestart(true)

	if resumed := reg2.ResumeInterruptedRuns(); len(resumed) != 0 {
		t.Fatalf("ResumeInterruptedRuns() = %v, want none for Human-stopped run", resumed)
	}
	if n := e.runCount(t, chat.ID); n != 1 {
		t.Fatalf("runs on chat = %d, want 1", n)
	}
}

// TestRestart_SecondInterruption_GoesToFollowerNotResume verifies the at-most-once
// rule: a run that was already created by automatic resume and gets interrupted
// a second time is NOT resumed again — it goes to its follower instead (#1207).
func TestRestart_SecondInterruption_GoesToFollowerNotResume(t *testing.T) {
	t.Parallel()
	e := newNotifyEnv(t)
	child := e.newChild(t, e.task.ID, "twice-interrupted child")
	childChat := e.chatOf(t, child.ID)
	seedResumableSession(t, e.st, childChat)

	// Simulate the second run (created by an earlier auto-resume) being
	// interrupted by another daemon crash/restart with no side effects.
	if _, err := e.st.CreateRun(store.Run{
		ID: "r-auto-2", TaskID: child.ID, ChatID: childChat,
		Provider: "glm", Prompt: AutoResumePrompt, Status: "running",
		ReplyChatID: e.parentChat.ID, Origin: store.ChatQueueSourceAutoResume,
		FailoverOf: "r-orig-1", StartedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatalf("CreateRun: %v", err)
	}
	for i, row := range eventRows(t, toolEv("1", "Read", "success", "")) {
		if _, err := e.st.AppendRunEvent("r-auto-2", int64(i), row.EventData); err != nil {
			t.Fatalf("AppendRunEvent: %v", err)
		}
	}

	reg2 := newTestRegistry(t, e.st)
	reg2.SetStarter(e.wm, e.runner)
	reg2.SetNotifyDebounce(0)
	reg2.SetAutoResumeAfterRestart(true)

	if resumed := reg2.ResumeInterruptedRuns(); len(resumed) != 0 {
		t.Fatalf("ResumeInterruptedRuns() = %v, want none on second interruption", resumed)
	}
	reg2.NotifyPendingChildren()

	evs := e.events(t, e.parentChat.ID)
	if len(evs) != 1 {
		t.Fatalf("parent child_event count = %d, want 1 (escalated to follower)", len(evs))
	}
	if !strings.Contains(evs[0].Prompt, "r-auto-2") {
		t.Fatalf("follower notification = %q, want run r-auto-2", evs[0].Prompt)
	}
}

// TestRunEnd_NoHandoff_EscalatesToFollower verifies that a seat-contract run
// (lead/peer/validator) that finishes StatusDone without a json handoff
// (done/blocked/failed) or validation verdict is reported to its follower as an
// escalation ("stopped without handoff", with the stop reason), NOT as done (#1207).
func TestRunEnd_NoHandoff_EscalatesToFollower(t *testing.T) {
	t.Parallel()
	e := newNotifyEnv(t)
	child := e.newChild(t, e.task.ID, "peer without handoff")
	childChat := e.chatOf(t, child.ID)

	noOrch := false
	peerProf, err := e.st.CreateAgentProfile(store.AgentProfile{
		Name: "peer-test", Provider: "glm", OrchestrationTools: &noOrch,
	})
	if err != nil {
		t.Fatalf("CreateAgentProfile: %v", err)
	}

	// 1. Peer run ends StatusDone with plain prose (no json handoff).
	now := time.Now().UTC()
	if _, err := e.st.CreateRun(store.Run{
		ID: "r-no-handoff", TaskID: child.ID, ChatID: childChat,
		Provider: "glm", Prompt: "do work", Status: string(StatusDone),
		StopReason: "end_turn", ReplyChatID: e.parentChat.ID,
		ProfileID: peerProf.ID, Origin: store.ChatQueueSourceAgent,
		StartedAt: now, FinishedAt: &now,
	}); err != nil {
		t.Fatalf("CreateRun: %v", err)
	}
	textRow := eventRows(t, taskrunner.Event{Type: taskrunner.EventTypeText, Text: "All done, looks great!"})[0]
	if _, err := e.st.AppendRunEvent("r-no-handoff", 0, textRow.EventData); err != nil {
		t.Fatalf("AppendRunEvent: %v", err)
	}

	if err := e.st.JournalRunSettled(child.ID, "r-no-handoff", childChat); err != nil {
		t.Fatalf("JournalRunSettled: %v", err)
	}
	e.reg.NotifyPendingChildren()
	evs := e.events(t, e.parentChat.ID)
	if len(evs) != 1 {
		t.Fatalf("parent child_event count = %d, want 1", len(evs))
	}
	block := evs[0].Prompt
	if !strings.Contains(block, "stopped without handoff") {
		t.Fatalf("follower block = %q, want 'stopped without handoff' escalation", block)
	}
	if !strings.Contains(block, "end_turn") {
		t.Fatalf("follower block = %q, want stop reason 'end_turn'", block)
	}
	if strings.Contains(block, "r-no-handoff: done") {
		t.Fatalf("follower block = %q, must NOT report as done", block)
	}

	// 2. Contrast: a peer run that DOES include a valid json handoff IS settled
	//    and reported as done.
	child2 := e.newChild(t, e.task.ID, "peer with handoff")
	child2Chat := e.chatOf(t, child2.ID)
	if _, err := e.st.CreateRun(store.Run{
		ID: "r-with-handoff", TaskID: child2.ID, ChatID: child2Chat,
		Provider: "glm", Prompt: "do work", Status: string(StatusDone),
		StopReason: "end_turn", ReplyChatID: e.parentChat.ID,
		ProfileID: peerProf.ID, Origin: store.ChatQueueSourceAgent,
		StartedAt: time.Now().UTC(), FinishedAt: &now,
	}); err != nil {
		t.Fatalf("CreateRun: %v", err)
	}
	handoffText := "```json\n{\"status\":\"done\",\"branch\":\"b\"}\n```\nFinished."
	textRow2 := eventRows(t, taskrunner.Event{Type: taskrunner.EventTypeText, Text: handoffText})[0]
	if _, err := e.st.AppendRunEvent("r-with-handoff", 0, textRow2.EventData); err != nil {
		t.Fatalf("AppendRunEvent: %v", err)
	}

	if err := e.st.JournalRunSettled(child2.ID, "r-with-handoff", child2Chat); err != nil {
		t.Fatalf("JournalRunSettled: %v", err)
	}
	e.reg.NotifyPendingChildren()
	evs2 := e.events(t, e.parentChat.ID)
	// The second notice may be coalesced into the still-queued first item, so
	// read every item together: one escalation (the no-handoff run) only, and
	// the handoff run reported as done.
	var all strings.Builder
	for _, ev := range evs2 {
		all.WriteString(ev.Prompt + "\n")
	}
	if n := strings.Count(all.String(), "stopped without handoff"); n != 1 {
		t.Fatalf("escalations = %d, want exactly 1 (only the no-handoff run): %q", n, all.String())
	}
	if !strings.Contains(all.String(), "r-with-handoff: done") {
		t.Fatalf("notices = %q, want 'r-with-handoff: done'", all.String())
	}
}
