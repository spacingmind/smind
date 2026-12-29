package store

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Workflow is the Human's definition of a multi-step process (#1294,
// Discussion #1150): Definition is the JSON of the graph model that the
// internal/workflow package parses and validates.
type Workflow struct {
	ID          int64     `json:"id"`
	WorkspaceID int64     `json:"workspaceId"`
	Name        string    `json:"name"`
	Definition  string    `json:"definition"`
	CreatedAt   time.Time `json:"createdAt"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

// Workflow run states.
const (
	WorkflowRunRunning = "running"
	WorkflowRunDone    = "done"
	WorkflowRunFailed  = "failed"
	WorkflowRunStopped = "stopped"
)

// Workflow step states. A step is "starting" between its row and its run.
const (
	WorkflowStepStarting = "starting"
	WorkflowStepRunning  = "running"
	WorkflowStepDone     = "done"
	WorkflowStepFailed   = "failed"
	WorkflowStepStopped  = "stopped"
)

// WorkflowRun is one execution of a workflow. Definition is a snapshot taken
// at start, so editing the workflow never changes a run under way. TaskID is
// the run's task: each step is a chat on it.
type WorkflowRun struct {
	ID                int64      `json:"id"`
	WorkflowID        *int64     `json:"workflowId,omitempty"`
	WorkspaceID       int64      `json:"workspaceId"`
	Name              string     `json:"name"`
	Definition        string     `json:"definition"`
	Input             string     `json:"input"`
	Status            string     `json:"status"`
	CurrentStep       int        `json:"currentStep"`
	TaskID            int64      `json:"taskId"`
	Origin            string     `json:"origin"`
	AutomationAuditID *int64     `json:"automationAuditId,omitempty"`
	Error             string     `json:"error,omitempty"`
	StartedAt         time.Time  `json:"startedAt"`
	EndedAt           *time.Time `json:"endedAt,omitempty"`
}

// WorkflowStep is one attempt at one step of a run.
type WorkflowStep struct {
	ID         int64      `json:"id"`
	RunID      int64      `json:"runId"`
	StepIndex  int        `json:"stepIndex"`
	StepID     string     `json:"stepId"`
	Attempt    int        `json:"attempt"`
	Status     string     `json:"status"`
	ChatID     int64      `json:"chatId"`
	AgentRunID string     `json:"agentRunId"`
	Summary    string     `json:"summary,omitempty"`
	Note       string     `json:"note,omitempty"`
	StartedAt  time.Time  `json:"startedAt"`
	EndedAt    *time.Time `json:"endedAt,omitempty"`
}

// ErrWorkflowNotFound is returned for an unknown workflow, run or step.
var ErrWorkflowNotFound = errors.New("workflow not found")

// SaveWorkflow creates the workspace's workflow called name, or replaces the
// definition of the one that exists. Running runs keep their snapshot.
func (s *Store) SaveWorkflow(workspaceID int64, name, definition string) (Workflow, bool, error) {
	now := time.Now().UTC()
	var id int64
	err := s.db.QueryRow(`SELECT id FROM workflows WHERE workspace_id = ? AND name = ?`, workspaceID, name).Scan(&id)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		res, err := s.db.Exec(`INSERT INTO workflows (workspace_id, name, definition, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`,
			workspaceID, name, definition, now, now)
		if err != nil {
			return Workflow{}, false, fmt.Errorf("create workflow: %w", err)
		}
		id, _ = res.LastInsertId()
		w, err := s.GetWorkflow(id)
		return w, true, err
	case err != nil:
		return Workflow{}, false, fmt.Errorf("find workflow: %w", err)
	}
	if _, err := s.db.Exec(`UPDATE workflows SET definition = ?, updated_at = ? WHERE id = ?`, definition, now, id); err != nil {
		return Workflow{}, false, fmt.Errorf("update workflow: %w", err)
	}
	w, err := s.GetWorkflow(id)
	return w, false, err
}

const workflowColumns = `id, workspace_id, name, definition, created_at, updated_at`

func scanWorkflow(sc interface{ Scan(...any) error }) (Workflow, error) {
	var w Workflow
	err := sc.Scan(&w.ID, &w.WorkspaceID, &w.Name, &w.Definition, &w.CreatedAt, &w.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Workflow{}, ErrWorkflowNotFound
	}
	return w, err
}

// GetWorkflow returns workflow id.
func (s *Store) GetWorkflow(id int64) (Workflow, error) {
	return scanWorkflow(s.db.QueryRow(`SELECT `+workflowColumns+` FROM workflows WHERE id = ?`, id))
}

// GetWorkflowByName returns the workspace's workflow called name.
func (s *Store) GetWorkflowByName(workspaceID int64, name string) (Workflow, error) {
	return scanWorkflow(s.db.QueryRow(`SELECT `+workflowColumns+` FROM workflows WHERE workspace_id = ? AND name = ?`, workspaceID, name))
}

// ListWorkflows returns the workflows of a workspace (all when 0), by name.
func (s *Store) ListWorkflows(workspaceID int64) ([]Workflow, error) {
	q := `SELECT ` + workflowColumns + ` FROM workflows`
	var args []any
	if workspaceID > 0 {
		q += ` WHERE workspace_id = ?`
		args = append(args, workspaceID)
	}
	rows, err := s.db.Query(q+` ORDER BY workspace_id, name`, args...)
	if err != nil {
		return nil, fmt.Errorf("list workflows: %w", err)
	}
	defer rows.Close()
	var out []Workflow
	for rows.Next() {
		w, err := scanWorkflow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

// DeleteWorkflow removes a workflow; its runs stay, with workflow_id unset.
func (s *Store) DeleteWorkflow(id int64) error {
	res, err := s.db.Exec(`DELETE FROM workflows WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("delete workflow: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrWorkflowNotFound
	}
	return nil
}

// CreateWorkflowRun stores a new running run at step 0.
func (s *Store) CreateWorkflowRun(r WorkflowRun) (WorkflowRun, error) {
	if r.StartedAt.IsZero() {
		r.StartedAt = time.Now().UTC()
	}
	var wf, audit any
	if r.WorkflowID != nil {
		wf = *r.WorkflowID
	}
	if r.AutomationAuditID != nil {
		audit = *r.AutomationAuditID
	}
	res, err := s.db.Exec(`INSERT INTO workflow_runs (workflow_id, workspace_id, name, definition, input, status, current_step, task_id, origin, automation_audit_id, started_at)
		VALUES (?, ?, ?, ?, ?, ?, 0, ?, ?, ?, ?)`,
		wf, r.WorkspaceID, r.Name, r.Definition, r.Input, WorkflowRunRunning, nullID(r.TaskID), r.Origin, audit, r.StartedAt)
	if err != nil {
		return WorkflowRun{}, fmt.Errorf("create workflow run: %w", err)
	}
	id, _ := res.LastInsertId()
	return s.GetWorkflowRun(id)
}

const workflowRunColumns = `id, workflow_id, workspace_id, name, definition, input, status, current_step, task_id, origin, automation_audit_id, error, started_at, ended_at`

func scanWorkflowRun(sc interface{ Scan(...any) error }) (WorkflowRun, error) {
	var (
		r            WorkflowRun
		wf, task, au sql.NullInt64
		ended        sql.NullTime
	)
	err := sc.Scan(&r.ID, &wf, &r.WorkspaceID, &r.Name, &r.Definition, &r.Input, &r.Status, &r.CurrentStep, &task, &r.Origin, &au, &r.Error, &r.StartedAt, &ended)
	if errors.Is(err, sql.ErrNoRows) {
		return WorkflowRun{}, ErrWorkflowNotFound
	}
	if err != nil {
		return WorkflowRun{}, err
	}
	if wf.Valid {
		r.WorkflowID = &wf.Int64
	}
	if au.Valid {
		r.AutomationAuditID = &au.Int64
	}
	r.TaskID = task.Int64
	r.EndedAt = nullTimeToPtr(ended)
	return r, nil
}

// GetWorkflowRun returns run id.
func (s *Store) GetWorkflowRun(id int64) (WorkflowRun, error) {
	return scanWorkflowRun(s.db.QueryRow(`SELECT `+workflowRunColumns+` FROM workflow_runs WHERE id = ?`, id))
}

// WorkflowRunByTask returns the run whose task is taskID.
func (s *Store) WorkflowRunByTask(taskID int64) (WorkflowRun, error) {
	return scanWorkflowRun(s.db.QueryRow(`SELECT `+workflowRunColumns+` FROM workflow_runs WHERE task_id = ? ORDER BY id DESC LIMIT 1`, taskID))
}

// WorkflowRunInTaskTree reports whether taskID, or one of its ancestors, is
// a workflow run's task: an agent inside a workflow run may not start another
// workflow (workflow_start), so runs cannot start runs.
func (s *Store) WorkflowRunInTaskTree(taskID int64) (bool, error) {
	var n int
	err := s.db.QueryRow(`WITH RECURSIVE up(id, depth) AS (
			SELECT id, 0 FROM tasks WHERE id = ?
			UNION ALL
			SELECT t.parent_task_id, up.depth + 1 FROM tasks t JOIN up ON t.id = up.id
			WHERE t.parent_task_id IS NOT NULL AND up.depth < 10000
		)
		SELECT COUNT(*) FROM up JOIN workflow_runs r ON r.task_id = up.id`, taskID).Scan(&n)
	if err != nil {
		return false, fmt.Errorf("workflow run in task tree of %d: %w", taskID, err)
	}
	return n > 0, nil
}

// WorkflowRunFilter narrows ListWorkflowRuns; zero fields match all.
type WorkflowRunFilter struct {
	WorkspaceID int64  `json:"workspaceId"`
	WorkflowID  int64  `json:"workflowId"`
	Status      string `json:"status"`
	Limit       int    `json:"limit"`
}

// ListWorkflowRuns returns runs, newest first.
func (s *Store) ListWorkflowRuns(f WorkflowRunFilter) ([]WorkflowRun, error) {
	var where []string
	var args []any
	if f.WorkspaceID > 0 {
		where, args = append(where, "workspace_id = ?"), append(args, f.WorkspaceID)
	}
	if f.WorkflowID > 0 {
		where, args = append(where, "workflow_id = ?"), append(args, f.WorkflowID)
	}
	if f.Status != "" {
		where, args = append(where, "status = ?"), append(args, f.Status)
	}
	q := `SELECT ` + workflowRunColumns + ` FROM workflow_runs`
	if len(where) > 0 {
		q += ` WHERE ` + strings.Join(where, " AND ")
	}
	q += ` ORDER BY id DESC`
	if f.Limit > 0 {
		q += fmt.Sprintf(` LIMIT %d`, f.Limit)
	}
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, fmt.Errorf("list workflow runs: %w", err)
	}
	defer rows.Close()
	var out []WorkflowRun
	for rows.Next() {
		r, err := scanWorkflowRun(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// SetWorkflowRunTask records the run's task.
func (s *Store) SetWorkflowRunTask(id, taskID int64) error {
	_, err := s.db.Exec(`UPDATE workflow_runs SET task_id = ? WHERE id = ?`, taskID, id)
	return err
}

// SetWorkflowRunState moves a run to status at step current. ended is set
// for a final state and cleared for running.
func (s *Store) SetWorkflowRunState(id int64, status string, current int, errText string) error {
	var ended any
	if status != WorkflowRunRunning {
		ended = time.Now().UTC()
	}
	res, err := s.db.Exec(`UPDATE workflow_runs SET status = ?, current_step = ?, error = ?, ended_at = ? WHERE id = ?`, status, current, errText, ended, id)
	if err != nil {
		return fmt.Errorf("update workflow run: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrWorkflowNotFound
	}
	return nil
}

// InsertWorkflowStep stores a new attempt (status starting) and returns it.
func (s *Store) InsertWorkflowStep(runID int64, index int, stepID string) (WorkflowStep, error) {
	var attempt int
	if err := s.db.QueryRow(`SELECT COALESCE(MAX(attempt), 0) + 1 FROM workflow_steps WHERE run_id = ? AND step_index = ?`, runID, index).Scan(&attempt); err != nil {
		return WorkflowStep{}, fmt.Errorf("next attempt: %w", err)
	}
	res, err := s.db.Exec(`INSERT INTO workflow_steps (run_id, step_index, step_id, attempt, status, started_at) VALUES (?, ?, ?, ?, ?, ?)`,
		runID, index, stepID, attempt, WorkflowStepStarting, time.Now().UTC())
	if err != nil {
		return WorkflowStep{}, fmt.Errorf("insert workflow step: %w", err)
	}
	id, _ := res.LastInsertId()
	return s.getWorkflowStep(id)
}

// SetWorkflowStepChat records the chat a step's attempt runs in.
func (s *Store) SetWorkflowStepChat(id, chatID int64) error {
	_, err := s.db.Exec(`UPDATE workflow_steps SET chat_id = ? WHERE id = ?`, chatID, id)
	return err
}

// SetWorkflowStepRun records the started run and marks the attempt running.
func (s *Store) SetWorkflowStepRun(id int64, runID string) error {
	_, err := s.db.Exec(`UPDATE workflow_steps SET agent_run_id = ?, status = ? WHERE id = ?`, runID, WorkflowStepRunning, id)
	return err
}

// FinishWorkflowStep settles an attempt.
func (s *Store) FinishWorkflowStep(id int64, status, runID, summary, note string) error {
	_, err := s.db.Exec(`UPDATE workflow_steps SET status = ?, agent_run_id = CASE WHEN ? = '' THEN agent_run_id ELSE ? END, summary = ?, note = ?, ended_at = ? WHERE id = ?`,
		status, runID, runID, summary, note, time.Now().UTC(), id)
	return err
}

const workflowStepColumns = `id, run_id, step_index, step_id, attempt, status, chat_id, agent_run_id, summary, note, started_at, ended_at`

func scanWorkflowStep(sc interface{ Scan(...any) error }) (WorkflowStep, error) {
	var st WorkflowStep
	var ended sql.NullTime
	err := sc.Scan(&st.ID, &st.RunID, &st.StepIndex, &st.StepID, &st.Attempt, &st.Status, &st.ChatID, &st.AgentRunID, &st.Summary, &st.Note, &st.StartedAt, &ended)
	if errors.Is(err, sql.ErrNoRows) {
		return WorkflowStep{}, ErrWorkflowNotFound
	}
	st.EndedAt = nullTimeToPtr(ended)
	return st, err
}

func (s *Store) getWorkflowStep(id int64) (WorkflowStep, error) {
	return scanWorkflowStep(s.db.QueryRow(`SELECT `+workflowStepColumns+` FROM workflow_steps WHERE id = ?`, id))
}

// LatestWorkflowStep returns the newest attempt at step index of a run.
func (s *Store) LatestWorkflowStep(runID int64, index int) (WorkflowStep, error) {
	return scanWorkflowStep(s.db.QueryRow(`SELECT `+workflowStepColumns+` FROM workflow_steps WHERE run_id = ? AND step_index = ? ORDER BY attempt DESC LIMIT 1`, runID, index))
}

// ListWorkflowSteps returns every attempt of a run, in order.
func (s *Store) ListWorkflowSteps(runID int64) ([]WorkflowStep, error) {
	rows, err := s.db.Query(`SELECT `+workflowStepColumns+` FROM workflow_steps WHERE run_id = ? ORDER BY step_index, attempt`, runID)
	if err != nil {
		return nil, fmt.Errorf("list workflow steps: %w", err)
	}
	defer rows.Close()
	var out []WorkflowStep
	for rows.Next() {
		st, err := scanWorkflowStep(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, st)
	}
	return out, rows.Err()
}

// RunVerdictStatus returns the verdict status (pass, fail, blocked) recorded
// for a validator run, and false when the run has no verdict.
func (s *Store) RunVerdictStatus(runID string) (string, bool, error) {
	var status string
	err := s.db.QueryRow(`SELECT verdict_status FROM validations WHERE validator_run_id = ? AND verdict_json != '' ORDER BY id DESC LIMIT 1`, runID).Scan(&status)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("verdict of run %s: %w", runID, err)
	}
	return status, true, nil
}
