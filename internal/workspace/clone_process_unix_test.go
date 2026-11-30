//go:build !windows

package workspace

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/gitsafe"
)

type cloneReadyWriter struct {
	once  sync.Once
	ready chan struct{}
}

func (w *cloneReadyWriter) Write(p []byte) (int, error) {
	w.once.Do(func() { close(w.ready) })
	return len(p), nil
}

func TestClone_ProcessCancellationAndAnchoredCWD(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("SMIND_HOME", t.TempDir())
	parent := t.TempDir()
	path := filepath.Join(parent, "stage")
	if e := os.Mkdir(path, 0700); e != nil {
		t.Fatal(e)
	}
	stage, e := os.Open(path)
	if e != nil {
		t.Fatal(e)
	}
	defer stage.Close()
	moved := path + "-moved"
	if e = os.Rename(path, moved); e != nil {
		t.Fatal(e)
	}
	outside := t.TempDir()
	if e = os.Symlink(outside, path); e != nil {
		t.Fatal(e)
	}
	env := append(gitsafe.CloneEnv(os.Environ()), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_SYSTEM="+os.DevNull)
	// A test-only Git alias exercises the process-group mechanics without any
	// production relaxation of URL/transport policy or network activity.
	args := []string{"-c", "alias.clone-mechanics=!touch owned; sleep 60 & echo $! > sleep.pid; echo ready; wait", "clone-mechanics"}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	writer := &cloneReadyWriter{ready: make(chan struct{})}
	done := make(chan error, 1)
	go func() { done <- runClone(ctx, stage, args, env, writer) }()
	select {
	case <-writer.ready:
	case <-time.After(5 * time.Second):
		cancel()
		<-done
		t.Fatal("process did not start")
	}
	cancel()
	select {
	case e := <-done:
		if !errors.Is(e, context.Canceled) {
			t.Fatalf("cancel result %v", e)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("process group did not drain")
	}
	pidBytes, e := os.ReadFile(filepath.Join(moved, "sleep.pid"))
	if e != nil {
		t.Fatalf("missing sleep.pid: %v", e)
	}
	sleepPID, e := strconv.Atoi(strings.TrimSpace(string(pidBytes)))
	if e != nil || sleepPID <= 0 {
		t.Fatalf("invalid sleep.pid %q: %v", pidBytes, e)
	}
	if killErr := syscall.Kill(sleepPID, 0); !errors.Is(killErr, syscall.ESRCH) {
		_ = syscall.Kill(sleepPID, syscall.SIGKILL)
		t.Fatalf("descendant pid %d survived process-group cancel: %v", sleepPID, killErr)
	}
	if _, e = os.Stat(filepath.Join(moved, "owned")); e != nil {
		t.Fatalf("checkout was not anchored: %v", e)
	}
	if _, e = os.Stat(filepath.Join(outside, "owned")); !errors.Is(e, os.ErrNotExist) {
		t.Fatal("substituted directory written")
	}
}
