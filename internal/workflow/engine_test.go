package workflow

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/store"
)

// fakeHost makes tasks, chats and runs straight in the store; a test ends a
// run with finish.
type fakeHost struct {
	t      *testing.T
	st     *store.Store
	mu     sync.Mutex
	n      int
	starts []string // "profile: prompt"
	final  map[string]string
	failOn string // profile whose start fails
}

func (h *fakeHost) CreateTask(_ context.Context, ws int64, title, worktree string) (int64, error) {
	t, err := h.st.CreateTask(store.Task{WorkspaceID: ws, Title: title, Status: "idle", WorktreeMode: worktree})
	return t.ID, err
}

func (h *fakeHost) NewChat(taskID int64, title string) (int64, error) {
	c, err := h.st.CreateChat(taskID, title)
	return c.ID, err
}

func (h *fakeHost) StartRun(_ context.Context, taskID, chatID int64, profile, prompt string) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if profile == h.failOn {
		return "", fmt.Errorf("profile %q is not available", profile)
	}
	h.n++
	id := fmt.Sprintf("run-%d", h.n)
	if _, err := h.st.CreateRun(store.Run{ID: id, TaskID: taskID, ChatID: chatID, Provider: "glm", Prompt: prompt, Status: "running", StartedAt: time.Now()}); err != nil {
		return "", err
	}
	h.starts = append(h.starts, profile+": "+prompt)
	return id, nil
}

func (h *fakeHost) FinalText(runID string) string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.final[runID]
}

func (h *fakeHost) StopTask(int64, string) error { return nil }

func (h *fakeHost) finish(runID, status, finalText string) {
	h.t.Helper()
	h.mu.Lock()
	h.final[runID] = finalText
	h.mu.Unlock()
	now := time.Now()
	if _, err := h.st.UpdateRunStatus(runID, status, &now, "", ""); err != nil {
		h.t.Fatal(err)
	}
}

func (h *fakeHost) handoff(runID string, taskID int64, outcome, summary string) {
	h.t.Helper()
	if err := h.st.UpsertRunHandoff(store.RunHandoff{RunID: runID, TaskID: taskID, Outcome: outcome, Summary: summary,
		ResidualRisk: "none", Ownership: "peer", SubmittedAt: time.Now()}); err != nil {
		h.t.Fatal(err)
	}
}

func newEnv(t *testing.T, def string) (*store.Store, *fakeHost, store.Workflow) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "smind.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ws, err := st.CreateWorkspace(store.Workspace{Path: t.TempDir(), Title: "W", RoutingPolicy: "manual"})
	if err != nil {
		t.Fatal(err)
	}
	d, err := Parse(def)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	wf, _, err := st.SaveWorkflow(ws.ID, d.Name, d.JSON())
	if err != nil {
		t.Fatal(err)
	}
	return st, &fakeHost{t: t, st: st, final: map[string]string{}}, wf
}

const threeSteps = `
name: ship
steps:
  - id: research
    profile: researcher
    brief: "Research {{.Input}}."
  - id: implement
    profile: builder
    brief: "Implement it. Research said: {{.Prev.Summary}}"
  - id: validate
    profile: validator
    brief: "Validate step {{.Index}} of {{.Count}}."
`

