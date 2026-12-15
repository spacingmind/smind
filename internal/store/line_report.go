package store

import (
	"database/sql"
	"fmt"
	"strings"
	"time"
)

// LineReportFilter narrows the store rows loaded for `smind line report` (#1433).
// Since is inclusive and Until is exclusive. WorkspaceID nil means all workspaces.
type LineReportFilter struct {
	WorkspaceID *int64
	Since       *time.Time
	Until       *time.Time
}

// LineRunRow is the minimal run projection needed by the line report.
type LineRunRow struct {
	ID            string
	TaskID        int64
	WorkspaceID   int64
	ProfileID     int64
	Provider      string
	Status        string
	Origin        string
	StartedAt     time.Time
	FinishedAt    *time.Time
	FailureKind   string
	StopReason    string
	BaseSHA       *string
	HeadSHA       *string
	TaskCreatedAt time.Time
	ParentTaskID  int64
}

// LineContractRow is one validation_contracts row in the window.
type LineContractRow struct {
	ID            int64
	TaskID        int64
	Version       int
	CreatedAt     time.Time
	TaskCreatedAt time.Time
}

// LineHandoffRow is one run_handoffs row in the window.
type LineHandoffRow struct {
	RunID         string
	TaskID        int64
	Outcome       string
	SubmittedAt   time.Time
	ReviewOutcome string
	ReviewedAt    *time.Time
}

// LineGateRow is one handoff_gates row in the window.
type LineGateRow struct {
	TaskID     int64
	SHA        string
	State      string
	DurationMs int64
	CreatedAt  time.Time
}

// LineValidationRow is one validations row in the window.
type LineValidationRow struct {
	ID               int64
	TaskID           int64
	ValidatorProfile string
	CommitSHA        string
	CIState          string
	VerdictStatus    string
	ScopeViolation   bool
	CreatedAt        time.Time
	FinishedAt       *time.Time
}

// LinePRStateRow is one cached task_pr_state row.
type LinePRStateRow struct {
	TaskID    int64
	Snapshot  string
	FetchedAt *time.Time
}

// LinePRWatchEventRow is one cached pr_watch_events row.
type LinePRWatchEventRow struct {
	TaskID    int64
	Event     string
	HeadSHA   string
	CreatedAt time.Time
}

// LinePermissionAnswerRow is one human permission answer from permission_policy_audit.
type LinePermissionAnswerRow struct {
	TaskID    int64
	RunID     string
	Decision  string
	CreatedAt time.Time
}

// LineManualEnqueueRow is one human manual enqueue record from the event journal or inbox.
type LineManualEnqueueRow struct {
	TaskID    int64
	Kind      string
	CreatedAt time.Time
}

// LineProfileRow is the minimal agent_profiles projection for seat labeling.
type LineProfileRow struct {
	ID                 int64
	Name               string
	Provider           string
	OrchestrationTools bool
	ChildPolicy        string
}

// LineReportData holds every stored table slice needed to compute a line report
// in memory with a fixed number of bulk SQL queries (no N+1, no network).
type LineReportData struct {
	Runs              []LineRunRow
	Contracts         []LineContractRow
	Handoffs          []LineHandoffRow
	Gates             []LineGateRow
	Validations       []LineValidationRow
	PRStates          []LinePRStateRow
	PRWatchEvents     []LinePRWatchEventRow
	PermissionAnswers []LinePermissionAnswerRow
	ManualEnqueues    []LineManualEnqueueRow
	Profiles          []LineProfileRow
}

// LoadLineReportData loads all stored facts for f in a fixed set of bulk SQL queries.
func (s *Store) LoadLineReportData(f LineReportFilter) (LineReportData, error) {
	var data LineReportData
	var err error

	if data.Profiles, err = s.loadLineProfiles(); err != nil {
		return LineReportData{}, err
	}
	if data.Runs, err = s.loadLineRuns(f); err != nil {
		return LineReportData{}, err
	}
	if data.Contracts, err = s.loadLineContracts(f); err != nil {
		return LineReportData{}, err
	}
	if data.Handoffs, err = s.loadLineHandoffs(f); err != nil {
		return LineReportData{}, err
	}
	if data.Gates, err = s.loadLineGates(f); err != nil {
		return LineReportData{}, err
	}
	if data.Validations, err = s.loadLineValidations(f); err != nil {
		return LineReportData{}, err
	}
	if data.PRStates, err = s.loadLinePRStates(f); err != nil {
		return LineReportData{}, err
	}
	if data.PRWatchEvents, err = s.loadLinePRWatchEvents(f); err != nil {
		return LineReportData{}, err
	}
	if data.PermissionAnswers, err = s.loadLinePermissionAnswers(f); err != nil {
		return LineReportData{}, err
	}
	if data.ManualEnqueues, err = s.loadLineManualEnqueues(f); err != nil {
		return LineReportData{}, err
	}
	return data, nil
}

