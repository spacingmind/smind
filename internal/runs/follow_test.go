package runs

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/events"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner"
	"github.com/spacingmind/smind/internal/workspace"
)

func (e *notifyEnv) noticeCount(t *testing.T, followerTask int64, runID string, state string) int {
	t.Helper()
	var n int
	if err := e.st.DB().QueryRow(`SELECT COUNT(*) FROM follow_notices WHERE notice_id = ? AND state = ?`,
		store.FollowNoticeID(followerTask, runID), state).Scan(&n); err != nil {
		t.Fatalf("read follow_notices: %v", err)
	}
	return n
}

func (e *notifyEnv) sendAs(t *testing.T, taskID int64, source string, fromTask, fromChat int64, opts ...StartOption) string {
	t.Helper()
	out, err := e.reg.StartWhenBusy(context.Background(), e.wm, e.runner, taskID, 0, taskrunner.ProviderGLM, "work", taskrunner.PermissionSettings{}, "", WhenBusyReject, source, fromTask, fromChat, opts...)
	if err != nil {
		t.Fatalf("StartWhenBusy() error = %v", err)
	}
	waitForStatus(t, e.reg, out.RunID, StatusDone, 10*time.Second)
	e.waitSettled(t, out.RunID)
	evalFollows(t, e.reg, taskID)
	return out.RunID
}

// Follow_Explicit_StandingUntilExpiry: an explicit standing follow notices the
// target's runs until its follow_until passes; then it is cancelled silently.
func TestFollow_Explicit_StandingUntilExpiry(t *testing.T) {
	e := newNotifyEnv(t)
	e.reg.SetNotifyDebounce(time.Hour) // hold the items so they can be read
	watcher := e.newChild(t, e.task.ID, "Watcher")
	watcherChat := e.chatOf(t, watcher.ID)
	// A chat with a finished run is a live destination for the notice.
	e.sendAs(t, watcher.ID, store.ChatQueueSourceHuman, 0, 0)

	until := time.Now().Add(time.Hour).UTC()
	f, suppressed, err := e.st.CreateExplicitFollow(watcher.ID, watcherChat, e.child.ID, store.FollowKindRun, &until)
	if err != nil || suppressed != "" {
		t.Fatalf("create = %+v, %q, %v", f, suppressed, err)
	}
	e.childRun(t, e.child.ID, StatusDone)
	if n := len(e.events(t, watcherChat)); n != 1 {
		t.Fatalf("watcher notices = %d, want 1", n)
	}
	// Expire it: the next evaluation cancels it and enqueues nothing.
	if _, err := e.st.DB().Exec(`UPDATE follows SET follow_until = ? WHERE id = ?`, time.Now().Add(-time.Minute).UTC(), f.ID); err != nil {
		t.Fatal(err)
	}
	e.childRun(t, e.child.ID, StatusDone)
	if n := len(e.events(t, watcherChat)); n != 1 {
		t.Fatalf("watcher notices after expiry = %d, want 1", n)
	}
	if got, _ := e.st.GetFollow(f.ID); got.State != store.FollowCancelled {
		t.Fatalf("follow state = %q, want cancelled", got.State)
	}
}

