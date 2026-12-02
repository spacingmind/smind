package workspace

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/store"
)

func TestCapture_TreeBeforeAfterLeavesIndexAndHeadUntouched(t *testing.T) {
	dir := newTestRepo(t)
	if err := os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("dirty\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	head := strings.TrimSpace(runGitOutputT(t, dir, "rev-parse", "HEAD"))
	index := gitIndexFile(t, dir)
	before, err := os.ReadFile(index)
	if err != nil {
		t.Fatal(err)
	}
	cap, err := CaptureWorktreeTree(context.Background(), dir, "run1", "before")
	if err != nil || cap.SHA == "" || cap.TooLarge {
		t.Fatalf("capture = %+v, %v", cap, err)
	}
	after, err := os.ReadFile(index)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("capture rewrote the real index")
	}
	if got := strings.TrimSpace(runGitOutputT(t, dir, "rev-parse", "HEAD")); got != head {
		t.Fatalf("HEAD = %s, want %s", got, head)
	}
	names := runGitOutputT(t, dir, "ls-tree", "-r", "--name-only", cap.SHA)
	if !strings.Contains(names, "notes.txt") {
		t.Fatalf("captured tree = %q, want notes.txt", names)
	}
	if !TurnRefExists(context.Background(), dir, "run1", "before") {
		t.Fatal("before ref was not anchored")
	}
}

func TestCapture_IgnoredFilesExcluded(t *testing.T) {
	dir := newTestRepo(t)
	if err := os.WriteFile(filepath.Join(dir, ".gitignore"), []byte("node_modules/\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "node_modules"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "node_modules", "pkg.js"), []byte("nope\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "keep.txt"), []byte("yes\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cap, err := CaptureWorktreeTree(context.Background(), dir, "run-ign", "before")
	if err != nil || cap.SHA == "" {
		t.Fatalf("capture = %+v, %v", cap, err)
	}
	names := runGitOutputT(t, dir, "ls-tree", "-r", "--name-only", cap.SHA)
	if strings.Contains(names, "node_modules") || strings.Contains(names, "pkg.js") {
		t.Fatalf("ignored path was captured: %q", names)
	}
	if !strings.Contains(names, "keep.txt") {
		t.Fatalf("captured tree = %q, want keep.txt", names)
	}
}

func TestTurnRefs_NeverReachAPush(t *testing.T) {
	dir := newTestRepo(t)
	if _, err := CaptureWorktreeTree(context.Background(), dir, "run-push", "after"); err != nil {
		t.Fatal(err)
	}
	if err := RefuseNonBranchPush("refs/smind/turns/run-push/after:refs/smind/turns/run-push/after"); err == nil {
		t.Fatal("a refs/smind refspec was accepted")
	}
	if err := RefuseNonBranchPush("+refs/heads/main:refs/heads/main"); err == nil {
		t.Fatal("a forced refspec was accepted")
	}
	branch := strings.TrimSpace(runGitOutputT(t, dir, "rev-parse", "--abbrev-ref", "HEAD"))
	spec := pushRefspec(branch, branch)
	if err := RefuseNonBranchPush(spec); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(spec, "refs/heads/") || strings.Contains(spec, "refs/smind") || strings.Contains(spec, "*") {
		t.Fatalf("push refspec = %q", spec)
	}
	bare := t.TempDir()
	runGitT(t, bare, "init", "--bare")
	runGitT(t, dir, "remote", "add", "origin", bare)
	runGitT(t, dir, "push", "origin", spec)
	cmd := exec.Command("git", "show-ref")
	cmd.Dir = bare
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(out), "refs/smind/turns") {
		t.Fatalf("turn ref reached the remote:\n%s", out)
	}
	if !strings.Contains(string(out), "refs/heads/"+branch) {
		t.Fatalf("branch was not pushed:\n%s", out)
	}
}

func TestTurnRefs_DroppedOnTaskDelete(t *testing.T) {
	m := newTestManager(t)
	repo := newTestRepo(t)
	w, err := m.CreateWorkspace(repo, "W", "hard", nil)
	if err != nil {
		t.Fatal(err)
	}
	deleted := seedTaskWithTurnRef(t, m, w.ID, "turn-del")
	if _, err := m.DeleteTask(deleted.ID); err != nil {
		t.Fatal(err)
	}
	if turnRefOnRepo(t, repo, "turn-del") {
		t.Fatal("turn ref survived task delete")
	}
	archived := seedTaskWithTurnRef(t, m, w.ID, "turn-arch")
	if _, err := m.ArchiveTask(archived.ID); err != nil {
		t.Fatal(err)
	}
	if turnRefOnRepo(t, repo, "turn-arch") {
		t.Fatal("turn ref survived task archive")
	}
}

func seedTaskWithTurnRef(t *testing.T, m *Manager, wsID int64, runID string) store.Task {
	t.Helper()
	task, err := m.CreateTask(wsID, nil, runID)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	fin := now.Add(time.Second)
	if _, err := m.store.CreateRun(store.Run{
		ID: runID, TaskID: task.ID, Provider: "glm", Prompt: "p", Status: "done",
		StartedAt: now, FinishedAt: &fin,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := CaptureWorktreeTree(context.Background(), *task.WorktreePath, runID, "before"); err != nil {
		t.Fatal(err)
	}
	if !TurnRefExists(context.Background(), *task.WorktreePath, runID, "before") {
		t.Fatal("ref was not created")
	}
	return task
}

func turnRefOnRepo(t *testing.T, repo, runID string) bool {
	t.Helper()
	cmd := exec.Command("git", "show-ref", "--verify", "--quiet", TurnRefPrefix+runID+"/before")
	cmd.Dir = repo
	return cmd.Run() == nil
}

func gitIndexFile(t *testing.T, dir string) string {
	t.Helper()
	p := strings.TrimSpace(runGitOutputT(t, dir, "rev-parse", "--git-path", "index"))
	if !filepath.IsAbs(p) {
		p = filepath.Join(dir, p)
	}
	return p
}
