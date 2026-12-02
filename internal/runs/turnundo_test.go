package runs

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/workspace"
)

func newUndoEnv(t *testing.T) (*Registry, *store.Store, store.Task, string) {
	t.Helper()
	wm, st := newTestWorkspaceManager(t)
	task := newTestTask(t, wm, "")
	if task.WorktreePath == nil || *task.WorktreePath == "" {
		t.Fatal("task has no worktree")
	}
	return newTestRegistry(t, st), st, task, *task.WorktreePath
}

func seedUndoRun(t *testing.T, st *store.Store, task store.Task, dir, id, prompt string, start, end time.Time) int64 {
	t.Helper()
	ch, err := st.CreateChat(task.ID, "parent chat")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateRun(store.Run{
		ID: id, TaskID: task.ID, ChatID: ch.ID, Provider: "glm", Prompt: prompt,
		Status: "done", StartedAt: start, FinishedAt: &end,
	}); err != nil {
		t.Fatal(err)
	}
	head := gitHeadOf(t, dir)
	if err := st.UpdateRunProvenance(id, store.RunProvenance{BaseSHA: &head, HeadSHA: &head}); err != nil {
		t.Fatal(err)
	}
	return ch.ID
}

func captureSides(t *testing.T, reg *Registry, st *store.Store, dir, id string, mutate func()) {
	t.Helper()
	ctx := context.Background()
	reg.captureTurnTree(ctx, &run{id: id, worktree: dir}, true)
	if mutate != nil {
		mutate()
	}
	reg.captureTurnTree(ctx, &run{id: id, worktree: dir}, false)
	trees, err := st.GetTurnTrees(id)
	if err != nil || trees.Status != "ok" || trees.Before == "" || trees.After == "" {
		t.Fatalf("trees = %+v, %v", trees, err)
	}
}

func writeRel(t *testing.T, dir, rel, body string) {
	t.Helper()
	p := filepath.Join(dir, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readRel(t *testing.T, dir, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, rel))
	if err != nil {
		t.Fatalf("read %s: %v", rel, err)
	}
	return string(b)
}

func TestCapture_TimeoutRecordsNothingAndRunUnaffected(t *testing.T) {
	reg, st, task, dir := newUndoEnv(t)
	now := time.Now().UTC()
	fin := now.Add(time.Second)
	seedUndoRun(t, st, task, dir, "cap-timeout", "original prompt", now, fin)
	reg.turnCaptureTimeout = time.Nanosecond
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	reg.captureTurnTree(ctx, &run{id: "cap-timeout", worktree: dir}, true)
	trees, err := st.GetTurnTrees("cap-timeout")
	if err != nil {
		t.Fatal(err)
	}
	if trees.Before != "" || trees.After != "" || trees.Status != "" {
		t.Fatalf("timeout wrote a snapshot: %+v", trees)
	}
	row, err := st.GetRun("cap-timeout")
	if err != nil || row.Status != "done" {
		t.Fatalf("run after timeout = %+v, %v", row.Status, err)
	}
}

func TestUndo_RestoresBeforeBlobs(t *testing.T) {
	reg, st, task, dir := newUndoEnv(t)
	now := time.Now().UTC()
	fin := now.Add(time.Second)
	chatID := seedUndoRun(t, st, task, dir, "undo-1", "original prompt", now, fin)
	writeRel(t, dir, "note.txt", "before\n")
	captureSides(t, reg, st, dir, "undo-1", func() { writeRel(t, dir, "note.txt", "after\n") })

	dry, err := reg.UndoTurn(context.Background(), "undo-1", UndoOptions{DryRun: true})
	if err != nil || dry.Outcome != "dry_run" || dry.Reason != "" || len(dry.Paths) != 1 || dry.Paths[0].Action != "restore" {
		t.Fatalf("dry run = %+v, %v", dry, err)
	}
	if readRel(t, dir, "note.txt") != "after\n" {
		t.Fatal("dry run wrote the file")
	}
	if _, err := st.GetTurnUndo("undo-1"); err == nil {
		t.Fatal("dry run recorded an undo")
	}

	got, err := reg.UndoTurn(context.Background(), "undo-1", UndoOptions{})
	if err != nil || got.Outcome != "restored" {
		t.Fatalf("undo = %+v, %v", got, err)
	}
	if readRel(t, dir, "note.txt") != "before\n" {
		t.Fatalf("file = %q", readRel(t, dir, "note.txt"))
	}
	ch, err := st.GetChat(chatID)
	if err != nil || ch.Title != "parent chat" {
		t.Fatalf("chat = %+v, %v", ch, err)
	}
	row, err := st.GetRun("undo-1")
	if err != nil || row.Prompt != "original prompt" {
		t.Fatalf("prompt = %q, %v", row.Prompt, err)
	}
	if forks, _ := st.ListChatForksByTask(task.ID); len(forks) != 0 {
		t.Fatalf("undo wrote a fork: %+v", forks)
	}
	head := gitHeadOf(t, dir)
	if row.HeadSHA == nil || *row.HeadSHA != head {
		t.Fatal("undo moved HEAD")
	}
}

