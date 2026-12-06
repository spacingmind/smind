package main

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/spacingmind/smind/internal/automation"
	"github.com/spacingmind/smind/internal/config"
	"github.com/spacingmind/smind/internal/crash"
	"github.com/spacingmind/smind/internal/runs"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner"
	"github.com/spacingmind/smind/internal/workspace"
	"github.com/spacingmind/smind/internal/wsapi"
)

// automationTickPeriod is how often the engine ticks (ADR-0044 section 3).
const automationTickPeriod = 30 * time.Second

// automationStarter launches the task of a firing through the same workspace
// and runs path as the task.create / run.start RPCs. It adds no authority:
// the permission mode is the template's (never autoAccept), the run origin is
// "automation", and the seat policy, depth guard and tree budget apply as for
// any task.
type automationStarter struct {
	wm     *workspace.Manager
	reg    *runs.Registry
	runner *taskrunner.Runner
	db     *store.Store
	limits func() automation.Limits
}

func (s automationStarter) Start(ctx context.Context, req automation.StartRequest) (automation.StartResult, error) {
	// Target mode: queue into existing chat.
	if req.Def.Target != nil {
		t, err := s.wm.GetTask(req.Def.Target.TaskID)
		if err != nil {
			return automation.StartResult{}, fmt.Errorf("target task: %w", err)
		}
		if t.ArchivedAt != nil {
			return automation.StartResult{}, fmt.Errorf("target task is archived")
		}
		if t.WorkspaceID != req.Automation.WorkspaceID {
			return automation.StartResult{}, fmt.Errorf("target task is not in the automation's workspace")
		}
		c, err := s.wm.GetChat(req.Def.Target.ChatID)
		if err != nil {
			return automation.StartResult{}, fmt.Errorf("target chat: %w", err)
		}
		if c.ArchivedAt != nil {
			return automation.StartResult{}, fmt.Errorf("target chat is archived")
		}
		if c.TaskID != req.Def.Target.TaskID {
			return automation.StartResult{}, fmt.Errorf("target chat does not belong to target task")
		}
		// Queue into the target chat. StartWhenBusy will inherit sticky profile.
		out, err := s.reg.StartWhenBusy(context.WithoutCancel(ctx), s.wm, s.runner, req.Def.Target.TaskID, req.Def.Target.ChatID,
			"", req.Prompt, taskrunner.PermissionSettings{}, "", runs.WhenBusyQueue, store.ChatQueueSourceAutomation, 0, 0,
			runs.WithOrigin(automation.OriginAutomation), runs.WithAutomationAuditID(req.AuditID))
		if err != nil {
			return automation.StartResult{TaskID: req.Def.Target.TaskID}, fmt.Errorf("queue into target chat: %w", err)
		}
		_ = out
		return automation.StartResult{TaskID: req.Def.Target.TaskID, RunID: ""}, nil
	}
	// Existing behavior: create task + start run.
	prof, err := s.db.GetAgentProfile(req.Def.Template.ProfileID)
	if err != nil {
		return automation.StartResult{}, fmt.Errorf("profile %d: %w", req.Def.Template.ProfileID, err)
	}
	mode := req.Def.Template.Mode
	if mode == "" {
		mode = prof.PermissionMode
	}
	lim := automation.Limits{}
	if s.limits != nil {
		lim = s.limits()
	}
	if err := automation.RefuseUnattended(prof.Name, prof.AutoAccept || req.Def.Template.AutoAccept, mode, lim); err != nil {
		return automation.StartResult{}, err
	}
	opts := []workspace.CreateTaskOption{}
	if req.Def.Template.BaseRef != "" {
		opts = append(opts, workspace.WithBaseRef(req.Def.Template.BaseRef))
	}
	worktreeMode := req.Def.Template.Worktree
	if worktreeMode == "" {
		worktreeMode = prof.DefaultWorktree
	}
	opts = append(opts, workspace.WithWorktreeMode(worktreeMode))
	task, err := s.wm.CreateTask(req.Automation.WorkspaceID, nil, req.Title, opts...)
	if err != nil {
		return automation.StartResult{}, fmt.Errorf("create task: %w", err)
	}
	budget := req.Def.Template.BudgetUSD
	if err := s.db.SetTaskBudget(task.ID, &budget); err != nil {
		return automation.StartResult{}, fmt.Errorf("task %d created but its budget was not saved: %w", task.ID, err)
	}
	chat, err := s.wm.DefaultChat(task.ID)
	if err != nil {
		return automation.StartResult{}, err
	}
	// The run outlives this call: fire now arrives on an RPC whose context ends
	// when the handler returns, and that must not cancel the agent it started
	// (the run.start handler starts runs on a background context for the same
	// reason).
	runID, err := s.reg.Start(context.WithoutCancel(ctx), s.wm, s.runner, task.ID, chat.ID, taskrunner.Provider(prof.Provider), req.Prompt,
		taskrunner.PermissionSettings{Mode: mode, AutoAccept: false}, taskrunner.ThinkingLevel(prof.ThinkingLevel),
		runs.WithModel(req.Def.Template.Model), runs.WithOrigin(automation.OriginAutomation), runs.WithProfile(prof.ID))
	if err != nil {
		return automation.StartResult{TaskID: task.ID}, fmt.Errorf("start run: %w", err)
	}
	return automation.StartResult{TaskID: task.ID, RunID: runID}, nil
}

