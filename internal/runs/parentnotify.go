package runs

import (
	"log"
	"strings"
	"time"

	"github.com/spacingmind/smind/internal/runs/failure"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner"
)

// Parent notifier defaults (ADR-0041 B3).
const (
	defaultNotifyDebounce = 20 * time.Second
	defaultNotifyMaxHold  = 60 * time.Second
)

// SetNotifyParent switches the parent notifier on or off (default on). Off
// still claims finished child runs so a later re-enable does not replay them.
func (reg *Registry) SetNotifyParent(on bool) {
	reg.notifyMu.Lock()
	reg.notifyParent = on
	reg.notifyMu.Unlock()
}

// SetNotifyDebounce sets how long a notification is held for coalescing. A
// value <= 0 delivers at once (no hold).
func (reg *Registry) SetNotifyDebounce(d time.Duration) {
	reg.notifyMu.Lock()
	reg.notifyDebounce = d
	reg.notifyMu.Unlock()
}

// SetNoProgressThreshold sets how long a running run may repeat the same
// read/command with no meaningful progress before task.tree marks it
// no_progress. 0 disables the detector.
func (reg *Registry) SetNoProgressThreshold(d time.Duration) {
	reg.mu.Lock()
	reg.noProgressThreshold = d
	reg.mu.Unlock()
	reg.noProgressNanos.Store(int64(d))
}

// SetOnTreeEvaluated registers fn to be called after a run-end tree evaluation
// (the same points the parent notifier sees). It runs outside notifyMu. fn must
// not call back into notifyMu or deliverMu.
func (reg *Registry) SetOnTreeEvaluated(fn func(taskID int64)) {
	reg.notifyMu.Lock()
	reg.treeEvaluated = fn
	reg.notifyMu.Unlock()
}

// SetOnAutomationDelivered registers fn to be called when a queued item with
// AutomationAuditID is delivered (started). fn must not call back into runs locks.
func (reg *Registry) SetOnAutomationDelivered(fn func(auditID int64, taskID int64, runID string)) {
	reg.notifyMu.Lock()
	reg.onAutomationDeliver = fn
	reg.notifyMu.Unlock()
}

// fireTreeEvaluated calls the hook registered with SetOnTreeEvaluated.
func (reg *Registry) fireTreeEvaluated(taskID int64) {
	reg.notifyMu.Lock()
	hook := reg.treeEvaluated
	reg.notifyMu.Unlock()
	if hook != nil {
		hook(taskID)
	}
}

// notifyEligible: a finished run worth telling the parent about.
func notifyEligible(r store.Run) bool {
	if r.Purpose != "" && r.Purpose != store.RunPurposeUser {
		return false
	}
	switch Status(r.Status) {
	case StatusDone, StatusError:
		return true
	case StatusStopped, StatusInterrupted:
		return r.StopReason == StopReasonDaemonRestart ||
			r.StopReason == StopReasonHostSleep || r.StopReason == StopReasonProcessGone
	}
	return false
}

func (reg *Registry) childEventFacts(task store.Task, run store.Run) ChildEventFacts {
	f := ChildEventFacts{
		TaskID: task.ID, Title: task.Title, RunID: run.ID, Status: run.Status, StopReason: run.StopReason, SideEffects: run.SideEffects,
		Disposition: DispositionOf(DispositionFacts{
			Status: Status(run.Status), StopReason: run.StopReason, FailureKind: run.FailureKind, FailureResetAt: run.FailureResetAt,
			HasSession: run.Status == string(StatusError) && resumableKind(run.FailureKind) && chatHasSession(reg.st, run.ChatID), Now: time.Now(),
		}),
		FailureKind: run.FailureKind, FailureWindow: run.FailureWindow, FailureResetAt: run.FailureResetAt, FailureResetInferred: run.FailureResetInferred,
	}
	if strings.HasPrefix(run.ErrMsg, StopReasonCancelled+": permission ") || strings.HasPrefix(run.ErrMsg, BackgroundWaitPrefix) {
		f.EndCause = run.ErrMsg
	}
	if a := failureActionOf(run.FailureKind, run.Provider, run.Model, run.FailureWindow, run.FailureResetAt, nil, 0); a != nil {
		f.FailureNext = a.Label
	}
	if run.BaseSHA != nil {
		f.BaseSHA = *run.BaseSHA
	}
	if run.HeadSHA != nil {
		f.HeadSHA = *run.HeadSHA
	}
	if u, err := reg.st.GetRunUsage(run.ID); err == nil {
		f.CostUSD = u.CostUSD
	}
	if text, err := reg.LastAgentText(run.ID); err == nil {
		f.LastText = text
	}
	if run.Status == string(StatusDone) && reg.requiresHandoff(run) && !reg.isRunSettled(run, f.LastText) {
		f.Unsettled = true
	}
	if h, err := reg.st.GetRunHandoff(run.ID); err == nil {
		f.OpenQuestions = h.OpenQuestions
	}
	if vs, err := reg.st.ListValidationsByValidatorTask(task.ID); err == nil {
		for _, v := range vs {
			if v.VerdictStatus == "" {
				continue
			}
			n := &ValidationNote{ID: v.ID, Status: v.VerdictStatus, CommitSHA: v.CommitSHA}
			reg.notifyMu.Lock()
			ready := reg.validationMergeReady
			reg.notifyMu.Unlock()
			if ready != nil {
				n.MergeReady = ready(v)
			}
			f.Validation = n
		}
	}
	return f
}

