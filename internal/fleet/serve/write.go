package serve

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/spacingmind/smind/internal/events"
	"github.com/spacingmind/smind/internal/fleet/registry"
	"github.com/spacingmind/smind/internal/fleet/wire"
	"github.com/spacingmind/smind/internal/store"
)

// codeRunBusy names the refusal a Backend's StartRun returns when the task's
// chat is busy; it lives here so the write path, the adapter and the tests
// agree on the literal.
const codeRunBusy = "run_busy"

// defaultPollInterval is the fleet.run.wait poll period when
// Options.PollInterval is zero.
const defaultPollInterval = 500 * time.Millisecond

// TaskLookup is the owner and latest-run lookups of the write path: send and
// stop decide on the task rows and whose they are. It is the read Source's
// subset, so one wsapi adapter satisfies both.
type TaskLookup interface {
	GetTask(id int64) (store.Task, error)
	TaskOrigin(taskID int64) (host, trace string, err error)
	LatestRun(taskID int64) (store.Run, bool, error)
}

// write serves one write call. The rate limit and the provenance checks have
// already run; what remains is decode, grant, ownership, idempotency, budget
// and the effect.
func (s *Server) write(principal, method string, raw json.RawMessage, now time.Time, row *store.FleetAuditRow) (any, error) {
	switch method {
	case wire.MethodTaskCreate:
		var p wire.TaskCreateParams
		if err := decodeWrite(raw, &p); err != nil {
			return nil, err
		}
		if err := p.Validate(); err != nil {
			return nil, refuse(wire.CodeInvalid, err.Error())
		}
		return s.createTask(principal, method, p, now, row)
	case wire.MethodTaskSend:
		var p wire.TaskSendParams
		if err := decodeWrite(raw, &p); err != nil {
			return nil, err
		}
		if err := p.Validate(); err != nil {
			return nil, refuse(wire.CodeInvalid, err.Error())
		}
		return s.sendTask(principal, method, p, now, row)
	case wire.MethodTaskStop:
		var p wire.TaskStopParams
		if err := decodeWrite(raw, &p); err != nil {
			return nil, err
		}
		if err := p.Validate(); err != nil {
			return nil, refuse(wire.CodeInvalid, err.Error())
		}
		return s.stopTask(principal, p, row)
	case wire.MethodRunWait:
		var p wire.RunWaitParams
		if err := decodeWrite(raw, &p); err != nil {
			return nil, err
		}
		if err := p.Validate(); err != nil {
			return nil, refuse(wire.CodeInvalid, err.Error())
		}
		return s.runWait(principal, p, row)
	case wire.MethodRunWatch:
		var p wire.RunWatchParams
		if err := decodeWrite(raw, &p); err != nil {
			return nil, err
		}
		if err := p.Validate(); err != nil {
			return nil, refuse(wire.CodeInvalid, err.Error())
		}
		return s.runWatch(principal, p, row)
	case wire.MethodWorkspaceCreate:
		var p wire.WorkspaceCreateParams
		if err := decodeWrite(raw, &p); err != nil {
			return nil, err
		}
		if err := p.Validate(); err != nil {
			return nil, refuse(wire.CodeInvalid, err.Error())
		}
		return s.createProject(principal, method, p, now, row)
	default:
		return nil, refuse(wire.CodeInvalid, "unknown method")
	}
}

// decodeWrite unmarshals the whole request into v; every write params type
// embeds Prov, so one decode covers provenance and params alike.
func decodeWrite(raw json.RawMessage, v any) error {
	if err := json.Unmarshal(raw, v); err != nil {
		return refuse(wire.CodeInvalid, "malformed params")
	}
	return nil
}

