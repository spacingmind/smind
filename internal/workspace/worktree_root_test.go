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

// isolateTemp points the OS temp dir somewhere else, so paths made earlier
// with t.TempDir() are NOT covered by the guard's temp-dir allowance. Call it
// after creating every directory the test uses.
func isolateTemp(t *testing.T) {
	t.Helper()
	t.Setenv("TMPDIR", t.TempDir())
}

func TestRemovalGuard_ConfiguredRoot(t *testing.T) {
	t.Setenv("SMIND_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	root := filepath.Join(t.TempDir(), "wt")
	writeRootConfig(t, root)
	if err := os.MkdirAll(filepath.Join(root, "1", "a"), 0o700); err != nil {
		t.Fatal(err)
	}
	isolateTemp(t)
	if err := assertRemovablePath(filepath.Join(root, "1", "a"), nil); err != nil {
		t.Errorf("worktree under configured root refused: %v", err)
	}
	if err := assertRemovablePath(root, nil); err == nil {
		t.Error("the worktree root itself accepted")
	}
	if err := assertRemovablePath(filepath.Join(root, "1"), nil); err == nil {
		t.Error("a workspace folder under the root (<root>/<id>) accepted")
	}
	if err := assertRemovablePath(filepath.Dir(root), nil); err == nil {
		t.Error("an ancestor of the worktree root accepted")
	}
}

func TestRemovalGuard_ArbitraryStoredPathRefused(t *testing.T) {
	t.Setenv("SMIND_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	root := filepath.Join(t.TempDir(), "wt")
	writeRootConfig(t, root)
	arbitrary := filepath.Join(t.TempDir(), "Pictures", "family")
	if err := os.MkdirAll(arbitrary, 0o700); err != nil {
		t.Fatal(err)
	}
	isolateTemp(t)
	if err := assertRemovablePath(arbitrary, nil); err == nil {
		t.Error("an arbitrary directory outside every root accepted")
	}
	// ".." out of a root does not escape the allow list.
	if err := assertRemovablePath(filepath.Join(root, "1", "..", "..", "Pictures", "family"), nil); err == nil {
		t.Error("a .. escape from the root accepted")
	}
	// A symlinked worktree dir pointing outside is judged by its target.
	if err := os.MkdirAll(filepath.Join(root, "1"), 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "1", "link")
	if err := os.Symlink(arbitrary, link); err != nil {
		t.Fatal(err)
	}
	if err := assertRemovablePath(link, nil); err == nil {
		t.Error("a symlink out of the root accepted")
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
	isolateTemp(t)
	if err := assertRemovablePath(old, nil); err != nil {
		t.Errorf("stored worktree under the previous default root refused: %v", err)
	}
	if err := assertRemovablePath(filepath.Join(home, "worktrees"), nil); err == nil {
		t.Error("previous default root itself accepted")
	}
}

func TestRemovalGuard_PreviousCustomRootStaysRemovable(t *testing.T) {
	m, id, _ := rootEnv(t)
	t.Setenv("HOME", t.TempDir())
	first := filepath.Join(t.TempDir(), "disk1")
	writeRootConfig(t, first)
	task, err := m.CreateTask(id, nil, "old")
	if err != nil {
		t.Fatal(err)
	}
	writeRootConfig(t, filepath.Join(t.TempDir(), "disk2"))
	isolateTemp(t)
	if err := m.assertRemovable(*task.WorktreePath); err != nil {
		t.Errorf("worktree under a previous custom root refused: %v", err)
	}
	if err := m.assertRemovable(first); err == nil {
		t.Error("previous custom root itself accepted")
	}
}

func TestRemovalGuard_BrokenConfigStillAllowsDefaultRoot(t *testing.T) {
	home := t.TempDir()
	t.Setenv("SMIND_HOME", home)
	t.Setenv("HOME", t.TempDir())
	wt := filepath.Join(home, "worktrees", "1", "a")
	if err := os.MkdirAll(wt, 0o700); err != nil {
		t.Fatal(err)
	}
	other := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, "config.yaml"), []byte("worktrees: [\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	isolateTemp(t)
	if err := assertRemovablePath(wt, nil); err != nil {
		t.Errorf("default-root worktree refused under a broken config: %v", err)
	}
	if err := assertRemovablePath(other, nil); err == nil {
		t.Error("arbitrary path accepted under a broken config")
	}
}

func TestWorktreePathFor_StoresResolvedRoot(t *testing.T) {
	m, id, _ := rootEnv(t)
	real := filepath.Join(t.TempDir(), "real")
	if err := os.Mkdir(real, 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	writeRootConfig(t, link)
	p, err := m.worktreePathFor(id, "x")
	if err != nil {
		t.Fatal(err)
	}
	want, _ := filepath.EvalSymlinks(real)
	if !strings.HasPrefix(p, want+string(filepath.Separator)) {
		t.Fatalf("path %q is not under the resolved root %q", p, want)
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

// Regression for #1164: task worktrees must resolve under the isolated
// SMIND_HOME, never the real home or a host-configured worktrees.root.
func TestCreateTask_WorktreeStaysUnderIsolatedHome(t *testing.T) {
	m, id, _ := rootEnv(t)
	task, err := m.CreateTask(id, nil, "isolated")
	if err != nil {
		t.Fatal(err)
	}
	if task.WorktreePath == nil {
		t.Fatal("nil worktree path")
	}
	smindHome := os.Getenv("SMIND_HOME")
	if smindHome == "" {
		t.Fatal("SMIND_HOME not set")
	}
	want := filepath.Join(smindHome, "worktrees") + string(filepath.Separator)
	if !strings.HasPrefix(*task.WorktreePath, want) {
		t.Fatalf("worktree %q is outside isolated default root %q", *task.WorktreePath, want)
	}
	realHome, err := os.UserHomeDir()
	if err == nil && realHome != "" && realHome != smindHome {
		realDefault := filepath.Join(realHome, ".smind", "worktrees") + string(filepath.Separator)
		if strings.HasPrefix(*task.WorktreePath, realDefault) {
			t.Fatalf("worktree %q leaked under real home %q", *task.WorktreePath, realDefault)
		}
	}
}

func TestRestoreTask_ChangedRoot(t *testing.T) {
	m, id, _ := rootEnv(t)
	t.Setenv("HOME", t.TempDir())
	a := filepath.Join(t.TempDir(), "diskA")
	b := filepath.Join(t.TempDir(), "diskB")
	writeRootConfig(t, a)
	task, err := m.CreateTask(id, nil, "moves")
	if err != nil {
		t.Fatal(err)
	}
	storedA := *task.WorktreePath
	if !strings.HasPrefix(storedA, a+string(filepath.Separator)) {
		t.Fatalf("task path %q not under A %q", storedA, a)
	}
	if _, err := m.ArchiveTask(task.ID); err != nil {
		t.Fatal(err)
	}

	writeRootConfig(t, b)
	isolateTemp(t)

	got, err := m.RestoreTask(task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if *got.WorktreePath != storedA {
		t.Fatalf("restored path = %q, want the stored path %q under A", *got.WorktreePath, storedA)
	}
	if _, err := m.DeleteTask(task.ID); err != nil {
		t.Fatalf("removal under the previous root failed: %v", err)
	}
	if dirExists(storedA) {
		t.Fatal("the worktree under A was not removed")
	}

	fresh, err := m.CreateTask(id, nil, "new")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(*fresh.WorktreePath, b+string(filepath.Separator)) {
		t.Fatalf("new task path %q not under B %q", *fresh.WorktreePath, b)
	}
}
