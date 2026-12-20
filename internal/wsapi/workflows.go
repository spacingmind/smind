package wsapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"

	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/workflow"
)

// The workflow RPCs (#1294, Discussion #1150). Workflows are human-authored
// (decision 2), so every method that writes or starts one is human-only.
//
//	workflow.list    workflows of a workspace (workspaceId optional)
//	workflow.get     one workflow by id, or by workspaceId + name
//	workflow.save    create or replace a workflow from YAML or JSON text (HUMAN-ONLY)
//	workflow.delete  remove a workflow; its runs stay (HUMAN-ONLY)
//	workflow.start   start a run with an input (HUMAN-ONLY)
//	workflow.runs    runs, newest first (workspaceId, workflowId, status, limit)
//	workflow.run     one run with every step attempt
//	workflow.retry   run a failed or stopped run's step again, alone (HUMAN-ONLY)
//	workflow.stop    stop a running run (HUMAN-ONLY)
//	workflow.agentStart  an agent run starts a workflow of its own task's
//	                     workspace, by name; only a workflow whose definition
//	                     says agentStart: true (the workflow_start MCP tool)

type workflowHost struct {
	db  *store.Store
	mu  sync.RWMutex
	eng *workflow.Engine
}

func (h *workflowHost) engine() (*workflow.Engine, error) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	if h.eng == nil {
		return nil, errors.New("workflows are not running in this daemon")
	}
	return h.eng, nil
}

// SetWorkflows binds the workflow engine.
func (a *API) SetWorkflows(e *workflow.Engine) {
	a.workflows.mu.Lock()
	a.workflows.eng = e
	a.workflows.mu.Unlock()
}

type workflowView struct {
	store.Workflow
	Steps int `json:"steps"`
}

type workflowRunView struct {
	Run   store.WorkflowRun    `json:"run"`
	Steps []store.WorkflowStep `json:"steps"`
}

func workflowError(m string, err error) error {
	switch {
	case errors.Is(err, store.ErrWorkflowNotFound):
		return &rpcCodeError{code: codeNotFound, msg: m + ": " + err.Error()}
	case errors.Is(err, workflow.ErrNotRetryable):
		return &rpcCodeError{code: codeInvalid, msg: m + ": " + err.Error()}
	}
	return fmt.Errorf("%s: %w", m, err)
}

func (h *workflowHost) lookup(m string, raw json.RawMessage) (store.Workflow, error) {
	var p struct {
		ID          int64  `json:"id"`
		WorkspaceID int64  `json:"workspaceId"`
		Name        string `json:"name"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return store.Workflow{}, fmt.Errorf("%s: invalid params: %w", m, err)
	}
	var (
		wf  store.Workflow
		err error
	)
	switch {
	case p.ID > 0:
		wf, err = h.db.GetWorkflow(p.ID)
	case p.WorkspaceID > 0 && p.Name != "":
		wf, err = h.db.GetWorkflowByName(p.WorkspaceID, p.Name)
	default:
		return store.Workflow{}, &rpcCodeError{code: codeInvalid, msg: m + ": id, or workspaceId and name, is required"}
	}
	if err != nil {
		return store.Workflow{}, workflowError(m, err)
	}
	return wf, nil
}

func view(wf store.Workflow) workflowView {
	v := workflowView{Workflow: wf}
	if d, err := workflow.FromJSON(wf.Definition); err == nil {
		v.Steps = len(d.Steps)
	}
	return v
}

func (h *workflowHost) runView(m string, id int64) (any, error) {
	r, err := h.db.GetWorkflowRun(id)
	if err != nil {
		return nil, workflowError(m, err)
	}
	steps, err := h.db.ListWorkflowSteps(id)
	if err != nil {
		return nil, workflowError(m, err)
	}
	if steps == nil {
		steps = []store.WorkflowStep{}
	}
	return workflowRunView{Run: r, Steps: steps}, nil
}

func parseRunID(m string, raw json.RawMessage) (int64, string, error) {
	var p struct {
		ID     int64  `json:"id"`
		Reason string `json:"reason"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return 0, "", fmt.Errorf("%s: invalid params: %w", m, err)
	}
	if p.ID <= 0 {
		return 0, "", &rpcCodeError{code: codeInvalid, msg: m + ": id (the run's id) is required"}
	}
	return p.ID, p.Reason, nil
}

