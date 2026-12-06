package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/automation"
	"github.com/spacingmind/smind/internal/runs"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner"
)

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
	if err := os.WriteFile(filepath.Join(*task.WorktreePath, "scenario"), []byte("hang"), 0o644); err != nil {
		t.Fatal(err)
	}

	seedRun, err := e.reg.Start(context.Background(), e.starter.wm, e.starter.runner, task.ID, chat.ID, taskrunner.Provider(prof.Provider), "seed",
		taskrunner.PermissionSettings{Mode: prof.PermissionMode, AutoAccept: prof.AutoAccept}, taskrunner.ThinkingLevel(prof.ThinkingLevel),
		runs.WithProfile(prof.ID), runs.WithModel(prof.Model))
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		if len(e.reg.ListTaskHistory(task.ID)) >= 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("seed did not start")
		}
		time.Sleep(20 * time.Millisecond)
	}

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

	// release the seed run so the queued automation can deliver
	if err := os.WriteFile(filepath.Join(*task.WorktreePath, "scenario"), []byte(""), 0o644); err != nil {
		t.Fatal(err)
	}
	deadline = time.Now().Add(20 * time.Second)
	for {
		done := false
		for _, h := range e.reg.ListTaskHistory(task.ID) {
			if h.ID == seedRun && h.Status != runs.StatusRunning {
				done = true
			}
		}
		if done {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("seed did not finish")
		}
		time.Sleep(20 * time.Millisecond)
	}

	// wait for the delivered run
	deadline = time.Now().Add(20 * time.Second)
	var delivered string
	for {
		hist := e.reg.ListTaskHistory(task.ID)
		if len(hist) >= 2 {
			delivered = hist[0].ID
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("no delivered run (hist=%d)", len(hist))
		}
		time.Sleep(20 * time.Millisecond)
	}
	deadline = time.Now().Add(20 * time.Second)
	for {
		done := false
		for _, h := range e.reg.ListTaskHistory(task.ID) {
			if h.ID == delivered && h.Status != runs.StatusRunning {
				done = true
			}
		}
		if done {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("delivered run did not finish")
		}
		time.Sleep(20 * time.Millisecond)
	}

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
	if err := os.WriteFile(filepath.Join(*task.WorktreePath, "scenario"), []byte("hang"), 0o644); err != nil {
		t.Fatal(err)
	}

	seedRun, err := e.reg.Start(context.Background(), e.starter.wm, e.starter.runner, task.ID, chat.ID, taskrunner.Provider(prof.Provider), "seed",
		taskrunner.PermissionSettings{Mode: prof.PermissionMode}, "", runs.WithProfile(prof.ID), runs.WithModel(prof.Model))
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		if len(e.reg.ListTaskHistory(task.ID)) >= 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("seed did not start")
		}
		time.Sleep(20 * time.Millisecond)
	}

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

	// archive the chat before delivery
	if _, err := e.st.ArchiveChat(chat.ID); err != nil {
		t.Fatal(err)
	}

	// release the seed run
	if err := os.WriteFile(filepath.Join(*task.WorktreePath, "scenario"), []byte(""), 0o644); err != nil {
		t.Fatal(err)
	}
	deadline = time.Now().Add(20 * time.Second)
	for {
		finished := false
		for _, h := range e.reg.ListTaskHistory(task.ID) {
			if h.ID == seedRun && h.Status != runs.StatusRunning {
				finished = true
			}
		}
		if finished {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("seed did not finish")
		}
		time.Sleep(20 * time.Millisecond)
	}

	deadline = time.Now().Add(20 * time.Second)
	for {
		eng.Tick(context.Background())
		st, _ := e.starter.Status(task.ID, "")
		_ = st
		rows, _ := e.st.ListAutomationAudit(a.ID, 500, 0)
		finished := false
		for i := range rows {
			if rows[i].Decision == store.AuditFire && rows[i].FinishedAt != nil {
				finished = true
			}
		}
		if finished {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("firing never finished")
		}
		time.Sleep(200 * time.Millisecond)
	}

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
