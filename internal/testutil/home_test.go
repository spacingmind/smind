package testutil

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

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
	t.Cleanup(func() {}) // env restored by guard
	protected := t.TempDir()
	g := GuardProtectedRoots(protected)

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
	if strings.Contains(err.Error(), "file.txt:") { // no file contents
		t.Fatalf("Check() error leaked file contents: %v", err)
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
	if hadHome {
		if got := os.Getenv("HOME"); got != origHome {
			t.Fatalf("HOME restored = %q, want %q", got, origHome)
		}
	}
	if hadSmind {
		if got := os.Getenv("SMIND_HOME"); got != origSmind {
			t.Fatalf("SMIND_HOME restored = %q, want %q", got, origSmind)
		}
	}
}

func restoreEnvKey(key, value string, had bool) {
	if had {
		_ = os.Setenv(key, value)
	} else {
		_ = os.Unsetenv(key)
	}
}
