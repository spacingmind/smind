package srcupdate

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeHost is an installed binary and a daemon, in memory.
type fakeHost struct {
	installed string // version of the installed binary
	kept      string // what Swap kept for Restore
	running   string // version the daemon runs, "" when stopped
	managed   bool
	newBinVer string // what the freshly started new daemon reports
	calls     []string
	buildErr  error
	drainErr  error
	appOpen   bool
	built     string
}

func (h *fakeHost) steps(t *testing.T) Steps {
	return Steps{
		Build: func(_ context.Context, ref string) (Built, error) {
			h.calls = append(h.calls, "build "+ref)
			if h.buildErr != nil {
				return Built{Cleanup: func() { h.calls = append(h.calls, "cleanup") }}, h.buildErr
			}
			return Built{Path: "/bin/.smind-new", Commit: "abc123", Cleanup: func() { h.calls = append(h.calls, "cleanup") }}, nil
		},
		RunVersion: func(_ context.Context, exe string) (string, error) {
			if exe == "/bin/.smind-new" {
				return h.built, nil
			}
			return h.installed, nil
		},
		Status: func(context.Context) (Status, error) {
			return Status{Running: h.running != "", Version: h.running, Managed: h.managed}, nil
		},
		BackupBinary: func(exe, dst string) error { h.calls = append(h.calls, "backup-bin"); return nil },
		BackupDB: func(_ context.Context, dst string) (bool, error) {
			h.calls = append(h.calls, "backup-db")
			return true, nil
		},
		Drain: func(context.Context, time.Duration) error {
			h.calls = append(h.calls, "drain")
			if h.drainErr != nil {
				return h.drainErr
			}
			h.running = ""
			return nil
		},
		Swap: func(exe, staged string) error {
			h.calls = append(h.calls, "swap")
			h.kept, h.installed = h.installed, h.built
			return nil
		},
		Restore: func(string) error {
			h.calls = append(h.calls, "restore")
			h.installed = h.kept
			return nil
		},
		Discard: func(string) { h.calls = append(h.calls, "discard") },
		Start: func(_ context.Context, exe string, managed bool) error {
			h.calls = append(h.calls, "start")
			if managed != h.managed {
				t.Errorf("start managed = %v, want %v", managed, h.managed)
			}
			h.running = h.installed
			if h.installed == h.built && h.newBinVer != "" {
				h.running = h.newBinVer
			}
			return nil
		},
		Stop: func(context.Context) error { h.calls = append(h.calls, "stop"); h.running = ""; return nil },
		App: &AppSteps{
			Running: func() bool { return h.appOpen },
			Install: func(context.Context) error { h.calls = append(h.calls, "app"); return nil },
		},
	}
}

func opts(t *testing.T) Options {
	return Options{Ref: "origin/develop", Exe: "/bin/smind", BackupRoot: t.TempDir(), HealthTimeout: 200 * time.Millisecond, HealthPoll: 5 * time.Millisecond,
		Now: func() time.Time { return time.Now() }}
}

func TestUpdateFromSource_Success(t *testing.T) {
	h := &fakeHost{installed: "1.0.0-dev+aaa", running: "1.0.0-dev+aaa", built: "1.0.0-dev+abc"}
	o := opts(t)
	res, err := Run(context.Background(), o, h.steps(t))
	if err != nil {
		t.Fatal(err)
	}
	if !res.Updated || !res.DaemonRestarted || res.RolledBack || h.running != "1.0.0-dev+abc" {
		t.Fatalf("res = %+v running %q", res, h.running)
	}
	if res.From != "1.0.0-dev+aaa" || res.To != "1.0.0-dev+abc" || res.Commit != "abc123" {
		t.Fatalf("versions = %+v", res)
	}
	if !strings.HasPrefix(res.BinaryBackup, o.BackupRoot) || filepath.Base(res.BinaryBackup) != "smind" || filepath.Base(res.DBBackup) != "smind.db" {
		t.Fatalf("backups = %q %q", res.BinaryBackup, res.DBBackup)
	}
	want := "build origin/develop,backup-bin,backup-db,drain,swap,start,discard,cleanup"
	if got := strings.Join(h.calls, ","); got != want {
		t.Fatalf("calls = %s\nwant    %s", got, want)
	}
}

