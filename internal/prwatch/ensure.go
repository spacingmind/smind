package prwatch

import (
	"errors"
	"fmt"
	"time"

	"github.com/spacingmind/smind/internal/store"
)

// Refusals Ensure reports; the RPC layer maps them to typed errors.
var (
	ErrNoPR         = errors.New("the task has no pull request to watch")
	ErrTaskArchived = errors.New("the task is archived")
)

// Ensure creates the active watch of taskID's PR (or returns the existing
// one: created false). The repo comes from the task's stored PR identity,
// never from a client. createdBy is "human", "relay:<device>", "run:<runID>"
// or "auto". The 20-watch cap yields store.ErrPRWatchCap.
func Ensure(db *store.Store, taskID int64, createdBy string, now time.Time) (store.PRWatch, bool, error) {
	t, err := db.GetTask(taskID)
	if err != nil {
		return store.PRWatch{}, false, fmt.Errorf("task %d not found", taskID)
	}
	if t.ArchivedAt != nil {
		return store.PRWatch{}, false, ErrTaskArchived
	}
	if t.PRNumber <= 0 || t.PRRepo == "" {
		return store.PRWatch{}, false, ErrNoPR
	}
	return db.CreatePRWatch(store.PRWatch{TaskID: taskID, WorkspaceID: t.WorkspaceID, Repo: t.PRRepo, PRNumber: int(t.PRNumber),
		CreatedBy: createdBy, PollMinutes: DefaultPollMinutes}, now)
}
