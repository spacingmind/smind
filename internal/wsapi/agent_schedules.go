package wsapi

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/spacingmind/smind/internal/automation"
	"github.com/spacingmind/smind/internal/runs"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner"
	"github.com/spacingmind/smind/internal/toolsets"
	"github.com/spacingmind/smind/internal/treechannel"
)

// The agentSchedule.* RPCs (#1776) are an agent's narrow door to automations:
// schedules (new tasks in its own workspace) and heartbeats (a prompt into its
// own chat). Who the caller is, where a run goes and with which seat and
// permission mode all come from the connection's run identity. People use
// automation.*.

const (
	maxAgentSchedules = 10 // per task tree
	// agentPauseReason marks the one pause an agent may lift.
	agentPauseReason = "paused by an agent"
)

type agentScheduleView struct {
	ID        int64   `json:"id"`
	Name      string  `json:"name"`
	Kind      string  `json:"kind"` // "schedule" or "heartbeat"
	Cron      string  `json:"cron"`
	Prompt    string  `json:"prompt"`
	State     string  `json:"state"` // "active", "paused" or "disabled"
	Reason    string  `json:"reason,omitempty"`
	NextRunAt *string `json:"nextRunAt,omitempty"`
	ChatID    *int64  `json:"chatId,omitempty"`
}

func viewAgentSchedule(a store.Automation) (agentScheduleView, error) {
	d, err := automation.DefOf(a)
	if err != nil {
		return agentScheduleView{}, err
	}
	v := agentScheduleView{ID: a.ID, Name: a.Name, Kind: "schedule", Cron: d.Signal.Cron, Prompt: d.Template.PromptTemplate,
		State: a.Status, Reason: a.PausedReason, NextRunAt: tsPtr(a.NextRunAt), ChatID: a.TargetChatID}
	if a.TargetChatID != nil {
		v.Kind = "heartbeat"
	}
	if !a.Enabled {
		v.State = "disabled"
	}
	return v, nil
}

type agentScheduleParams struct {
	ID        int64  `json:"id"`
	Heartbeat bool   `json:"heartbeat"`
	Name      string `json:"name"`
	Prompt    string `json:"prompt"`
	Cron      string `json:"cron"`
	Every     int    `json:"everyMinutes"`
	Paused    *bool  `json:"paused"`
}

// cron turns the interval form into a cron line; only intervals cron can keep
// evenly are accepted.
func (p agentScheduleParams) cron() (string, error) {
	n := p.Every
	switch {
	case n == 0:
		return p.Cron, nil
	case p.Cron != "":
		return "", fmt.Errorf("give cron or everyMinutes, not both")
	case n > 0 && n < 60 && 60%n == 0:
		return fmt.Sprintf("*/%d * * * *", n), nil
	case n >= 60 && n < 1440 && n%60 == 0 && 24%(n/60) == 0:
		return fmt.Sprintf("0 */%d * * *", n/60), nil
	case n == 1440:
		return "0 0 * * *", nil
	}
	return "", fmt.Errorf("everyMinutes must divide an hour (5, 10, 15, 20, 30), be hours that divide a day (60, 120, 180, 240, 360, 480, 720) or be 1440; otherwise use cron")
}

type agentScheduleCaller struct {
	id   runIdentity
	run  store.Run
	task store.Task
	root int64
}

type agentScheduleHost struct {
	*automationHost
	reg *runs.Registry
}

// seat is the template of what the caller's run writes: the run's own profile,
// provider, model and permission mode, never a parameter.
func (h agentScheduleHost) seat(c agentScheduleCaller, name, prompt string, heartbeat bool) (automation.Template, error) {
	t := automation.Template{Mode: c.run.PermissionMode, TitleTemplate: name, PromptTemplate: prompt}
	catalog, err := h.reg.ProviderCatalogForRun(c.id.runID)
	if err != nil {
		return t, err
	}
	if !h.reg.ToolOn(toolsets.FullAuto) && taskrunner.ModeAutoApproves(catalog, taskrunner.PermissionSettings{Mode: t.Mode}) {
		return t, forbidden(fmt.Sprintf("your mode %q approves tool calls by itself; a schedule or heartbeat may not use it (a person can allow it with `smind tools enable full-auto`)", t.Mode))
	}
	// A heartbeat names no profile or provider: if the chat is ever gone, it
	// starts nothing.
	if heartbeat {
		return t, nil
	}
	t.ProfileID, t.Provider, t.Model = c.run.ProfileID, c.run.Provider, c.run.Model
	return t, nil
}

// mayStart refuses what would spend outside the caller's budget or goal.
func (h agentScheduleHost) mayStart(c agentScheduleCaller, heartbeat bool) error {
	if err := h.reg.CheckTreeBudget(c.id.taskID, store.ChatQueueSourceAgent); err != nil {
		return err
	}
	if heartbeat {
		return nil
	}
	escapes, err := h.reg.SpendEscapes(c.id.taskID, 0)
	if err != nil {
		return err
	}
	if escapes {
		return forbidden("your task has a budget or a goal, and a scheduled task would run outside it")
	}
	return nil
}

