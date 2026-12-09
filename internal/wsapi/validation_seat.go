package wsapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/spacingmind/smind/internal/config"
	"github.com/spacingmind/smind/internal/crash"
	"github.com/spacingmind/smind/internal/profiles"
	"github.com/spacingmind/smind/internal/runs"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner"
	"github.com/spacingmind/smind/internal/validation"
	"github.com/spacingmind/smind/internal/workspace"
)

// validatorProfileName is the role pack's validator seat (ADR-0045 §4).
const validatorProfileName = "validator"

// validationWatchPeriod is how often a running validation is supervised.
const validationWatchPeriod = 2 * time.Second

// validationCI reports CI state for commit sha on task taskID. state is
// ""|success|failure|pending|none; hasRemote reports whether the workspace
// has a GitHub remote (false means the CI gate is inapplicable).
type validationCI func(ctx context.Context, taskID int64, sha string) (state string, hasRemote bool, err error)

// validationSeat starts validator runs for validation.request and keeps each
// run's one-time verdict token in memory only: it reaches the validator's MCP
// entry through the runs registry's env hook and nothing else.
type validationSeat struct {
	svc           *validation.Service
	wm            *workspace.Manager
	db            *store.Store
	reg           *runs.Registry
	runner        *taskrunner.Runner
	profReg       *profiles.Registry
	profileConfig func() (config.ValidationConfig, error)
	ci            validationCI

	mu     sync.Mutex
	tokens map[int64]seatToken // by validator task id
	active map[int64]bool      // validation ids a watch (or a request in flight) owns in this process

	watchPeriod time.Duration
	// ctx bounds the watchers' lifetime (the daemon's).
	ctx context.Context
}

type seatToken struct {
	validationID int64
	contractID   int64
	token        string
}

func newValidationSeat(svc *validation.Service, wm *workspace.Manager, db *store.Store, reg *runs.Registry, runner *taskrunner.Runner, profReg *profiles.Registry, ci validationCI) *validationSeat {
	s := &validationSeat{svc: svc, wm: wm, db: db, reg: reg, runner: runner, profReg: profReg, ci: ci,
		tokens: map[int64]seatToken{}, active: map[int64]bool{}, watchPeriod: validationWatchPeriod, ctx: context.Background()}
	reg.SetRunEnvSource(s.runEnv)
	return s
}

// runEnv is the runs registry hook: the extra MCP environment of a validator
// task's runs, only while its validation has no verdict.
func (s *validationSeat) runEnv(taskID int64) (map[string]string, bool) {
	s.mu.Lock()
	t, ok := s.tokens[taskID]
	s.mu.Unlock()
	if !ok {
		return nil, false
	}
	if val, err := s.db.GetValidation(t.validationID); err != nil || val.VerdictJSON != "" {
		return nil, false
	}
	return map[string]string{
		"SMIND_VALIDATION_ID": fmt.Sprint(t.validationID),
		"SMIND_CONTRACT_ID":   fmt.Sprint(t.contractID),
		"SMIND_VERDICT_TOKEN": t.token,
	}, true
}

func (s *validationSeat) forget(taskID int64) {
	s.mu.Lock()
	delete(s.tokens, taskID)
	s.mu.Unlock()
}

type requestResult struct {
	ValidationID     int64  `json:"validationId"`
	ContractID       int64  `json:"contractId"`
	CommitSHA        string `json:"commitSha"`
	ValidatorTaskID  int64  `json:"validatorTaskId"`
	ChatID           int64  `json:"chatId"`
	RunID            string `json:"runId"`
	ValidatorProfile string `json:"validatorProfile"`
}

