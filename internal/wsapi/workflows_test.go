package wsapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/workflow"
)

// rpcFakeHost is a workflow.Host that writes tasks, chats and runs straight
// to the store, so the RPCs drive a real engine without an agent.
type rpcFakeHost struct {
	db *store.Store
	mu sync.Mutex
	n  int
}

func (h *rpcFakeHost) CreateTask(_ context.Context, ws int64, title, worktree string) (int64, error) {
	t, err := h.db.CreateTask(store.Task{WorkspaceID: ws, Title: title, Status: "idle", WorktreeMode: worktree})
	return t.ID, err
}

func (h *rpcFakeHost) NewChat(taskID int64, title string) (int64, error) {
	c, err := h.db.CreateChat(taskID, title)
	return c.ID, err
}

func (h *rpcFakeHost) StartRun(_ context.Context, taskID, chatID int64, _ string, prompt string) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.n++
	id := fmt.Sprintf("wf-run-%d", h.n)
	_, err := h.db.CreateRun(store.Run{ID: id, TaskID: taskID, ChatID: chatID, Provider: "glm", Prompt: prompt, Status: "running", StartedAt: time.Now()})
	return id, err
}

func (h *rpcFakeHost) FinalText(string) string      { return "" }
func (h *rpcFakeHost) StopTask(int64, string) error { return nil }

type workflowEnv struct {
	db    *store.Store
	hs    map[string]handlerFunc
	ws    int64
	agent *requestContext
	human *requestContext
}

func newWorkflowEnv(t *testing.T, withEngine bool) *workflowEnv {
	t.Helper()
	wm, db := newTestWorkspaceManager(t)
	task := newTestTask(t, wm, "")
	h := &workflowHost{db: db}
	if withEngine {
		h.eng = workflow.New(db, &rpcFakeHost{db: db})
	}
	return &workflowEnv{db: db, hs: workflowHandlers(h), ws: task.WorkspaceID,
		agent: &requestContext{runScoped: true, ident: runIdentity{taskID: task.ID, runID: "r1"}},
		human: &requestContext{local: true}}
}

func (e *workflowEnv) call(t *testing.T, rc *requestContext, method string, params any) (any, error) {
	t.Helper()
	raw, err := json.Marshal(params)
	if err != nil {
		t.Fatal(err)
	}
	h, ok := e.hs[method]
	if !ok {
		t.Fatalf("no handler for %s", method)
	}
	return h(context.Background(), rc, raw)
}

const rpcWorkflowDef = `name: review
steps:
  - id: write
    profile: builder
    brief: "Write it: {{.Input}}"
  - id: check
    profile: reviewer
    brief: "Check what {{.Prev.ID}} did: {{.Prev.Summary}}"
`

// TestWorkflowRPC_HumanOnly: an agent can neither read nor write workflows;
// every workflow method is refused for a run-scoped caller.
func TestWorkflowRPC_HumanOnly(t *testing.T) {
	t.Parallel()
	e := newWorkflowEnv(t, true)
	for m := range e.hs {
		if !strings.HasPrefix(m, "workflow.") {
			t.Fatalf("unexpected method %s", m)
		}
		if m == "workflow.agentStart" { // the agents' one method; TestWorkflowRPC_AgentStart
			continue
		}
		_, err := e.call(t, e.agent, m, map[string]any{"id": 1})
		var ce *rpcCodeError
		if !errors.As(err, &ce) || ce.code != codeForbidden {
			t.Fatalf("%s for an agent: err=%v, want a refusal", m, err)
		}
	}
}

