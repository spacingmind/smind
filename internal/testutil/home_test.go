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
