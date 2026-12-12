package runs

import (
	"encoding/json"
	"log"
	"time"

	"github.com/spacingmind/smind/internal/profiles"
	"github.com/spacingmind/smind/internal/store"
)

// ResumeSupervisorsAfterRestart queues a short continue notice once per task
// per daemon startup. enabled is the workspace's automation/Steward switch;
// nil fails closed. It does not change the opt-in recovery of ordinary runs.
func (reg *Registry) ResumeSupervisorsAfterRestart(enabled func(store.Workspace) bool) int {
	nudged := 0
	reg.restartResumeOnce.Do(func() {
		if enabled == nil || reg.closing.Load() || reg.draining.Load() {
			return
		}
		workspaces, err := reg.st.ListWorkspaces()
		if err != nil {
			return
		}
		reg.notifyMu.Lock()
		debounce, maxHold := reg.notifyDebounce, reg.notifyMaxHold
		reg.notifyMu.Unlock()
		for _, ws := range workspaces {
			if !enabled(ws) {
				continue
			}
			if _, stopped, err := reg.st.GetLineStop(ws.ID); err != nil || stopped {
				continue
			}
			tasks, err := reg.st.ListTasksByWorkspace(ws.ID)
			if err != nil {
				continue
			}
			for _, task := range tasks {
				if task.ArchivedAt != nil || task.ParentTaskID != nil {
					continue
				}
				chats, err := reg.st.ListChatsByTask(task.ID, false)
				if err != nil {
					continue
				}
				var last store.Run
				for _, chat := range chats {
					r, ok, err := reg.st.LatestRunForChat(chat.ID)
					if err != nil {
						last = store.Run{}
						break
					}
					if ok && (last.ID == "" || r.StartedAt.After(last.StartedAt)) {
						last = r
					}
				}
				if !supervisorRestartEligible(last) {
					continue
				}
				p, err := reg.st.GetAgentProfile(last.ProfileID)
				if err != nil || !(profiles.SeatKindOf(p) == profiles.SeatSupervisor ||
					(p.OrchestrationTools != nil && *p.OrchestrationTools)) {
					continue
				}
				// Existing Human prompts and surviving notices already wake it.
				items, err := reg.st.ListChatQueue(last.ChatID)
				if err != nil {
					continue
				}
				queued := false
				for _, item := range items {
					queued = queued || item.Status == store.ChatQueueStatusQueued
				}
				if queued {
					continue
				}
				cfg, err := json.Marshal(reg.stickyWakeConfig(last))
				if err != nil {
					continue
				}
				_, _, err = reg.st.EnqueueChildEvent(store.ChildEventInput{
					ChatID: last.ChatID, Block: "[restart resume] The daemon restarted. Continue your Supervisor work.",
					RunConfig: string(cfg), Now: time.Now(), Debounce: debounce, MaxHold: maxHold,
				})
				if err != nil {
					log.Printf("runs: restart resume task %d: %v", task.ID, err)
					continue
				}
				reg.notifyQueueUpdated(last.ChatID)
				reg.armQueueWake()
				nudged++
			}
		}
	})
	return nudged
}

func supervisorRestartEligible(r store.Run) bool {
	if r.ProfileID == 0 || r.ChatID == 0 || (r.Purpose != "" && r.Purpose != store.RunPurposeUser) || r.SideEffects == store.SideEffectsSome {
		return false
	}
	return (r.Status == string(StatusStopped) && DispositionFor(StatusStopped, r.StopReason) == DispositionNeedsContinue) ||
		(r.Status == string(StatusInterrupted) && r.SideEffects == store.SideEffectsNone)
}
