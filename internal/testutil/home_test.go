package testutil

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func restoreEnvKey(key, value string, had bool) {
	if had {
		_ = os.Setenv(key, value)
	} else {
		_ = os.Unsetenv(key)
	}
}

func TestHomeGuard_IsolatesPaths(t *testing.T) {
	origHome, hadHome := os.LookupEnv("HOME")
	origProfile, hadProfile := os.LookupEnv("USERPROFILE")
	origSmind, hadSmind := os.LookupEnv("SMIND_HOME")
	t.Cleanup(func() {
		restoreEnvKey("HOME", origHome, hadHome)
		restoreEnvKey("USERPROFILE", origProfile, hadProfile)
		restoreEnvKey("SMIND_HOME", origSmind, hadSmind)
	})

	protected := t.TempDir()
	g := GuardProtectedRoots(protected)
	t.Cleanup(func() { g.Close(0) })

	if got := os.Getenv("HOME"); got == "" || got == origHome {
		t.Fatalf("HOME = %q, want isolated temp dir", got)
	}
	if got := os.Getenv("USERPROFILE"); got != os.Getenv("HOME") {
		t.Fatalf("USERPROFILE = %q, want HOME %q", got, os.Getenv("HOME"))
	}
	if got := os.Getenv("SMIND_HOME"); got != filepath.Join(os.Getenv("HOME"), ".smind") {
		t.Fatalf("SMIND_HOME = %q, want %q", got, filepath.Join(os.Getenv("HOME"), ".smind"))
	}
	if _, err := os.Stat(g.TempSmindHome()); err != nil {
		t.Fatalf("TempSmindHome() missing: %v", err)
	}
	if code := g.Close(0); code != 0 {
		t.Fatalf("Close(0) = %d, want 0", code)
	}
	if hadHome {
		if got := os.Getenv("HOME"); got != origHome {
			t.Fatalf("HOME restored = %q, want %q", got, origHome)
		}
	} else if _, ok := os.LookupEnv("HOME"); ok {
		t.Fatalf("HOME should be unset after Close")
	}
	if hadProfile {
		if got := os.Getenv("USERPROFILE"); got != origProfile {
			t.Fatalf("USERPROFILE restored = %q, want %q", got, origProfile)
		}
	} else if _, ok := os.LookupEnv("USERPROFILE"); ok {
		t.Fatalf("USERPROFILE should be unset after Close")
	}
	if hadSmind {
		if got := os.Getenv("SMIND_HOME"); got != origSmind {
			t.Fatalf("SMIND_HOME restored = %q, want %q", got, origSmind)
		}
	} else if _, ok := os.LookupEnv("SMIND_HOME"); ok {
		t.Fatalf("SMIND_HOME should be unset after Close")
	}
}

func TestHomeGuard_DetectsExternalWrite(t *testing.T) {
	protected := t.TempDir()
	g := GuardProtectedRoots(protected)
	t.Cleanup(func() { g.Close(0) })

	leak := filepath.Join(protected, "1", "leaked-task")
	if err := os.MkdirAll(leak, 0o755); err != nil {
		t.Fatalf("MkdirAll leak: %v", err)
	}
	if err := os.WriteFile(filepath.Join(leak, "file.txt"), []byte("x"), 0o644); err != nil {
		t.Fatalf("WriteFile leak: %v", err)
	}
	err := g.Check()
	if err == nil {
		t.Fatal("Check() = nil, want drift error")
	}
	if !strings.Contains(err.Error(), "protected worktree root changed") {
		t.Fatalf("Check() error = %v, want protected root drift", err)
	}
	if !strings.Contains(err.Error(), protected) {
		t.Fatalf("Check() error = %v, want protected path", err)
	}
	if code := g.Close(0); code != 1 {
		t.Fatalf("Close(0) after drift = %d, want 1", code)
	}
}