func TestUpdateFromSource_BuildFails_NoChange(t *testing.T) {
	h := &fakeHost{installed: "1.0.0", running: "1.0.0", built: "x", buildErr: errors.New("compile error")}
	res, err := Run(context.Background(), opts(t), h.steps(t))
	if !errors.Is(err, ErrBuild) {
		t.Fatalf("err = %v, want ErrBuild", err)
	}
	if res.Updated || h.installed != "1.0.0" || h.running != "1.0.0" {
		t.Fatalf("something changed: res=%+v installed=%q running=%q", res, h.installed, h.running)
	}
	if got := strings.Join(h.calls, ","); got != "build origin/develop,cleanup" {
		t.Fatalf("calls = %s", got)
	}
}

func TestUpdateFromSource_DrainFails_BinaryUnchanged(t *testing.T) {
	h := &fakeHost{installed: "1.0.0", running: "1.0.0", built: "1.1.0", drainErr: errors.New("runs still going")}
	_, err := Run(context.Background(), opts(t), h.steps(t))
	if err == nil || !strings.Contains(err.Error(), "not changed") {
		t.Fatalf("err = %v", err)
	}
	if h.installed != "1.0.0" {
		t.Fatalf("installed = %q", h.installed)
	}
	for _, c := range h.calls {
		if c == "swap" {
			t.Fatal("swapped after a failed drain")
		}
	}
}

func TestUpdateFromSource_HealthFails_RollsBack(t *testing.T) {
	// The new daemon comes up reporting the wrong version (as if it crashed
	// and an old one answered): the health check fails.
	h := &fakeHost{installed: "1.0.0", running: "1.0.0", built: "1.1.0", newBinVer: "broken"}
	res, err := Run(context.Background(), opts(t), h.steps(t))
	if err == nil || !strings.Contains(err.Error(), "rolled back to smind 1.0.0 and restarted it") {
		t.Fatalf("err = %v", err)
	}
	if res.Updated || !res.RolledBack || h.installed != "1.0.0" || h.running != "1.0.0" {
		t.Fatalf("res=%+v installed=%q running=%q", res, h.installed, h.running)
	}
	want := "build origin/develop,backup-bin,backup-db,drain,swap,start,stop,restore,start,cleanup"
	if got := strings.Join(h.calls, ","); got != want {
		t.Fatalf("calls = %s\nwant    %s", got, want)
	}
}

func TestUpdateFromSource_SmokeFails_RollsBack(t *testing.T) {
	h := &fakeHost{installed: "1.0.0", running: "1.0.0", built: "1.1.0"}
	s := h.steps(t)
	s.Smoke = func(context.Context, string) error { return errors.New("status failed") }
	res, err := Run(context.Background(), opts(t), s)
	if err == nil || !res.RolledBack || h.installed != "1.0.0" {
		t.Fatalf("err=%v res=%+v installed=%q", err, res, h.installed)
	}
}

func TestUpdateFromSource_DaemonNotRunning_StartsNew(t *testing.T) {
	h := &fakeHost{installed: "1.0.0", built: "1.1.0", managed: false}
	res, err := Run(context.Background(), opts(t), h.steps(t))
	if err != nil || !res.DaemonRestarted || h.running != "1.1.0" {
		t.Fatalf("err=%v res=%+v running=%q", err, res, h.running)
	}
	for _, c := range h.calls {
		if c == "drain" {
			t.Fatal("drained a daemon that was not running")
		}
	}
}

func TestUpdateFromSource_ManagedUsesServiceManager(t *testing.T) {
	h := &fakeHost{installed: "1.0.0", running: "1.0.0", built: "1.1.0", managed: true}
	if _, err := Run(context.Background(), opts(t), h.steps(t)); err != nil {
		t.Fatal(err)
	}
}

func TestUpdateFromSource_AppSkippedWhileRunning(t *testing.T) {
	h := &fakeHost{installed: "1.0.0", running: "1.0.0", built: "1.1.0", appOpen: true}
	o := opts(t)
	o.App = true
	res, err := Run(context.Background(), o, h.steps(t))
	if err != nil || res.AppInstalled || !strings.Contains(res.AppSkipped, "running") {
		t.Fatalf("err=%v res=%+v", err, res)
	}
	h = &fakeHost{installed: "1.0.0", running: "1.0.0", built: "1.1.0"}
	res, err = Run(context.Background(), o, h.steps(t))
	if err != nil || !res.AppInstalled {
		t.Fatalf("closed app: err=%v res=%+v", err, res)
	}
}
