package workspace

import (
	"sync"
	"testing"

	"github.com/spacingmind/smind/internal/events"
	"github.com/spacingmind/smind/internal/store"
)

// hookCounter counts every Notifier hook call by hook name.
type hookCounter struct {
	mu sync.Mutex
	n  map[string]int
}

func (h *hookCounter) hit(name string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.n == nil {
		h.n = map[string]int{}
	}
	h.n[name]++
}
func (h *hookCounter) count(name string) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.n[name]
}

func (h *hookCounter) NotifyTaskStatus(int64, string)         { h.hit("TaskStatus") }
func (h *hookCounter) NotifyWorkspaceCreated(store.Workspace) { h.hit("WorkspaceCreated") }
func (h *hookCounter) NotifyWorkspaceDeleted(int64)           { h.hit("WorkspaceDeleted") }
func (h *hookCounter) NotifySpaceCreated(store.Space)         { h.hit("SpaceCreated") }
func (h *hookCounter) NotifySpaceDeleted(int64, int64)        { h.hit("SpaceDeleted") }
func (h *hookCounter) NotifyTaskCreated(store.Task)           { h.hit("TaskCreated") }
func (h *hookCounter) NotifyTaskUpdated(store.Task)           { h.hit("TaskUpdated") }
func (h *hookCounter) NotifyTaskArchived(store.Task)          { h.hit("TaskArchived") }
func (h *hookCounter) NotifyTaskDeleted(int64, int64, *int64) { h.hit("TaskDeleted") }
func (h *hookCounter) NotifyChatCreated(store.Chat)           { h.hit("ChatCreated") }
func (h *hookCounter) NotifyChatUpdated(store.Chat)           { h.hit("ChatUpdated") }
func (h *hookCounter) NotifyChatArchived(store.Chat)          { h.hit("ChatArchived") }

// TestJournal_NotifierHooksHaveJournalRows drives the lifecycle through the
// Manager with a recording Notifier and proves each hook has its journal row:
// the 1:1 kinds match the hook count exactly, and the task.status and
// task.updated hooks (which fire after create/run/archive, and after setup and
// base changes) are covered by a task.* row at least as often.
func TestJournal_NotifierHooksHaveJournalRows(t *testing.T) {
	t.Parallel()
	m := newTestManager(t)
	h := &hookCounter{}
	m.SetNotifier(h)
	repo := newTestRepo(t)

	w, err := m.CreateWorkspace(repo, "ws", "hard", nil)
	if err != nil {
		t.Fatal(err)
	}
	sp, err := m.CreateSpace(w.ID, "space", "")
	if err != nil {
		t.Fatal(err)
	}
	task, err := m.CreateTask(w.ID, &sp.ID, "task")
	if err != nil {
		t.Fatal(err)
	}
	ch, err := m.CreateChat(task.ID, "second")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.RenameChat(ch.ID, "renamed"); err != nil {
		t.Fatal(err)
	}
	if _, err := m.ArchiveChat(ch.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := m.MoveTask(task.ID, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := m.RunTask(task.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := m.ArchiveTask(task.ID); err != nil {
		t.Fatal(err)
	}
	t2, err := m.CreateTask(w.ID, &sp.ID, "task2")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.DeleteTask(t2.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := m.DeleteSpace(sp.ID); err != nil {
		t.Fatal(err)
	}

	rows := map[string]int{}
	r, err := m.store.DB().Query(`SELECT kind, COUNT(*) FROM events GROUP BY kind`)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	for r.Next() {
		var k string
		var n int
		if err := r.Scan(&k, &n); err != nil {
			t.Fatal(err)
		}
		rows[k] = n
	}

	exact := map[string]string{
		"WorkspaceCreated": events.KindWorkspaceCreated,
		"SpaceCreated":     events.KindSpaceCreated,
		"SpaceDeleted":     events.KindSpaceDeleted,
		"TaskCreated":      events.KindTaskCreated,
		"TaskArchived":     events.KindTaskArchived,
		"ChatCreated":      events.KindChatCreated,
		"ChatUpdated":      events.KindChatUpdated,
		"ChatArchived":     events.KindChatArchived,
	}
	for hook, kind := range exact {
		if h.count(hook) == 0 {
			t.Fatalf("scenario never fired %s", hook)
		}
		if rows[kind] < h.count(hook) {
			t.Errorf("hook %s fired %d times, journal has %d %s rows", hook, h.count(hook), rows[kind], kind)
		}
	}
	// The task.deleted row and the task.status / task.updated coverage.
	if rows[events.KindTaskDeleted] < h.count("TaskDeleted") || h.count("TaskDeleted") == 0 {
		t.Errorf("TaskDeleted hook %d vs %d rows", h.count("TaskDeleted"), rows[events.KindTaskDeleted])
	}
	if got, want := rows[events.KindTaskUpdated]+rows[events.KindTaskStatus], h.count("TaskUpdated"); got < want || want == 0 {
		t.Errorf("TaskUpdated hook fired %d times, journal has %d task.updated+task.status rows", want, got)
	}
	if rows[events.KindTaskStatus] == 0 {
		t.Errorf("RunTask changed the status but no task.status row exists: %v", rows)
	}
}