func TestHomeGuard_CleansUp(t *testing.T) {
	origHome, hadHome := os.LookupEnv("HOME")
	origSmind, hadSmind := os.LookupEnv("SMIND_HOME")
	t.Cleanup(func() {
		restoreEnvKey("HOME", origHome, hadHome)
		restoreEnvKey("SMIND_HOME", origSmind, hadSmind)
	})

	protected := t.TempDir()
	g := GuardProtectedRoots(protected)
	t.Cleanup(func() { g.Close(0) })
	tempHome := g.TempHome()
	tempSmind := g.TempSmindHome()
	if _, err := os.Stat(tempHome); err != nil {
		t.Fatalf("temp home missing before Close: %v", err)
	}
	if _, err := os.Stat(tempSmind); err != nil {
		t.Fatalf("temp smind home missing before Close: %v", err)
	}
	if code := g.Close(0); code != 0 {
		t.Fatalf("Close(0) = %d, want 0", code)
	}
	if _, err := os.Stat(tempHome); !os.IsNotExist(err) {
		t.Fatalf("temp home should be removed, stat err = %v", err)
	}
}

func TestHomeGuard_ProtectsRealAndOverrideRoots(t *testing.T) {
	origHome, hadHome := os.LookupEnv("HOME")
	origProfile, hadProfile := os.LookupEnv("USERPROFILE")
	origSmind, hadSmind := os.LookupEnv("SMIND_HOME")
	origTel, hadTel := os.LookupEnv("GOTELEMETRY")
	t.Cleanup(func() {
		restoreEnvKey("HOME", origHome, hadHome)
		restoreEnvKey("USERPROFILE", origProfile, hadProfile)
		restoreEnvKey("SMIND_HOME", origSmind, hadSmind)
		restoreEnvKey("GOTELEMETRY", origTel, hadTel)
	})
	os.Setenv("GOTELEMETRY", "off")

	fakeRealHome := t.TempDir()
	fakeActualSmind := filepath.Join(fakeRealHome, ".smind")
	actualDefaultRoot := filepath.Join(fakeActualSmind, "worktrees")
	actualCustomRoot := filepath.Join(fakeRealHome, "actual-custom-root")
	if err := os.MkdirAll(actualDefaultRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(actualCustomRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(fakeActualSmind, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fakeActualSmind, "config.yaml"), []byte("worktrees:\n  root: "+actualCustomRoot+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	fakeExplicitSmind := filepath.Join(t.TempDir(), "smind-home")
	explicitDefaultRoot := filepath.Join(fakeExplicitSmind, "worktrees")
	explicitCustomRoot := filepath.Join(fakeRealHome, "explicit-custom-root")
	if err := os.MkdirAll(explicitDefaultRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(explicitCustomRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(fakeExplicitSmind, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fakeExplicitSmind, "config.yaml"), []byte("worktrees:\n  root: ~/explicit-custom-root\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	os.Setenv("HOME", fakeRealHome)
	os.Setenv("USERPROFILE", fakeRealHome)
	os.Setenv("SMIND_HOME", fakeExplicitSmind)

	g := GuardHome()
	t.Cleanup(func() { g.Close(0) })

	for _, root := range []string{actualDefaultRoot, actualCustomRoot, explicitDefaultRoot, explicitCustomRoot} {
		leak := filepath.Join(root, "1", "leak")
		if err := os.MkdirAll(leak, 0o755); err != nil {
			t.Fatalf("MkdirAll(%s): %v", root, err)
		}
		if err := os.WriteFile(filepath.Join(leak, "f"), []byte("x"), 0o644); err != nil {
			t.Fatalf("WriteFile(%s): %v", root, err)
		}
	}
	err := g.Check()
	if err == nil {
		t.Fatal("Check() = nil, want drift")
	}
	for _, root := range []string{actualDefaultRoot, actualCustomRoot, explicitDefaultRoot, explicitCustomRoot} {
		if !strings.Contains(err.Error(), root) {
			t.Fatalf("Check() missing root %s: %v", root, err)
		}
	}
	if code := g.Close(0); code != 1 {
		t.Fatalf("Close(0) = %d, want 1", code)
	}
}

func TestHomeGuard_DetectsSymlinkTargetWrite(t *testing.T) {
	base := t.TempDir()
	target := filepath.Join(base, "target-root")
	link := filepath.Join(base, "worktrees-link")
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}
	Link(t, target, link)

	g := GuardProtectedRoots(link)
	t.Cleanup(func() { g.Close(0) })

	leak := filepath.Join(target, "1", "leak")
	if err := os.MkdirAll(leak, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(leak, "f"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	err := g.Check()
	if err == nil {
		t.Fatal("Check() = nil, want symlink target drift")
	}
	if !strings.Contains(err.Error(), "protected worktree root changed") {
		t.Fatalf("Check() error = %v", err)
	}
	if code := g.Close(0); code != 1 {
		t.Fatalf("Close(0) = %d, want 1", code)
	}
}

func TestHomeGuard_ReportsSnapshotError(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "1"), 0o755); err != nil {
		t.Fatal(err)
	}
	g := GuardProtectedRoots(root)
	t.Cleanup(func() { _ = os.Chmod(root, 0o755); g.Close(0) })
	if err := os.Chmod(root, 0o000); err != nil {
		t.Skipf("chmod not supported: %v", err)
	}
	t.Cleanup(func() { _ = os.Chmod(root, 0o755) })
	err := g.Check()
	if err == nil {
		if _, statErr := os.ReadDir(root); statErr != nil {
			t.Fatal("Check() = nil, want snapshot error")
		}
		t.Skip("root can still read chmod 000 directory in this environment")
	}
	if !strings.Contains(err.Error(), "snapshot error") {
		t.Fatalf("Check() error = %v, want snapshot error", err)
	}
	if code := g.Close(0); code != 1 {
		t.Fatalf("Close(0) = %d, want 1", code)
	}
}

func TestHomeGuard_ConfigCustomRootAbsoluteAndTilde(t *testing.T) {
	origHome, hadHome := os.LookupEnv("HOME")
	origProfile, hadProfile := os.LookupEnv("USERPROFILE")
	origSmind, hadSmind := os.LookupEnv("SMIND_HOME")
	origTel, hadTel := os.LookupEnv("GOTELEMETRY")
	t.Cleanup(func() {
		restoreEnvKey("HOME", origHome, hadHome)
		restoreEnvKey("USERPROFILE", origProfile, hadProfile)
		restoreEnvKey("SMIND_HOME", origSmind, hadSmind)
		restoreEnvKey("GOTELEMETRY", origTel, hadTel)
	})
	os.Setenv("GOTELEMETRY", "off")

	// absolute
	fakeHome := t.TempDir()
	fakeSmind := filepath.Join(fakeHome, ".smind")
	absRoot := filepath.Join(t.TempDir(), "abs-root")
	for _, d := range []string{fakeSmind, absRoot} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(fakeSmind, "config.yaml"), []byte("worktrees:\n  root: "+absRoot+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	os.Setenv("HOME", fakeHome)
	os.Setenv("USERPROFILE", fakeHome)
	os.Setenv("SMIND_HOME", fakeSmind)
	g := GuardHome()
	t.Cleanup(func() { g.Close(0) })
	if err := os.MkdirAll(filepath.Join(absRoot, "1", "leak"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := g.Check(); err == nil || !strings.Contains(err.Error(), absRoot) {
		t.Fatalf("absolute root not protected: %v", err)
	}
	_ = g.Close(0)

	// tilde
	fakeHome2 := t.TempDir()
	fakeSmind2 := filepath.Join(fakeHome2, ".smind")
	tildeRoot := filepath.Join(fakeHome2, "tilde-root")
	for _, d := range []string{fakeSmind2, tildeRoot} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(fakeSmind2, "config.yaml"), []byte("worktrees:\n  root: ~/tilde-root\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	os.Setenv("HOME", fakeHome2)
	os.Setenv("USERPROFILE", fakeHome2)
	os.Setenv("SMIND_HOME", fakeSmind2)
	g2 := GuardHome()
	t.Cleanup(func() { g2.Close(0) })
	if err := os.MkdirAll(filepath.Join(tildeRoot, "1", "leak"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := g2.Check(); err == nil || !strings.Contains(err.Error(), tildeRoot) {
		t.Fatalf("tilde root not protected: %v", err)
	}
	_ = g2.Close(0)
}

func makeLinkedWorktree(t *testing.T, wtDir, adminDir, head string) {
	t.Helper()
	if err := os.MkdirAll(wtDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(adminDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(adminDir, "HEAD"), []byte(head), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wtDir, ".git"), []byte("gitdir: "+adminDir+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestHomeGuard_IgnoresFileEditsInsideOtherWorktrees(t *testing.T) {
	root := t.TempDir()
	admin := filepath.Join(t.TempDir(), "git-admin")

	otherNested := filepath.Join(root, "4", "other-lead-task")
	makeLinkedWorktree(t, otherNested, filepath.Join(admin, "wt1"), "ref: refs/heads/smind/other\n")
	existingFile := filepath.Join(otherNested, "README.md")
	if err := os.WriteFile(existingFile, []byte("before\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(otherNested, "node_modules", "pkg"), 0o755); err != nil {
		t.Fatal(err)
	}

	otherTop := filepath.Join(root, "top-level-wt")
	makeLinkedWorktree(t, otherTop, filepath.Join(admin, "wt2"), "ref: refs/heads/smind/top\n")

	g := GuardProtectedRoots(root)
	t.Cleanup(func() { g.Close(0) })

	// Concurrent edits, new files, build output, and deletions inside existing worktrees.
	if err := os.WriteFile(existingFile, []byte("after concurrent edit\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(otherNested, "dirty.go"), []byte("package dirty\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(otherNested, "node_modules", "pkg", "index.js"), []byte("module.exports = {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(otherTop, "notes.txt"), []byte("ok\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(existingFile); err != nil {
		t.Fatal(err)
	}

	if err := g.Check(); err != nil {
		t.Fatalf("Check() = %v, want nil for edits inside other worktrees", err)
	}
	if code := g.Close(0); code != 0 {
		t.Fatalf("Close(0) = %d, want 0", code)
	}
}

func TestHomeGuard_IgnoresOwnWorktreeTmp(t *testing.T) {
	origWD, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(origWD) })

	t.Run("nested worktree with .git", func(t *testing.T) {
		root := t.TempDir()
		ownWT := filepath.Join(root, "4", "1471-own-task")
		makeLinkedWorktree(t, ownWT, filepath.Join(t.TempDir(), "admin"), "ref: refs/heads/smind/own\n")
		if err := os.Chdir(ownWT); err != nil {
			t.Fatal(err)
		}

		g := GuardProtectedRoots(root)
		t.Cleanup(func() { g.Close(0) })

		tmpDir := filepath.Join(ownWT, "tmp")
		if err := os.MkdirAll(tmpDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(tmpDir, "wsapi-run.log"), []byte("PASS\n"), 0o644); err != nil {
			t.Fatal(err)
		}

		if err := g.Check(); err != nil {
			t.Fatalf("Check() = %v, want nil for own worktree tmp/", err)
		}
		if code := g.Close(0); code != 0 {
			t.Fatalf("Close(0) = %d, want 0", code)
		}
	})

	t.Run("direct worktree without .git", func(t *testing.T) {
		root := t.TempDir()
		ownWT := filepath.Join(root, "own-plain-wt")
		if err := os.MkdirAll(ownWT, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Chdir(ownWT); err != nil {
			t.Fatal(err)
		}

		g := GuardProtectedRoots(root)
		t.Cleanup(func() { g.Close(0) })

		tmpDir := filepath.Join(ownWT, "tmp")
		if err := os.MkdirAll(tmpDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(tmpDir, "run.log"), []byte("ok\n"), 0o644); err != nil {
			t.Fatal(err)
		}

		if err := g.Check(); err != nil {
			t.Fatalf("Check() = %v, want nil for own worktree tmp/", err)
		}
		if code := g.Close(0); code != 0 {
			t.Fatalf("Close(0) = %d, want 0", code)
		}
	})
}

func TestHomeGuard_CatchesNewWorktreeUnderRoot(t *testing.T) {
	root := t.TempDir()
	existing := filepath.Join(root, "4", "existing-task")
	makeLinkedWorktree(t, existing, filepath.Join(t.TempDir(), "admin1"), "ref: refs/heads/smind/existing\n")

	g := GuardProtectedRoots(root)
	t.Cleanup(func() { g.Close(0) })

	leaked := filepath.Join(root, "4", "leaked-new-task")
	makeLinkedWorktree(t, leaked, filepath.Join(t.TempDir(), "admin2"), "ref: refs/heads/smind/leaked\n")

	err := g.Check()
	if err == nil {
		t.Fatal("Check() = nil, want drift for new worktree")
	}
	if !strings.Contains(err.Error(), "protected worktree root changed") || !strings.Contains(err.Error(), "4/leaked-new-task") {
		t.Fatalf("Check() error = %v, want diff mentioning 4/leaked-new-task", err)
	}
	if code := g.Close(0); code != 1 {
		t.Fatalf("Close(0) = %d, want 1", code)
	}
}

func TestHomeGuard_CatchesRemovedWorktree(t *testing.T) {
	root := t.TempDir()
	existing := filepath.Join(root, "4", "existing-task")
	makeLinkedWorktree(t, existing, filepath.Join(t.TempDir(), "admin"), "ref: refs/heads/smind/existing\n")

	g := GuardProtectedRoots(root)
	t.Cleanup(func() { g.Close(0) })

	if err := os.RemoveAll(existing); err != nil {
		t.Fatal(err)
	}

	err := g.Check()
	if err == nil {
		t.Fatal("Check() = nil, want drift for removed worktree")
	}
	if !strings.Contains(err.Error(), "protected worktree root changed") || !strings.Contains(err.Error(), "- 4/existing-task") {
		t.Fatalf("Check() error = %v, want diff mentioning removed 4/existing-task", err)
	}
	if code := g.Close(0); code != 1 {
		t.Fatalf("Close(0) = %d, want 1", code)
	}
}

func TestHomeGuard_CatchesGitMetadataRewrite(t *testing.T) {
	t.Run("linked .git file rewrite", func(t *testing.T) {
		root := t.TempDir()
		wt := filepath.Join(root, "4", "linked-task")
		admin := filepath.Join(t.TempDir(), "admin-a")
		makeLinkedWorktree(t, wt, admin, "ref: refs/heads/smind/main\n")

		g := GuardProtectedRoots(root)
		t.Cleanup(func() { g.Close(0) })

		otherAdmin := filepath.Join(filepath.Dir(admin), "admin-b")
		if err := os.WriteFile(filepath.Join(wt, ".git"), []byte("gitdir: "+otherAdmin+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}

		err := g.Check()
		if err == nil || !strings.Contains(err.Error(), "4/linked-task/.git") {
			t.Fatalf("Check() = %v, want .git rewrite drift", err)
		}
		if code := g.Close(0); code != 1 {
			t.Fatalf("Close(0) = %d, want 1", code)
		}
	})

	t.Run("linked worktree HEAD rewrite", func(t *testing.T) {
		root := t.TempDir()
		wt := filepath.Join(root, "4", "linked-head-task")
		admin := filepath.Join(t.TempDir(), "admin")
		makeLinkedWorktree(t, wt, admin, "ref: refs/heads/smind/orig\n")

		g := GuardProtectedRoots(root)
		t.Cleanup(func() { g.Close(0) })

		if err := os.WriteFile(filepath.Join(admin, "HEAD"), []byte("ref: refs/heads/smind/hack\n"), 0o644); err != nil {
			t.Fatal(err)
		}

		err := g.Check()
		if err == nil || !strings.Contains(err.Error(), "4/linked-head-task/.git/HEAD") {
			t.Fatalf("Check() = %v, want HEAD rewrite drift", err)
		}
		if code := g.Close(0); code != 1 {
			t.Fatalf("Close(0) = %d, want 1", code)
		}
	})

	t.Run("standalone .git dir HEAD rewrite", func(t *testing.T) {
		root := t.TempDir()
		wt := filepath.Join(root, "4", "standalone-task")
		gitDir := filepath.Join(wt, ".git")
		if err := os.MkdirAll(gitDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(gitDir, "HEAD"), []byte("ref: refs/heads/main\n"), 0o644); err != nil {
			t.Fatal(err)
		}

		g := GuardProtectedRoots(root)
		t.Cleanup(func() { g.Close(0) })

		if err := os.WriteFile(filepath.Join(gitDir, "HEAD"), []byte("ref: refs/heads/evil\n"), 0o644); err != nil {
			t.Fatal(err)
		}

		err := g.Check()
		if err == nil || !strings.Contains(err.Error(), "4/standalone-task/.git/HEAD") {
			t.Fatalf("Check() = %v, want .git/HEAD rewrite drift", err)
		}
		if code := g.Close(0); code != 1 {
			t.Fatalf("Close(0) = %d, want 1", code)
		}
	})

	t.Run("standalone .git config rewrite", func(t *testing.T) {
		root := t.TempDir()
		gitDir := filepath.Join(root, "4", "standalone-cfg", ".git")
		if err := os.MkdirAll(gitDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(gitDir, "HEAD"), []byte("ref: refs/heads/main\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		cfg := filepath.Join(gitDir, "config")
		if err := os.WriteFile(cfg, []byte("[core]\n\tbare = false\n"), 0o644); err != nil {
			t.Fatal(err)
		}

		g := GuardProtectedRoots(root)
		t.Cleanup(func() { g.Close(0) })

		if err := os.WriteFile(cfg, []byte("[core]\n\tbare = true\n"), 0o644); err != nil {
			t.Fatal(err)
		}

		err := g.Check()
		if err == nil || !strings.Contains(err.Error(), "4/standalone-cfg/.git/config") {
			t.Fatalf("Check() = %v, want .git/config rewrite drift", err)
		}
	})

	t.Run("standalone .git packed-refs rewrite", func(t *testing.T) {
		root := t.TempDir()
		gitDir := filepath.Join(root, "4", "standalone-pr", ".git")
		if err := os.MkdirAll(gitDir, 0o755); err != nil {
			t.Fatal(err)
		}
		pr := filepath.Join(gitDir, "packed-refs")
		if err := os.WriteFile(pr, []byte("aaa refs/heads/a\n"), 0o644); err != nil {
			t.Fatal(err)
		}

		g := GuardProtectedRoots(root)
		t.Cleanup(func() { g.Close(0) })

		if err := os.WriteFile(pr, []byte("bbb refs/heads/a\n"), 0o644); err != nil {
			t.Fatal(err)
		}

		err := g.Check()
		if err == nil || !strings.Contains(err.Error(), "4/standalone-pr/.git/packed-refs") {
			t.Fatalf("Check() = %v, want packed-refs rewrite drift", err)
		}
	})

	t.Run("linked admin config rewrite", func(t *testing.T) {
		root := t.TempDir()
		wt := filepath.Join(root, "4", "linked-cfg")
		admin := filepath.Join(t.TempDir(), "admin")
		makeLinkedWorktree(t, wt, admin, "ref: refs/heads/smind/orig\n")
		cfg := filepath.Join(admin, "config")
		if err := os.WriteFile(cfg, []byte("[core]\n\ta = 1\n"), 0o644); err != nil {
			t.Fatal(err)
		}

		g := GuardProtectedRoots(root)
		t.Cleanup(func() { g.Close(0) })

		if err := os.WriteFile(cfg, []byte("[core]\n\ta = 2\n"), 0o644); err != nil {
			t.Fatal(err)
		}

		err := g.Check()
		if err == nil || !strings.Contains(err.Error(), "4/linked-cfg/.git/config") {
			t.Fatalf("Check() = %v, want linked config rewrite drift", err)
		}
	})

	t.Run("linked admin gitdir pointer rewrite", func(t *testing.T) {
		root := t.TempDir()
		wt := filepath.Join(root, "4", "linked-ptr")
		admin := filepath.Join(t.TempDir(), "admin")
		makeLinkedWorktree(t, wt, admin, "ref: refs/heads/smind/orig\n")
		ptr := filepath.Join(admin, "gitdir")
		if err := os.WriteFile(ptr, []byte(filepath.Join(wt, ".git")+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}

		g := GuardProtectedRoots(root)
		t.Cleanup(func() { g.Close(0) })

		if err := os.WriteFile(ptr, []byte("/elsewhere/.git\n"), 0o644); err != nil {
			t.Fatal(err)
		}

		err := g.Check()
		if err == nil || !strings.Contains(err.Error(), "4/linked-ptr/.git/gitdir") {
			t.Fatalf("Check() = %v, want gitdir pointer rewrite drift", err)
		}
	})
}
