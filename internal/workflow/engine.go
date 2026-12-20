package workflow

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/spacingmind/smind/internal/runs"
	"github.com/spacingmind/smind/internal/store"
)

// Run origins.
const (
	OriginHuman      = "human"
	OriginAutomation = "automation"
	// OriginAgent is a run an agent started with workflow_start.
	OriginAgent = "agent"
)

// interruptGrace is how long a step waits on an interrupted run before it
// counts as failed, so the opt-in auto-resume after a restart (#1207) can
// continue it in the same chat first.
const interruptGrace = 2 * time.Minute

// Host is what the engine needs from the daemon: tasks, chats and runs
// through the same paths as the RPCs.
type Host interface {
	// CreateTask creates the run's task in the workspace.
	CreateTask(ctx context.Context, workspaceID int64, title, worktree string) (int64, error)
	// NewChat adds a chat to the task for one step attempt.
	NewChat(taskID int64, title string) (int64, error)
	// StartRun starts the step's run in the chat with the named profile.
	StartRun(ctx context.Context, taskID, chatID int64, profile, prompt string) (string, error)
	// FinalText is the run's last agent message ("" when unknown).
	FinalText(runID string) string
	// StopTask stops the task's running runs.
	StopTask(taskID int64, reason string) error
}

// Engine walks running workflow runs. Start, Tick, Retry and Stop are
// serialised.
type Engine struct {
	st   *store.Store
	host Host
	now  func() time.Time
	mu   sync.Mutex
}

// New builds an engine.
func New(st *store.Store, host Host) *Engine {
	return &Engine{st: st, host: host, now: time.Now}
}

// SetClock replaces the clock (tests).
func (e *Engine) SetClock(now func() time.Time) { e.now = now }