func (s *validationSeat) request(ctx context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
	const m = "validation.request"
	if rc == nil {
		return nil, forbidden(m + " is not available")
	}
	var p struct {
		TaskID           int64  `json:"taskId"`
		ContractID       int64  `json:"contractId"`
		CommitSHA        string `json:"commitSha"`
		ValidatorProfile string `json:"validatorProfile"`
		NoCIGate         bool   `json:"noCIGate"`
	}
	if err := pluginParams(m, raw, &p); err != nil {
		return nil, err
	}
	if rc.runScoped {
		if p.TaskID == 0 {
			p.TaskID = rc.ident.taskID
		}
		if p.TaskID != rc.ident.taskID {
			return nil, forbidden(m + " is only available for the caller's own task")
		}
	}
	if p.TaskID <= 0 {
		return nil, &rpcCodeError{code: codeInvalid, msg: m + ": taskId is required"}
	}
	lead, err := s.db.GetTask(p.TaskID)
	if err == nil && taskHasNoVCS(s.db, lead) {
		return nil, workspace.ErrNoVCS
	}
	if err != nil || lead.WorktreePath == nil {
		return nil, &rpcCodeError{code: codeNotFound, msg: fmt.Sprintf("%s: task %d has no worktree", m, p.TaskID)}
	}

	var rec validation.ContractRecord
	if p.ContractID > 0 {
		rec, err = s.svc.GetContract(p.ContractID)
		if err == nil && rec.TaskID != p.TaskID {
			err = validation.ErrNotFound
		}
	} else {
		rec, err = s.svc.LatestContract(p.TaskID)
	}
	if err != nil {
		return nil, validationErr(m, fmt.Errorf("submit a contract first (validation.contract.submit): %w", err))
	}

	head, err := validation.GitHead(ctx, *lead.WorktreePath)
	if err != nil {
		return nil, fmt.Errorf("%s: read the branch head: %w", m, err)
	}
	sha := p.CommitSHA
	if sha == "" {
		sha = head
	} else {
		if !validation.IsSHA(sha) {
			return nil, &rpcCodeError{code: codeInvalid, msg: m + ": commitSha must be a full 40-hex commit id"}
		}
		ok, err := validation.IsAncestor(ctx, *lead.WorktreePath, sha, head)
		if err != nil || !ok {
			return nil, &rpcCodeError{code: codeInvalid, msg: m + ": commitSha is not on the task branch"}
		}
	}

	ciState := ""
	if s.ci != nil {
		state, hasRemote, ciErr := s.ci(ctx, p.TaskID, sha)
		if ciErr != nil {
			return nil, fmt.Errorf("%s: read CI state: %w", m, ciErr)
		}
		ciState = state
		if hasRemote && !p.NoCIGate && (state == "pending" || state == "failure") {
			return nil, &rpcCodeError{code: codeInvalid, msg: fmt.Sprintf("%s: CI on %s is %s; wait for green CI, or pass noCIGate: true to request validation anyway", m, sha[:7], state)}
		}
	}

	prof, err := s.validatorProfile(lead, p.ValidatorProfile)
	if err != nil {
		return nil, &rpcCodeError{code: codeInvalid, msg: m + ": " + err.Error()}
	}

	// The validator is an agent launch under the tree budget (ADR-0041 A5); a
	// human-requested validation is never refused.
	if rc.runScoped {
		if err := s.reg.CheckTreeBudget(p.TaskID, store.ChatQueueSourceAgent); err != nil {
			return nil, err
		}
	}

	// Close what a restart left open for this task, so one new validation is accepted.
	s.reconcile(p.TaskID, false)

	val, token, err := s.svc.CreateValidation(p.TaskID, rec.ID, sha, ciState, prof.Name)
	if err != nil {
		return nil, validationErr(m, err)
	}
	s.setActive(val.ID, true)
	fail := func(err error) (any, error) {
		s.setActive(val.ID, false)
		_ = s.svc.WriteBlocked(val.ID, validation.ReasonCrashed, "the validator could not be started")
		return nil, fmt.Errorf("%s: %w", m, err)
	}

	before, _ := validation.Take(ctx, *lead.WorktreePath)

	title := fmt.Sprintf("validate #%d: %s", val.ID, rec.Contract.Milestone)
	if len(title) > 120 {
		title = title[:120]
	}
	vtask, err := s.wm.CreateTask(lead.WorkspaceID, lead.SpaceID, title, workspace.WithParentTask(lead.ID), workspace.WithBaseRef(sha))
	if err != nil {
		return fail(err)
	}
	if vtask.WorktreePath == nil {
		return fail(errors.New("the validator worktree was not created"))
	}
	chat, err := s.wm.DefaultChat(vtask.ID)
	if err != nil {
		return fail(err)
	}
	if err := s.db.SetValidationValidatorTask(val.ID, vtask.ID, *vtask.WorktreePath); err != nil {
		return fail(err)
	}
	s.mu.Lock()
	s.tokens[vtask.ID] = seatToken{validationID: val.ID, contractID: rec.ID, token: token}
	s.mu.Unlock()

	var replyChat int64
	if rc.runScoped {
		replyChat = rc.ident.chatID
	}
	origin := store.ChatQueueSourceHuman
	if rc.runScoped {
		origin = store.ChatQueueSourceAgent
	}
	opts := []runs.StartOption{
		runs.WithOrigin(origin), runs.WithProfile(prof.ID), runs.WithReplyChat(replyChat),
		runs.WithNotifyOnFinish(replyChat != 0),
	}
	if prof.Model != "" {
		opts = append(opts, runs.WithModel(prof.Model))
	}
	runID, err := s.reg.Start(context.Background(), s.wm, s.runner, vtask.ID, chat.ID, taskrunner.Provider(prof.Provider),
		validation.BuildPrompt(rec, val.ID, sha, ciState)+gateEvidence(s.db, lead.ID, sha),
		taskrunner.PermissionSettings{Mode: prof.PermissionMode, AutoAccept: prof.AutoAccept},
		taskrunner.ThinkingLevel(prof.ThinkingLevel), opts...)
	if err != nil {
		s.forget(vtask.ID)
		return fail(err)
	}
	_ = s.svc.BindRun(val.ID, runID, vtask.ID, *vtask.WorktreePath)

	w := &validation.Watch{
		Svc: s.svc, ValidationID: val.ID, ValidatorTaskID: vtask.ID,
		MaxMinutes: rec.Contract.Limits.MaxMinutes, BudgetUSD: rec.Contract.Limits.BudgetUSD,
		Probe: s.probe, Stop: func() { s.stopTask(vtask.ID) },
		Before: before, LeadSnapshot: func() (validation.Snapshot, error) { return validation.Take(context.Background(), *lead.WorktreePath) },
	}
	crash.GoFatal("wsapi.validationWatch", func() {
		defer s.forget(vtask.ID)
		defer s.setActive(val.ID, false)
		w.Run(s.ctx, s.watchPeriod)
	})
	return requestResult{ValidationID: val.ID, ContractID: rec.ID, CommitSHA: sha, ValidatorTaskID: vtask.ID, ChatID: chat.ID, RunID: runID, ValidatorProfile: prof.Name}, nil
}