func TestUndo_RefusesWhenFileChangedSince(t *testing.T) {
	reg, st, task, dir := newUndoEnv(t)
	now := time.Now().UTC()
	fin := now.Add(time.Second)
	seedUndoRun(t, st, task, dir, "undo-since", "p", now, fin)
	writeRel(t, dir, "note.txt", "before\n")
	captureSides(t, reg, st, dir, "undo-since", func() { writeRel(t, dir, "note.txt", "after\n") })
	writeRel(t, dir, "note.txt", "later\n")
	got, err := reg.UndoTurn(context.Background(), "undo-since", UndoOptions{})
	if err != nil || got.Outcome != "refused" || got.Reason != "changed_since" {
		t.Fatalf("undo = %+v, %v", got, err)
	}
	if readRel(t, dir, "note.txt") != "later\n" {
		t.Fatalf("file = %q, want the later edit kept", readRel(t, dir, "note.txt"))
	}
}

func TestUndo_AtomicNothingTouchedOnAnyRefusal(t *testing.T) {
	reg, st, task, dir := newUndoEnv(t)
	now := time.Now().UTC()
	fin := now.Add(time.Second)
	seedUndoRun(t, st, task, dir, "undo-atomic", "p", now, fin)
	writeRel(t, dir, "note.txt", "before-note\n")
	writeRel(t, dir, "other.txt", "before-other\n")
	captureSides(t, reg, st, dir, "undo-atomic", func() {
		writeRel(t, dir, "note.txt", "after-note\n")
		writeRel(t, dir, "other.txt", "after-other\n")
	})
	writeRel(t, dir, "note.txt", "later\n")
	got, err := reg.UndoTurn(context.Background(), "undo-atomic", UndoOptions{})
	if err != nil || got.Outcome != "refused" || got.Reason != "changed_since" {
		t.Fatalf("undo = %+v, %v", got, err)
	}
	if readRel(t, dir, "note.txt") != "later\n" || readRel(t, dir, "other.txt") != "after-other\n" {
		t.Fatalf("note=%q other=%q", readRel(t, dir, "note.txt"), readRel(t, dir, "other.txt"))
	}
}