// SetValidationMergeReady registers how the notice labels a verdict merge-ready
// (the validation service owns that rule; runs cannot import it).
func (reg *Registry) SetValidationMergeReady(fn func(store.Validation) bool) {
	reg.notifyMu.Lock()
	reg.validationMergeReady = fn
	reg.notifyMu.Unlock()
}

// trailingAgentText is the last contiguous assistant text of a run: the
// text chunks after the final content event, ignoring the turn's trailing
// bookkeeping events (done, usage, notes, rate-limit and mcp snapshots).
func trailingAgentText(history []Event) string {
	end := len(history)
	for end > 0 && isBookkeepingEvent(history[end-1].Type) {
		end--
	}
	history = history[:end]
	i := len(history)
	for i > 0 && history[i-1].Type == taskrunner.EventTypeText {
		i--
	}
	var b strings.Builder
	for _, e := range history[i:] {
		b.WriteString(e.Text)
	}
	return b.String()
}

func isBookkeepingEvent(t taskrunner.EventType) bool {
	switch t {
	case taskrunner.EventTypeDone, taskrunner.EventTypeUsage, taskrunner.EventTypeSessionNote,
		taskrunner.EventTypePermissionModeChanged, taskrunner.EventTypeMcpServers, taskrunner.EventTypeRateLimit:
		return true
	}
	return false
}

// liveParentChat follows a task's handover rather than the chat that originally
// dispatched the child. Empty and archived chats cannot supply launch settings.
func (reg *Registry) liveParentChat(replyChatID int64) (int64, store.Run, bool) {
	chat, err := reg.st.GetChat(replyChatID)
	if err != nil {
		return 0, store.Run{}, false
	}
	task, err := reg.st.GetTask(chat.TaskID)
	if err != nil || task.ArchivedAt != nil {
		return 0, store.Run{}, false
	}
	chats, err := reg.st.ListChatsByTask(chat.TaskID, false)
	if err != nil {
		return 0, store.Run{}, false
	}
	latest := make(map[int64]store.Run)
	providerLatest := make(map[string]store.Run)
	blocked := make(map[string]bool)
	for _, c := range chats {
		r, ok, err := reg.st.LatestRunForChat(c.ID)
		if err != nil {
			return 0, store.Run{}, false
		}
		if !ok {
			continue
		}
		latest[c.ID] = r
		if prev, ok := providerLatest[r.Provider]; !ok || r.StartedAt.After(prev.StartedAt) {
			providerLatest[r.Provider] = r
		}
	}
	for _, r := range providerLatest {
		if r.Status == string(StatusError) && (failure.IsPlanLimit(r.FailureKind) || r.FailureKind == failure.KindAuthExpired || r.FailureKind == failure.KindAccountBlocked) {
			if r.FailureResetAt == nil || r.FailureResetAt.After(time.Now()) {
				blocked[r.Provider] = true
			}
		}
	}
	for i := len(chats) - 1; i >= 0; i-- {
		c := chats[i]
		r, ok := latest[c.ID]
		if !ok || blocked[r.Provider] || r.Status == string(StatusError) {
			continue
		}
		if _, cooling := reg.activeProviderCooldown(r.Provider); cooling {
			continue
		}
		if _, held := reg.chatHeldForHuman(c.ID); held {
			continue
		}
		return c.ID, r, true
	}
	return 0, store.Run{}, false
}

func parentWakeConfig(prev store.Run) chatQueueRunConfig {
	return chatQueueRunConfig{
		Provider: prev.Provider, PermissionMode: prev.PermissionMode,
		AutoAccept: prev.AutoAccept, Model: prev.Model,
		// Keep the selected chat's seat and its orchestration tools.
		ProfileID: prev.ProfileID,
	}
}

// stickyWakeConfig is the run config of a daemon-originated delivery (child
// event, budget notice, remote notice) that names no settings of its own
// (#1231). The seat is the sticky profile, so its permission mode and
// auto-accept follow the profile; the last run's values were possibly a
// one-off override on a single human send and must not carry over. A chat
// with no profile, a missing profile, or a profile of another provider (the
// last run switched provider) keeps the last run's settings.
func (reg *Registry) stickyWakeConfig(prev store.Run) chatQueueRunConfig {
	cfg := parentWakeConfig(prev)
	if prev.ProfileID == 0 {
		return cfg
	}
	prof, err := reg.st.GetAgentProfile(prev.ProfileID)
	if err != nil || prof.Provider != prev.Provider {
		return cfg
	}
	cfg.PermissionMode, cfg.AutoAccept = prof.PermissionMode, prof.AutoAccept
	return cfg
}

// restoreFailedChildWake keeps the durable event, including coalesced blocks,
// when the provider failed before it could act. Serialize with MarkDelivered:
// a fast provider can finish before Start returns to queue delivery.
func (reg *Registry) restoreFailedChildWake(r *run) {
	reg.deliverMu.Lock()
	defer reg.deliverMu.Unlock()
	if err := reg.st.RequeueChildEventForRun(r.id); err != nil {
		log.Printf("runs: restore child event for run %s: %v", r.id, err)
	}
}
