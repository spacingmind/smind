package wsapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"

	"github.com/spacingmind/smind/internal/store"
)

// handleTaskSetKeep is task.setKeep {taskId, keep}: a HUMAN marks a task as
// never to be garbage-collected by the worktree GC (#1425), for example a
// standing Supervisor. It is not in RunScopedMethods, is named in
// permpolicy.HumanOnlyRPCs and refuses run-scoped callers too, so no agent can
// set or clear the marker. The change is audited in the daemon log.
func handleTaskSetKeep(db *store.Store) handlerFunc {
	return func(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
		if err := refuseRunScoped("task.setKeep", rc); err != nil {
			return nil, err
		}
		var p struct {
			TaskID int64 `json:"taskId"`
			Keep   *bool `json:"keep"`
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, fmt.Errorf("task.setKeep: invalid params: %w", err)
		}
		if p.TaskID <= 0 || p.Keep == nil {
			return nil, errors.New("task.setKeep: taskId and keep (true|false) are required")
		}
		if err := db.SetTaskKeep(p.TaskID, *p.Keep); err != nil {
			return nil, fmt.Errorf("task.setKeep: task %d: %w", p.TaskID, err)
		}
		log.Printf("audit: task.setKeep: human set keep=%v on task %d", *p.Keep, p.TaskID)
		return map[string]any{"taskId": p.TaskID, "keep": *p.Keep}, nil
	}
}
