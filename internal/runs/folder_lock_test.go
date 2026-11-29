package runs

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner"
)

func folderTask(t *testing.T, st *store.Store, ws store.Workspace, title string, inPlace bool) store.Task {
	t.Helper()
	task, err := st.CreateTask(store.Task{WorkspaceID: ws.ID, Title: title, Status: "created", InPlace: inPlace, WorktreePath: &ws.Path})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateChat(task.ID, "Chat"); err != nil {
		t.Fatal(err)
	}
	return task
}

func newFolderEnv(t *testing.T) (*queuedTestEnv, store.Task) {
	t.Helper()
	wm, st := newTestWorkspaceManager(t)
	dir := t.TempDir()
	ws, err := st.CreateWorkspaceWithVcs(dir, "Folder", "hard", store.VcsNone)
	if err != nil {
		t.Fatal(err)
	}
	a := folderTask(t, st, ws, "Writer A", true)
	b := folderTask(t, st, ws, "Writer B", true)
	if err := os.WriteFile(filepath.Join(dir, "scenario"), []byte("hold"), 0600); err != nil {
		t.Fatal(err)
	}
	reg := newTestRegistry(t, st)
	runner := newTestRunner(wm)
	reg.SetStarter(wm, runner)
	return &queuedTestEnv{wm: wm, st: st, task: a, reg: reg, runner: runner}, b
}

func folderStart(e *queuedTestEnv, ctx context.Context, task store.Task) (string, error) {
	return e.reg.Start(ctx, e.wm, e.runner, task.ID, 0, taskrunner.ProviderGLM, "hello", taskrunner.PermissionSettings{}, "")
}

func folderSend(e *queuedTestEnv, task store.Task, mode WhenBusy) (StartOutcome, error) {
	return e.reg.StartWhenBusy(context.Background(), e.wm, e.runner, task.ID, 0, taskrunner.ProviderGLM, "hello", taskrunner.PermissionSettings{}, "", mode, store.ChatQueueSourceHuman, 0, 0)
}

func holdFolder(t *testing.T, e *queuedTestEnv, ctx context.Context) string {
	t.Helper()
	id, err := folderStart(e, ctx, e.task)
	if err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "fake agent holds folder", func() bool {
		hist, _, _ := e.reg.History(id)
		for _, event := range hist {
			if event.Text == "before hold" {
				return true
			}
		}
		return false
	})
	return id
}

func releaseFolder(t *testing.T, e *queuedTestEnv) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(*e.task.WorktreePath, "release"), nil, 0600); err != nil {
		t.Fatal(err)
	}
}

func assertFolderBusy(t *testing.T, err error, holder store.Task) {
	t.Helper()
	if err == nil || err.Error() != "Waiting for "+holder.Title+", which is using this folder." {
		t.Fatalf("error = %v, want folder waiting reason", err)
	}
	var folderErr *FolderBusyError
	if !errors.As(err, &folderErr) || folderErr.TaskID != holder.ID || folderErr.Title != holder.Title {
		t.Fatalf("holder = %+v", err)
	}
}

func Test_second_in_place_run_in_the_same_folder_waits_with_the_reason(t *testing.T) {
	e, b := newFolderEnv(t)
	holdFolder(t, e, context.Background())
	_, err := folderStart(e, context.Background(), b)
	assertFolderBusy(t, err, e.task)
	_, err = folderSend(e, b, WhenBusyReject)
	assertFolderBusy(t, err, e.task)
	for _, mode := range []WhenBusy{WhenBusyQueue, WhenBusyInterrupt} {
		out, err := folderSend(e, b, mode)
		if err != nil || !out.Queued || out.RunID != "" {
			t.Fatalf("%s: %+v, %v", mode, out, err)
		}
		item, err := e.st.GetChatQueueItem(out.QueueItemID)
		if err != nil || item.Status != store.ChatQueueStatusQueued {
			t.Fatalf("item = %+v, %v", item, err)
		}
	}
}

func Test_folder_lock_releases_when_the_run_finishes_errors_or_stops(t *testing.T) {
	for _, ending := range []string{"finishes", "errors", "stops"} {
		t.Run(ending, func(t *testing.T) {
			e, b := newFolderEnv(t)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			id := holdFolder(t, e, ctx)
			out, err := folderSend(e, b, WhenBusyQueue)
			if err != nil || !out.Queued {
				t.Fatalf("queue = %+v, %v", out, err)
			}
			want := StatusDone
			switch ending {
			case "finishes":
				releaseFolder(t, e)
			case "errors":
				cancel()
				want = StatusError
			case "stops":
				if err := e.reg.Stop(id); err != nil {
					t.Fatal(err)
				}
				want = StatusStopped
			}
			waitForStatus(t, e.reg, id, want, 5*time.Second)
			item := e.waitForQueuedStatus(t, out.QueueItemID, store.ChatQueueStatusDelivered)
			if item.RunID == nil {
				t.Fatal("delivered item has no run")
			}
		})
	}
}