// createTask is fleet.task.create: the one method that makes a task, with the
// caller's provider, model and prompt but the callee's own accounts and
// settings (ADR-0048 D6). The prompt body travels to the Backend and nowhere
// else: not into an error, not into the audit row.
func (s *Server) createTask(principal, method string, p wire.TaskCreateParams, now time.Time, row *store.FleetAuditRow) (any, error) {
	g, err := s.opts.Authorizer.Authorize(principal, registry.OpCreate, p.WorkspaceID)
	if err != nil {
		return nil, refuse(wire.CodeNotGranted, "not granted")
	}
	// An empty provider list means every provider the callee configured; a
	// closed list is a human's choice and is enforced before anything else.
	if len(g.Providers) > 0 && !slices.Contains(g.Providers, p.Provider) {
		return nil, refuse(wire.CodeNotGranted, "not granted")
	}
	// Held from the idempotency lookup to the idempotency store, so the
	// budget check and the start cannot interleave between two concurrent
	// calls and both pass maxLiveAgents.
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	res, replayed, err := idemReplay[wire.TaskCreateResult](s.opts.Ledger, principal, method, p.IdempotencyKey, now, row)
	if err != nil {
		return nil, err
	}
	if replayed {
		res.Replayed = true
		return res, nil
	}
	if err := s.checkBudget(principal, g); err != nil {
		return nil, err
	}
	if !s.opts.Backend.ProviderConfigured(p.Provider) {
		return nil, refuse(wire.CodeProviderNotConfigured, "provider is not configured on this host")
	}
	title := p.Title
	if strings.TrimSpace(title) == "" {
		title = "remote task"
	}
	ti, err := s.opts.Backend.CreateTask(p.WorkspaceID, title, p.Branch, p.BaseRef)
	if err != nil {
		return nil, err
	}
	row.TaskID = strconv.FormatInt(ti.ID, 10)
	if err := s.opts.Backend.SetTaskOrigin(ti.ID, principal, p.Prov.Trace); err != nil {
		return nil, err
	}
	runID, warnings, err := s.opts.Backend.StartRun(ti.ID, p.Provider, p.Model, p.Prompt, principal)
	if err != nil {
		return nil, err
	}
	row.RunID = runID
	out := wire.TaskCreateResult{TaskID: ti.ID, RunID: runID, Branch: ti.Branch, Warnings: warnings}
	if err := s.storeIdem(principal, method, p.IdempotencyKey, row.TaskID, runID, out, now); err != nil {
		return nil, err
	}
	return out, nil
}

// sendTask is fleet.task.send: a follow-up prompt on a task this host
// created, re-using the provider and model of the run that created it -- a
// remote caller cannot retarget a task onto another provider.
func (s *Server) sendTask(principal, method string, p wire.TaskSendParams, now time.Time, row *store.FleetAuditRow) (any, error) {
	task, err := s.opts.Tasks.GetTask(p.TaskID)
	if err != nil {
		if isNotFound(err) {
			return nil, refuse(wire.CodeNotFound, "not found")
		}
		return nil, err
	}
	row.TaskID = strconv.FormatInt(task.ID, 10)
	g, err := s.opts.Authorizer.Authorize(principal, registry.OpSend, task.WorkspaceID)
	if err != nil {
		return nil, refuse(wire.CodeNotGranted, "not granted")
	}
	// The task must be this principal's: a local task (empty origin) is not
	// sendable either, it was never the fleet's to drive.
	host, _, _ := s.opts.Tasks.TaskOrigin(task.ID)
	if host != principal {
		return nil, refuse(wire.CodeNotOwner, "task was not created by this host")
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	res, replayed, err := idemReplay[wire.TaskSendResult](s.opts.Ledger, principal, method, p.IdempotencyKey, now, row)
	if err != nil {
		return nil, err
	}
	if replayed {
		res.Replayed = true
		return res, nil
	}
	if err := s.checkBudget(principal, g); err != nil {
		return nil, err
	}
	prev, ok, err := s.opts.Tasks.LatestRun(task.ID)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, refuse(wire.CodeInvalid, "task has no run to continue")
	}
	if !s.opts.Backend.ProviderConfigured(prev.Provider) {
		return nil, refuse(wire.CodeProviderNotConfigured, "provider is not configured on this host")
	}
	runID, warnings, err := s.opts.Backend.StartRun(task.ID, prev.Provider, prev.Model, p.Prompt, principal)
	if err != nil {
		return nil, err
	}
	row.RunID = runID
	out := wire.TaskSendResult{TaskID: task.ID, RunID: runID, Warnings: warnings}
	if err := s.storeIdem(principal, method, p.IdempotencyKey, row.TaskID, runID, out, now); err != nil {
		return nil, err
	}
	return out, nil
}

