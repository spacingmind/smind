package runs

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/attach"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner"
)

func waitForSteerState(t *testing.T, reg *Registry, runID, state string, timeout time.Duration) Event {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		hist, _, err := reg.History(runID)
		if err != nil {
			t.Fatalf("History: %v", err)
		}
		for _, e := range hist {
			if e.Type == taskrunner.EventTypeUserSteer && e.Steer != nil && e.Steer.State == state {
				return e
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("no user_steer state %q in %d events", state, len(hist))
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func queuePrompts(t *testing.T, st *store.Store, chatID int64, prompt string) int {
	t.Helper()
	items, err := st.ListChatQueue(chatID)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, it := range items {
		if it.Prompt == prompt {
			n++
		}
	}
	return n
}

func steerHuman(t *testing.T, e *queuedTestEnv, chatID int64, provider taskrunner.Provider, text string, perm taskrunner.PermissionSettings, level taskrunner.ThinkingLevel, opts ...StartOption) (StartOutcome, error) {
	t.Helper()
	return e.reg.StartWhenBusy(context.Background(), e.wm, e.runner, e.task.ID, chatID, provider, text, perm, level, WhenBusySteer, store.ChatQueueSourceHuman, 0, 0, opts...)
}

func TestSteer_ClaudeInjectsWhileTurnRuns(t *testing.T) {
	e := claudeScenarioEnv(t, "steer-hold")
	id := startClaude(t, e)
	chatID := e.chatIDOf(t, id)
	waitForText(t, e.reg, id, "holding", 10*time.Second)

	out, err := steerHuman(t, e, chatID, taskrunner.ProviderClaudeNative, "please also do this", taskrunner.PermissionSettings{}, "")
	if err != nil {
		t.Fatal(err)
	}
	if !out.Steered || out.RunID != id || out.SteerID == "" {
		t.Fatalf("outcome = %+v, want steered on %s", out, id)
	}
	echoed := waitForSteerState(t, e.reg, id, "echoed", 10*time.Second)
	if echoed.Steer.SteerID != out.SteerID || echoed.Steer.Text != "please also do this" || echoed.Steer.Source != store.ChatQueueSourceHuman {
		t.Fatalf("echoed = %+v", echoed.Steer)
	}
	raw, err := os.ReadFile(filepath.Join(*e.task.WorktreePath, "steer-stdin"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "please also do this") {
		t.Fatalf("steer-stdin = %s", raw)
	}
	waitForStatus(t, e.reg, id, StatusDone, 10*time.Second)
	if n := queuePrompts(t, e.st, chatID, "please also do this"); n != 0 {
		t.Fatalf("queued %d copies of a steer that landed", n)
	}
}

func TestSteer_ClaudeSingleResultStillOneResult(t *testing.T) {
	e := claudeScenarioEnv(t, "steer-hold")
	id := startClaude(t, e)
	chatID := e.chatIDOf(t, id)
	waitForText(t, e.reg, id, "holding", 10*time.Second)
	if _, err := steerHuman(t, e, chatID, taskrunner.ProviderClaudeNative, "more", taskrunner.PermissionSettings{}, ""); err != nil {
		t.Fatal(err)
	}
	waitForStatus(t, e.reg, id, StatusDone, 10*time.Second)
	hist, _, err := e.reg.History(id)
	if err != nil {
		t.Fatal(err)
	}
	done := 0
	for _, ev := range hist {
		if ev.Type == taskrunner.EventTypeDone {
			done++
		}
	}
	if done != 1 {
		t.Fatalf("done events = %d, want 1", done)
	}
	if runs := e.reg.List(chatID); len(runs) != 1 {
		t.Fatalf("runs = %d, want 1", len(runs))
	}
}

func TestSteer_EchoAnchorsEvent(t *testing.T) {
	e := claudeScenarioEnv(t, "steer-hold")
	id := startClaude(t, e)
	chatID := e.chatIDOf(t, id)
	waitForText(t, e.reg, id, "holding", 10*time.Second)
	out, err := steerHuman(t, e, chatID, taskrunner.ProviderClaudeNative, "anchor me", taskrunner.PermissionSettings{}, "")
	if err != nil {
		t.Fatal(err)
	}
	waitForSteerState(t, e.reg, id, "echoed", 10*time.Second)
	args, err := os.ReadFile(filepath.Join(*e.task.WorktreePath, "args"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(args), "--replay-user-messages") {
		t.Fatalf("argv missing --replay-user-messages:\n%s", args)
	}
	hist, _, err := e.reg.History(id)
	if err != nil {
		t.Fatal(err)
	}
	for _, ev := range hist {
		if ev.Type == taskrunner.EventTypeUserMessage && ev.Text == "anchor me" {
			t.Fatal("steer echo was also kept as a user message")
		}
		if ev.Type == taskrunner.EventTypeUserSteer && ev.Steer != nil && ev.Steer.State == "echoed" && ev.Steer.SteerID != out.SteerID {
			t.Fatalf("echoed id = %s, want %s", ev.Steer.SteerID, out.SteerID)
		}
	}
}

func TestSteer_WriteFailureEnqueuesOnce(t *testing.T) {
	e := claudeScenarioEnv(t, "hang")
	id := startClaude(t, e)
	chatID := e.chatIDOf(t, id)
	e.reg.testSteer = func(context.Context, int64, taskrunner.Provider, string) (taskrunner.SteerAck, error) {
		return taskrunner.SteerAck{}, errors.New("boom")
	}
	out, err := steerHuman(t, e, chatID, taskrunner.ProviderClaudeNative, "keep me", taskrunner.PermissionSettings{}, "")
	if err != nil {
		t.Fatal(err)
	}
	if !out.Queued || out.Steered || out.SteerFallback != "queue" || out.SteerFallbackReason != "write_failed" || out.SteerID == "" {
		t.Fatalf("outcome = %+v", out)
	}
	if n := queuePrompts(t, e.st, chatID, "keep me"); n != 1 {
		t.Fatalf("queue copies = %d, want 1", n)
	}
	item, err := e.st.GetChatQueueItem(out.QueueItemID)
	if err != nil {
		t.Fatal(err)
	}
	if item.Status != store.ChatQueueStatusQueued {
		t.Fatalf("status = %s, want queued", item.Status)
	}
	ev := waitForSteerState(t, e.reg, id, "queued", 2*time.Second)
	if ev.Steer.SteerID != out.SteerID {
		t.Fatalf("queued steer id = %s, want %s", ev.Steer.SteerID, out.SteerID)
	}
	_, st, err := e.reg.History(id)
	if err != nil {
		t.Fatal(err)
	}
	if st.Status != StatusRunning {
		t.Fatalf("status = %s, want running", st.Status)
	}
}

func TestSteer_RunFinishedInRaceEnqueues(t *testing.T) {
	e := claudeScenarioEnv(t, "hang")
	id := startClaude(t, e)
	chatID := e.chatIDOf(t, id)
	e.reg.testSteer = func(context.Context, int64, taskrunner.Provider, string) (taskrunner.SteerAck, error) {
		if err := e.reg.Stop(id); err != nil {
			return taskrunner.SteerAck{}, err
		}
		deadline := time.Now().Add(5 * time.Second)
		for {
			_, st, err := e.reg.History(id)
			if err == nil && st.Status != StatusRunning {
				break
			}
			if time.Now().After(deadline) {
				return taskrunner.SteerAck{}, errors.New("run did not finish")
			}
			time.Sleep(5 * time.Millisecond)
		}
		return taskrunner.SteerAck{}, errors.New("closed")
	}
	out, err := steerHuman(t, e, chatID, taskrunner.ProviderClaudeNative, "race me", taskrunner.PermissionSettings{}, "")
	if err != nil {
		t.Fatal(err)
	}
	if !out.Queued || out.SteerFallbackReason == "" {
		t.Fatalf("outcome = %+v, want a queued fallback", out)
	}
	if n := queuePrompts(t, e.st, chatID, "race me"); n != 1 {
		t.Fatalf("queue copies = %d, want 1", n)
	}
}

func TestSteer_NeverDuplicatesOnFallback(t *testing.T) {
	e := newQueuedTestEnv(t, "hang")
	runID := e.startRun(t, "a")
	chatID := e.chatIDOf(t, runID)
	waitForHistoryLen(t, e.reg, runID, 1, 5*time.Second)
	t.Cleanup(func() { _ = e.reg.Stop(runID) })

	for _, text := range []string{"one", "two"} {
		out, err := steerHuman(t, e, chatID, taskrunner.ProviderGLM, text, taskrunner.PermissionSettings{}, "")
		if err != nil {
			t.Fatal(err)
		}
		if !out.Queued || out.SteerFallbackReason != "unsupported" {
			t.Fatalf("outcome = %+v", out)
		}
	}
	items, err := e.st.ListChatQueue(chatID)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 {
		t.Fatalf("queue len = %d, want 2", len(items))
	}
}

func TestSteer_OneInFlightPerRun(t *testing.T) {
	e := claudeScenarioEnv(t, "hang")
	id := startClaude(t, e)
	chatID := e.chatIDOf(t, id)
	var mu sync.Mutex
	n := 0
	started := make(chan struct{})
	release := make(chan struct{})
	e.reg.testSteer = func(context.Context, int64, taskrunner.Provider, string) (taskrunner.SteerAck, error) {
		mu.Lock()
		n++
		c := n
		mu.Unlock()
		if c == 1 {
			close(started)
			<-release
		}
		return taskrunner.SteerAck{EchoedNow: true}, nil
	}
	errc := make(chan error, 1)
	go func() {
		_, err := steerHuman(t, e, chatID, taskrunner.ProviderClaudeNative, "first", taskrunner.PermissionSettings{}, "")
		errc <- err
	}()
	<-started
	_, err := steerHuman(t, e, chatID, taskrunner.ProviderClaudeNative, "second", taskrunner.PermissionSettings{}, "")
	close(release)
	if err == nil || !strings.Contains(err.Error(), "a steer is already pending") {
		t.Fatalf("second steer error = %v", err)
	}
	if first := <-errc; first != nil {
		t.Fatalf("first steer: %v", first)
	}
	mu.Lock()
	got := n
	mu.Unlock()
	if got != 1 {
		t.Fatalf("provider writes = %d, want 1", got)
	}
	if nq := queuePrompts(t, e.st, chatID, "second"); nq != 0 {
		t.Fatalf("second steer enqueued %d items", nq)
	}
}

func TestSteer_RejectsAttachmentsAndSettingChanges(t *testing.T) {
	e := claudeScenarioEnv(t, "hang")
	id := startClaude(t, e)
	chatID := e.chatIDOf(t, id)

	_, err := steerHuman(t, e, chatID, taskrunner.ProviderClaudeNative, "x", taskrunner.PermissionSettings{}, "",
		WithAttachments(attach.Set{ID: "s", Items: []attach.Item{{Kind: "file"}}}, nil))
	if err == nil || err.Error() != "runs: steer: attachments are not accepted" {
		t.Fatalf("attachments error = %v", err)
	}
	long := strings.Repeat("a", steerTextCap+1)
	_, err = steerHuman(t, e, chatID, taskrunner.ProviderClaudeNative, long, taskrunner.PermissionSettings{}, "")
	if err == nil || !strings.Contains(err.Error(), "65536") {
		t.Fatalf("length error = %v", err)
	}
	_, err = steerHuman(t, e, chatID, taskrunner.ProviderClaudeNative, "mode", taskrunner.PermissionSettings{Mode: "plan"}, "")
	if err == nil || err.Error() != errSteerSettings.Error() {
		t.Fatalf("mode error = %v", err)
	}
	_, err = steerHuman(t, e, chatID, taskrunner.ProviderClaudeNative, "think", taskrunner.PermissionSettings{}, taskrunner.ThinkingLevelStandard)
	if err == nil || err.Error() != errSteerSettings.Error() {
		t.Fatalf("thinking error = %v", err)
	}
	if n := len(mustQueue(t, e.st, chatID)); n != 0 {
		t.Fatalf("claude queue len = %d, want 0", n)
	}

	g := newQueuedTestEnv(t, "hang")
	gid := g.startRun(t, "a")
	gchat := g.chatIDOf(t, gid)
	waitForHistoryLen(t, g.reg, gid, 1, 5*time.Second)
	t.Cleanup(func() { _ = g.reg.Stop(gid) })
	_, err = steerHuman(t, g, gchat, taskrunner.ProviderGLM, "auto", taskrunner.PermissionSettings{AutoAccept: true}, "")
	if err == nil || err.Error() != errSteerSettings.Error() {
		t.Fatalf("autoAccept error = %v", err)
	}
	_, err = steerHuman(t, g, gchat, taskrunner.ProviderGLM, "model", taskrunner.PermissionSettings{}, "", WithModel("fake-model-b"))
	if err == nil || err.Error() != errSteerSettings.Error() {
		t.Fatalf("model error = %v", err)
	}
	if n := len(mustQueue(t, g.st, gchat)); n != 0 {
		t.Fatalf("glm queue len = %d, want 0", n)
	}
}

func mustQueue(t *testing.T, st *store.Store, chatID int64) []store.ChatQueueItem {
	t.Helper()
	items, err := st.ListChatQueue(chatID)
	if err != nil {
		t.Fatal(err)
	}
	return items
}

func TestSteer_AgentAndRemoteSourcesDowngradedToQueue(t *testing.T) {
	e := claudeScenarioEnv(t, "hang")
	id, err := e.reg.Start(context.Background(), e.wm, e.runner, e.task.ID, 0, taskrunner.ProviderClaudeNative, "do the thing", taskrunner.PermissionSettings{Mode: "plan"}, "")
	if err != nil {
		t.Fatal(err)
	}
	chatID := e.chatIDOf(t, id)
	var calls int
	e.reg.testSteer = func(context.Context, int64, taskrunner.Provider, string) (taskrunner.SteerAck, error) {
		calls++
		return taskrunner.SteerAck{EchoedNow: true}, nil
	}
	perm := taskrunner.PermissionSettings{Mode: "plan"}
	for _, source := range []string{store.ChatQueueSourceAgent, store.ChatQueueSourceRemote} {
		out, err := e.reg.StartWhenBusy(context.Background(), e.wm, e.runner, e.task.ID, chatID, taskrunner.ProviderClaudeNative, "from "+source, perm, "", WhenBusySteer, source, 1, 1)
		if err != nil {
			t.Fatal(err)
		}
		if !out.Queued || out.Steered || out.SteerFallbackReason != "source" {
			t.Fatalf("%s outcome = %+v", source, out)
		}
	}
	if calls != 0 {
		t.Fatalf("provider writes = %d, want 0", calls)
	}
	out, err := e.reg.StartWhenBusy(context.Background(), e.wm, e.runner, e.task.ID, chatID, taskrunner.ProviderClaudeNative, "from orchestrator", perm, "", WhenBusySteer, store.ChatQueueSourceOrchestrator, 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	if !out.Steered || out.RunID != id || calls != 1 {
		t.Fatalf("orchestrator outcome = %+v calls = %d", out, calls)
	}
}

func TestSteer_CannotReachRespondPermission(t *testing.T) {
	e := claudeScenarioEnv(t, "hang")
	id := startClaude(t, e)
	chatID := e.chatIDOf(t, id)
	e.reg.mu.Lock()
	r := e.reg.runs[id]
	e.reg.mu.Unlock()
	ch := make(chan permissionAnswer, 1)
	r.mu.Lock()
	r.pendingPermissions["perm-1"] = &pendingPermission{ch: ch}
	r.mu.Unlock()
	e.reg.testSteer = func(context.Context, int64, taskrunner.Provider, string) (taskrunner.SteerAck, error) {
		return taskrunner.SteerAck{EchoedNow: true}, nil
	}
	out, err := steerHuman(t, e, chatID, taskrunner.ProviderClaudeNative, "no grant", taskrunner.PermissionSettings{}, "")
	if err != nil || !out.Steered {
		t.Fatalf("steer = %+v %v", out, err)
	}
	select {
	case ans := <-ch:
		t.Fatalf("steer answered the permission: %+v", ans)
	default:
	}
	hist, _, err := e.reg.History(id)
	if err != nil {
		t.Fatal(err)
	}
	for _, ev := range hist {
		if ev.Type == taskrunner.EventTypePermissionResolved {
			t.Fatal("steer recorded permission_resolved")
		}
	}
}

func TestSteer_UnsupportedProviderDegradesToQueue(t *testing.T) {
	e := newQueuedTestEnv(t, "hang")
	runID := e.startRun(t, "a")
	chatID := e.chatIDOf(t, runID)
	waitForHistoryLen(t, e.reg, runID, 1, 5*time.Second)
	t.Cleanup(func() { _ = e.reg.Stop(runID) })
	calls := 0
	e.reg.testSteer = func(context.Context, int64, taskrunner.Provider, string) (taskrunner.SteerAck, error) {
		calls++
		return taskrunner.SteerAck{}, nil
	}
	out, err := steerHuman(t, e, chatID, taskrunner.ProviderGLM, "later", taskrunner.PermissionSettings{}, "")
	if err != nil {
		t.Fatal(err)
	}
	if calls != 0 || !out.Queued || out.SteerFallback != "queue" || out.SteerFallbackReason != "unsupported" || out.RunID != "" {
		t.Fatalf("calls=%d outcome=%+v", calls, out)
	}
	if n := queuePrompts(t, e.st, chatID, "later"); n != 1 {
		t.Fatalf("queue copies = %d, want 1", n)
	}
	ev := waitForSteerState(t, e.reg, runID, "queued", 2*time.Second)
	if ev.Steer.Text != "later" || ev.Steer.SteerID != out.SteerID {
		t.Fatalf("event = %+v", ev.Steer)
	}
}

func TestSteer_IdleChatStartsNormally(t *testing.T) {
	e := newQueuedTestEnv(t, "reply")
	out, err := e.reg.StartWhenBusy(context.Background(), e.wm, e.runner, e.task.ID, 0, taskrunner.ProviderGLM, "hello", taskrunner.PermissionSettings{}, "", WhenBusySteer, store.ChatQueueSourceHuman, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if out.Steered || out.Queued || out.RunID == "" || out.SteerID != "" {
		t.Fatalf("outcome = %+v, want a normal start", out)
	}
	waitForStatus(t, e.reg, out.RunID, StatusDone, 10*time.Second)
}

func TestSteer_NewEventIgnoredByOldDecoder(t *testing.T) {
	if taskrunner.EventTypeUserSteer != 15 {
		t.Fatalf("user_steer type = %d, want 15", taskrunner.EventTypeUserSteer)
	}
	ev := taskrunner.SteerEvent{SteerID: "s1", Text: "hi", Source: "human", State: "sent", At: time.Unix(1, 0).UTC()}
	b, err := json.Marshal(persistedEvent{Type: taskrunner.EventTypeUserSteer, Text: "hi", Steer: &ev})
	if err != nil {
		t.Fatal(err)
	}
	var old struct {
		Type taskrunner.EventType `json:"type"`
		Text string               `json:"text"`
	}
	if err := json.Unmarshal(b, &old); err != nil {
		t.Fatal(err)
	}
	if old.Type != 15 || old.Text != "hi" {
		t.Fatalf("old decoder = %+v", old)
	}
	var back persistedEvent
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatal(err)
	}
	if back.Steer == nil || back.Steer.SteerID != "s1" || back.Steer.State != "sent" {
		t.Fatalf("round trip = %+v", back.Steer)
	}
}

func TestWhenBusy_InterruptUnchanged(t *testing.T) {
	e := newQueuedTestEnv(t, "hang")
	runID := e.startRun(t, "a")
	chatID := e.chatIDOf(t, runID)
	waitForHistoryLen(t, e.reg, runID, 1, 5*time.Second)
	out, err := e.reg.StartWhenBusy(context.Background(), e.wm, e.runner, e.task.ID, chatID, taskrunner.ProviderGLM, "stop me", taskrunner.PermissionSettings{}, "", WhenBusyInterrupt, store.ChatQueueSourceHuman, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if !out.Queued || out.Steered {
		t.Fatalf("outcome = %+v", out)
	}
	item, err := e.st.GetChatQueueItem(out.QueueItemID)
	if err != nil {
		t.Fatal(err)
	}
	if item.Priority != 1 {
		t.Fatalf("priority = %d, want 1", item.Priority)
	}
	waitForStatus(t, e.reg, runID, StatusStopped, 5*time.Second)
}

func TestCodex_TurnSteerMismatchFallsBackToQueue(t *testing.T) {
	wm, st := newTestWorkspaceManager(t)
	task := newTestTask(t, wm, "hang")
	reg := newTestRegistry(t, st)
	runner := taskrunner.New(wm,
		taskrunner.WithSessionStore(taskrunner.NewChatSessionStore(st)),
		taskrunner.WithCodexCommand([]string{fakeCodexAgentPath}))
	reg.SetStarter(wm, runner)
	runID, err := reg.Start(context.Background(), wm, runner, task.ID, 0, taskrunner.ProviderCodexNative, "hi", taskrunner.PermissionSettings{}, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = reg.Stop(runID) })
	waitForText(t, reg, runID, "before hang", 10*time.Second)
	_, status, err := reg.History(runID)
	if err != nil {
		t.Fatal(err)
	}
	chatID := status.ChatID
	out, err := reg.StartWhenBusy(context.Background(), wm, runner, task.ID, chatID, taskrunner.ProviderCodexNative, "nudge", taskrunner.PermissionSettings{}, "", WhenBusySteer, store.ChatQueueSourceHuman, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if !out.Steered || out.RunID != runID || out.SteerID == "" {
		t.Fatalf("first steer = %+v", out)
	}
	raw, err := os.ReadFile(filepath.Join(*task.WorktreePath, "steer-params"))
	if err != nil {
		t.Fatal(err)
	}
	var params struct {
		ExpectedTurnID string `json:"expectedTurnId"`
	}
	if err := json.Unmarshal(raw, &params); err != nil {
		t.Fatal(err)
	}
	if params.ExpectedTurnID != "fake-turn-1" {
		t.Fatalf("expectedTurnId = %q, body %s", params.ExpectedTurnID, raw)
	}
	second, err := reg.StartWhenBusy(context.Background(), wm, runner, task.ID, chatID, taskrunner.ProviderCodexNative, "later", taskrunner.PermissionSettings{}, "", WhenBusySteer, store.ChatQueueSourceHuman, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if second.Steered || !second.Queued || second.SteerFallback != "queue" {
		t.Fatalf("second steer = %+v", second)
	}
	if n := queuePrompts(t, st, chatID, "later"); n != 1 {
		t.Fatalf("queue copies = %d, want 1", n)
	}
}
