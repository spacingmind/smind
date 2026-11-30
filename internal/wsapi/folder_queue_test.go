package wsapi

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/spacingmind/smind/internal/runs"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner"
)

func TestChatQueueList_FolderWaitingForOnWire(t *testing.T) {
	wm, st := newTestWorkspaceManager(t)
	ws, err := st.CreateWorkspaceWithVcs(t.TempDir(), "Folder", "hard", store.VcsNone)
	if err != nil {
		t.Fatal(err)
	}
	makeTask := func(title string) (store.Task, store.Chat) {
		t.Helper()
		task, err := st.CreateTask(store.Task{WorkspaceID: ws.ID, Title: title, Status: "created", InPlace: true, WorktreePath: &ws.Path})
		if err != nil {
			t.Fatal(err)
		}
		chat, err := st.CreateChat(task.ID, "Chat")
		if err != nil {
			t.Fatal(err)
		}
		return task, chat
	}
	if err := os.WriteFile(filepath.Join(ws.Path, "scenario"), []byte("hang"), 0600); err != nil {
		t.Fatal(err)
	}
	a, _ := makeTask("Writer")
	_, chat := makeTask("Waiting")
	reg, err := runs.New(st)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(reg.CloseAll)
	// The fake runner hangs, and registration is synchronous with Start.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	// No starter is wired: after release the queued items remain available
	// for inspecting the absence of a computed waiting reason.
	_, err = reg.Start(ctx, wm, newTestRunner(wm), a.ID, 0, taskrunner.ProviderGLM, "hello", taskrunner.PermissionSettings{}, "")
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, err := st.EnqueueChatPrompt(chat.ID, "queued", `{"provider":"glm"}`, store.ChatQueueSourceHuman, 0, 0, 0); err != nil {
			t.Fatal(err)
		}
	}
	raw, err := json.Marshal(map[string]int64{"chatId": chat.ID})
	if err != nil {
		t.Fatal(err)
	}
	result, err := handleChatQueueList(reg)(context.Background(), nil, raw)
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	var wire struct {
		Items []struct {
			WaitingFor *struct {
				TaskID int64  `json:"taskId"`
				Title  string `json:"title"`
			} `json:"waitingFor"`
		} `json:"items"`
	}
	if err := json.Unmarshal(data, &wire); err != nil {
		t.Fatal(err)
	}
	if len(wire.Items) != 2 {
		t.Fatalf("items = %s", data)
	}
	for _, item := range wire.Items {
		if item.WaitingFor == nil || item.WaitingFor.TaskID != a.ID || item.WaitingFor.Title != a.Title {
			t.Fatalf("wire = %s", data)
		}
	}
	reg.CloseAll()
	result, err = handleChatQueueList(reg)(context.Background(), nil, raw)
	if err != nil {
		t.Fatal(err)
	}
	data, err = json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	var free struct {
		Items []map[string]json.RawMessage `json:"items"`
	}
	if err := json.Unmarshal(data, &free); err != nil {
		t.Fatal(err)
	}
	for _, item := range free.Items {
		if _, ok := item["waitingFor"]; ok {
			t.Fatalf("free folder wire = %s", data)
		}
	}
}