func TestUndo_NeverFollowsSymlinks(t *testing.T) {
	reg, st, task, dir := newUndoEnv(t)
	now := time.Now().UTC()
	fin := now.Add(time.Second)
	seedUndoRun(t, st, task, dir, "undo-link", "p", now, fin)
	writeRel(t, dir, "link", "old\n")
	outside := filepath.Join(t.TempDir(), "safe.txt")
	captureSides(t, reg, st, dir, "undo-link", func() {
		if err := os.Remove(filepath.Join(dir, "link")); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(outside, []byte("safe\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, filepath.Join(dir, "link")); err != nil {
			t.Fatal(err)
		}
	})
	got, err := reg.UndoTurn(context.Background(), "undo-link", UndoOptions{})
	if err != nil || got.Outcome != "restored" {
		t.Fatalf("undo = %+v, %v", got, err)
	}
	if readRel(t, dir, "link") != "old\n" {
		t.Fatalf("link = %q", readRel(t, dir, "link"))
	}
	b, err := os.ReadFile(outside)
	if err != nil || string(b) != "safe\n" {
		t.Fatalf("outside = %q, %v", b, err)
	}
	fi, err := os.Lstat(filepath.Join(dir, "link"))
	if err != nil || fi.Mode()&os.ModeSymlink != 0 {
		t.Fatalf("restored path is still a symlink: %v", fi)
	}
}

func TestUndo_RefusesWhenHeadMoved(t *testing.T) {
	reg, st, task, dir := newUndoEnv(t)
	now := time.Now().UTC()
	fin := now.Add(time.Second)
	seedUndoRun(t, st, task, dir, "undo-head", "p", now, fin)
	writeRel(t, dir, "note.txt", "before\n")
	captureSides(t, reg, st, dir, "undo-head", func() { writeRel(t, dir, "note.txt", "after\n") })
	runGitT(t, dir, "add", "-A")
	runGitT(t, dir, "commit", "-m", "later commit")
	got, err := reg.UndoTurn(context.Background(), "undo-head", UndoOptions{})
	if err != nil || got.Outcome != "refused" || got.Reason != "head_moved" {
		t.Fatalf("undo = %+v, %v", got, err)
	}
	if readRel(t, dir, "note.txt") != "after\n" {
		t.Fatalf("file = %q", readRel(t, dir, "note.txt"))
	}
}

func TestUndo_RefusesCommittedTurn(t *testing.T) {
	reg, st, task, dir := newUndoEnv(t)
	now := time.Now().UTC()
	fin := now.Add(time.Second)
	seedUndoRun(t, st, task, dir, "undo-commit", "p", now, fin)
	writeRel(t, dir, "note.txt", "before\n")
	captureSides(t, reg, st, dir, "undo-commit", func() { writeRel(t, dir, "note.txt", "after\n") })
	trees, err := st.GetTurnTrees("undo-commit")
	if err != nil {
		t.Fatal(err)
	}
	base := trees.Before
	if err := st.UpdateRunProvenance("undo-commit", store.RunProvenance{BaseSHA: &base}); err != nil {
		t.Fatal(err)
	}
	got, err := reg.UndoTurn(context.Background(), "undo-commit", UndoOptions{})
	if err != nil || got.Outcome != "refused" || got.Reason != "turn_committed" {
		t.Fatalf("undo = %+v, %v", got, err)
	}
	if readRel(t, dir, "note.txt") != "after\n" {
		t.Fatalf("file = %q", readRel(t, dir, "note.txt"))
	}
}

func TestUndo_SharedWorktreeNeedsConfirm(t *testing.T) {
	reg, st, task, dir := newUndoEnv(t)
	now := time.Now().UTC()
	fin := now.Add(2 * time.Second)
	seedUndoRun(t, st, task, dir, "undo-share", "p", now, fin)
	otherEnd := now.Add(3 * time.Second)
	if _, err := st.CreateRun(store.Run{
		ID: "other", TaskID: task.ID, Provider: "glm", Prompt: "other", Status: "done",
		StartedAt: now.Add(time.Second), FinishedAt: &otherEnd,
	}); err != nil {
		t.Fatal(err)
	}
	writeRel(t, dir, "note.txt", "before\n")
	captureSides(t, reg, st, dir, "undo-share", func() { writeRel(t, dir, "note.txt", "after\n") })
	got, err := reg.UndoTurn(context.Background(), "undo-share", UndoOptions{})
	if err != nil || got.Outcome != "refused" || got.Reason != "shared_worktree" {
		t.Fatalf("undo = %+v, %v", got, err)
	}
	if readRel(t, dir, "note.txt") != "after\n" {
		t.Fatal("unconfirmed shared undo wrote")
	}
	got, err = reg.UndoTurn(context.Background(), "undo-share", UndoOptions{ConfirmShared: true})
	if err != nil || got.Outcome != "restored" {
		t.Fatalf("confirmed undo = %+v, %v", got, err)
	}
	if readRel(t, dir, "note.txt") != "before\n" {
		t.Fatalf("file = %q", readRel(t, dir, "note.txt"))
	}
}

func TestUndo_DeletesFilesTheTurnCreated(t *testing.T) {
	reg, st, task, dir := newUndoEnv(t)
	now := time.Now().UTC()
	fin := now.Add(time.Second)
	seedUndoRun(t, st, task, dir, "undo-new", "p", now, fin)
	captureSides(t, reg, st, dir, "undo-new", func() { writeRel(t, dir, "created.txt", "new\n") })
	got, err := reg.UndoTurn(context.Background(), "undo-new", UndoOptions{})
	if err != nil || got.Outcome != "restored" || len(got.Paths) != 1 || got.Paths[0].Action != "delete" {
		t.Fatalf("undo = %+v, %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "created.txt")); !os.IsNotExist(err) {
		t.Fatalf("created file still exists: %v", err)
	}
}

func TestUndo_SecretPathNeverRestored(t *testing.T) {
	reg, st, task, dir := newUndoEnv(t)
	now := time.Now().UTC()
	fin := now.Add(time.Second)
	seedUndoRun(t, st, task, dir, "undo-secret", "p", now, fin)
	writeRel(t, dir, ".env", "before-secret\n")
	writeRel(t, dir, "note.txt", "before-note\n")
	captureSides(t, reg, st, dir, "undo-secret", func() {
		writeRel(t, dir, ".env", "super-secret\n")
		writeRel(t, dir, "note.txt", "after-note\n")
	})
	got, err := reg.UndoTurn(context.Background(), "undo-secret", UndoOptions{})
	if err != nil || got.Outcome != "refused" || got.Reason != "secret_path" {
		t.Fatalf("undo = %+v, %v", got, err)
	}
	if len(got.Paths) != 1 || got.Paths[0].Path != ".env" {
		t.Fatalf("paths = %+v, want only the secret path", got.Paths)
	}
	for _, p := range got.Paths {
		if p.Path != ".env" && p.Path != "note.txt" {
			t.Fatalf("unexpected path %q", p.Path)
		}
	}
	blob := readRel(t, dir, ".env") + readRel(t, dir, "note.txt")
	if blob != "super-secret\nafter-note\n" {
		t.Fatalf("files changed: %q", blob)
	}
}

func TestUndo_Twice_IsRefused(t *testing.T) {
	reg, st, task, dir := newUndoEnv(t)
	now := time.Now().UTC()
	fin := now.Add(time.Second)
	seedUndoRun(t, st, task, dir, "undo-twice", "p", now, fin)
	writeRel(t, dir, "note.txt", "before\n")
	captureSides(t, reg, st, dir, "undo-twice", func() { writeRel(t, dir, "note.txt", "after\n") })
	if got, err := reg.UndoTurn(context.Background(), "undo-twice", UndoOptions{}); err != nil || got.Outcome != "restored" {
		t.Fatalf("first = %+v, %v", got, err)
	}
	got, err := reg.UndoTurn(context.Background(), "undo-twice", UndoOptions{})
	if err != nil || got.Outcome != "refused" || got.Reason != "already_undone" {
		t.Fatalf("second = %+v, %v", got, err)
	}
	if readRel(t, dir, "note.txt") != "before\n" {
		t.Fatalf("file = %q", readRel(t, dir, "note.txt"))
	}
}

func TestTurnRefs_PrunedWithRetention(t *testing.T) {
	e := newPruneEnv(t, true, 1)
	dir := *e.task.WorktreePath
	ctx := context.Background()
	if _, err := workspace.CaptureWorktreeTree(ctx, dir, "old-0", "before"); err != nil {
		t.Fatal(err)
	}
	if !workspace.TurnRefExists(ctx, dir, "old-0", "before") {
		t.Fatal("ref missing before prune")
	}
	reg := newTestRegistry(t, e.st)
	if _, err := e.pruner(reg).Run(ctx); err != nil {
		t.Fatal(err)
	}
	if workspace.TurnRefExists(ctx, dir, "old-0", "before") {
		t.Fatal("turn ref survived retention")
	}
}
