package runs

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner"
)

func TestLineStop_EveryStartPathRefuses(t *testing.T) {
	t.Parallel()

	wm, st := newTestWorkspaceManager(t)
	reg := newTestRegistry(t, st)
	// Delivery must actually attempt a start (not no-op on a missing starter)
	// for the leave-queued check below to mean anything.
	reg.SetStarter(wm, taskrunner.New(wm))
	ctx := context.Background()

	repo := newTestRepo(t)
	ws, err := wm.CreateWorkspace(repo, "ws", "manual", nil)
	if err != nil {
		t.Fatalf("CreateWorkspace: %v", err)
	}
	task, err := wm.CreateTask(ws.ID, nil, "t")
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	chat, err := wm.CreateChat(task.ID, "chat")
	if err != nil {
		t.Fatalf("CreateChat: %v", err)
	}

	_, _, err = st.PullLineStop(ws.ID, "agent:task:99", "incident", time.Now())
	if err != nil {
		t.Fatalf("PullLineStop: %v", err)
	}

	// Direct start path (task_send/run.start) goes through prepareStart.
	_, err = reg.Start(ctx, wm, nil, task.ID, chat.ID, taskrunner.ProviderClaudeNative, "hi", taskrunner.PermissionSettings{}, "")
	var lsErr *LineStoppedError
	if !errors.As(err, &lsErr) {
		t.Fatalf("Start err=%v want LineStoppedError", err)
	}
	if lsErr.WorkspaceID != ws.ID || lsErr.Reason != "incident" {
		t.Fatalf("lsErr=%+v", lsErr)
	}

	// StartWhenBusy (queueing path entry) also refuses via prepareStart.
	_, err = reg.StartWhenBusy(ctx, wm, nil, task.ID, chat.ID, taskrunner.ProviderClaudeNative, "hi", taskrunner.PermissionSettings{}, "", WhenBusyQueue, store.ChatQueueSourceHuman, 0, 0)
	if !errors.As(err, &lsErr) {
		t.Fatalf("StartWhenBusy err=%v want LineStoppedError", err)
	}

	// Queue delivery leaves the item queued (original order preserved) when the
	// line is stopped, so release can resume it.
	if _, err := st.EnqueueChatPrompt(chat.ID, "hello", `{"provider":"claude","permissionMode":"default"}`, store.ChatQueueSourceHuman, 0, 0, 0); err != nil {
		t.Fatalf("EnqueueChatPrompt: %v", err)
	}
	items, err := st.ListChatQueue(chat.ID)
	if err != nil {
		t.Fatalf("ListChatQueue: %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("queued items=%d want 1", len(items))
	}
	reg.deliverOne(chat.ID)
	items, err = st.ListChatQueue(chat.ID)
	if err != nil {
		t.Fatalf("ListChatQueue after deliver: %v", err)
	}
	if len(items) != 1 || items[0].Status != store.ChatQueueStatusQueued {
		t.Fatalf("items after deliver=%+v want 1 (must remain queued)", items)
	}
}

func TestLineStop_RunningRunsContinue(t *testing.T) {
	t.Parallel()
	// A run that is already running is not affected by a line stop: the stop is
	// checked only at start.
	wm, st := newTestWorkspaceManager(t)
	reg := newTestRegistry(t, st)
	_ = reg
	repo := newTestRepo(t)
	ws, err := wm.CreateWorkspace(repo, "ws", "manual", nil)
	if err != nil {
		t.Fatalf("CreateWorkspace: %v", err)
	}
	task, err := wm.CreateTask(ws.ID, nil, "t")
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	chat, err := wm.CreateChat(task.ID, "chat")
	if err != nil {
		t.Fatalf("CreateChat: %v", err)
	}
	now := time.Now()
	if _, err := st.CreateRun(store.Run{ID: "run-1", TaskID: task.ID, ChatID: chat.ID, Provider: "claude", Status: string(StatusRunning), Prompt: "hi", StartedAt: now}); err != nil {
		t.Fatalf("CreateRun: %v", err)
	}
	if _, _, err := st.PullLineStop(ws.ID, "human", "pause", now); err != nil {
		t.Fatalf("PullLineStop: %v", err)
	}
	r, err := st.GetRun("run-1")
	if err != nil {
		t.Fatalf("GetRun: %v", err)
	}
	if r.Status != string(StatusRunning) {
		t.Fatalf("status=%s want running", r.Status)
	}
}

func TestLineStop_ReleaseResumesQueueOrder(t *testing.T) {
	t.Parallel()

	wm, st := newTestWorkspaceManager(t)
	reg := newTestRegistry(t, st)
	// Delivery must actually attempt a start (not no-op on a missing starter)
	// for the leave-queued check below to mean anything.
	reg.SetStarter(wm, taskrunner.New(wm))

	repo := newTestRepo(t)
	ws, err := wm.CreateWorkspace(repo, "ws", "manual", nil)
	if err != nil {
		t.Fatalf("CreateWorkspace: %v", err)
	}
	task, err := wm.CreateTask(ws.ID, nil, "t")
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	chat, err := wm.CreateChat(task.ID, "chat")
	if err != nil {
		t.Fatalf("CreateChat: %v", err)
	}

	now := time.Now()
	if _, _, err := st.PullLineStop(ws.ID, "human", "pause", now); err != nil {
		t.Fatalf("PullLineStop: %v", err)
	}
	// Two items queued in order while stopped.
	if _, err := st.EnqueueChatPrompt(chat.ID, "first", `{"provider":"claude","permissionMode":"default"}`, store.ChatQueueSourceHuman, 0, 0, 0); err != nil {
		t.Fatalf("enqueue first: %v", err)
	}
	if _, err := st.EnqueueChatPrompt(chat.ID, "second", `{"provider":"claude","permissionMode":"default"}`, store.ChatQueueSourceHuman, 0, 0, 0); err != nil {
		t.Fatalf("enqueue second: %v", err)
	}
	items, err := st.ListChatQueue(chat.ID)
	if err != nil {
		t.Fatalf("ListChatQueue: %v", err)
	}
	if len(items) != 2 || items[0].Prompt != "first" || items[1].Prompt != "second" {
		t.Fatalf("order before release: %+v", items)
	}

	// deliverOne while stopped leaves them queued in original order.
	reg.deliverOne(chat.ID)
	items, _ = st.ListChatQueue(chat.ID)
	if len(items) != 2 || items[0].Prompt != "first" || items[0].Status != store.ChatQueueStatusQueued || items[1].Status != store.ChatQueueStatusQueued {
		t.Fatalf("after stopped deliver: %+v", items)
	}

	// Release: items remain queued in original order.
	if err := st.ReleaseLineStop(ws.ID); err != nil {
		t.Fatalf("ReleaseLineStop: %v", err)
	}
	items, _ = st.ListChatQueue(chat.ID)
	if len(items) != 2 || items[0].Prompt != "first" || items[1].Prompt != "second" {
		t.Fatalf("order after release: %+v", items)
	}
}