// tree lists the automations agents of root's task tree created.
func (h agentScheduleHost) tree(root int64) ([]store.Automation, error) {
	all, err := h.db.ListAutomations()
	if err != nil {
		return nil, err
	}
	var out []store.Automation
	for _, a := range all {
		if a.CreatorTaskID == nil {
			continue
		}
		r, err := treechannel.RootOf(h.db, *a.CreatorTaskID)
		if err != nil {
			return nil, err
		}
		if r == root {
			out = append(out, a)
		}
	}
	return out, nil
}

// own returns id if it belongs to the caller's tree; anything else is "not
// found". ownChat also requires a heartbeat to be the caller's own chat's.
func (h agentScheduleHost) own(c agentScheduleCaller, id int64, ownChat bool) (store.Automation, error) {
	rows, err := h.tree(c.root)
	if err != nil {
		return store.Automation{}, err
	}
	i := slices.IndexFunc(rows, func(a store.Automation) bool { return a.ID == id })
	if i < 0 {
		return store.Automation{}, &rpcCodeError{code: codeNotFound, msg: "no such schedule among those your task tree created"}
	}
	a := rows[i]
	if ownChat && a.TargetChatID != nil && *a.TargetChatID != c.id.chatID {
		return a, forbidden("only the chat a heartbeat belongs to may change or run it")
	}
	return a, nil
}

func (h agentScheduleHost) create(c agentScheduleCaller, p agentScheduleParams) (any, error) {
	if err := h.mayStart(c, p.Heartbeat); err != nil {
		return nil, err
	}
	// A schedule's own tasks may not write schedules: each firing is a new
	// tree with its own limit, so they would multiply.
	if started, err := h.db.TaskStartedByAutomation(c.root); err != nil {
		return nil, err
	} else if started {
		return nil, forbidden("an automation started this task, so it may not create schedules or heartbeats")
	}
	rows, err := h.tree(c.root)
	if err != nil {
		return nil, err
	}
	if len(rows) >= maxAgentSchedules {
		return nil, forbidden(fmt.Sprintf("your task tree already has %d schedules; delete one first", len(rows)))
	}
	cron, err := p.cron()
	if err != nil {
		return nil, err
	}
	tpl, err := h.seat(c, p.Name, p.Prompt, p.Heartbeat)
	if err != nil {
		return nil, err
	}
	d := automation.Def{Name: p.Name, WorkspaceID: c.task.WorkspaceID, Signal: automation.SignalSpec{Kind: automation.KindCron, Cron: cron}, Template: tpl}
	if p.Heartbeat {
		d.Target = &automation.Target{TaskID: c.id.taskID, ChatID: c.id.chatID}
		d.Rails.MaxRunsPerHour = 12 // the ceiling: a short interval is the point
	}
	a, err := automation.Create(h.db, d, automationLimits())
	if err != nil {
		return nil, err
	}
	// Created disabled: it is armed only once it has an owner.
	if err := h.db.SetAutomationCreator(a.ID, &c.id.taskID); err != nil {
		_ = h.db.DeleteAutomation(a.ID)
		return nil, err
	}
	if err := h.db.SetAutomationEnabled(a.ID, true); err != nil {
		return nil, err
	}
	return h.view(a.ID)
}

func (h agentScheduleHost) update(c agentScheduleCaller, p agentScheduleParams) (any, error) {
	a, err := h.own(c, p.ID, true)
	if err != nil {
		return nil, err
	}
	if p.Name != "" || p.Prompt != "" || p.Cron != "" || p.Every != 0 {
		d, err := automation.DefOf(a)
		if err != nil {
			return nil, err
		}
		cron, err := p.cron()
		if err != nil {
			return nil, err
		}
		if cron != "" {
			d.Signal.Cron = cron
		}
		if p.Name != "" {
			d.Name = p.Name
		}
		prompt := d.Template.PromptTemplate
		if p.Prompt != "" {
			prompt = p.Prompt
		}
		// Whoever rewrites it sets the seat, so a run in a narrower mode
		// cannot borrow the creator's.
		if d.Template, err = h.seat(c, d.Name, prompt, d.Target != nil); err != nil {
			return nil, err
		}
		if _, err := automation.Update(h.db, a.ID, d, automationLimits()); err != nil {
			return nil, err
		}
		if err := h.db.SetAutomationCreator(a.ID, &c.id.taskID); err != nil {
			return nil, err
		}
		if a.BudgetBlocked { // an edit clears the block; only a person may
			if err := h.db.SetAutomationBudgetBlocked(a.ID, true); err != nil {
				return nil, err
			}
		}
	}
	switch {
	case p.Paused == nil:
	case *p.Paused:
		if a.Status == store.AutomationActive {
			if err := h.db.PauseAutomation(a.ID, agentPauseReason, time.Now()); err != nil {
				return nil, err
			}
		}
	case !a.Enabled:
		return nil, forbidden("this one is disabled; only a person can enable it")
	case a.Status == store.AutomationPaused:
		if a.PausedReason != agentPauseReason {
			return nil, forbidden("smind or a person paused this (" + a.PausedReason + "); only a person can resume it")
		}
		if err := h.db.ReactivateAutomation(a.ID); err != nil {
			return nil, err
		}
	}
	return h.view(a.ID)
}