// Follow_ParentDispatch_EquivalentToChildEvent: the parent-sent case produces
// the exact text and timing the reply-chat notifier produced, now through the
// standing follow (the run carries no reply chat and no parent_notified_at).
func TestFollow_ParentDispatch_EquivalentToChildEvent(t *testing.T) {
	e := newNotifyEnv(t)
	e.reg.SetNotifyDebounce(time.Hour) // hold the item so it can be read before it delivers
	runID := e.childRun(t, e.child.ID, StatusDone)

	items := e.events(t, e.parentChat.ID)
	if len(items) != 1 {
		t.Fatalf("child_event items = %d, want 1: %+v", len(items), items)
	}
	run, err := e.st.GetRun(runID)
	if err != nil {
		t.Fatal(err)
	}
	child, _ := e.st.GetTask(e.child.ID)
	want := BuildChildEventBlock(e.reg.childEventFacts(child, run))
	if items[0].Prompt != want {
		t.Fatalf("notice text differs from today's child-event block:\n got %q\nwant %q", items[0].Prompt, want)
	}
	if !strings.Contains(items[0].Prompt, "run "+runID) {
		t.Fatalf("notice does not name the dispatch run %s: %q", runID, items[0].Prompt)
	}
	if hold := items[0].NotBefore.Sub(items[0].CreatedAt); hold < 59*time.Minute || hold > 61*time.Minute {
		t.Fatalf("debounce hold = %v, want about 1h", hold)
	}
	if run.ReplyChatID != 0 || run.ParentNotifiedAt != nil {
		t.Fatalf("run reply_chat_id=%d parent_notified_at=%v, want the follow to carry it", run.ReplyChatID, run.ParentNotifiedAt)
	}
	if !e.notified(t, runID) {
		t.Fatal("no notice recorded for the run")
	}
}

// Follow_Parent_HumanSentChildRun_Notifies is G5: a child run started by a
// human send (no sender ids) still tells the parent.
func TestFollow_Parent_HumanSentChildRun_Notifies(t *testing.T) {
	e := newNotifyEnv(t)
	runID := e.sendAs(t, e.child.ID, store.ChatQueueSourceHuman, 0, 0)
	waitUntil(t, "parent heard the human-sent child run", func() bool { return len(e.events(t, e.parentChat.ID)) == 1 })
	if !strings.Contains(e.events(t, e.parentChat.ID)[0].Prompt, "run "+runID) {
		t.Fatalf("notice = %q, want it to name run %s", e.events(t, e.parentChat.ID)[0].Prompt, runID)
	}
}

// Follow_GrantSend_NotifiesSupervisorOnFinish is G6: a supervisor that is not
// the lead's parent sends to it through a #1203 grant and hears when it finishes.
func TestFollow_GrantSend_NotifiesSupervisorOnFinish(t *testing.T) {
	e := newNotifyEnv(t)
	lead := e.newChild(t, e.child.ID, "Lead")
	leadChat := e.chatOf(t, lead.ID)
	prof, err := e.st.CreateAgentProfile(store.AgentProfile{Name: "supervisor", Provider: "glm"})
	if err != nil {
		t.Fatal(err)
	}
	g, err := e.st.CreateChatSendGrant(e.task.ID, prof.ID, lead.ID, leadChat)
	if err != nil {
		t.Fatal(err)
	}
	runID := e.sendAs(t, lead.ID, store.ChatQueueSourceAgent, e.task.ID, e.parentChat.ID, WithSendGrant(g.ID), WithProfile(prof.ID))
	waitUntil(t, "supervisor heard the lead finish", func() bool { return len(e.events(t, e.parentChat.ID)) == 1 })
	if !strings.Contains(e.events(t, e.parentChat.ID)[0].Prompt, "run "+runID) {
		t.Fatalf("notice = %q, want it to name run %s", e.events(t, e.parentChat.ID)[0].Prompt, runID)
	}
	// The follow is settled after its notice is queued, so the notice alone does not say it is.
	waitUntil(t, "the supervisor's grant follow on the lead settles", func() bool {
		fs, err := e.st.ListFollowsOfFollower(e.task.ID)
		if err != nil {
			t.Fatal(err)
		}
		return slices.ContainsFunc(fs, func(f store.Follow) bool {
			return f.TargetTaskID == lead.ID && f.Origin == store.FollowOriginGrant && f.DispatchRunID == runID && f.State == store.FollowSettled
		})
	})
}

