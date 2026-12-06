//go:build !windows

package wsapi

import (
	"fmt"
	"os"
	"strconv"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/store"
)

// TestPerf_InboxSubscribed is the perf harness for #1274 (E5 inbox journal
// consumer). It is skipped unless SMIND_PERF=1, so CI never runs it.
//
// It seeds 25 tasks with runs, registers a subscriber on TopicInboxChanged,
// and holds the inbox idle for SMIND_PERF_SECONDS (default 6) seconds while
// measuring OS process CPU time (getrusage user+sys) and how many times the
// inbox recomputed its fingerprint.
//
//	SMIND_PERF=1 go test ./internal/wsapi -run '^TestPerf_InboxSubscribed$' -count=1 -v
func TestPerf_InboxSubscribed(t *testing.T) {
	if os.Getenv("SMIND_PERF") != "1" {
		t.Skip("set SMIND_PERF=1 to run the inbox perf harness")
	}
	secs := 6
	if v, err := strconv.Atoi(os.Getenv("SMIND_PERF_SECONDS")); err == nil && v > 0 {
		secs = v
	}

	wm, db := newTestWorkspaceManager(t)
	api, srv := newGitTestAPI(t, wm, db, nil)

	ws, err := db.CreateWorkspace(store.Workspace{Path: t.TempDir(), Title: "perf-ws", RoutingPolicy: "hard"})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	for i := 0; i < 25; i++ {
		task, err := db.CreateTask(store.Task{WorkspaceID: ws.ID, Title: fmt.Sprintf("task-%d", i), Status: "created"})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.CreateRun(store.Run{
			ID: fmt.Sprintf("perf-run-%d", i), TaskID: task.ID, Provider: "glm",
			Prompt: "p", Status: "done", StartedAt: now, FinishedAt: &now,
		}); err != nil {
			t.Fatal(err)
		}
	}

	var checks atomic.Int64
	api.SetStalledSource(func() map[int64]time.Time {
		checks.Add(1)
		return nil
	})

	ec := newEventConn(t, dialWS(t, srv, "tok"))
	ec.subscribe("inbox-perf", TopicInboxChanged)

	// Settle before measuring.
	time.Sleep(300 * time.Millisecond) // sleep-ok: perf harness settle window before starting CPU measurement
	checks.Store(0)

	readCPU := func() time.Duration {
		var ru syscall.Rusage
		if err := syscall.Getrusage(syscall.RUSAGE_SELF, &ru); err != nil {
			t.Fatal(err)
		}
		u := time.Duration(ru.Utime.Sec)*time.Second + time.Duration(ru.Utime.Usec)*time.Microsecond
		s := time.Duration(ru.Stime.Sec)*time.Second + time.Duration(ru.Stime.Usec)*time.Microsecond
		return u + s
	}
	cpuBefore := readCPU()
	wallStart := time.Now()
	time.Sleep(time.Duration(secs) * time.Second) // sleep-ok: perf harness measures idle subscribed CPU over this fixed window
	wall := time.Since(wallStart)
	cpuDelta := readCPU() - cpuBefore
	t.Logf("PERF_INBOX duration=%v checks=%d cpu_ms=%.3f", wall.Round(time.Millisecond), checks.Load(), float64(cpuDelta)/float64(time.Millisecond))
}