func lineTimeWorkspaceWhere(wsCol, tsCol string, f LineReportFilter, extra ...string) (string, []any) {
	conds := append([]string(nil), extra...)
	var args []any
	if f.WorkspaceID != nil {
		conds = append(conds, wsCol+" = ?")
		args = append(args, *f.WorkspaceID)
	}
	if f.Since != nil && tsCol != "" {
		conds = append(conds, tsCol+" >= ?")
		args = append(args, f.Since.UTC())
	}
	if f.Until != nil && tsCol != "" {
		conds = append(conds, tsCol+" < ?")
		args = append(args, f.Until.UTC())
	}
	if len(conds) == 0 {
		return "", args
	}
	return " WHERE " + strings.Join(conds, " AND "), args
}

func (s *Store) loadLineProfiles() ([]LineProfileRow, error) {
	rows, err := s.db.Query(`SELECT id, name, provider, COALESCE(orchestration_tools, 0), child_policy FROM agent_profiles`)
	if err != nil {
		return nil, fmt.Errorf("line report profiles: %w", err)
	}
	defer rows.Close()
	var out []LineProfileRow
	for rows.Next() {
		var r LineProfileRow
		var orch int
		if err := rows.Scan(&r.ID, &r.Name, &r.Provider, &orch, &r.ChildPolicy); err != nil {
			return nil, fmt.Errorf("scan line profile: %w", err)
		}
		r.OrchestrationTools = orch != 0
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) loadLineRuns(f LineReportFilter) ([]LineRunRow, error) {
	where, args := lineTimeWorkspaceWhere("t.workspace_id", "r.started_at", f, "r.purpose = 'user'")
	rows, err := s.db.Query(
		`SELECT r.id, r.task_id, t.workspace_id, COALESCE(r.profile_id, 0), r.provider, r.status,
		        r.origin, r.started_at, r.finished_at, r.failure_kind, r.stop_reason,
		        r.base_sha, r.head_sha, t.created_at, COALESCE(t.parent_task_id, 0)
		 FROM runs r
		 JOIN tasks t ON t.id = r.task_id`+where+`
		 ORDER BY r.started_at ASC, r.id ASC`, args...)
	if err != nil {
		return nil, fmt.Errorf("line report runs: %w", err)
	}
	defer rows.Close()
	var out []LineRunRow
	for rows.Next() {
		var r LineRunRow
		var finished sql.NullTime
		var baseSHA, headSHA sql.NullString
		if err := rows.Scan(&r.ID, &r.TaskID, &r.WorkspaceID, &r.ProfileID, &r.Provider, &r.Status,
			&r.Origin, &r.StartedAt, &finished, &r.FailureKind, &r.StopReason,
			&baseSHA, &headSHA, &r.TaskCreatedAt, &r.ParentTaskID); err != nil {
			return nil, fmt.Errorf("scan line run: %w", err)
		}
		r.FinishedAt = nullToTimePtr(finished)
		r.BaseSHA = nullToStringPtr(baseSHA)
		r.HeadSHA = nullToStringPtr(headSHA)
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) loadLineContracts(f LineReportFilter) ([]LineContractRow, error) {
	where, args := lineTimeWorkspaceWhere("t.workspace_id", "c.created_at", f)
	rows, err := s.db.Query(
		`SELECT c.id, c.task_id, c.version, c.created_at, t.created_at
		 FROM validation_contracts c
		 JOIN tasks t ON t.id = c.task_id`+where+`
		 ORDER BY c.task_id ASC, c.version ASC, c.id ASC`, args...)
	if err != nil {
		return nil, fmt.Errorf("line report contracts: %w", err)
	}
	defer rows.Close()
	var out []LineContractRow
	for rows.Next() {
		var r LineContractRow
		if err := rows.Scan(&r.ID, &r.TaskID, &r.Version, &r.CreatedAt, &r.TaskCreatedAt); err != nil {
			return nil, fmt.Errorf("scan line contract: %w", err)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) loadLineHandoffs(f LineReportFilter) ([]LineHandoffRow, error) {
	where, args := lineTimeWorkspaceWhere("t.workspace_id", "h.submitted_at", f)
	rows, err := s.db.Query(
		`SELECT h.run_id, h.task_id, h.outcome, h.submitted_at, h.review_outcome, h.reviewed_at
		 FROM run_handoffs h
		 JOIN tasks t ON t.id = h.task_id`+where+`
		 ORDER BY h.submitted_at ASC, h.run_id ASC`, args...)
	if err != nil {
		return nil, fmt.Errorf("line report handoffs: %w", err)
	}
	defer rows.Close()
	var out []LineHandoffRow
	for rows.Next() {
		var r LineHandoffRow
		var reviewed sql.NullTime
		if err := rows.Scan(&r.RunID, &r.TaskID, &r.Outcome, &r.SubmittedAt, &r.ReviewOutcome, &reviewed); err != nil {
			return nil, fmt.Errorf("scan line handoff: %w", err)
		}
		r.ReviewedAt = nullToTimePtr(reviewed)
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) loadLineGates(f LineReportFilter) ([]LineGateRow, error) {
	where, args := lineTimeWorkspaceWhere("t.workspace_id", "g.created_at", f)
	rows, err := s.db.Query(
		`SELECT g.task_id, g.sha, g.state, g.duration_ms, g.created_at
		 FROM handoff_gates g
		 JOIN tasks t ON t.id = g.task_id`+where+`
		 ORDER BY g.created_at ASC, g.task_id ASC`, args...)
	if err != nil {
		return nil, fmt.Errorf("line report gates: %w", err)
	}
	defer rows.Close()
	var out []LineGateRow
	for rows.Next() {
		var r LineGateRow
		if err := rows.Scan(&r.TaskID, &r.SHA, &r.State, &r.DurationMs, &r.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan line gate: %w", err)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) loadLineValidations(f LineReportFilter) ([]LineValidationRow, error) {
	where, args := lineTimeWorkspaceWhere("t.workspace_id", "v.created_at", f)
	rows, err := s.db.Query(
		`SELECT v.id, v.task_id, v.validator_profile, v.commit_sha, v.ci_state, v.verdict_status,
		        v.scope_violation, v.created_at, v.finished_at
		 FROM validations v
		 JOIN tasks t ON t.id = v.task_id`+where+`
		 ORDER BY v.created_at ASC, v.id ASC`, args...)
	if err != nil {
		return nil, fmt.Errorf("line report validations: %w", err)
	}
	defer rows.Close()
	var out []LineValidationRow
	for rows.Next() {
		var r LineValidationRow
		var scopeViol int
		var finished sql.NullTime
		if err := rows.Scan(&r.ID, &r.TaskID, &r.ValidatorProfile, &r.CommitSHA, &r.CIState,
			&r.VerdictStatus, &scopeViol, &r.CreatedAt, &finished); err != nil {
			return nil, fmt.Errorf("scan line validation: %w", err)
		}
		r.ScopeViolation = scopeViol != 0
		r.FinishedAt = nullToTimePtr(finished)
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) loadLinePRStates(f LineReportFilter) ([]LinePRStateRow, error) {
	where, args := lineTimeWorkspaceWhere("t.workspace_id", "p.fetched_at", f)
	rows, err := s.db.Query(
		`SELECT p.task_id, p.snapshot, p.fetched_at
		 FROM task_pr_state p
		 JOIN tasks t ON t.id = p.task_id`+where, args...)
	if err != nil {
		return nil, fmt.Errorf("line report pr states: %w", err)
	}
	defer rows.Close()
	var out []LinePRStateRow
	for rows.Next() {
		var r LinePRStateRow
		var fetched sql.NullTime
		if err := rows.Scan(&r.TaskID, &r.Snapshot, &fetched); err != nil {
			return nil, fmt.Errorf("scan line pr state: %w", err)
		}
		r.FetchedAt = nullToTimePtr(fetched)
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) loadLinePRWatchEvents(f LineReportFilter) ([]LinePRWatchEventRow, error) {
	where, args := lineTimeWorkspaceWhere("w.workspace_id", "e.created_at", f)
	rows, err := s.db.Query(
		`SELECT w.task_id, e.event, e.head_sha, e.created_at
		 FROM pr_watch_events e
		 JOIN pr_watches w ON w.id = e.watch_id`+where+`
		 ORDER BY e.created_at ASC, e.id ASC`, args...)
	if err != nil {
		return nil, fmt.Errorf("line report pr watch events: %w", err)
	}
	defer rows.Close()
	var out []LinePRWatchEventRow
	for rows.Next() {
		var r LinePRWatchEventRow
		if err := rows.Scan(&r.TaskID, &r.Event, &r.HeadSHA, &r.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan line pr watch event: %w", err)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) loadLinePermissionAnswers(f LineReportFilter) ([]LinePermissionAnswerRow, error) {
	where, args := lineTimeWorkspaceWhere("workspace_id", "created_at", f,
		"decision IN ('ask_human_allow', 'ask_human_deny')")
	rows, err := s.db.Query(
		`SELECT task_id, run_id, decision, created_at
		 FROM permission_policy_audit`+where+`
		 ORDER BY created_at ASC, id ASC`, args...)
	if err != nil {
		return nil, fmt.Errorf("line report permission answers: %w", err)
	}
	defer rows.Close()
	var out []LinePermissionAnswerRow
	for rows.Next() {
		var r LinePermissionAnswerRow
		if err := rows.Scan(&r.TaskID, &r.RunID, &r.Decision, &r.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan line permission answer: %w", err)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) loadLineManualEnqueues(f LineReportFilter) ([]LineManualEnqueueRow, error) {
	where, args := lineTimeWorkspaceWhere("workspace_id", "created_at", f,
		"kind IN ('pr.enqueue', 'merge.enqueue', 'line.enqueue')")
	rows, err := s.db.Query(
		`SELECT COALESCE(task_id, 0), kind, created_at
		 FROM events`+where+`
		 ORDER BY created_at ASC, seq ASC`, args...)
	if err != nil {
		return nil, fmt.Errorf("line report manual enqueues: %w", err)
	}
	defer rows.Close()
	var out []LineManualEnqueueRow
	for rows.Next() {
		var r LineManualEnqueueRow
		if err := rows.Scan(&r.TaskID, &r.Kind, &r.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan line manual enqueue: %w", err)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