func (s automationStarter) Status(taskID int64, runID string) (automation.RunStatus, error) {
	if runID != "" {
		// Check if the specific run is still running
		if f, ok := s.reg.TaskRunFacts()[taskID]; ok {
			for _, rid := range f.RunningRunIDs {
				if rid == runID {
					st := "running"
					if f.PendingPermissions > 0 {
						st = "waiting_permission"
					}
					return automation.RunStatus{State: st}, nil
				}
			}
		}
		// Look up the specific run in history
		hist := s.reg.ListTaskHistory(taskID)
		for _, h := range hist {
			if h.ID == runID {
				out := automation.RunStatus{State: string(h.Status)}
				if h.Status == runs.StatusRunning {
					return out, nil
				}
				if text, err := s.reg.FinalAgentText(h.ID); err == nil {
					out.FinalText = text
				}
				if known, unknown, err := s.db.TreeKnownCost(taskID); err == nil && (known > 0 || unknown == 0) {
					out.CostUSD = &known
				}
				return out, nil
			}
		}
		// Run not found in history yet; might still be starting
		return automation.RunStatus{State: "running"}, nil
	}
	// No run ID yet (e.g., queued but not delivered). Keep the firing open.
	return automation.RunStatus{State: "running"}, nil
}

func (s automationStarter) Stop(taskID int64, reason string) error {
	f, ok := s.reg.TaskRunFacts()[taskID]
	if !ok {
		return nil
	}
	log.Printf("automation: stopping task %d (%s)", taskID, reason)
	for _, id := range f.RunningRunIDs {
		if err := s.reg.Stop(id); err != nil {
			return err
		}
	}
	return nil
}

// automationConfig reads config.yaml on every tick: a human edit applies
// without a restart and an unreadable or invalid file is OFF (fail closed).
func automationConfig() automation.Config {
	cfg, err := config.Load()
	if err != nil {
		return automation.Config{Limits: automation.Limits{MaxBudgetUSD: config.DefaultMaxAutomationBudgetUSD}}
	}
	a := cfg.Automations
	return automation.Config{Enabled: a.Enabled, Paused: a.Paused,
		Limits: automation.Limits{MaxBudgetUSD: a.MaxBudgetUSD, AllowUnattendedModes: a.AllowUnattendedModes}}
}

type automationArchiver struct {
	wm  *workspace.Manager
	reg *runs.Registry
}

func (a automationArchiver) ArchiveTask(taskID int64) error {
	release, err := a.reg.TryBeginArchive(taskID)
	if err != nil {
		return err
	}
	defer release()
	_, err = a.wm.ArchiveTask(taskID)
	return err
}

func (a automationArchiver) HasUnmergedWork(taskID int64) (bool, error) {
	return a.wm.TaskHasUnmergedWork(taskID)
}

func automationTreeLive(db *store.Store, reg *runs.Registry, taskID int64) (bool, error) {
	busy, err := db.SubtreeBusy(taskID)
	if err != nil || busy {
		return true, err
	}
	facts := reg.TaskRunFacts()
	stack := []int64{taskID}
	seen := map[int64]bool{}
	for len(stack) > 0 {
		id := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if id == 0 || seen[id] {
			continue
		}
		seen[id] = true
		if f, ok := facts[id]; ok {
			if len(f.RunningRunIDs) > 0 || f.PendingPermissions > 0 || f.PendingQuestions > 0 {
				return true, nil
			}
		}
		children, err := db.ListTasksByParent(id)
		if err != nil {
			return true, err
		}
		for _, c := range children {
			if c.ArchivedAt == nil {
				stack = append(stack, c.ID)
			}
		}
	}
	return false, nil
}

// wireAutomations builds the engine, binds it to the API (automation.fire) and
// starts its ticker. The ticker idles while automations.enabled is false:
// nothing polls and nothing fires. The returned func stops it.
func wireAutomations(ctx context.Context, db *store.Store, api *wsapi.API, wm *workspace.Manager, runner *taskrunner.Runner, sources ...automation.Source) (stop func()) {
	eng := automation.New(automation.Deps{
		Store:    db,
		Starter:  automationStarter{wm: wm, reg: api.Runs, runner: runner, db: db, limits: func() automation.Limits { return automationConfig().Limits }},
		Memory:   automation.Memory{Home: config.Dir()},
		Sources:  sources,
		Config:   automationConfig,
		Sink:     api.AutomationSink(),
		Archiver: automationArchiver{wm: wm, reg: api.Runs},
		TreeLive: func(taskID int64) (bool, error) { return automationTreeLive(db, api.Runs, taskID) },
	})
	api.SetAutomations(eng)
	api.Runs.SetOnTreeEvaluated(func(taskID int64) { eng.CheckArchiveWhenDone(taskID) })
	api.Runs.SetOnAutomationDelivered(func(auditID, taskID int64, runID string) { _ = db.SetAutomationAuditTask(auditID, taskID, runID) })
	eng.SweepArchiveWhenDone()
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	crash.GoFatal("smind.automationRun", func() {
		defer close(done)
		eng.Run(ctx, automationTickPeriod)
	})
	return func() {
		cancel()
		<-done
	}
}