// Peer_Handoff_ReachesLead is #1209: a peer's final report reaches its lead even
// when a human, not the lead, sent the peer's prompt. (The handoff json block is
// kept whole up to 4 KB by BuildChildEventBlock; childevent_text_test covers it.)
func TestPeer_Handoff_ReachesLead(t *testing.T) {
	e := newNotifyEnv(t)
	peer := e.newChild(t, e.task.ID, "Peer")
	runID := e.sendAs(t, peer.ID, store.ChatQueueSourceHuman, 0, 0)
	waitUntil(t, "lead heard the peer", func() bool { return len(e.events(t, e.parentChat.ID)) == 1 })
	p := e.events(t, e.parentChat.ID)[0].Prompt
	if !strings.Contains(p, "run "+runID) || !strings.Contains(p, "<child-response") {
		t.Fatalf("notice = %q, want the run id and the peer's response", p)
	}
}

// Follow_NoticeIdempotentAcrossRestart: replaying the whole journal, and the
// startup sweep, enqueue nothing more.
func TestFollow_NoticeIdempotentAcrossRestart(t *testing.T) {
	e := newNotifyEnv(t)
	e.reg.SetNotifyDebounce(time.Hour)
	e.childRun(t, e.child.ID, StatusDone)
	waitUntil(t, "the first notice", func() bool { return len(e.events(t, e.parentChat.ID)) == 1 })
	if n := len(e.events(t, e.parentChat.ID)); n != 1 {
		t.Fatalf("items = %d, want 1", n)
	}
	if _, err := e.st.DB().Exec(`UPDATE event_consumers SET cursor = 0 WHERE name = ?`, FollowConsumerName); err != nil {
		t.Fatal(err)
	}
	e.st.SetEventWake(nil)
	d := attachFollowDispatcher(t, e.st, e.reg)
	if _, err := d.DispatchOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	e.reg.FollowConsumer().Sweep(context.Background())
	items := e.events(t, e.parentChat.ID)
	if len(items) != 1 || strings.Count(items[0].Prompt, "run ") != 1 {
		t.Fatalf("after replay + sweep: %+v, want still one notice", items)
	}
}

// Follow_SupersededDispatch_StaleNotice: a newer send supersedes the older
// dispatch; the older run's notice is recorded stale and enqueues nothing.
func TestFollow_SupersededDispatch_StaleNotice(t *testing.T) {
	e := newNotifyEnv(t)
	lead := e.newChild(t, e.child.ID, "Lead")
	leadChat := e.chatOf(t, lead.ID)
	mk := func(id string, status string) {
		fin := time.Now()
		r := store.Run{ID: id, TaskID: lead.ID, ChatID: leadChat, Provider: "glm", Prompt: "p", Status: status, StartedAt: time.Now(), ReplyChatID: e.parentChat.ID}
		if status != "running" {
			r.FinishedAt = &fin
		}
		if _, err := e.st.CreateRun(r); err != nil {
			t.Fatal(err)
		}
	}
	mk("old-dispatch", "running")
	mk("new-dispatch", "running")
	fs, _ := e.st.ListFollowsForTarget(lead.ID)
	var superseded, active int
	for _, f := range fs {
		switch f.State {
		case store.FollowSuperseded:
			superseded++
		case store.FollowActive:
			active++
		}
	}
	// the standing parent follow of Lead (its parent is Child) stays active too
	if superseded != 1 || active != 2 {
		t.Fatalf("follows superseded=%d active=%d, want 1 and 2 (new send + standing): %+v", superseded, active, fs)
	}
	if _, err := e.st.UpdateRunStatus("old-dispatch", "done", ptrTime(time.Now()), "", ""); err != nil {
		t.Fatal(err)
	}
	if err := e.st.JournalRunSettled(lead.ID, "old-dispatch", leadChat); err != nil {
		t.Fatal(err)
	}
	evalFollows(t, e.reg, lead.ID)
	if e.noticeCount(t, e.task.ID, "old-dispatch", store.NoticeStale) != 1 {
		t.Fatal("old dispatch notice was not recorded stale")
	}
	if n := len(e.events(t, e.parentChat.ID)); n != 0 {
		t.Fatalf("stale notice enqueued %d items", n)
	}
}