// stopTask is fleet.task.stop: only the host that created the task may stop
// it, and without a runId only its live run.
func (s *Server) stopTask(principal string, p wire.TaskStopParams, row *store.FleetAuditRow) (any, error) {
	task, err := s.opts.Tasks.GetTask(p.TaskID)
	if err != nil {
		if isNotFound(err) {
			return nil, refuse(wire.CodeNotFound, "not found")
		}
		return nil, err
	}
	row.TaskID = strconv.FormatInt(task.ID, 10)
	if _, err := s.opts.Authorizer.Authorize(principal, registry.OpStop, task.WorkspaceID); err != nil {
		return nil, refuse(wire.CodeNotGranted, "not granted")
	}
	host, _, _ := s.opts.Tasks.TaskOrigin(task.ID)
	if host != principal {
		return nil, refuse(wire.CodeNotOwner, "task was not created by this host")
	}
	latest, ok, err := s.opts.Tasks.LatestRun(task.ID)
	if err != nil {
		return nil, err
	}
	runID := p.RunID
	if runID == "" {
		if ok && latest.Status == "running" {
			runID = latest.ID
		}
	} else if !ok || latest.ID != runID {
		// TaskLookup has no GetRun, so a given runId can only be checked
		// against the task's live run; anything else is not this task's.
		return nil, refuse(wire.CodeInvalid, "runId does not belong to the task's live run")
	}
	if runID == "" {
		return wire.TaskStopResult{Stopped: false}, nil
	}
	row.RunID = runID
	if err := s.opts.Backend.StopRun(runID); err != nil {
		return nil, err
	}
	return wire.TaskStopResult{Stopped: true}, nil
}

// runWait is fleet.run.wait: a bounded long poll the caller resumes by
// cursor (ADR-0048 F3a). A permission request is never answered or described
// here -- the caller learns only that one waits (AC19).
func (s *Server) runWait(principal string, p wire.RunWaitParams, row *store.FleetAuditRow) (any, error) {
	g, err := s.opts.Authorizer.Authorize(principal, registry.OpRead, 0)
	if err != nil {
		return nil, refuse(wire.CodeNotGranted, "not granted")
	}
	row.RunID = p.RunID
	timeout := time.Duration(p.TimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = time.Second
	}
	timeout = min(timeout, wire.MaxRunWait)
	poll := s.opts.PollInterval
	if poll <= 0 {
		poll = defaultPollInterval
	}
	deadline := time.Now().Add(timeout)
	ticker := time.NewTicker(poll)
	defer ticker.Stop()
	for {
		st, err := s.opts.Reader.RunStatus(g, wire.RunStatusParams{RunID: p.RunID})
		if err != nil {
			return nil, mapReadErr(err)
		}
		row.TaskID = strconv.FormatInt(st.TaskID, 10)
		act, _ := s.opts.Reader.Activity(g, wire.TaskActivityParams{
			TaskID: st.TaskID, RunID: p.RunID, Cursor: p.Cursor, Limit: wire.MaxPageSize,
		})
		done := st.State != "running"
		// Events are returned the moment they exist; Done waits until the
		// last page holding them is drained, so Done never cuts a tail off.
		if len(act.Events) > 0 || (done && !act.HasMore) {
			return s.waitResult(p, st, act, done && !act.HasMore), nil
		}
		if !time.Now().Before(deadline) {
			return s.waitResult(p, st, wire.Activity{}, false), nil
		}
		<-ticker.C
	}
}