func Test_other_folders_and_git_tasks_do_not_wait(t *testing.T) {
	e, _ := newFolderEnv(t)
	// An idle task in the same folder cannot prevent the first writer.
	holdFolder(t, e, context.Background())
	for _, vcs := range []string{store.VcsNone, store.VcsGit} {
		dir := t.TempDir()
		if vcs == store.VcsGit {
			dir = newTestRepo(t)
		}
		ws, err := e.st.CreateWorkspaceWithVcs(dir, vcs, "hard", vcs)
		if err != nil {
			t.Fatal(err)
		}
		task := folderTask(t, e.st, ws, "Other", vcs == store.VcsNone)
		if _, err := folderStart(e, context.Background(), task); err != nil {
			t.Fatal(err)
		}
	}
}

func queuedForFolder(t *testing.T, e *queuedTestEnv, b store.Task) store.ChatQueueItem {
	t.Helper()
	chat, err := e.wm.DefaultChat(b.ID)
	if err != nil {
		t.Fatal(err)
	}
	item, err := e.st.EnqueueChatPrompt(chat.ID, "queued", `{"provider":"glm"}`, store.ChatQueueSourceHuman, 0, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	return item
}

func Test_queued_prompt_waits_for_the_folder_and_is_not_cancelled(t *testing.T) {
	e, b := newFolderEnv(t)
	out, err := folderSend(e, e.task, WhenBusyReject)
	if err != nil || out.RunID == "" || out.Queued {
		t.Fatalf("holder start = %+v, %v", out, err)
	}
	waitForHistoryLen(t, e.reg, out.RunID, 1, 5*time.Second)
	item := queuedForFolder(t, e, b)
	e.reg.deliverOne(item.ChatID)
	got, err := e.st.GetChatQueueItem(item.ID)
	if err != nil || got.Status != store.ChatQueueStatusQueued {
		t.Fatalf("waiting item = %+v, %v", got, err)
	}
	releaseFolder(t, e)
	e.waitForQueuedStatus(t, item.ID, store.ChatQueueStatusDelivered)
}

func Test_queue_listing_names_who_is_holding_the_folder(t *testing.T) {
	e, b := newFolderEnv(t)
	id := holdFolder(t, e, context.Background())
	item := queuedForFolder(t, e, b)
	check := func(want bool) {
		t.Helper()
		items, err := e.reg.ListChatQueue(item.ChatID)
		if err != nil {
			t.Fatal(err)
		}
		data, err := json.Marshal(items)
		if err != nil {
			t.Fatal(err)
		}
		var wire []struct {
			WaitingFor *struct {
				TaskID int64  `json:"taskId"`
				Title  string `json:"title"`
			} `json:"waitingFor"`
		}
		if err := json.Unmarshal(data, &wire); err != nil {
			t.Fatal(err)
		}
		if len(wire) != 1 {
			t.Fatalf("listing = %s", data)
		}
		if want {
			if wire[0].WaitingFor == nil || wire[0].WaitingFor.TaskID != e.task.ID || wire[0].WaitingFor.Title != e.task.Title {
				t.Fatalf("waitingFor = %s", data)
			}
		} else if wire[0].WaitingFor != nil {
			t.Fatalf("free folder has waitingFor: %s", data)
		}
	}
	check(true)
	releaseFolder(t, e)
	waitForStatus(t, e.reg, id, StatusDone, 5*time.Second)
	check(false)
}

func Test_folder_lock_keys_on_the_folder_not_the_workspace(t *testing.T) {
	e, _ := newFolderEnv(t)
	// A second workspace row pointing at the very same folder.
	ws2, err := e.st.CreateWorkspaceWithVcs(*e.task.WorktreePath, "Folder again", "hard", store.VcsNone)
	if err != nil {
		t.Fatal(err)
	}
	other := folderTask(t, e.st, ws2, "Other workspace writer", true)
	holdFolder(t, e, context.Background())
	_, err = folderStart(e, context.Background(), other)
	assertFolderBusy(t, err, e.task)
}

// The lock key is the folder's identity, not its spelling: a symlink to the folder and a trailing slash name the same folder.
func Test_folder_lock_keys_on_the_folder_through_symlinks_and_spelling(t *testing.T) {
	for _, spell := range []struct {
		name string
		path func(t *testing.T, folder string) string
	}{
		{"symlink", func(t *testing.T, folder string) string {
			link := filepath.Join(t.TempDir(), "alias")
			if err := os.Symlink(folder, link); err != nil {
				t.Fatal(err)
			}
			return link
		}},
		{"trailing_slash", func(t *testing.T, folder string) string { return folder + string(os.PathSeparator) }},
	} {
		t.Run(spell.name, func(t *testing.T) {
			e, _ := newFolderEnv(t)
			ws2, err := e.st.CreateWorkspaceWithVcs(spell.path(t, *e.task.WorktreePath), "Folder spelled differently", "hard", store.VcsNone)
			if err != nil {
				t.Fatal(err)
			}
			other := folderTask(t, e.st, ws2, "Other spelling writer", true)
			holdFolder(t, e, context.Background())
			_, err = folderStart(e, context.Background(), other)
			assertFolderBusy(t, err, e.task)
		})
	}
}