func ptrTime(t time.Time) *time.Time { return &t }

// Follow_PendingWork_SilentUntilSettled: while the target has queued work the
// follow is pending and silent; once the work ends the notice goes, once.
func TestFollow_PendingWork_SilentUntilSettled(t *testing.T) {
	e := newNotifyEnv(t)
	e.reg.SetNotifyDebounce(time.Hour)
	grand := e.newChild(t, e.child.ID, "Grand")
	writeScenario(t, grand, "hold")
	out, err := e.reg.StartWhenBusy(context.Background(), e.wm, e.runner, grand.ID, 0, taskrunner.ProviderGLM, "work", taskrunner.PermissionSettings{}, "", WhenBusyReject, store.ChatQueueSourceHuman, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	waitForStatus(t, e.reg, out.RunID, StatusRunning, 5*time.Second)
	runID := e.sendAs(t, e.child.ID, store.ChatQueueSourceHuman, 0, 0)
	if n := len(e.events(t, e.parentChat.ID)); n != 0 {
		t.Fatalf("parent heard while a descendant runs: %d items", n)
	}
	waitUntil(t, "the follow goes pending", func() bool {
		f, _ := e.st.ListFollowsForTarget(e.child.ID)
		return len(f) == 1 && f[0].State == store.FollowPending
	})
	fs, _ := e.st.ListFollowsForTarget(e.child.ID)
	if len(fs) != 1 || fs[0].State != store.FollowPending {
		t.Fatalf("follow = %+v, want one pending standing follow", fs)
	}
	// the Child hears Grand on its own chat; deliver at once so it settles
	e.reg.SetNotifyDebounce(0)
	release(t, grand)
	waitForStatus(t, e.reg, out.RunID, StatusDone, 10*time.Second)
	waitUntil(t, "parent heard once the subtree settled", func() bool { return len(e.events(t, e.parentChat.ID)) == 1 })
	waitUntil(t, "the run is noticed", func() bool { return e.notified(t, runID) })
	// The notice row lands before noticeFollow flips the follow back to active
	// (settle runs after the enqueue), so wait instead of racing the notifier:
	// CI under load read the state while it was still pending.
	waitUntil(t, "the standing follow goes active again", func() bool {
		fs, _ := e.st.ListFollowsForTarget(e.child.ID)
		return len(fs) == 1 && fs[0].State == store.FollowActive
	})
}

// A pending follow goes loud after orchestration.follow.pendingLimitMinutes.
func TestFollow_PendingLimit_NoticeGoesAnyway(t *testing.T) {
	e := newNotifyEnv(t)
	e.reg.SetNotifyDebounce(time.Hour)
	e.reg.SetFollowPendingLimit(time.Millisecond)
	grand := e.newChild(t, e.child.ID, "Grand")
	writeScenario(t, grand, "hold")
	out, err := e.reg.StartWhenBusy(context.Background(), e.wm, e.runner, grand.ID, 0, taskrunner.ProviderGLM, "work", taskrunner.PermissionSettings{}, "", WhenBusyReject, store.ChatQueueSourceHuman, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	waitForStatus(t, e.reg, out.RunID, StatusRunning, 5*time.Second)
	e.sendAs(t, e.child.ID, store.ChatQueueSourceHuman, 0, 0) // goes pending
	time.Sleep(20 * time.Millisecond)
	evalFollows(t, e.reg, e.child.ID)
	if n := len(e.events(t, e.parentChat.ID)); n != 1 {
		t.Fatalf("items after the pending limit = %d, want 1", n)
	}
	release(t, grand)
	waitForStatus(t, e.reg, out.RunID, StatusDone, 10*time.Second)
}

// Archiving the target (or the follower) cancels its follows.
func TestFollow_ArchiveCancels(t *testing.T) {
	e := newNotifyEnv(t)
	if _, err := e.st.ArchiveTask(e.child.ID); err != nil {
		t.Fatal(err)
	}
	fs, _ := e.st.ListFollowsOfFollower(e.task.ID)
	for _, f := range fs {
		if f.TargetTaskID == e.child.ID && f.State != store.FollowCancelled {
			t.Fatalf("follow on archived target = %s, want cancelled", f.State)
		}
	}
}

var _ = workspace.WithParentTask

// orchestration.follow.onSend=false: a non-parent send adds no follow.
func TestFollow_OnSendOff_NoPerSendFollow(t *testing.T) {
	e := newNotifyEnv(t)
	e.reg.SetFollowOnSend(false)
	lead := e.newChild(t, e.child.ID, "Lead")
	e.sendAs(t, lead.ID, store.ChatQueueSourceAgent, e.task.ID, e.parentChat.ID)
	fs, _ := e.st.ListFollowsOfFollower(e.task.ID)
	for _, f := range fs {
		if f.TargetTaskID == lead.ID {
			t.Fatalf("per-send follow created with onSend off: %+v", f)
		}
	}
}

// rootGrantSend drives the live scenario's shape: a supervisor sends through a
// #1203 grant to a ROOT lead chat and the lead's run finishes.
func (e *notifyEnv) rootGrantSend(t *testing.T) (lead store.Task, runID string) {
	t.Helper()
	lead, err := e.wm.CreateTask(e.task.WorkspaceID, nil, "Root lead")
	if err != nil {
		t.Fatal(err)
	}
	leadChat := e.chatOf(t, lead.ID)
	prof, err := e.st.CreateAgentProfile(store.AgentProfile{Name: "supervisor-root", Provider: "glm"})
	if err != nil {
		t.Fatal(err)
	}
	g, err := e.st.CreateChatSendGrant(e.task.ID, prof.ID, lead.ID, leadChat)
	if err != nil {
		t.Fatal(err)
	}
	runID = e.sendAs(t, lead.ID, store.ChatQueueSourceAgent, e.task.ID, e.parentChat.ID, WithSendGrant(g.ID), WithProfile(prof.ID))
	return lead, runID
}

// Follow_RootLead_GrantSend_ExactlyOneNotice: grant to a root lead chat, the
// supervisor task_sends, the lead finishes: exactly one notice lands.
func TestFollow_RootLead_GrantSend_ExactlyOneNotice(t *testing.T) {
	e := newNotifyEnv(t)
	_, runID := e.rootGrantSend(t)
	waitUntil(t, "the supervisor's notice", func() bool { return len(e.events(t, e.parentChat.ID)) == 1 })
	time.Sleep(300 * time.Millisecond) // a duplicate would have arrived by now
	evalFollows(t, e.reg, e.task.ID)
	items := e.events(t, e.parentChat.ID)
	if len(items) != 1 || strings.Count(items[0].Prompt, "run ") != 1 || !strings.Contains(items[0].Prompt, "run "+runID) {
		t.Fatalf("supervisor items = %+v, want exactly one notice for run %s", items, runID)
	}
}

// Follow_RootLead_GrantSend_ReplayNoSecondNotice: replaying the whole journal
// and sweeping again leaves still exactly one notice.
func TestFollow_RootLead_GrantSend_ReplayNoSecondNotice(t *testing.T) {
	e := newNotifyEnv(t)
	e.reg.SetNotifyDebounce(time.Hour)
	lead, _ := e.rootGrantSend(t)
	waitUntil(t, "the supervisor's notice", func() bool { return len(e.events(t, e.parentChat.ID)) == 1 })
	if _, err := e.st.DB().Exec(`UPDATE event_consumers SET cursor = 0 WHERE name = ?`, FollowConsumerName); err != nil {
		t.Fatal(err)
	}
	d := attachFollowDispatcher(t, e.st, e.reg)
	if _, err := d.DispatchOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	e.reg.FollowConsumer().Sweep(context.Background())
	evalFollows(t, e.reg, lead.ID)
	items := e.events(t, e.parentChat.ID)
	if len(items) != 1 || strings.Count(items[0].Prompt, "run ") != 1 {
		t.Fatalf("after replay: %+v, want still exactly one notice", items)
	}
}

func TestTreeChannel_MentionWakesOnlyTarget(t *testing.T) {
	e := newNotifyEnv(t)
	e.reg.SetNotifyDebounce(time.Hour)
	childA := e.newChild(t, e.task.ID, "Child A")
	childB := e.newChild(t, e.task.ID, "Child B")
	chatA := e.chatOf(t, childA.ID)
	chatB := e.chatOf(t, childB.ID)
	// Make chats live destinations.
	e.sendAs(t, childA.ID, store.ChatQueueSourceHuman, 0, 0)
	e.sendAs(t, childB.ID, store.ChatQueueSourceHuman, 0, 0)

	// Append a mention that targets only child B.
	payload := map[string]any{"root": e.task.ID, "author": childA.ID, "body": "please check", "mention": childB.ID}
	b, _ := json.Marshal(payload)
	ev := events.Event{Kind: events.KindTreeMention, TaskID: e.task.ID, WorkspaceID: e.task.WorkspaceID, Payload: b}
	if _, err := e.st.AppendEventsReturning([]events.Event{ev}); err != nil {
		t.Fatalf("append mention: %v", err)
	}
	// Process via follow consumer.
	evs, err := e.st.ReadJournalEventsAfter(0, 1000)
	if err != nil {
		t.Fatal(err)
	}
	fc := e.reg.FollowConsumer()
	if err := fc.Process(context.Background(), evs); err != nil {
		t.Fatalf("process: %v", err)
	}
	fc.AfterProcess()

	itemsB := e.events(t, chatB)
	itemsA := e.events(t, chatA)
	if len(itemsB) == 0 {
		t.Fatalf("mentioned task got no wake; events=%+v", itemsB)
	}
	found := false
	for _, it := range itemsB {
		if strings.Contains(it.Prompt, "tree mention") && strings.Contains(it.Prompt, "please check") {
			found = true
		}
	}
	if !found {
		t.Fatalf("mention wake missing expected text: %+v", itemsB)
	}
	// Only target woke: child A must not get the mention.
	for _, it := range itemsA {
		if strings.Contains(it.Prompt, "tree mention") {
			t.Fatalf("non-target task was woken by mention: %+v", itemsA)
		}
	}
}

// TestFollow_OpenQuestions_RenderedForLead (#1281): the questions stored with a blocked
// handoff are part of the child event facts and the block the follow delivers (the
// notice text is BuildChildEventBlock(childEventFacts), see ParentDispatch_Equivalent).
func TestFollow_OpenQuestions_RenderedForLead(t *testing.T) {
	e := newNotifyEnv(t)
	e.reg.SetNotifyDebounce(time.Hour)
	runID := e.childRun(t, e.child.ID, StatusDone)
	if err := e.st.UpsertRunHandoff(store.RunHandoff{
		RunID: runID, TaskID: e.child.ID, Outcome: store.HandoffBlocked, Summary: "s", ResidualRisk: "r", Ownership: "o",
		OpenQuestions: []string{"Which API?", "30 days <ok>?"}, SubmittedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}
	run, _ := e.st.GetRun(runID)
	child, _ := e.st.GetTask(e.child.ID)
	block := BuildChildEventBlock(e.reg.childEventFacts(child, run))
	if !strings.Contains(block, `<open-questions task="`) || !strings.Contains(block, "Which API? | 30 days &lt;ok&gt;?") {
		t.Fatalf("block = %q, want the escaped open questions", block)
	}
}
