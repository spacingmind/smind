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
	"github.com/spacingmind/smind/internal/workflow"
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
	// workflows starts a template's workflow (#1294); nil = not wired.
	workflows *workflow.Engine
}

func (s automationStarter) Start(ctx context.Context, req automation.StartRequest) (automation.StartResult, error) {
	// Target mode: queue into existing chat.
	if req.Def.Target != nil {
		// Re-check that the target chat exists and belongs to the target task.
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
		// Inherit the seat from the chat's sticky profile (#1231): permission
		// mode and auto-accept come from the profile, never from the last run's
		// one-off values. A chat with no profile (or a missing/cross-provider
		// profile) keeps the last run's settings — the same rule as
		// stickyWakeConfig.
		last, ok, err := s.reg.LatestChatRun(req.Def.Target.ChatID)
		if err != nil || !ok {
			return automation.StartResult{TaskID: req.Def.Target.TaskID}, fmt.Errorf("target chat has no prior run")
		}
		provider := taskrunner.Provider(last.Provider)
		perm := taskrunner.PermissionSettings{Mode: last.PermissionMode, AutoAccept: last.AutoAccept}
		model := last.Model
		profileID := s.reg.InheritedProfile(req.Def.Target.ChatID)
		var thinkingLevel taskrunner.ThinkingLevel
		if profileID > 0 {
			prof, perr := s.db.GetAgentProfile(profileID)
			if perr == nil && prof.Provider == last.Provider {
				perm = taskrunner.PermissionSettings{Mode: prof.PermissionMode, AutoAccept: prof.AutoAccept}
				model = prof.Model
				thinkingLevel = taskrunner.ThinkingLevel(prof.ThinkingLevel)
			}
			// missing/cross-provider profile: keep last-run settings (stickyWakeConfig rule)
		}
		if provider == "" {
			return automation.StartResult{TaskID: req.Def.Target.TaskID}, fmt.Errorf("target chat has no inherited profile or prior run settings")
		}
		startOpts := []runs.StartOption{runs.WithOrigin(automation.OriginAutomation), runs.WithAutomationAuditID(req.AuditID), runs.WithModel(model)}
		if profileID > 0 {
			startOpts = append(startOpts, runs.WithProfile(profileID))
		}
		out, err := s.reg.StartWhenBusy(context.WithoutCancel(ctx), s.wm, s.runner, req.Def.Target.TaskID, req.Def.Target.ChatID,
			provider, req.Prompt, perm, thinkingLevel, runs.WhenBusyQueue, store.ChatQueueSourceAutomation, 0, 0, startOpts...)
		if err != nil {
			return automation.StartResult{TaskID: req.Def.Target.TaskID}, fmt.Errorf("queue into target chat: %w", err)
		}
		_ = out
		return automation.StartResult{TaskID: req.Def.Target.TaskID, RunID: ""}, nil
	}

	// Workflow mode (#1294): the rendered prompt is the run's input; the
	// steps carry their own profiles.
	if req.Def.Template.WorkflowID > 0 {
		return s.startWorkflow(ctx, req)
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

func (s automationStarter) startWorkflow(ctx context.Context, req automation.StartRequest) (automation.StartResult, error) {
	if s.workflows == nil {
		return automation.StartResult{}, fmt.Errorf("workflows are not running in this daemon")
	}
	wf, err := s.db.GetWorkflow(req.Def.Template.WorkflowID)
	if err != nil {
		return automation.StartResult{}, fmt.Errorf("workflow %d: %w", req.Def.Template.WorkflowID, err)
	}
	if wf.WorkspaceID != req.Automation.WorkspaceID {
		return automation.StartResult{}, fmt.Errorf("workflow %d is not in the automation's workspace", wf.ID)
	}
	r, err := s.workflows.Start(context.WithoutCancel(ctx), wf, req.Prompt, workflow.OriginAutomation, req.AuditID)
	if r.TaskID > 0 {
		budget := req.Def.Template.BudgetUSD
		if berr := s.db.SetTaskBudget(r.TaskID, &budget); berr != nil && err == nil {
			err = fmt.Errorf("task %d started but its budget was not saved: %w", r.TaskID, berr)
		}
	}
	if err != nil {
		return automation.StartResult{TaskID: r.TaskID}, fmt.Errorf("start workflow %q: %w", wf.Name, err)
	}
	return automation.StartResult{TaskID: r.TaskID}, nil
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
	// A workflow fire (runID empty) is open while its workflow run is.
	if wr, err := s.db.WorkflowRunByTask(taskID); err == nil {
		switch wr.Status {
		case store.WorkflowRunRunning:
			return automation.RunStatus{State: "running"}, nil
		case store.WorkflowRunDone:
			return automation.RunStatus{State: "done", FinalText: "workflow " + wr.Name + " done"}, nil
		case store.WorkflowRunStopped:
			return automation.RunStatus{State: "stopped"}, nil
		default:
			return automation.RunStatus{State: "error", FinalText: wr.Error}, nil
		}
	}
	// Target-mode queued fire (runID empty): if the target task or chat is
	// gone, the queued item can never be delivered, so the firing is over.
	gone, err := targetTaskOrChatGone(s, taskID)
	if err != nil {
		return automation.RunStatus{}, err
	}
	if gone {
		return automation.RunStatus{State: "error"}, nil
	}
	// No run ID yet (e.g., queued but not delivered). Keep the firing open.
	return automation.RunStatus{State: "running"}, nil
}

func (s automationStarter) Stop(taskID int64, reason string) error {
	// A workflow fire: end the workflow run too, so the next step does not
	// start after the automation stopped it (budget, timeout).
	if s.workflows != nil {
		if wr, err := s.db.WorkflowRunByTask(taskID); err == nil && wr.Status == store.WorkflowRunRunning {
			if _, err := s.workflows.Stop(wr.ID, reason); err != nil {
				return err
			}
			return nil
		}
	}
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
	return automation.Config{Enabled: a.Enabled, Paused: a.Paused, WorktreeGC: a.WorktreeGC, WorktreeGCDryRun: a.WorktreeGCDryRun,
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

// worktreeGCHost is the worktree GC's workspace side (#1425): git facts from
// the cached state, one bounded PR lookup, and an archive that runs the #1405
// guard, never forces, and deletes only a branch with no commits of its own.
type worktreeGCHost struct {
	wm  *workspace.Manager
	reg *runs.Registry
}

func (h worktreeGCHost) Facts(taskID int64) (automation.GCFacts, error) {
	f, err := h.wm.TaskGCFacts(taskID)
	return automation.GCFacts{HasWorktree: f.HasWorktree, Merged: f.Merged, PRState: f.PRState, AheadOfBase: f.AheadOfBase}, err
}

func (h worktreeGCHost) LookupPR(taskID int64) string { return h.wm.GCPRLookup(taskID) }

func (h worktreeGCHost) Archive(taskID int64) (bool, error) {
	release, err := h.reg.TryBeginArchive(taskID)
	if err != nil {
		return false, err
	}
	defer release()
	return h.wm.ArchiveForGC(taskID)
}

func (h worktreeGCHost) Cleanup(taskID int64) error {
	release, err := h.reg.TryBeginArchive(taskID)
	if err != nil {
		return err
	}
	defer release()
	return h.wm.CleanupForGC(taskID)
}

// targetTaskOrChatGone reports whether a target-mode fire's task or chat is
// gone (deleted or archived), so the queued item can never be delivered. It
// reads the target from the automation definition (not an in-memory map) so it
// survives restarts and is not keyed by task.
func targetTaskOrChatGone(s automationStarter, taskID int64) (bool, error) {
	t, err := s.wm.GetTask(taskID)
	if err != nil || t.ArchivedAt != nil {
		return true, nil
	}
	audit, ok, err := s.db.AutomationAuditForTask(taskID)
	if err != nil || !ok {
		return false, err
	}
	if audit.RunID != "" || audit.FinishedAt != nil {
		return false, nil
	}
	row, err := s.db.GetAutomation(audit.AutomationID)
	if err != nil {
		return false, nil
	}
	def, err := automation.DefOf(row)
	if err != nil {
		return false, nil
	}
	if def.Target == nil || def.Target.ChatID <= 0 {
		return false, nil
	}
	c, err := s.wm.GetChat(def.Target.ChatID)
	if err != nil || c.ArchivedAt != nil {
		return true, nil
	}
	return false, nil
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
func wireAutomations(ctx context.Context, db *store.Store, api *wsapi.API, wm *workspace.Manager, runner *taskrunner.Runner, workflows *workflow.Engine, sources ...automation.Source) (stop func()) {
	eng := automation.New(automation.Deps{
		Store:    db,
		Starter:  automationStarter{wm: wm, reg: api.Runs, runner: runner, db: db, limits: func() automation.Limits { return automationConfig().Limits }, workflows: workflows},
		Memory:   automation.Memory{Home: config.Dir()},
		Sources:  sources,
		Config:   automationConfig,
		Sink:     api.AutomationSink(),
		Archiver: automationArchiver{wm: wm, reg: api.Runs},
		GC:       worktreeGCHost{wm: wm, reg: api.Runs},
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