func mustRun(t *testing.T, st *store.Store, id int64) store.WorkflowRun {
	t.Helper()
	r, err := st.GetWorkflowRun(id)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestPipeline_RunsStepsInOrder_SettlesOnHandoff(t *testing.T) {
	t.Parallel()
	st, h, wf := newEnv(t, threeSteps)
	eng := New(st, h)
	ctx := context.Background()
	r, err := eng.Start(ctx, wf, "the cache bug", OriginHuman, 0)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	if r.Status != store.WorkflowRunRunning || r.CurrentStep != 0 || len(h.starts) != 1 || !strings.Contains(h.starts[0], "researcher: [Workflow \"ship\", step 1 of 3 (research)") || !strings.Contains(h.starts[0], "Research the cache bug.") {
		t.Fatalf("after start: run=%+v starts=%q", r, h.starts)
	}
	// A run that ends without a handoff does not move on while it runs.
	eng.Tick(ctx)
	if len(h.starts) != 1 {
		t.Fatalf("a running step started the next one: %q", h.starts)
	}
	h.handoff("run-1", r.TaskID, store.HandoffDelivered, "the TTL is wrong")
	h.finish("run-1", "done", "")
	eng.Tick(ctx)
	if got := mustRun(t, st, r.ID); got.CurrentStep != 1 || len(h.starts) != 2 || !strings.Contains(h.starts[1], "Research said: the TTL is wrong") {
		t.Fatalf("after step 1: run=%+v starts=%q", got, h.starts)
	}
	// A fenced json handoff settles a step too.
	h.finish("run-2", "done", "Done.\n```json\n{\"status\":\"done\",\"summary\":\"fixed\"}\n```")
	eng.Tick(ctx)
	h.finish("run-3", "done", "```json\n{\"status\": \"done\"}\n```")
	eng.Tick(ctx)
	got := mustRun(t, st, r.ID)
	if got.Status != store.WorkflowRunDone || got.EndedAt == nil {
		t.Fatalf("final run = %+v", got)
	}
	steps, _ := st.ListWorkflowSteps(r.ID)
	if len(steps) != 3 || steps[1].Summary != "fixed" {
		t.Fatalf("steps = %+v", steps)
	}
	// Each step is its own chat on the run's one task.
	if steps[0].ChatID == steps[1].ChatID || steps[1].ChatID == steps[2].ChatID {
		t.Fatalf("steps share a chat: %+v", steps)
	}
}

func TestPipeline_FailedStep_RetriedAlone(t *testing.T) {
	t.Parallel()
	st, h, wf := newEnv(t, threeSteps)
	eng := New(st, h)
	ctx := context.Background()
	r, err := eng.Start(ctx, wf, "x", OriginHuman, 0)
	if err != nil {
		t.Fatal(err)
	}
	h.handoff("run-1", r.TaskID, store.HandoffDelivered, "ok")
	h.finish("run-1", "done", "")
	eng.Tick(ctx)
	// Step 2 stops without a handoff: the run fails there (stop on first failure).
	h.finish("run-2", "done", "I think it works.")
	eng.Tick(ctx)
	got := mustRun(t, st, r.ID)
	if got.Status != store.WorkflowRunFailed || got.CurrentStep != 1 || !strings.Contains(got.Error, "without a handoff") {
		t.Fatalf("failed run = %+v", got)
	}
	if len(h.starts) != 2 {
		t.Fatalf("a step started after the failure: %q", h.starts)
	}
	if _, err := eng.Retry(ctx, r.ID); err != nil {
		t.Fatalf("Retry: %v", err)
	}
	if len(h.starts) != 3 || !strings.HasPrefix(h.starts[2], "builder: ") {
		t.Fatalf("retry started %q, want the implement step again", h.starts)
	}
	h.handoff("run-3", r.TaskID, store.HandoffDelivered, "now")
	h.finish("run-3", "done", "")
	eng.Tick(ctx)
	h.handoff("run-4", r.TaskID, store.HandoffDelivered, "valid")
	h.finish("run-4", "done", "")
	eng.Tick(ctx)
	if got := mustRun(t, st, r.ID); got.Status != store.WorkflowRunDone {
		t.Fatalf("after retry run = %+v", got)
	}
	steps, _ := st.ListWorkflowSteps(r.ID)
	var attempts []string
	for _, s := range steps {
		attempts = append(attempts, fmt.Sprintf("%s#%d:%s", s.StepID, s.Attempt, s.Status))
	}
	if strings.Join(attempts, " ") != "research#1:done implement#1:failed implement#2:done validate#1:done" {
		t.Fatalf("history = %v", attempts)
	}
	if _, err := eng.Retry(ctx, r.ID); err != ErrNotRetryable {
		t.Fatalf("retry of a done run: %v", err)
	}
}

func TestPipeline_ResumesAfterRestart(t *testing.T) {
	t.Parallel()
	st, h, wf := newEnv(t, threeSteps)
	ctx := context.Background()
	first := New(st, h)
	r, err := first.Start(ctx, wf, "x", OriginHuman, 0)
	if err != nil {
		t.Fatal(err)
	}
	// The daemon stops while step 1 runs; it finishes with a handoff while
	// no engine is up. A new engine (a restart) picks the run up.
	h.handoff("run-1", r.TaskID, store.HandoffDelivered, "found it")
	h.finish("run-1", "done", "")
	second := New(st, h)
	second.Tick(ctx)
	if got := mustRun(t, st, r.ID); got.CurrentStep != 1 || len(h.starts) != 2 {
		t.Fatalf("after restart: run=%+v starts=%d", got, len(h.starts))
	}

	// An interrupted run waits for auto-resume, which continues in the same
	// chat; the step follows the chat's newest run.
	clock := time.Now()
	second.SetClock(func() time.Time { return clock })
	h.finish("run-2", "interrupted", "")
	second.Tick(ctx)
	if got := mustRun(t, st, r.ID); got.Status != store.WorkflowRunRunning || got.CurrentStep != 1 {
		t.Fatalf("interrupted step settled at once: %+v", got)
	}
	steps, _ := st.ListWorkflowSteps(r.ID)
	if _, err := st.CreateRun(store.Run{ID: "resumed", TaskID: r.TaskID, ChatID: steps[1].ChatID, Provider: "glm", Prompt: "continue", Status: "running", StartedAt: time.Now().Add(time.Second)}); err != nil {
		t.Fatal(err)
	}
	h.handoff("resumed", r.TaskID, store.HandoffDelivered, "done after resume")
	h.finish("resumed", "done", "")
	clock = clock.Add(time.Hour)
	second.Tick(ctx)
	if got := mustRun(t, st, r.ID); got.CurrentStep != 2 {
		t.Fatalf("resumed step not settled: %+v", got)
	}

	// A restart between a step's chat and its run starts the run once.
	h2 := &fakeHost{t: t, st: st, final: map[string]string{}, n: 100}
	third := New(st, h2)
	wfID := wf.ID
	r3, err := st.CreateWorkflowRun(store.WorkflowRun{WorkflowID: &wfID, WorkspaceID: wf.WorkspaceID, Name: wf.Name, Definition: wf.Definition, Origin: OriginHuman})
	if err != nil {
		t.Fatal(err)
	}
	taskID, _ := h2.CreateTask(ctx, wf.WorkspaceID, "t", "git")
	_ = st.SetWorkflowRunTask(r3.ID, taskID)
	half, _ := st.InsertWorkflowStep(r3.ID, 0, "research")
	chatID, _ := h2.NewChat(taskID, "step")
	_ = st.SetWorkflowStepChat(half.ID, chatID)
	third.Tick(ctx)
	third.Tick(ctx)
	if len(h2.starts) != 1 {
		t.Fatalf("restart started the step %d times: %q", len(h2.starts), h2.starts)
	}
	if cur, _ := st.LatestWorkflowStep(r3.ID, 0); cur.Status != store.WorkflowStepRunning || cur.ChatID != chatID || cur.Attempt != 1 {
		t.Fatalf("resumed attempt = %+v", cur)
	}
}

func TestPipeline_StartFailure_And_Continue(t *testing.T) {
	t.Parallel()
	st, h, wf := newEnv(t, `
name: tolerant
steps:
  - id: lint
    profile: missing
    brief: lint
    onFailure: continue
  - id: build
    profile: builder
    brief: build
`)
	h.failOn = "missing"
	eng := New(st, h)
	r, err := eng.Start(context.Background(), wf, "", OriginHuman, 0)
	if err != nil {
		t.Fatal(err)
	}
	if r.CurrentStep != 1 || len(h.starts) != 1 || !strings.HasPrefix(h.starts[0], "builder: ") {
		t.Fatalf("run=%+v starts=%q", r, h.starts)
	}
	steps, _ := st.ListWorkflowSteps(r.ID)
	if steps[0].Status != store.WorkflowStepFailed || !strings.Contains(steps[0].Note, "not available") {
		t.Fatalf("lint step = %+v", steps[0])
	}
	if got, err := eng.Stop(r.ID, ""); err != nil || got.Status != store.WorkflowRunStopped {
		t.Fatalf("Stop: %+v %v", got, err)
	}
}

func TestDefinition_LinearOnly(t *testing.T) {
	t.Parallel()
	base := "name: w\nsteps:\n  - {id: a, profile: p, brief: x}\n  - {id: b, profile: p, brief: y}\n"
	for name, tc := range map[string]struct{ text, want string }{
		"condition": {base + "edges:\n  - {from: a, to: b, when: pass}\n", "conditions are not supported"},
		"loop":      {base + "edges:\n  - {from: b, to: a}\n", "loops are not supported"},
		"group":     {"name: w\nsteps:\n  - {id: a, profile: p, brief: x, group: g}\n", "parallel groups"},
		"unknown":   {base + "retries: 3\n", "field retries not found"},
		"field":     {"name: w\nsteps:\n  - {id: a, profile: p, brief: \"{{.Nope}}\"}\n", "brief"},
		"dup":       {"name: w\nsteps:\n  - {id: a, profile: p, brief: x}\n  - {id: a, profile: p, brief: x}\n", "used twice"},
		"expect":    {"name: w\nsteps:\n  - {id: a, profile: p, brief: x, expect: vibes}\n", "expect must be"},
	} {
		if _, err := Parse(tc.text); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %v, want %q", name, err, tc.want)
		}
	}
	d, err := Parse(base + "edges:\n  - {from: a, to: b}\n")
	if err != nil || d.Steps[0].Expect != ExpectHandoff || d.Steps[0].OnFailure != OnFailureStop || d.Worktree != "git" {
		t.Fatalf("chain: %+v %v", d, err)
	}
}
