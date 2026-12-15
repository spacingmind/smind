package main

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/spacingmind/smind/internal/automation"
	"github.com/spacingmind/smind/internal/crash"
	"github.com/spacingmind/smind/internal/runs"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner"
	"github.com/spacingmind/smind/internal/workflow"
	"github.com/spacingmind/smind/internal/workspace"
	"github.com/spacingmind/smind/internal/wsapi"
)

// workflowTickPeriod is how often the workflow engine looks at running runs.
const workflowTickPeriod = 10 * time.Second

// workflowHost runs workflow steps through the same workspace and runs paths
// as task.create / chat.create / run.start. It adds no authority: a step runs
// with its profile's permission mode, never auto-accept unless automations
// allow unattended modes, and the seat policy, depth guard and tree budget
// apply as for any task.
type workflowHost struct {
	wm     *workspace.Manager
	reg    *runs.Registry
	runner *taskrunner.Runner
	db     *store.Store
	limits func() automation.Limits
}

func (h workflowHost) CreateTask(_ context.Context, workspaceID int64, title, worktree string) (int64, error) {
	t, err := h.wm.CreateTask(workspaceID, nil, title, workspace.WithWorktreeMode(worktree))
	if err != nil {
		return 0, err
	}
	return t.ID, nil
}

func (h workflowHost) NewChat(taskID int64, title string) (int64, error) {
	c, err := h.wm.CreateChat(taskID, title)
	if err != nil {
		return 0, err
	}
	return c.ID, nil
}

func (h workflowHost) profile(name string) (store.AgentProfile, error) {
	profs, err := h.db.ListAgentProfiles()
	if err != nil {
		return store.AgentProfile{}, err
	}
	for _, p := range profs {
		if p.Name == name {
			return p, nil
		}
	}
	return store.AgentProfile{}, fmt.Errorf("no agent profile named %q", name)
}

func (h workflowHost) StartRun(ctx context.Context, taskID, chatID int64, profile, prompt string) (string, error) {
	prof, err := h.profile(profile)
	if err != nil {
		return "", err
	}
	lim := automation.Limits{}
	if h.limits != nil {
		lim = h.limits()
	}
	// A step runs with nobody watching it start: the unattended-mode rule of
	// automations applies.
	if err := automation.RefuseUnattended(prof.Name, prof.AutoAccept, prof.PermissionMode, lim); err != nil {
		return "", err
	}
	return h.reg.Start(context.WithoutCancel(ctx), h.wm, h.runner, taskID, chatID, taskrunner.Provider(prof.Provider), prompt,
		taskrunner.PermissionSettings{Mode: prof.PermissionMode, AutoAccept: false}, taskrunner.ThinkingLevel(prof.ThinkingLevel),
		runs.WithModel(prof.Model), runs.WithOrigin(store.ChatQueueSourceOrchestrator), runs.WithProfile(prof.ID))
}

func (h workflowHost) FinalText(runID string) string {
	text, err := h.reg.FinalAgentText(runID)
	if err != nil {
		return ""
	}
	return text
}

func (h workflowHost) StopTask(taskID int64, reason string) error {
	f, ok := h.reg.TaskRunFacts()[taskID]
	if !ok {
		return nil
	}
	log.Printf("workflow: stopping task %d (%s)", taskID, reason)
	for _, id := range f.RunningRunIDs {
		if err := h.reg.Stop(id); err != nil {
			return err
		}
	}
	return nil
}

// wireWorkflows builds the workflow engine, binds it to the API and starts its
// ticker; a running run continues after a restart from its stored state. It
// returns the engine (automations start workflows through it) and a stop func.
func wireWorkflows(ctx context.Context, db *store.Store, api *wsapi.API, wm *workspace.Manager, runner *taskrunner.Runner) (*workflow.Engine, func()) {
	eng := workflow.New(db, workflowHost{wm: wm, reg: api.Runs, runner: runner, db: db, limits: func() automation.Limits { return automationConfig().Limits }})
	api.SetWorkflows(eng)
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	crash.GoFatal("smind.workflowRun", func() {
		defer close(done)
		eng.Run(ctx, workflowTickPeriod)
	})
	return eng, func() {
		cancel()
		<-done
	}
}