// waitResult shapes one poll answer. Empty events keep the caller's cursor,
// so a timeout is a no-op the caller can repeat unchanged.
func (s *Server) waitResult(p wire.RunWaitParams, st wire.RunStatus, act wire.Activity, done bool) wire.RunWaitResult {
	events := act.Events
	if events == nil {
		events = []wire.Event{}
	}
	next := act.NextCursor
	if len(events) == 0 {
		next = p.Cursor
	}
	out := wire.RunWaitResult{
		RunID: p.RunID, State: st.State,
		Events: events, NextCursor: next, Done: done, StopReason: st.StopReason,
	}
	if st.State == "running" {
		out.WaitingPermission = s.opts.Backend.WaitingPermission(p.RunID)
	}
	return out
}

// idemReplay returns the stored response of a previous create or send for
// the same key, with the caller's audit row pointed at the stored ids. A key
// past the window is a miss, so the request re-executes; the bool says the
// response was replayed and nothing was done.
func idemReplay[T any](l Ledger, principal, method, key string, now time.Time, row *store.FleetAuditRow) (T, bool, error) {
	var zero T
	idem, ok, err := l.GetFleetIdem(principal, key)
	if err != nil {
		return zero, false, err
	}
	if !ok || now.Sub(idem.CreatedAt) > wire.IdempotencyWindow {
		return zero, false, nil
	}
	if idem.Method != method {
		return zero, false, refuse(wire.CodeInvalid, "idempotencyKey was used for another method")
	}
	var res T
	if err := json.Unmarshal([]byte(idem.Response), &res); err != nil {
		return zero, false, err
	}
	row.TaskID, row.RunID = idem.TaskID, idem.RunID
	return res, true, nil
}

// storeIdem records a response after its effect. created=false means a
// same-key row already won; its response stands and this one is dropped.
func (s *Server) storeIdem(principal, method, key, taskID, runID string, res any, now time.Time) error {
	b, err := json.Marshal(res)
	if err != nil {
		return err
	}
	_, _, err = s.opts.Ledger.PutFleetIdem(store.FleetIdem{
		HostID: principal, Key: key, Method: method, TaskID: taskID, RunID: runID,
		Response: string(b), CreatedAt: now,
	})
	return err
}

// mapReadErr gives a Reader error the same wire shape the read path answers
// with, so run.wait refuses exactly like run.status.
func mapReadErr(err error) error {
	var rf *Refusal
	if errors.As(err, &rf) {
		return rf
	}
	if errors.Is(err, ErrNotFound) {
		return refuse(wire.CodeNotFound, "not found")
	}
	return err
}

