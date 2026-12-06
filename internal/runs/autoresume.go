package runs

import (
	"context"
	"log"

	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner"
)

// AutoResumePrompt is sent to a chat whose interrupted run is automatically
// resumed after a daemon restart (#1207).
const AutoResumePrompt = "The daemon restarted while your previous run was in progress. Check `git status` to see the current state of the worktree, then continue the step you were on."

// SetAutoResumeAfterRestart turns opt-in automatic resumption of interrupted
// runs after a daemon restart on or off (default off, #1207). Live-reloadable.
func (reg *Registry) SetAutoResumeAfterRestart(on bool) {
	reg.autoResumeAfterRestart.Store(on)
}

// AutoResumeAfterRestart reports whether automatic resumption after restart is
// enabled.
func (reg *Registry) AutoResumeAfterRestart() bool {
	return reg.autoResumeAfterRestart.Load()
}

// autoResumeEligible reports whether a persisted run may be automatically
// resumed once after a restart (#1207):
//   - user run with a chat;
//   - needs-continue specifically from a daemon stop/restart/crash (never a
//     human stop, which has stop_reason == "", and never daemon_restart_fresh);
//   - no side effects (hold.go: side_effects == "none");
//   - not already an automatic resume (at most one automatic resume per run).
func autoResumeEligible(r store.Run) bool {
	if r.Purpose != "" && r.Purpose != store.RunPurposeUser {
		return false
	}
	if r.ChatID == 0 {
		return false
	}
	if DispositionFor(Status(r.Status), r.StopReason) != DispositionNeedsContinue {
		return false
	}
	if r.StopReason != StopReasonDaemonRestart && r.StopReason != StopReasonHostSleep && r.StopReason != StopReasonProcessGone {
		return false
	}
	if r.SideEffects != store.SideEffectsNone {
		return false
	}
	if r.Origin == store.ChatQueueSourceAutoResume {
		return false
	}
	return true
}

// ResumeInterruptedRuns consumes the interrupted-run set recorded at shutdown
// or crash reconcile and, when orchestration.autoResumeAfterRestart is enabled,
// resumes each eligible run ONCE in its same chat with the same profile
// settings (#1207). Runs with side effects, human-stopped runs, validator runs,
// and runs that were already an automatic resume are skipped so they go to
// their follower and the inbox instead.
//
// Returns the IDs of the newly started resume runs.
func (reg *Registry) ResumeInterruptedRuns() []string {
	if reg.closing.Load() || reg.draining.Load() {
		return nil
	}
	ids, err := reg.st.ConsumeAutoResumeCandidates()
	if err != nil {
		log.Printf("runs: consume auto-resume candidates: %v", err)
		return nil
	}
	if len(ids) == 0 || !reg.autoResumeAfterRestart.Load() {
		return nil
	}
	wm, runner, ok := reg.starterDeps()
	if !ok {
		return nil
	}

	var resumed []string
	for _, id := range ids {
		r, err := reg.st.GetRun(id)
		if err != nil || !autoResumeEligible(r) {
			continue
		}
		if isVal, err := reg.st.IsValidatorTask(r.TaskID); err != nil || isVal {
			continue
		}
		task, err := reg.st.GetTask(r.TaskID)
		if err != nil || task.ArchivedAt != nil {
			continue
		}
		chat, err := reg.st.GetChat(r.ChatID)
		if err != nil || chat.ArchivedAt != nil {
			continue
		}
		latest, ok, err := reg.st.LatestRunForChat(r.ChatID)
		if err != nil || !ok || latest.ID != r.ID {
			continue
		}

		cfg := reg.stickyWakeConfig(r)
		opts := []StartOption{
			WithOrigin(store.ChatQueueSourceAutoResume),
			WithFailoverOf(r.ID),
			WithModel(cfg.Model),
			WithInheritedLevel(),
		}
		if cfg.ProfileID != 0 {
			opts = append(opts, WithProfile(cfg.ProfileID))
		}
		if r.ReplyChatID != 0 {
			opts = append(opts, WithReplyChat(r.ReplyChatID))
		}
		newID, err := reg.Start(
			context.Background(), wm, runner,
			r.TaskID, r.ChatID, taskrunner.Provider(cfg.Provider),
			AutoResumePrompt,
			taskrunner.PermissionSettings{Mode: cfg.PermissionMode, AutoAccept: cfg.AutoAccept},
			"", opts...,
		)
		if err != nil {
			log.Printf("runs: auto-resume run %s (task %d, chat %d): %v", r.ID, r.TaskID, r.ChatID, err)
			continue
		}
		log.Printf("runs: auto-resumed interrupted run %s as %s (task %d, chat %d)", r.ID, newID, r.TaskID, r.ChatID)
		resumed = append(resumed, newID)
	}
	return resumed
}
