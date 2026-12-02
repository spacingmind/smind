package workspace

import (
	"context"
	"fmt"
	"time"

	"github.com/spacingmind/smind/internal/store"
)

// dropTurnRefs deletes refs/smind/turns for every run of the task. Archive
// and delete both call it while the worktree still exists. A task with no
// snapshots is a no-op.
func (m *Manager) dropTurnRefs(t store.Task) error {
	if t.WorktreePath == nil || *t.WorktreePath == "" {
		return nil
	}
	ids, err := m.store.ListTaskRunIDs(t.ID)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	for _, id := range ids {
		if err := DeleteTurnRefs(ctx, *t.WorktreePath, id); err != nil {
			return fmt.Errorf("turn refs %s: %w", id, err)
		}
	}
	return nil
}
