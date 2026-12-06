package main

import (
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/accounts"
	"github.com/spacingmind/smind/internal/runs"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner"
	"github.com/spacingmind/smind/internal/workspace"
	"github.com/spacingmind/smind/internal/wsapi"
)

type serveWiringTable struct{ dead map[string]bool }

func (t serveWiringTable) Alive(id string) bool { return !t.dead[id] }

func TestWake_ServeWiring_KeepsLiveRunAndInterruptsDeadRun(t *testing.T) {
	st, err := store.Open(t.TempDir() + "/smind.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	wm := workspace.New(st)
	runner := taskrunner.New(wm)
	api, err := wsapi.New(wm, accounts.New(st), runner, st, "tok")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(api.Close)

	now := time.Now()
	table := serveWiringTable{dead: map[string]bool{"dead-run": true}}
	det := wireWakeReconcile(api, runner, func() time.Time { return now }, table)

	runs.RegisterRunningForTest(api.Runs, "live-run", 1, 1, now)
	runs.RegisterRunningForTest(api.Runs, "dead-run", 1, 1, now)

	// baseline tick
	det.Tick()
	// jump
	now = now.Add(5 * time.Minute)
	if !det.Tick() {
		t.Fatal("expected reconcile trigger")
	}

	_, liveStatus, err := api.Runs.History("live-run")
	if err != nil {
		t.Fatal(err)
	}
	if liveStatus.Status != runs.StatusRunning {
		t.Fatalf("live status = %q, want running", liveStatus.Status)
	}
	_, deadStatus, err := api.Runs.History("dead-run")
	if err != nil {
		t.Fatal(err)
	}
	if deadStatus.Status != runs.StatusInterrupted {
		t.Fatalf("dead status = %q, want interrupted", deadStatus.Status)
	}
	if deadStatus.Disposition != runs.DispositionNeedsContinue {
		t.Fatalf("dead disposition = %q, want needs-continue", deadStatus.Disposition)
	}
}
