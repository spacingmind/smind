package main

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/automation"
	"github.com/spacingmind/smind/internal/runs"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner"
)

func waitCond(t *testing.T, msg string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Minute)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal(msg)
		}
		runtime.Gosched()
	}
}

func TestAutomation_TargetExistingChat_KeepsStickyProfile_OnDelivery(t *testing.T) {
	e := newStarterEnv(t)
	prof := e.profile(t, store.AgentProfile{PermissionMode: "accept_edits", Model: "fake-model-a"})

	task, err := e.starter.wm.CreateTask(e.ws.ID, nil, "host")
	if err != nil {
		t.Fatal(err)
	}
	chat, err := e.starter.wm.CreateChat(task.ID, "main")
	if err != nil {
		t.Fatal(err)
	}
	if task.WorktreePath == nil {
		t.Fatal("no worktree path")
	}
	if err := os.WriteFile(filepath.Join(*task.WorktreePath, "scenario"), []byte("hold"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Seed run: use a one-off permission mode different from the profile to
	// prove the automation inherits the profile's mode, not the last run's.
	seedRun, err := e.reg.Start(context.Background(), e.starter.wm, e.starter.runner, task.ID, chat.ID, taskrunner.Provider(prof.Provider), "seed",
		taskrunner.PermissionSettings{Mode: "default", AutoAccept: false}, taskrunner.ThinkingLevel(prof.ThinkingLevel),
		runs.WithProfile(prof.ID), runs.WithModel(prof.Model))
	if err != nil {
		t.Fatal(err)
	}
	waitCond(t, "seed did not start", func() bool {
		return len(e.reg.ListTaskHistory(task.ID)) >= 1
	})

	def := automation.Def{Name: "sticky", WorkspaceID: e.ws.ID,
		Signal:   automation.SignalSpec{Kind: automation.KindCron, Cron: "0 * * * *"},
		Target:   &automation.Target{TaskID: task.ID, ChatID: chat.ID},
		Template: automation.Template{ProfileID: prof.ID, Model: "fake-model-a", TitleTemplate: "t", PromptTemplate: "p"}}
	a, err := automation.Create(e.st, def, *e.lim)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.st.SetAutomationEnabled(a.ID, true); err != nil {
		t.Fatal(err)
	}

	eng := automation.New(automation.Deps{Store: e.st, Starter: e.starter, Memory: automation.Memory{Home: t.TempDir()},
		Config: func() automation.Config { return automation.Config{Enabled: true, Limits: *e.lim} }})
	if _, err := eng.Fire(context.Background(), a.ID); err != nil {
		t.Fatal(err)
	}

	// Release the seed run so the queued automation can deliver.
	if err := os.WriteFile(filepath.Join(*task.WorktreePath, "release"), []byte("go"), 0o644); err != nil {
		t.Fatal(err)
	}
	waitCond(t, "seed did not finish", func() bool {
		for _, h := range e.reg.ListTaskHistory(task.ID) {
			if h.ID == seedRun && h.Status != runs.StatusRunning {
				return true
			}
		}
		return false
	})

	waitCond(t, "no delivered run", func() bool {
		return len(e.reg.ListTaskHistory(task.ID)) >= 2
	})
	var delivered string
	for _, h := range e.reg.ListTaskHistory(task.ID) {
		if h.ID != seedRun {
			delivered = h.ID
			break
		}
	}
	waitCond(t, "delivered run did not finish", func() bool {
		for _, h := range e.reg.ListTaskHistory(task.ID) {
			if h.ID == delivered && h.Status != runs.StatusRunning {
				return true
			}
		}
		return false
	})

	var run runs.RunSummary
	for _, h := range e.reg.ListTaskHistory(task.ID) {
		if h.ID == delivered {
			run = h
		}
	}
	if run.ProfileID != prof.ID {
		t.Fatalf("profile = %d, want %d", run.ProfileID, prof.ID)
	}
	if run.PermissionMode != prof.PermissionMode {
		t.Fatalf("permission mode = %q, want %q", run.PermissionMode, prof.PermissionMode)
	}
	if run.Model != prof.Model {
		t.Fatalf("model = %q, want %q", run.Model, prof.Model)
	}
}

func TestAutomation_TargetDeleted_FiringNotLeftRunning(t *testing.T) {
	e := newStarterEnv(t)
	prof := e.profile(t, store.AgentProfile{PermissionMode: "default", Model: "fake-model-a"})

	task, err := e.starter.wm.CreateTask(e.ws.ID, nil, "host")
	if err != nil {
		t.Fatal(err)
	}
	chat, err := e.starter.wm.CreateChat(task.ID, "main")
	if err != nil {
		t.Fatal(err)
	}
	if task.WorktreePath == nil {
		t.Fatal("no worktree path")
	}
	if err := os.WriteFile(filepath.Join(*task.WorktreePath, "scenario"), []byte("hold"), 0o644); err != nil {
		t.Fatal(err)
	}

	seedRun, err := e.reg.Start(context.Background(), e.starter.wm, e.starter.runner, task.ID, chat.ID, taskrunner.Provider(prof.Provider), "seed",
		taskrunner.PermissionSettings{Mode: prof.PermissionMode}, "", runs.WithProfile(prof.ID), runs.WithModel(prof.Model))
	if err != nil {
		t.Fatal(err)
	}
	waitCond(t, "seed did not start", func() bool {
		return len(e.reg.ListTaskHistory(task.ID)) >= 1
	})

	rails := automation.Rails{PauseAfterFailures: 1}
	def := automation.Def{Name: "del", WorkspaceID: e.ws.ID,
		Signal:   automation.SignalSpec{Kind: automation.KindCron, Cron: "0 * * * *"},
		Target:   &automation.Target{TaskID: task.ID, ChatID: chat.ID},
		Template: automation.Template{ProfileID: prof.ID, Model: "fake-model-a", TitleTemplate: "t", PromptTemplate: "p"},
		Rails:    rails}
	a, err := automation.Create(e.st, def, *e.lim)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.st.SetAutomationEnabled(a.ID, true); err != nil {
		t.Fatal(err)
	}

	eng := automation.New(automation.Deps{Store: e.st, Starter: e.starter, Memory: automation.Memory{Home: t.TempDir()},
		Config: func() automation.Config { return automation.Config{Enabled: true, Limits: *e.lim} }})
	row, err := eng.Fire(context.Background(), a.ID)
	if err != nil {
		t.Fatal(err)
	}
	if row.TaskID == nil {
		t.Fatal("no task id")
	}

	// Archive the chat before delivery so the queued item can never be delivered.
	if _, err := e.st.ArchiveChat(chat.ID); err != nil {
		t.Fatal(err)
	}

	// Release the seed run.
	if err := os.WriteFile(filepath.Join(*task.WorktreePath, "release"), []byte("go"), 0o644); err != nil {
		t.Fatal(err)
	}
	waitCond(t, "seed did not finish", func() bool {
		for _, h := range e.reg.ListTaskHistory(task.ID) {
			if h.ID == seedRun && h.Status != runs.StatusRunning {
				return true
			}
		}
		return false
	})

	waitCond(t, "firing never finished", func() bool {
		eng.Tick(context.Background())
		rows, _ := e.st.ListAutomationAudit(a.ID, 500, 0)
		for i := range rows {
			if rows[i].Decision == store.AuditFire && rows[i].FinishedAt != nil {
				return true
			}
		}
		return false
	})

	rows, _ := e.st.ListAutomationAudit(a.ID, 500, 0)
	var fireOutcome string
	for i := range rows {
		if rows[i].Decision == store.AuditFire {
			fireOutcome = rows[i].Outcome
		}
	}
	if fireOutcome == "running" || fireOutcome == "" {
		t.Fatalf("firing left running: outcome=%q", fireOutcome)
	}
}

// TestAutomation_TargetExistingChat_IdleFireReconcilesAndRefires guards against
// idle target-chat fires leaving automation_audit.run_id empty, which would
// keep the first firing permanently "running" and cap all subsequent fires (#1225).
func TestAutomation_TargetExistingChat_IdleFireReconcilesAndRefires(t *testing.T) {
	e := newStarterEnv(t)
	prof := e.profile(t, store.AgentProfile{PermissionMode: "default", Model: "fake-model-a"})

	task, err := e.starter.wm.CreateTask(e.ws.ID, nil, "host")
	if err != nil {
		t.Fatal(err)
	}
	chat, err := e.starter.wm.CreateChat(task.ID, "main")
	if err != nil {
		t.Fatal(err)
	}

	// Seed run finishes immediately so the standing chat is idle before the first fire.
	seedRun, err := e.reg.Start(context.Background(), e.starter.wm, e.starter.runner, task.ID, chat.ID, taskrunner.Provider(prof.Provider), "seed",
		taskrunner.PermissionSettings{Mode: prof.PermissionMode}, "", runs.WithProfile(prof.ID), runs.WithModel(prof.Model))
	if err != nil {
		t.Fatal(err)
	}
	waitCond(t, "seed did not finish", func() bool {
		for _, h := range e.reg.ListTaskHistory(task.ID) {
			if h.ID == seedRun && h.Status != runs.StatusRunning {
				return true
			}
		}
		return false
	})

	def := automation.Def{Name: "idle-refire", WorkspaceID: e.ws.ID,
		Signal:   automation.SignalSpec{Kind: automation.KindCron, Cron: "0 * * * *"},
		Target:   &automation.Target{TaskID: task.ID, ChatID: chat.ID},
		Template: automation.Template{ProfileID: prof.ID, Model: "fake-model-a", TitleTemplate: "t", PromptTemplate: "p"},
		Rails:    automation.Rails{MaxRunsPerHour: 12}}
	a, err := automation.Create(e.st, def, *e.lim)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.st.SetAutomationEnabled(a.ID, true); err != nil {
		t.Fatal(err)
	}

	eng := automation.New(automation.Deps{Store: e.st, Starter: e.starter, Memory: automation.Memory{Home: t.TempDir()},
		Config: func() automation.Config { return automation.Config{Enabled: true, Limits: *e.lim} }})

	first, err := eng.Fire(context.Background(), a.ID)
	if err != nil {
		t.Fatal(err)
	}
	if first.Decision != store.AuditFire || first.RunID == "" {
		t.Fatalf("first fire = %+v, want decision=fire with non-empty runId", first)
	}
	waitCond(t, "first fire run did not finish", func() bool {
		for _, h := range e.reg.ListTaskHistory(task.ID) {
			if h.ID == first.RunID && h.Status != runs.StatusRunning {
				return true
			}
		}
		return false
	})

	second, err := eng.Fire(context.Background(), a.ID)
	if err != nil {
		t.Fatal(err)
	}
	if second.Decision != store.AuditFire || second.RunID == "" {
		t.Fatalf("second fire = %+v, want decision=fire (first fire must reconcile, not cap)", second)
	}
	waitCond(t, "second fire run did not finish", func() bool {
		for _, h := range e.reg.ListTaskHistory(task.ID) {
			if h.ID == second.RunID && h.Status != runs.StatusRunning {
				return true
			}
		}
		return false
	})
}