// Run ticks every period until ctx is done.
func (e *Engine) Run(ctx context.Context, period time.Duration) {
	t := time.NewTicker(period)
	defer t.Stop()
	for {
		e.Tick(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// ErrNotRetryable is returned when a run has no failed step to retry.
var ErrNotRetryable = errors.New("only a failed or stopped run can be retried")

// Start begins a run of wf: it snapshots the definition, creates the task
// and starts the first step.
func (e *Engine) Start(ctx context.Context, wf store.Workflow, input, origin string, auditID int64) (store.WorkflowRun, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	d, err := FromJSON(wf.Definition)
	if err != nil {
		return store.WorkflowRun{}, err
	}
	if err := d.Validate(); err != nil {
		return store.WorkflowRun{}, fmt.Errorf("workflow %q is no longer valid: %w", wf.Name, err)
	}
	wfID := wf.ID
	r := store.WorkflowRun{WorkflowID: &wfID, WorkspaceID: wf.WorkspaceID, Name: wf.Name, Definition: d.JSON(), Input: input, Origin: origin}
	if auditID > 0 {
		r.AutomationAuditID = &auditID
	}
	r, err = e.st.CreateWorkflowRun(r)
	if err != nil {
		return store.WorkflowRun{}, err
	}
	taskID, err := e.host.CreateTask(ctx, wf.WorkspaceID, fmt.Sprintf("workflow %s #%d", wf.Name, r.ID), d.Worktree)
	if err != nil {
		_ = e.st.SetWorkflowRunState(r.ID, store.WorkflowRunFailed, 0, "could not create the task: "+err.Error())
		out, _ := e.st.GetWorkflowRun(r.ID)
		return out, fmt.Errorf("create task: %w", err)
	}
	if err := e.st.SetWorkflowRunTask(r.ID, taskID); err != nil {
		return store.WorkflowRun{}, err
	}
	r.TaskID = taskID
	e.advance(ctx, r)
	return e.st.GetWorkflowRun(r.ID)
}

// Tick advances every running run once.
func (e *Engine) Tick(ctx context.Context) {
	e.mu.Lock()
	defer e.mu.Unlock()
	active, err := e.st.ListWorkflowRuns(store.WorkflowRunFilter{Status: store.WorkflowRunRunning})
	if err != nil {
		log.Printf("workflow: list runs: %v", err)
		return
	}
	for _, r := range active {
		if ctx.Err() != nil {
			return
		}
		e.advance(ctx, r)
	}
}

// Retry runs the failed (or stopped) step of a finished run again, alone:
// the steps before it keep their results.
func (e *Engine) Retry(ctx context.Context, id int64) (store.WorkflowRun, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	r, err := e.st.GetWorkflowRun(id)
	if err != nil {
		return store.WorkflowRun{}, err
	}
	if r.Status != store.WorkflowRunFailed && r.Status != store.WorkflowRunStopped {
		return r, ErrNotRetryable
	}
	if r.TaskID == 0 {
		return r, fmt.Errorf("run %d has no task to retry in", id)
	}
	d, err := FromJSON(r.Definition)
	if err != nil {
		return r, err
	}
	if err := e.st.SetWorkflowRunState(r.ID, store.WorkflowRunRunning, r.CurrentStep, ""); err != nil {
		return r, err
	}
	r.Status, r.Error = store.WorkflowRunRunning, ""
	e.startStep(ctx, r, d, r.CurrentStep)
	e.advance(ctx, r)
	return e.st.GetWorkflowRun(r.ID)
}

// Stop ends a running run and stops its task's runs.
func (e *Engine) Stop(id int64, reason string) (store.WorkflowRun, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	r, err := e.st.GetWorkflowRun(id)
	if err != nil {
		return store.WorkflowRun{}, err
	}
	if r.Status != store.WorkflowRunRunning {
		return r, fmt.Errorf("run %d is %s, not running", id, r.Status)
	}
	if reason == "" {
		reason = "stopped by the Human"
	}
	if cur, err := e.st.LatestWorkflowStep(r.ID, r.CurrentStep); err == nil && !stepFinished(cur.Status) {
		_ = e.st.FinishWorkflowStep(cur.ID, store.WorkflowStepStopped, "", "", reason)
	}
	if r.TaskID > 0 {
		if err := e.host.StopTask(r.TaskID, reason); err != nil {
			log.Printf("workflow: run %d: stop task %d: %v", r.ID, r.TaskID, err)
		}
	}
	if err := e.st.SetWorkflowRunState(r.ID, store.WorkflowRunStopped, r.CurrentStep, reason); err != nil {
		return r, err
	}
	return e.st.GetWorkflowRun(r.ID)
}

func stepFinished(status string) bool {
	switch status {
	case store.WorkflowStepDone, store.WorkflowStepFailed, store.WorkflowStepStopped:
		return true
	}
	return false
}

func (e *Engine) fail(r store.WorkflowRun, step int, msg string) {
	if err := e.st.SetWorkflowRunState(r.ID, store.WorkflowRunFailed, step, msg); err != nil {
		log.Printf("workflow: run %d: %v", r.ID, err)
	}
}

// advance moves r as far as it can now: it settles the current step when
// its run has ended and starts the next one.
func (e *Engine) advance(ctx context.Context, r store.WorkflowRun) {
	d, err := FromJSON(r.Definition)
	if err != nil {
		e.fail(r, r.CurrentStep, err.Error())
		return
	}
	for i := r.CurrentStep; i < len(d.Steps); {
		cur, err := e.st.LatestWorkflowStep(r.ID, i)
		if errors.Is(err, store.ErrWorkflowNotFound) {
			cur = e.startStep(ctx, r, d, i)
		} else if err != nil {
			log.Printf("workflow: run %d step %d: %v", r.ID, i, err)
			return
		}
		switch cur.Status {
		case store.WorkflowStepStarting:
			cur = e.resumeStart(ctx, r, d, i, cur)
			if cur.Status == store.WorkflowStepStarting {
				return
			}
			if !stepFinished(cur.Status) {
				return
			}
		case store.WorkflowStepRunning:
			settled := e.settle(d.Steps[i], cur)
			if !settled {
				return
			}
			if cur, err = e.st.LatestWorkflowStep(r.ID, i); err != nil {
				return
			}
		}
		switch cur.Status {
		case store.WorkflowStepDone:
		case store.WorkflowStepFailed:
			if d.Steps[i].OnFailure != OnFailureContinue {
				e.fail(r, i, fmt.Sprintf("step %q failed: %s", d.Steps[i].ID, cur.Note))
				return
			}
		case store.WorkflowStepStopped:
			return
		default:
			return
		}
		i++
		if i == len(d.Steps) {
			if err := e.st.SetWorkflowRunState(r.ID, store.WorkflowRunDone, len(d.Steps)-1, ""); err != nil {
				log.Printf("workflow: run %d: %v", r.ID, err)
			}
			return
		}
		if err := e.st.SetWorkflowRunState(r.ID, store.WorkflowRunRunning, i, ""); err != nil {
			log.Printf("workflow: run %d: %v", r.ID, err)
			return
		}
		r.CurrentStep = i
	}
}

// startStep records a new attempt at step i and starts it.
func (e *Engine) startStep(ctx context.Context, r store.WorkflowRun, d Definition, i int) store.WorkflowStep {
	st, err := e.st.InsertWorkflowStep(r.ID, i, d.Steps[i].ID)
	if err != nil {
		log.Printf("workflow: run %d step %d: %v", r.ID, i, err)
		return store.WorkflowStep{Status: store.WorkflowStepStarting}
	}
	return e.resumeStart(ctx, r, d, i, st)
}

// resumeStart finishes starting attempt st: it creates the chat if the
// attempt has none, and starts the run unless the chat already has one (a
// restart between the run's start and its record).
func (e *Engine) resumeStart(ctx context.Context, r store.WorkflowRun, d Definition, i int, st store.WorkflowStep) store.WorkflowStep {
	failStart := func(msg string) store.WorkflowStep {
		_ = e.st.FinishWorkflowStep(st.ID, store.WorkflowStepFailed, "", "", msg)
		st.Status, st.Note = store.WorkflowStepFailed, msg
		return st
	}
	step := d.Steps[i]
	if st.ChatID == 0 {
		chatID, err := e.host.NewChat(r.TaskID, fmt.Sprintf("step %d/%d %s (attempt %d)", i+1, len(d.Steps), step.ID, st.Attempt))
		if err != nil {
			return failStart("could not create the step's chat: " + err.Error())
		}
		if err := e.st.SetWorkflowStepChat(st.ID, chatID); err != nil {
			return failStart(err.Error())
		}
		st.ChatID = chatID
	} else if run, ok, err := e.st.LatestRunForChat(st.ChatID); err == nil && ok {
		_ = e.st.SetWorkflowStepRun(st.ID, run.ID)
		st.Status, st.AgentRunID = store.WorkflowStepRunning, run.ID
		return st
	}
	prompt, err := e.prompt(r, d, i)
	if err != nil {
		return failStart(err.Error())
	}
	runID, err := e.host.StartRun(ctx, r.TaskID, st.ChatID, step.Profile, prompt)
	if err != nil {
		return failStart("could not start the step: " + err.Error())
	}
	if err := e.st.SetWorkflowStepRun(st.ID, runID); err != nil {
		log.Printf("workflow: run %d step %d: %v", r.ID, i, err)
	}
	st.Status, st.AgentRunID = store.WorkflowStepRunning, runID
	return st
}

func (e *Engine) prompt(r store.WorkflowRun, d Definition, i int) (string, error) {
	data := BriefData{Workflow: d.Name, Input: r.Input, Step: d.Steps[i].ID, Index: i + 1, Count: len(d.Steps)}
	if i > 0 {
		data.Prev.ID = d.Steps[i-1].ID
		if prev, err := e.st.LatestWorkflowStep(r.ID, i-1); err == nil {
			data.Prev.Summary = prev.Summary
		}
	}
	brief, err := d.RenderBrief(i, data)
	if err != nil {
		return "", err
	}
	settle := "End the step with handoff_submit (or a fenced json handoff with status done, blocked or failed); a step that ends without one fails."
	if d.Steps[i].Expect == ExpectVerdict {
		settle = "The step settles on your validation verdict; a step that ends without one fails."
	}
	return fmt.Sprintf("[Workflow %q, step %d of %d (%s). %s]\n\n%s", d.Name, i+1, len(d.Steps), d.Steps[i].ID, settle, brief), nil
}

// settle looks at the step's chat. It returns false while the step's run is
// still going (or may be resumed), and true once it recorded the outcome.
func (e *Engine) settle(step Step, st store.WorkflowStep) bool {
	run, ok, err := e.st.LatestRunForChat(st.ChatID)
	if err != nil || !ok {
		return false
	}
	switch run.Status {
	case "running", "waiting_permission", "queued", "starting":
		return false
	case "interrupted":
		if run.FinishedAt == nil || e.now().Sub(*run.FinishedAt) < interruptGrace {
			return false
		}
	}
	status, summary, note := e.outcome(step, run)
	if err := e.st.FinishWorkflowStep(st.ID, status, run.ID, summary, note); err != nil {
		log.Printf("workflow: step %d: %v", st.ID, err)
		return false
	}
	return true
}

// outcome reads what settles a step (#1207): a handoff_submit row or a
// fenced json handoff, or for expect: verdict a validation verdict.
// jsonHandoffDone is the status of a fenced json handoff that delivered.
const jsonHandoffDone = "done"

func (e *Engine) outcome(step Step, run store.Run) (status, summary, note string) {
	if step.Expect == ExpectVerdict {
		v, ok, err := e.st.RunVerdictStatus(run.ID)
		switch {
		case err != nil:
			return store.WorkflowStepFailed, "", err.Error()
		case !ok:
			return store.WorkflowStepFailed, "", fmt.Sprintf("the run ended (%s) without a validation verdict", run.Status)
		case v == "pass":
			return store.WorkflowStepDone, "verdict pass", ""
		default:
			return store.WorkflowStepFailed, "", "verdict " + v
		}
	}
	if h, err := e.st.GetRunHandoff(run.ID); err == nil {
		if h.Outcome == store.HandoffDelivered {
			return store.WorkflowStepDone, h.Summary, ""
		}
		return store.WorkflowStepFailed, h.Summary, fmt.Sprintf("handoff %s: %s", h.Outcome, oneLine(h.Summary))
	}
	if st, sum, ok := runs.ParseJSONHandoff(e.host.FinalText(run.ID)); ok {
		if st == jsonHandoffDone {
			return store.WorkflowStepDone, sum, ""
		}
		return store.WorkflowStepFailed, sum, fmt.Sprintf("handoff %s: %s", st, oneLine(sum))
	}
	return store.WorkflowStepFailed, "", fmt.Sprintf("the run ended (%s) without a handoff", run.Status)
}

func oneLine(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > 200 {
		s = s[:200] + "..."
	}
	return s
}