// view publishes the change and returns the agent's view of id.
func (h agentScheduleHost) view(id int64) (any, error) {
	h.updated(id)
	a, err := h.db.GetAutomation(id)
	if err != nil {
		return nil, err
	}
	return viewAgentSchedule(a)
}

func agentScheduleHandlers(ah *automationHost, reg *runs.Registry) map[string]handlerFunc {
	h := agentScheduleHost{automationHost: ah, reg: reg}
	hs := map[string]handlerFunc{}
	add := func(method string, fn func(context.Context, agentScheduleCaller, agentScheduleParams) (any, error)) {
		hs[method] = func(ctx context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
			if rc == nil || !rc.runScoped {
				return nil, forbidden(method + " is for agent runs; use automation.*")
			}
			if !reg.ToolOn("automations") {
				return nil, forbidden(method + ": the automations tool set is off (smind tools enable automations)")
			}
			var p agentScheduleParams
			if err := json.Unmarshal(raw, &p); err != nil {
				return nil, &rpcCodeError{code: codeInvalid, msg: method + ": invalid params: " + err.Error()}
			}
			p.Name = strings.TrimSpace(p.Name)
			c := agentScheduleCaller{id: rc.ident}
			var err error
			if c.run, err = h.db.GetRun(c.id.runID); err != nil {
				return nil, fmt.Errorf("%s: %w", method, err)
			}
			if c.task, err = h.db.GetTask(c.id.taskID); err != nil {
				return nil, fmt.Errorf("%s: %w", method, err)
			}
			if c.root, err = treechannel.RootOf(h.db, c.id.taskID); err != nil {
				return nil, fmt.Errorf("%s: %w", method, err)
			}
			out, err := fn(ctx, c, p)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", method, err)
			}
			return out, nil
		}
	}
	add("agentSchedule.create", func(_ context.Context, c agentScheduleCaller, p agentScheduleParams) (any, error) {
		return h.create(c, p)
	})
	add("agentSchedule.update", func(_ context.Context, c agentScheduleCaller, p agentScheduleParams) (any, error) {
		return h.update(c, p)
	})
	add("agentSchedule.list", func(_ context.Context, c agentScheduleCaller, _ agentScheduleParams) (any, error) {
		rows, err := h.tree(c.root)
		if err != nil {
			return nil, err
		}
		out := []agentScheduleView{}
		for _, a := range rows {
			v, err := viewAgentSchedule(a)
			if err != nil {
				return nil, err
			}
			out = append(out, v)
		}
		return map[string]any{"schedules": out}, nil
	})
	add("agentSchedule.delete", func(_ context.Context, c agentScheduleCaller, p agentScheduleParams) (any, error) {
		a, err := h.own(c, p.ID, false)
		if err != nil {
			return nil, err
		}
		if err := h.db.DeleteAutomation(a.ID); err != nil {
			return nil, err
		}
		h.updated(a.ID)
		return map[string]any{"deleted": true}, nil
	})
	add("agentSchedule.run", func(ctx context.Context, c agentScheduleCaller, p agentScheduleParams) (any, error) {
		a, err := h.own(c, p.ID, true)
		if err != nil {
			return nil, err
		}
		if !a.Enabled {
			return nil, forbidden("this one is disabled; only a person can enable it")
		}
		if err := h.mayStart(c, a.TargetChatID != nil); err != nil {
			return nil, err
		}
		eng := h.engine()
		if eng == nil {
			return nil, &rpcCodeError{code: codeUnavailable, msg: "the automation engine is not running"}
		}
		row, err := eng.Fire(ctx, a.ID)
		if err != nil {
			return nil, err
		}
		return viewAudit(row), nil
	})
	add("agentSchedule.logs", func(_ context.Context, c agentScheduleCaller, p agentScheduleParams) (any, error) {
		a, err := h.own(c, p.ID, false)
		if err != nil {
			return nil, err
		}
		rows, err := h.db.ListAutomationAudit(a.ID, 20, 0)
		if err != nil {
			return nil, err
		}
		out := make([]automationAuditView, len(rows))
		for i, r := range rows {
			out[i] = viewAudit(r)
		}
		return map[string]any{"rows": out}, nil
	})
	return hs
}
