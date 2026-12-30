package runs

import (
	"fmt"
	"log"
	"sync"

	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/toolsets"
)

// holdReadErrLogged limits the "could not read the latest run" line to once
// per process (the gate is hit on every delivery pass).
var holdReadErrLogged sync.Once

// chatHeldForHuman reports whether chatID must start nothing by itself: its
// LATEST run was interrupted by a restart and may have changed things
// (side_effects "some"). Queued items and retry items then stay queued until
// a person starts a newer run on the chat, which is not a delivery. A latest
// interrupted run classified "none" (or unclassified) does not hold, and a
// chat with no interrupted latest run is never held. A store error holds:
// starting work on a half-finished task is the unsafe direction. Nothing is
// held while the auto-continue set is on.
func (reg *Registry) chatHeldForHuman(chatID int64) (runID string, held bool) {
	if reg.ToolOn(toolsets.AutoContinue) {
		return "", false
	}
	r, ok, err := reg.st.LatestRunForChat(chatID)
	if err != nil {
		holdReadErrLogged.Do(func() {
			log.Printf("runs: chat %d: reading its latest run failed (%v); holding queued work for a human", chatID, err)
		})
		return "", true
	}
	if !ok {
		return "", false
	}
	if (r.Status == string(StatusInterrupted) || (r.Status == string(StatusStopped) && r.StopReason == StopReasonDaemonRestart)) && r.SideEffects == store.SideEffectsSome {
		return r.ID, true
	}
	return "", false
}

// HeldError is StartWhenBusy refusing a non-human send to a chat that waits
// for a person (its last run was interrupted and may have changed things).
type HeldError struct {
	ChatID int64
	RunID  string
}

func (e *HeldError) Error() string {
	return fmt.Sprintf("runs: start: chat %d waits for a human: its last run (%s) was interrupted by a restart and may have changed things; ask a human to review the task and continue it", e.ChatID, e.RunID)
}