func workflowHandlers(h *workflowHost) map[string]handlerFunc {
	human := func(m string, fn handlerFunc) handlerFunc {
		return func(ctx context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
			if err := refuseAgent(m, rc); err != nil {
				return nil, err
			}
			return fn(ctx, rc, raw)
		}
	}
	return map[string]handlerFunc{
		"workflow.list": human("workflow.list", func(_ context.Context, _ *requestContext, raw json.RawMessage) (any, error) {
			var p struct {
				WorkspaceID int64 `json:"workspaceId"`
			}
			if len(raw) > 0 {
				if err := json.Unmarshal(raw, &p); err != nil {
					return nil, fmt.Errorf("workflow.list: invalid params: %w", err)
				}
			}
			wfs, err := h.db.ListWorkflows(p.WorkspaceID)
			if err != nil {
				return nil, workflowError("workflow.list", err)
			}
			out := make([]workflowView, 0, len(wfs))
			for _, wf := range wfs {
				out = append(out, view(wf))
			}
			return map[string]any{"workflows": out}, nil
		}),
		"workflow.get": human("workflow.get", func(_ context.Context, _ *requestContext, raw json.RawMessage) (any, error) {
			wf, err := h.lookup("workflow.get", raw)
			if err != nil {
				return nil, err
			}
			return view(wf), nil
		}),
		"workflow.save": human("workflow.save", func(_ context.Context, _ *requestContext, raw json.RawMessage) (any, error) {
			const m = "workflow.save"
			var p struct {
				WorkspaceID int64  `json:"workspaceId"`
				Definition  string `json:"definition"`
			}
			if err := json.Unmarshal(raw, &p); err != nil {
				return nil, fmt.Errorf("%s: invalid params: %w", m, err)
			}
			if p.WorkspaceID <= 0 {
				return nil, &rpcCodeError{code: codeInvalid, msg: m + ": workspaceId is required"}
			}
			if _, err := h.db.GetWorkspace(p.WorkspaceID); err != nil {
				return nil, &rpcCodeError{code: codeNotFound, msg: fmt.Sprintf("%s: unknown workspace %d", m, p.WorkspaceID)}
			}
			d, err := workflow.Parse(p.Definition)
			if err != nil {
				return nil, &rpcCodeError{code: codeInvalid, msg: m + ": " + err.Error()}
			}
			wf, created, err := h.db.SaveWorkflow(p.WorkspaceID, d.Name, d.JSON())
			if err != nil {
				return nil, workflowError(m, err)
			}
			return map[string]any{"workflow": view(wf), "created": created}, nil
		}),
		"workflow.delete": human("workflow.delete", func(_ context.Context, _ *requestContext, raw json.RawMessage) (any, error) {
			wf, err := h.lookup("workflow.delete", raw)
			if err != nil {
				return nil, err
			}
			if err := h.db.DeleteWorkflow(wf.ID); err != nil {
				return nil, workflowError("workflow.delete", err)
			}
			return map[string]any{"deleted": wf.ID}, nil
		}),
		"workflow.start": human("workflow.start", func(ctx context.Context, _ *requestContext, raw json.RawMessage) (any, error) {
			const m = "workflow.start"
			wf, err := h.lookup(m, raw)
			if err != nil {
				return nil, err
			}
			var p struct {
				Input string `json:"input"`
			}
			_ = json.Unmarshal(raw, &p)
			eng, err := h.engine()
			if err != nil {
				return nil, fmt.Errorf("%s: %w", m, err)
			}
			// The run outlives the RPC.
			r, err := eng.Start(context.WithoutCancel(ctx), wf, p.Input, workflow.OriginHuman, 0)
			if err != nil && r.ID == 0 {
				return nil, workflowError(m, err)
			}
			return h.runView(m, r.ID)
		}),
		// workflow.agentStart is the one workflow method an agent has, and
		// only for a workflow the Human opted in (agentStart: true). The
		// workspace is the caller's task's, never a param; a run inside a
		// workflow run's task tree cannot start one; and a workflow has at
		// most one running agent-started run at a time.
		"workflow.agentStart": func(ctx context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
			const m = "workflow.agentStart"
			if rc == nil || !rc.runScoped || rc.ident.taskID <= 0 {
				return nil, forbidden(m + " is the agents' tool: the Human starts workflows with workflow.start")
			}
			var p struct {
				Name  string `json:"name"`
				Input string `json:"input"`
			}
			if err := json.Unmarshal(raw, &p); err != nil {
				return nil, fmt.Errorf("%s: invalid params: %w", m, err)
			}
			if p.Name == "" {
				return nil, &rpcCodeError{code: codeInvalid, msg: m + ": name is required"}
			}
			task, err := h.db.GetTask(rc.ident.taskID)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", m, err)
			}
			wf, err := h.db.GetWorkflowByName(task.WorkspaceID, p.Name)
			if err != nil {
				return nil, workflowError(m, err)
			}
			d, err := workflow.FromJSON(wf.Definition)
			if err != nil {
				return nil, workflowError(m, err)
			}
			if !d.AgentStart {
				return nil, forbidden(fmt.Sprintf("%s: workflow %q does not allow agents to start it (the Human sets agentStart: true in its definition)", m, wf.Name))
			}
			inRun, err := h.db.WorkflowRunInTaskTree(rc.ident.taskID)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", m, err)
			}
			if inRun {
				return nil, forbidden(m + ": this task is part of a workflow run, and a workflow run cannot start another")
			}
			running, err := h.db.ListWorkflowRuns(store.WorkflowRunFilter{WorkflowID: wf.ID, Status: store.WorkflowRunRunning})
			if err != nil {
				return nil, workflowError(m, err)
			}
			for _, r := range running {
				if r.Origin == workflow.OriginAgent {
					return nil, &rpcCodeError{code: codeInvalid, msg: fmt.Sprintf("%s: workflow %q already has an agent-started run (#%d) running", m, wf.Name, r.ID)}
				}
			}
			eng, err := h.engine()
			if err != nil {
				return nil, fmt.Errorf("%s: %w", m, err)
			}
			r, err := eng.Start(context.WithoutCancel(ctx), wf, p.Input, workflow.OriginAgent, 0)
			if err != nil && r.ID == 0 {
				return nil, workflowError(m, err)
			}
			return h.runView(m, r.ID)
		},
		"workflow.runs": human("workflow.runs", func(_ context.Context, _ *requestContext, raw json.RawMessage) (any, error) {
			var p store.WorkflowRunFilter
			if len(raw) > 0 {
				if err := json.Unmarshal(raw, &p); err != nil {
					return nil, fmt.Errorf("workflow.runs: invalid params: %w", err)
				}
			}
			if p.Limit <= 0 || p.Limit > 200 {
				p.Limit = 50
			}
			rs, err := h.db.ListWorkflowRuns(p)
			if err != nil {
				return nil, workflowError("workflow.runs", err)
			}
			if rs == nil {
				rs = []store.WorkflowRun{}
			}
			return map[string]any{"runs": rs}, nil
		}),
		"workflow.run": human("workflow.run", func(_ context.Context, _ *requestContext, raw json.RawMessage) (any, error) {
			id, _, err := parseRunID("workflow.run", raw)
			if err != nil {
				return nil, err
			}
			return h.runView("workflow.run", id)
		}),
		"workflow.retry": human("workflow.retry", func(ctx context.Context, _ *requestContext, raw json.RawMessage) (any, error) {
			const m = "workflow.retry"
			id, _, err := parseRunID(m, raw)
			if err != nil {
				return nil, err
			}
			eng, err := h.engine()
			if err != nil {
				return nil, fmt.Errorf("%s: %w", m, err)
			}
			if _, err := eng.Retry(context.WithoutCancel(ctx), id); err != nil {
				return nil, workflowError(m, err)
			}
			return h.runView(m, id)
		}),
		"workflow.stop": human("workflow.stop", func(_ context.Context, _ *requestContext, raw json.RawMessage) (any, error) {
			const m = "workflow.stop"
			id, reason, err := parseRunID(m, raw)
			if err != nil {
				return nil, err
			}
			eng, err := h.engine()
			if err != nil {
				return nil, fmt.Errorf("%s: %w", m, err)
			}
			if _, err := eng.Stop(id, reason); err != nil {
				return nil, &rpcCodeError{code: codeInvalid, msg: m + ": " + err.Error()}
			}
			return h.runView(m, id)
		}),
	}
}
