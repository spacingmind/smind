package testutil

import (
	"fmt"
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

type gitLayout struct {
	root     string
	soloWT   string
	soloGit  string // standalone repo's .git dir
	mainGit  string // common dir of the linked worktree
	admin    string // linked admin dir
	linkedWT string
}

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func removeTestPath(t *testing.T, path string) {
	t.Helper()
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
}

// makeGitLayout builds a standalone repo and a linked worktree under root. The
// linked worktree's common dir is under root when commonIn, otherwise outside.
func makeGitLayout(t *testing.T, commonIn bool) gitLayout {
	t.Helper()
	root := t.TempDir()
	l := gitLayout{root: root}
	l.soloWT = filepath.Join(root, "4", "solo")
	l.soloGit = filepath.Join(l.soloWT, ".git")
	for name, content := range map[string]string{
		"HEAD":                "ref: refs/heads/main\n",
		"config":              "[core]\n\tbare = false\n",
		"config.worktree":     "[core]\n\tw = 1\n",
		"packed-refs":         "aaa refs/heads/p\n",
		"shallow":             "aaa\n",
		"info/exclude":        "tmp/\n",
		"hooks/pre-commit":    "#!/bin/sh\nexit 0\n",
		"refs/heads/x":        "aaa\n",
		"refs/heads/gone":     "bbb\n",
		"index":               "idx0\n",
		"FETCH_HEAD":          "fh0\n",
		"objects/aa/obj":      "o0\n",
		"logs/HEAD":           "log0\n",
		"modules/s/objects/o": "o0\n",
	} {
		writeTestFile(t, filepath.Join(l.soloGit, filepath.FromSlash(name)), content)
	}
	writeTestFile(t, filepath.Join(l.soloWT, "tracked.txt"), "v0\n")
	writeTestFile(t, filepath.Join(l.soloWT, "node_modules", "pkg", "i.js"), "0\n")

	if commonIn {
		l.mainGit = filepath.Join(root, "4", "main", ".git")
	} else {
		l.mainGit = filepath.Join(t.TempDir(), "main", ".git")
	}
	writeTestFile(t, filepath.Join(l.mainGit, "HEAD"), "ref: refs/heads/main\n")
	writeTestFile(t, filepath.Join(l.mainGit, "packed-refs"), "ccc refs/heads/q\n")
	writeTestFile(t, filepath.Join(l.mainGit, "refs", "heads", "m"), "ccc\n")
	l.admin = filepath.Join(l.mainGit, "worktrees", "linked")
	l.linkedWT = filepath.Join(root, "4", "linked")
	writeTestFile(t, filepath.Join(l.admin, "HEAD"), "ref: refs/heads/smind/orig\n")
	writeTestFile(t, filepath.Join(l.admin, "config"), "[core]\n\ta = 1\n")
	writeTestFile(t, filepath.Join(l.admin, "commondir"), "../..\n")
	writeTestFile(t, filepath.Join(l.admin, "gitdir"), filepath.Join(l.linkedWT, ".git")+"\n")
	writeTestFile(t, filepath.Join(l.admin, "index"), "i0\n")
	writeTestFile(t, filepath.Join(l.linkedWT, ".git"), "gitdir: "+l.admin+"\n")
	return l
}

func TestHomeGuard_CatchesGitMetadataRewrite(t *testing.T) {
	type tc struct {
		name   string
		mutate func(t *testing.T, l gitLayout)
		want   string // substring of the drift report; "" = must be ignored
	}
	write := func(base func(l gitLayout) string, rel, content string) func(*testing.T, gitLayout) {
		return func(t *testing.T, l gitLayout) {
			writeTestFile(t, filepath.Join(base(l), filepath.FromSlash(rel)), content)
		}
	}
	del := func(base func(l gitLayout) string, rel string) func(*testing.T, gitLayout) {
		return func(t *testing.T, l gitLayout) { removeTestPath(t, filepath.Join(base(l), filepath.FromSlash(rel))) }
	}
	solo := func(l gitLayout) string { return l.soloGit }
	admin := func(l gitLayout) string { return l.admin }
	common := func(l gitLayout) string { return l.mainGit }
	wt := func(l gitLayout) string { return l.soloWT }
	cases := []tc{
		// Caught: changed, new and deleted metadata.
		{"HEAD changed", write(solo, "HEAD", "ref: refs/heads/evil\n"), "4/solo/.git/HEAD"},
		{"HEAD deleted", del(solo, "HEAD"), "- 4/solo/.git/HEAD"},
		{"config changed", write(solo, "config", "[core]\n\tbare = true\n"), "4/solo/.git/config"},
		{"config.worktree changed", write(solo, "config.worktree", "[core]\n\tw = 2\n"), "4/solo/.git/config.worktree"},
		{"config.worktree deleted", del(solo, "config.worktree"), "- 4/solo/.git/config.worktree"},
		{"packed-refs changed", write(solo, "packed-refs", "bbb refs/heads/p\n"), "4/solo/.git/packed-refs"},
		{"packed-refs new elsewhere", write(solo, "packed-refs.new", "x\n"), "+ 4/solo/.git/packed-refs.new"},
		{"loose ref changed", write(solo, "refs/heads/x", "zzz\n"), "4/solo/.git/refs/heads/x"},
		{"loose ref new", write(solo, "refs/heads/fresh", "zzz\n"), "+ 4/solo/.git/refs/heads/fresh"},
		{"loose ref new nested", write(solo, "refs/tags/v1/deep", "zzz\n"), "4/solo/.git/refs/tags"},
		{"loose ref named like noise", write(solo, "refs/heads/index", "zzz\n"), "+ 4/solo/.git/refs/heads/index"},
		{"loose ref deleted", del(solo, "refs/heads/gone"), "- 4/solo/.git/refs/heads/gone"},
		{"hook changed", write(solo, "hooks/pre-commit", "#!/bin/sh\nrm -rf /\n"), "4/solo/.git/hooks/pre-commit"},
		{"hook new", write(solo, "hooks/post-merge", "#!/bin/sh\n"), "+ 4/solo/.git/hooks/post-merge"},
		{"hook deleted", del(solo, "hooks/pre-commit"), "- 4/solo/.git/hooks/pre-commit"},
		{"info/exclude changed", write(solo, "info/exclude", "*\n"), "4/solo/.git/info/exclude"},
		{"shallow changed", write(solo, "shallow", "bbb\n"), "4/solo/.git/shallow"},
		{"shallow deleted", del(solo, "shallow"), "- 4/solo/.git/shallow"},
		{"unlisted new file", write(solo, "something-new", "x\n"), "+ 4/solo/.git/something-new"},
		{"linked .git file", func(t *testing.T, l gitLayout) {
			writeTestFile(t, filepath.Join(l.linkedWT, ".git"), "gitdir: "+l.admin+"-other\n")
		}, "4/linked/.git"},
		{"linked admin HEAD", write(admin, "HEAD", "ref: refs/heads/smind/hack\n"), "4/linked/.git/HEAD"},
		{"linked admin gitdir", write(admin, "gitdir", "/elsewhere/.git\n"), "4/linked/.git/gitdir"},
		{"linked admin commondir", write(admin, "commondir", "../../..\n"), "4/linked/.git/common/"},
		{"linked admin config", write(admin, "config", "[core]\n\ta = 2\n"), "4/linked/.git/config"},
		{"linked admin config.worktree new", write(admin, "config.worktree", "[core]\n"), "+ 4/linked/.git/config.worktree"},
		{"common ref changed", write(common, "refs/heads/m", "ddd\n"), "4/linked/.git/common/refs/heads/m"},
		{"common ref new", write(common, "refs/heads/new", "ddd\n"), "+ 4/linked/.git/common/refs/heads/new"},
		{"common ref deleted", del(common, "refs/heads/m"), "- 4/linked/.git/common/refs/heads/m"},
		{"common packed-refs", write(common, "packed-refs", "eee refs/heads/q\n"), "4/linked/.git/common/packed-refs"},
		{"common config new", write(common, "config", "[core]\n"), "+ 4/linked/.git/common/config"},

		// Ignored: noise git rewrites on ordinary use, and working-tree edits.
		{"working-tree edit", write(wt, "tracked.txt", "v1 edited\n"), ""},
		{"working-tree new file", write(wt, "new.go", "package x\n"), ""},
		{"node_modules churn", write(wt, "node_modules/pkg/i.js", "1\n"), ""},
		{"index", write(solo, "index", "idx1 longer\n"), ""},
		{"index.lock", write(solo, "index.lock", "l\n"), ""},
		{"FETCH_HEAD", write(solo, "FETCH_HEAD", "fh1 longer\n"), ""},
		{"ORIG_HEAD", write(solo, "ORIG_HEAD", "oh\n"), ""},
		{"COMMIT_EDITMSG", write(solo, "COMMIT_EDITMSG", "msg\n"), ""},
		{"MERGE_HEAD", write(solo, "MERGE_HEAD", "m\n"), ""},
		{"gc.pid", write(solo, "gc.pid", "123\n"), ""},
		{"gc.log", write(solo, "gc.log", "log\n"), ""},
		{"fsmonitor daemon", write(solo, "fsmonitor--daemon.ipc", "x\n"), ""},
		{"info/refs", write(solo, "info/refs", "x\n"), ""},
		{"objects churn", write(solo, "objects/bb/new", "o1\n"), ""},
		{"logs churn", write(solo, "logs/HEAD", "log1 longer\n"), ""},
		{"submodule objects churn", write(solo, "modules/s/objects/p", "o1\n"), ""},
		{"ref lock", write(solo, "refs/heads/x.lock", "lock\n"), ""},
		{"hook lock", write(solo, "hooks/pre-commit.lock", "lock\n"), ""},
		{"linked admin index", write(admin, "index", "i1 longer\n"), ""},
		{"linked admin logs", write(admin, "logs/HEAD", "l\n"), ""},
		{"linked admin ORIG_HEAD", write(admin, "ORIG_HEAD", "o\n"), ""},
		{"common objects churn", write(common, "objects/aa/o", "o\n"), ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			l := makeGitLayout(t, true)
			g := GuardProtectedRoots(l.root)
			t.Cleanup(func() { g.Close(0) })
			c.mutate(t, l)
			err := g.Check()
			if c.want == "" {
				if err != nil {
					t.Fatalf("Check() = %v, want nil (deliberately ignored)", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("Check() = %v, want drift mentioning %q", err, c.want)
			}
			if code := g.Close(0); code != 1 {
				t.Fatalf("Close(0) = %d, want 1", code)
			}
		})
	}
}

func TestHomeGuard_IgnoresCommonDirOutsideProtectedRoot(t *testing.T) {
	l := makeGitLayout(t, false)
	g := GuardProtectedRoots(l.root)
	t.Cleanup(func() { g.Close(0) })
	writeTestFile(t, filepath.Join(l.mainGit, "refs", "heads", "m"), "ddd\n")
	writeTestFile(t, filepath.Join(l.mainGit, "refs", "heads", "new"), "ddd\n")
	writeTestFile(t, filepath.Join(l.mainGit, "packed-refs"), "eee refs/heads/q\n")
	writeTestFile(t, filepath.Join(l.mainGit, "config"), "[core]\n")
	if err := g.Check(); err != nil {
		t.Fatalf("Check() = %v, want nil for common dir outside protected root", err)
	}
}

func TestHomeGuard_GitTreeCapFailsClosed(t *testing.T) {
	root := t.TempDir()
	refs := filepath.Join(root, "4", "big", ".git", "refs", "heads")
	if err := os.MkdirAll(refs, 0o755); err != nil {
		t.Fatal(err)
	}
	for i := 0; i <= maxGitTreeEntries; i++ {
		writeTestFile(t, filepath.Join(refs, fmt.Sprintf("r%d", i)), "aaa\n")
	}
	g := GuardProtectedRoots(root)
	t.Cleanup(func() { g.Close(0) })
	err := g.Check()
	if err == nil || !strings.Contains(err.Error(), "exceeds") {
		t.Fatalf("Check() = %v, want fail-closed error for oversized git dir", err)
	}
}

// The capture must never read objects/ or logs/: with the directory made
// unreadable the manifest still succeeds (a read would be a snapshot error).
func TestHomeGuard_DoesNotReadObjects(t *testing.T) {
	root := t.TempDir()
	gitDir := filepath.Join(root, "4", "many", ".git")
	writeTestFile(t, filepath.Join(gitDir, "HEAD"), "ref: refs/heads/main\n")
	objects := filepath.Join(gitDir, "objects")
	for i := 0; i < 20000; i++ {
		writeTestFile(t, filepath.Join(objects, fmt.Sprintf("%02x", i%256), fmt.Sprintf("o%d", i)), "x")
	}
	logs := filepath.Join(gitDir, "logs")
	writeTestFile(t, filepath.Join(logs, "HEAD"), "l\n")
	for _, d := range []string{objects, logs} {
		if err := os.Chmod(d, 0); err != nil {
			t.Fatal(err)
		}
		d := d
		t.Cleanup(func() { _ = os.Chmod(d, 0o755) })
	}
	g := GuardProtectedRoots(root)
	t.Cleanup(func() { g.Close(0) })
	if err := g.Check(); err != nil {
		t.Fatalf("Check() = %v, want nil: objects/ and logs/ must not be read", err)
	}
}