// runWatch is fleet.run.watch: a journal-backed long poll (E8, #1277). It
// returns when a journal run.status change for the run is observed after
// AfterSeq, when the run is already done, or on timeout. If AfterSeq is below
// the retention floor it returns Resync so the caller can do an explicit resync.
func (s *Server) runWatch(principal string, p wire.RunWatchParams, row *store.FleetAuditRow) (any, error) {
	g, err := s.opts.Authorizer.Authorize(principal, registry.OpRead, 0)
	if err != nil {
		return nil, refuse(wire.CodeNotGranted, "not granted")
	}
	row.RunID = p.RunID
	timeout := time.Duration(p.TimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = time.Second
	}
	timeout = min(timeout, wire.MaxRunWait)
	poll := s.opts.PollInterval
	if poll <= 0 {
		poll = 200 * time.Millisecond
	}
	deadline := time.Now().Add(timeout)
	ticker := time.NewTicker(poll)
	defer ticker.Stop()
	for {
		st, err := s.opts.Reader.RunStatus(g, wire.RunStatusParams{RunID: p.RunID})
		if err != nil {
			return nil, mapReadErr(err)
		}
		row.TaskID = strconv.FormatInt(st.TaskID, 10)
		j := s.opts.Journal
		if j == nil {
			return s.watchResult(st, 0, st.State != "running", false, ""), nil
		}
		head, err := j.Head(context.Background())
		if err != nil {
			return nil, err
		}
		floor, err := j.Floor(context.Background())
		if err != nil {
			return nil, err
		}
		if p.AfterSeq > 0 && (p.AfterSeq < floor || p.AfterSeq > head) {
			return s.watchResult(st, head, st.State != "running", true, "floor"), nil
		}
		if p.AfterSeq == 0 {
			return s.watchResult(st, head, st.State != "running", false, ""), nil
		}
		rows, err := j.ReadRange(context.Background(), p.AfterSeq, head, 2000)
		if err != nil {
			return nil, err
		}
		changed := false
		for _, e := range rows {
			if e.RunID == p.RunID && e.Kind == events.KindRunStatus {
				changed = true
			}
		}
		done := st.State != "running"
		if changed || done {
			return s.watchResult(st, head, done, false, ""), nil
		}
		if !time.Now().Before(deadline) {
			return s.watchResult(st, head, false, false, ""), nil
		}
		<-ticker.C
	}
}

func (s *Server) watchResult(st wire.RunStatus, journalSeq int64, done bool, resync bool, reason string) wire.RunWatchResult {
	out := wire.RunWatchResult{RunID: st.RunID, State: st.State, JournalSeq: journalSeq, Done: done, StopReason: st.StopReason, Resync: resync, ResyncReason: reason}
	if st.State == "running" && s.opts.Backend != nil {
		out.WaitingPermission = s.opts.Backend.WaitingPermission(st.RunID)
	}
	return out
}

// ProjectBackend is the Backend's optional project effect (issue #1142): make
// the folder name directly under root and register it as a workspace.
type ProjectBackend interface {
	CreateProject(root, name string, git bool, title string) (store.Workspace, error)
}

// ProjectGranter is the Authorizer's optional grant write for a new project;
// *registry.Registry satisfies it.
type ProjectGranter interface {
	GrantProject(hostID string, workspaceID int64) error
}

// createProject is fleet.workspace.create (issue #1142): a new folder directly
// under one of the grant's project roots, registered as a workspace that the
// grant then lets the caller read and write. The caller names the root (which
// must match a root exactly) and one folder name; never another path.
func (s *Server) createProject(principal, method string, p wire.WorkspaceCreateParams, now time.Time, row *store.FleetAuditRow) (any, error) {
	g, err := s.opts.Authorizer.Authorize(principal, registry.OpProject, 0)
	if err != nil || !g.AllowsProjectRoot(p.Root) {
		return nil, refuse(wire.CodeNotGranted, "not granted")
	}
	pb, okB := s.opts.Backend.(ProjectBackend)
	pg, okG := s.opts.Authorizer.(ProjectGranter)
	if !okB || !okG {
		return nil, refuse(wire.CodeNotGranted, "not granted")
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	res, replayed, err := idemReplay[wire.WorkspaceCreateResult](s.opts.Ledger, principal, method, p.IdempotencyKey, now, row)
	if err != nil {
		return nil, err
	}
	if replayed {
		res.Replayed = true
		return res, nil
	}
	ws, err := pb.CreateProject(p.Root, p.Name, p.Git, p.Title)
	if err != nil {
		return nil, err
	}
	if err := pg.GrantProject(principal, ws.ID); err != nil {
		return nil, err
	}
	out := wire.WorkspaceCreateResult{WorkspaceID: ws.ID, Path: ws.Path, Title: ws.Title, Vcs: ws.Vcs}
	if err := s.storeIdem(principal, method, p.IdempotencyKey, "", "", out, now); err != nil {
		return nil, err
	}
	return out, nil
}
