package workspace

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeRootConfig(t *testing.T, root string) {
	t.Helper()
	y := "worktrees:\n  root: " + root + "\n"
	if err := os.WriteFile(filepath.Join(os.Getenv("SMIND_HOME"), "config.yaml"), []byte(y), 0o600); err != nil {
		t.Fatal(err)
	}
}

func rootEnv(t *testing.T) (*Manager, int64, string) {
	t.Helper()
	t.Setenv("SMIND_HOME", t.TempDir())
	m := newTestManager(t)
	ws, err := m.CreateWorkspace(newTestRepo(t), "W", "hard", nil)
	if err != nil {
		t.Fatal(err)
	}
	return m, ws.ID, ws.Path
}

func TestCreateTask_UsesConfiguredRoot(t *testing.T) {
	m, id, _ := rootEnv(t)
	root := filepath.Join(t.TempDir(), "disk2", "wt")
	writeRootConfig(t, root)
	task, err := m.CreateTask(id, nil, "elsewhere")
	if err != nil {
		t.Fatal(err)
	}
	if task.WorktreePath == nil || !strings.HasPrefix(*task.WorktreePath, root+string(filepath.Separator)) {
		t.Fatalf("worktree path = %v, want under %s", task.WorktreePath, root)
	}
	if info, err := os.Stat(root); err != nil || info.Mode().Perm() != 0o700 {
		t.Fatalf("root stat = %v, %v; want 0700", info, err)
	}
}

func TestCreateTask_RootInsideWorkspaceRefused(t *testing.T) {
	m, id, repo := rootEnv(t)
	writeRootConfig(t, filepath.Join(repo, "wt"))
	if _, err := m.CreateTask(id, nil, "bad"); err == nil || !strings.Contains(err.Error(), "inside workspace") {
		t.Fatalf("err = %v, want inside-workspace refusal", err)
	}
}

func TestCreateTask_RootUnwritableFails(t *testing.T) {
	m, id, _ := rootEnv(t)
	ro := t.TempDir()
	if err := os.Chmod(ro, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(ro, 0o700) })
	writeRootConfig(t, filepath.Join(ro, "wt"))
	_, err := m.CreateTask(id, nil, "ro")
	if err == nil || !strings.Contains(err.Error(), "worktrees.root") {
		t.Fatalf("err = %v, want a clear worktrees.root error", err)
	}
	if _, statErr := os.Stat(filepath.Join(os.Getenv("SMIND_HOME"), "worktrees")); statErr == nil {
		t.Fatal("silently fell back to the default root")
	}
}

func TestRemovalGuard_ConfiguredRoot(t *testing.T) {
	t.Setenv("SMIND_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	root := filepath.Join(t.TempDir(), "wt")
	writeRootConfig(t, root)
	if err := os.MkdirAll(filepath.Join(root, "1", "a"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := assertRemovablePath(filepath.Join(root, "1", "a"), nil); err != nil {
		t.Errorf("worktree under configured root refused: %v", err)
	}
	if err := assertRemovablePath(root, nil); err == nil {
		t.Error("the worktree root itself accepted")
	}
	if err := assertRemovablePath(filepath.Dir(root), nil); err == nil {
		t.Error("an ancestor of the worktree root accepted")
	}
}

func TestRemovalGuard_OldRootStillRemovesAfterChange(t *testing.T) {
	home := t.TempDir()
	t.Setenv("SMIND_HOME", home)
	t.Setenv("HOME", t.TempDir())
	old := filepath.Join(home, "worktrees", "1", "a")
	if err := os.MkdirAll(old, 0o700); err != nil {
		t.Fatal(err)
	}
	writeRootConfig(t, filepath.Join(t.TempDir(), "new"))
	if err := assertRemovablePath(old, nil); err != nil {
		t.Errorf("stored worktree under the previous default root refused: %v", err)
	}
	if err := assertRemovablePath(filepath.Join(home, "worktrees"), nil); err == nil {
		t.Error("previous default root itself accepted")
	}
}

func TestRemovalGuard_BrokenConfigFailsClosed(t *testing.T) {
	home := t.TempDir()
	t.Setenv("SMIND_HOME", home)
	t.Setenv("HOME", t.TempDir())
	if err := os.WriteFile(filepath.Join(home, "config.yaml"), []byte("worktrees: [\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := assertRemovablePath(t.TempDir(), nil); err == nil {
		t.Error("removal allowed with an unreadable config")
	}
}

func TestCreateTask_ExistingReadOnlyRootFails(t *testing.T) {
	m, id, _ := rootEnv(t)
	ro := filepath.Join(t.TempDir(), "wt")
	if err := os.Mkdir(ro, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(ro, 0o700) })
	writeRootConfig(t, ro)
	if _, err := m.CreateTask(id, nil, "ro"); err == nil || !strings.Contains(err.Error(), "not writable") {
		t.Fatalf("err = %v, want not-writable", err)
	}
}
