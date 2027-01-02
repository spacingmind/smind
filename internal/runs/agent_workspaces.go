package runs

import (
	"fmt"

	"github.com/spacingmind/smind/internal/store"
)

// Block registration of new runs before checking existing ones, including
// starts in tasks created during the check.
func (reg *Registry) BeginIdleWorkspaceChange(id int64) ([]store.Task, func(), error) {
	reg.mu.Lock()
	if reg.changingWorkspace[id] {
		reg.mu.Unlock()
		return nil, nil, fmt.Errorf("workspace is already being changed")
	}
	if reg.changingWorkspace == nil {
		reg.changingWorkspace = make(map[int64]bool)
	}
	reg.changingWorkspace[id] = true
	reg.mu.Unlock()
	release := func() {
		reg.mu.Lock()
		delete(reg.changingWorkspace, id)
		reg.mu.Unlock()
	}
	tasks, err := reg.st.ListAllTasksByWorkspace(id)
	if err != nil {
		release()
		return nil, nil, err
	}
	for _, t := range tasks {
		_, _, active, err := reg.ActiveRunForTask(t.ID)
		if err != nil || active {
			release()
			if err != nil {
				return nil, nil, err
			}
			return nil, nil, fmt.Errorf("workspace has a running or queued task")
		}
	}
	return tasks, release, nil
}