// TestWorkflowRPC_SaveStartRun: the Human saves a definition, starts it, and
// reads the run back with its first step started on one run task.
func TestWorkflowRPC_SaveStartRun(t *testing.T) {
	t.Parallel()
	e := newWorkflowEnv(t, true)
	res, err := e.call(t, e.human, "workflow.save", map[string]any{"workspaceId": e.ws, "definition": rpcWorkflowDef})
	if err != nil {
		t.Fatal(err)
	}
	saved := res.(map[string]any)
	wf := saved["workflow"].(workflowView)
	if saved["created"] != true || wf.Name != "review" || wf.Steps != 2 {
		t.Fatalf("save = %+v", saved)
	}
	// Saving again updates in place.
	res, err = e.call(t, e.human, "workflow.save", map[string]any{"workspaceId": e.ws, "definition": rpcWorkflowDef})
	if err != nil || res.(map[string]any)["created"] != false {
		t.Fatalf("second save = %+v, %v", res, err)
	}
	// A bad definition is refused as invalid, naming the problem.
	_, err = e.call(t, e.human, "workflow.save", map[string]any{"workspaceId": e.ws, "definition": "name: x\nsteps:\n  - id: a\n    profile: p\n    brief: b\n    group: g\n"})
	var ce *rpcCodeError
	if !errors.As(err, &ce) || ce.code != codeInvalid || !strings.Contains(ce.msg, "not supported yet") {
		t.Fatalf("parallel group: err=%v, want invalid 'not supported yet'", err)
	}

	res, err = e.call(t, e.human, "workflow.start", map[string]any{"workspaceId": e.ws, "name": "review", "input": "the login page"})
	if err != nil {
		t.Fatal(err)
	}
	rv := res.(workflowRunView)
	if rv.Run.Status != store.WorkflowRunRunning || rv.Run.TaskID == 0 || rv.Run.Origin != workflow.OriginHuman {
		t.Fatalf("run = %+v", rv.Run)
	}
	if len(rv.Steps) != 1 || rv.Steps[0].StepID != "write" || rv.Steps[0].Status != store.WorkflowStepRunning {
		t.Fatalf("steps = %+v", rv.Steps)
	}
	res, err = e.call(t, e.human, "workflow.runs", map[string]any{"workspaceId": e.ws})
	if err != nil || len(res.(map[string]any)["runs"].([]store.WorkflowRun)) != 1 {
		t.Fatalf("runs = %+v, %v", res, err)
	}
	// Retry is only for a failed or stopped run.
	if _, err := e.call(t, e.human, "workflow.retry", map[string]any{"id": rv.Run.ID}); err == nil {
		t.Fatal("retry of a running run was accepted")
	}
	if _, err := e.call(t, e.human, "workflow.stop", map[string]any{"id": rv.Run.ID, "reason": "enough"}); err != nil {
		t.Fatal(err)
	}
	res, err = e.call(t, e.human, "workflow.run", map[string]any{"id": rv.Run.ID})
	if err != nil || res.(workflowRunView).Run.Status != store.WorkflowRunStopped {
		t.Fatalf("after stop = %+v, %v", res, err)
	}
	if _, err := e.call(t, e.human, "workflow.retry", map[string]any{"id": rv.Run.ID}); err != nil {
		t.Fatalf("retry of a stopped run: %v", err)
	}
	if _, err := e.call(t, e.human, "workflow.delete", map[string]any{"workspaceId": e.ws, "name": "review"}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.call(t, e.human, "workflow.get", map[string]any{"workspaceId": e.ws, "name": "review"}); !errors.As(err, &ce) || ce.code != codeNotFound {
		t.Fatalf("get after delete: err=%v, want not found", err)
	}
}

// TestWorkflowRPC_NoEngine: without the daemon's engine, start says so.
func TestWorkflowRPC_NoEngine(t *testing.T) {
	t.Parallel()
	e := newWorkflowEnv(t, false)
	if _, err := e.call(t, e.human, "workflow.save", map[string]any{"workspaceId": e.ws, "definition": rpcWorkflowDef}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.call(t, e.human, "workflow.start", map[string]any{"workspaceId": e.ws, "name": "review"}); err == nil || !strings.Contains(err.Error(), "not running") {
		t.Fatalf("start without engine: err=%v", err)
	}
}

// TestWorkflowRPC_AgentStart: an agent starts only a workflow the Human opted
// in (agentStart: true), in its own task's workspace, never from inside a
// workflow run, and one agent-started run of a workflow at a time. The Human
// cannot use the agents' method.
func TestWorkflowRPC_AgentStart(t *testing.T) {
	t.Parallel()
	e := newWorkflowEnv(t, true)
	var ce *rpcCodeError
	refused := func(what string, err error, code string) {
		t.Helper()
		if !errors.As(err, &ce) || ce.code != code {
			t.Fatalf("%s: err=%v, want code %s", what, err, code)
		}
	}
	if _, err := e.call(t, e.human, "workflow.save", map[string]any{"workspaceId": e.ws, "definition": rpcWorkflowDef}); err != nil {
		t.Fatal(err)
	}
	_, err := e.call(t, e.human, "workflow.agentStart", map[string]any{"name": "review"})
	refused("human caller", err, codeForbidden)
	_, err = e.call(t, e.agent, "workflow.agentStart", map[string]any{"name": "review"})
	refused("not opted in", err, codeForbidden)
	if !strings.Contains(ce.msg, "agentStart") {
		t.Fatalf("refusal should name agentStart: %q", ce.msg)
	}
	_, err = e.call(t, e.agent, "workflow.agentStart", map[string]any{"name": "nope"})
	refused("unknown workflow", err, codeNotFound)

	if _, err := e.call(t, e.human, "workflow.save", map[string]any{"workspaceId": e.ws, "definition": "agentStart: true\n" + rpcWorkflowDef}); err != nil {
		t.Fatal(err)
	}
	res, err := e.call(t, e.agent, "workflow.agentStart", map[string]any{"name": "review", "input": "the login page"})
	if err != nil {
		t.Fatal(err)
	}
	rv := res.(workflowRunView)
	if rv.Run.Origin != workflow.OriginAgent || rv.Run.WorkspaceID != e.ws || rv.Run.Input != "the login page" || rv.Run.Status != store.WorkflowRunRunning {
		t.Fatalf("run = %+v", rv.Run)
	}
	_, err = e.call(t, e.agent, "workflow.agentStart", map[string]any{"name": "review"})
	refused("second agent run while one runs", err, codeInvalid)

	// A run inside the workflow run's task tree cannot start one, even once
	// the first run has stopped.
	if _, err := e.call(t, e.human, "workflow.stop", map[string]any{"id": rv.Run.ID}); err != nil {
		t.Fatal(err)
	}
	child, err := e.db.CreateTask(store.Task{WorkspaceID: e.ws, Title: "child", Status: "idle", ParentTaskID: &rv.Run.TaskID})
	if err != nil {
		t.Fatal(err)
	}
	inner := &requestContext{runScoped: true, ident: runIdentity{taskID: child.ID, runID: "r2"}}
	_, err = e.call(t, inner, "workflow.agentStart", map[string]any{"name": "review"})
	refused("inside a workflow run", err, codeForbidden)
	// The outside agent may start it again now that no agent run is running.
	if _, err := e.call(t, e.agent, "workflow.agentStart", map[string]any{"name": "review"}); err != nil {
		t.Fatalf("start after stop: %v", err)
	}
}