// probe reads the validator task's runs and queue.
func (s *validationSeat) probe(taskID int64) validation.ProbeState {
	var ps validation.ProbeState
	rows, err := s.db.ListRunsByTask(taskID, 50)
	if err != nil {
		return ps
	}
	ps.Started = len(rows) > 0
	ids := make([]string, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.ID)
		if r.Status == string(runs.StatusRunning) {
			ps.Running = true
		}
	}
	if usage, err := s.db.ListRunUsage(ids); err == nil {
		for _, u := range usage {
			if u.CostUSD != nil {
				ps.CostUSD += *u.CostUSD
			}
		}
	}
	if chat, err := s.wm.DefaultChat(taskID); err == nil {
		if items, err := s.db.ListChatQueue(chat.ID); err == nil && len(items) > 0 {
			ps.Queued = true
		}
	}
	return ps
}

func (s *validationSeat) stopTask(taskID int64) {
	rows, err := s.db.ListRunsByTask(taskID, 50)
	if err != nil {
		return
	}
	for _, r := range rows {
		if r.Status == string(runs.StatusRunning) {
			_ = s.reg.Stop(r.ID)
		}
	}
}

func (s *validationSeat) setActive(id int64, on bool) {
	s.mu.Lock()
	if on {
		s.active[id] = true
	} else {
		delete(s.active, id)
	}
	s.mu.Unlock()
}

// claim marks validation id as owned; false when it already was.
func (s *validationSeat) claim(id int64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.active[id] {
		return false
	}
	s.active[id] = true
	return true
}

// startingGrace is how long a validation without a validator task may be
// "still starting" in a live daemon before reconcile treats it as orphaned.
const startingGrace = time.Minute

// reconcileAll runs at daemon startup: nothing is in flight yet, so every
// open validation is stopped and closed.
func (s *validationSeat) reconcileAll() { s.reconcile(0, true) }

// reconcile settles the open validations of taskID (0: all) that this process
// does not own (#1204). The verdict token lives in memory only, so a validator
// that survived the restart (a running run, a queued prompt) can never submit:
// it is stopped, its queue cancelled, and the validation closed with the
// daemon-owned blocked verdict "interrupted". The daemon never writes a pass.
func (s *validationSeat) reconcile(taskID int64, startup bool) {
	open, err := s.db.ListOpenValidations(taskID)
	if err != nil {
		return
	}
	for _, val := range open {
		// A validation a live request is still starting (no validator task yet) is that request's: never
		// touch its ownership flag, which settle would clear on the way out.
		if !startup && val.ValidatorTaskID == nil && time.Since(val.CreatedAt) <= startingGrace {
			continue
		}
		if !s.claim(val.ID) {
			continue
		}
		s.settle(val, startup)
	}
}

func (s *validationSeat) settle(val store.Validation, startup bool) {
	defer s.setActive(val.ID, false)
	closeIt := func(summary string) {
		_ = s.svc.WriteBlocked(val.ID, validation.ReasonInterrupted, summary)
	}
	if val.ValidatorTaskID == nil {
		if startup || time.Since(val.CreatedAt) > startingGrace {
			closeIt("the daemon stopped before the validator started")
		}
		return
	}
	vid := *val.ValidatorTaskID
	live := false
	// Cancel the queued prompts first so stopping the run cannot start the next one.
	if chat, err := s.wm.DefaultChat(vid); err == nil {
		if items, err := s.db.ListChatQueue(chat.ID); err == nil {
			for _, it := range items {
				if it.Status == store.ChatQueueStatusQueued {
					live = true
					_ = s.db.MarkCancelled(it.ID, store.ChatQueueCancelAuto, "validation interrupted by a daemon restart")
				}
			}
		}
	}
	if s.probe(vid).Running {
		live = true
		s.stopTask(vid)
	}
	summary := "the daemon restarted while the validator was running; request a new validation"
	if live {
		summary = "the validator was stopped because its verdict token was lost in a daemon restart; request a new validation"
	}
	closeIt(summary)
}
