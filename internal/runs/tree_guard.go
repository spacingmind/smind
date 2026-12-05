package runs

import (
	"fmt"

	"github.com/spacingmind/smind/internal/store"
)

// defaultMaxConcurrentRunsPerTree is the per-tree concurrency limit when
// SetMaxConcurrentRunsPerTree has not been called (or was called with a
// non-positive value), mirroring how maxDepth's unwired default behaves.
const defaultMaxConcurrentRunsPerTree = 4

// TreeBusyError is the per-tree concurrency guard's rejection: at most
// maxConcurrentRunsPerTree runs may be StatusRunning in one task tree
// (a root task plus all its descendants). Its message is model-readable,
// telling an agent the two ways to free a slot.
type TreeBusyError struct {
	RootTaskID int64
	Limit      int
	Running    int
}

func (e *TreeBusyError) Error() string {
	return fmt.Sprintf("runs: start: task tree concurrency limit reached (%d of %d runs already running in task tree #%d): wait for one to finish (task_wait) or stop one (task_stop), then try again", e.Running, e.Limit, e.RootTaskID)
}

// SetMaxConcurrentRunsPerTree sets the per-tree running-run cap. n <= 0
// restores the default. Guarded by reg.mu.
func (reg *Registry) SetMaxConcurrentRunsPerTree(n int) {
	reg.mu.Lock()
	reg.maxConcurrentRunsPerTree = n
	reg.mu.Unlock()
}

// MaxConcurrentRunsPerTree reports the effective per-tree running-run cap.
func (reg *Registry) MaxConcurrentRunsPerTree() int {
	reg.mu.Lock()
	defer reg.mu.Unlock()
	if reg.maxConcurrentRunsPerTree > 0 {
		return reg.maxConcurrentRunsPerTree
	}
	return defaultMaxConcurrentRunsPerTree
}

// maxConcurrentRunsPerTreeLocked returns the effective limit; callers must
// hold reg.mu.
func (reg *Registry) maxConcurrentRunsPerTreeLocked() int {
	if reg.maxConcurrentRunsPerTree > 0 {
		return reg.maxConcurrentRunsPerTree
	}
	return defaultMaxConcurrentRunsPerTree
}

// treeRootWalkHopLimit bounds parent_task_id traversal in treeRootOf, so
// corrupt data (a cycle or an unreasonably deep chain) can never loop or
// spiral.
const treeRootWalkHopLimit = 32

// treeRootOf resolves the root of taskID's tree by walking parent_task_id
// links through the store. It must be called BEFORE reg.mu is taken
// (parent links are immutable while a run exists, so resolving early is
// safe; the store call must not happen under the registry lock). The walk
// is bounded to 32 hops and cycle-safe: a corrupt cycle resolves to the
// lowest task id seen on it (or the task itself when it has no parent),
// never loops.
func (reg *Registry) treeRootOf(taskID int64) (int64, error) {
	id, _, _, err := reg.treeRootTask(taskID)
	return id, err
}

// TreeRoot returns the id of the root of taskID's tree (taskID itself for a
// task with no parent).
func (reg *Registry) TreeRoot(taskID int64) (int64, error) { return reg.treeRootOf(taskID) }

// treeAncestorsOf returns the chain of task ids from taskID up to its tree
// root, inclusive of both ends (a root task's chain is just itself). Same
// walk, same bounds as treeRootOf; for the caller-subtree concurrency
// count (#1068), which needs "is this run's task a strict descendant of
// the caller's task" without another store pass under the lock.
func (reg *Registry) treeAncestorsOf(taskID int64) ([]int64, error) {
	_, _, chain, err := reg.treeRootTask(taskID)
	return chain, err
}

// treeRootTask is treeRootOf that also returns the root's Task row and the
// ancestor chain (task, parent, ..., root). The final step of the walk has
// already loaded it, so the tree budget check (checkBudget) costs no extra
// GetTask; only the corrupt-cycle and hop-limit fallbacks, which resolve to
// a task the walk did not end on, read it once more.
func (reg *Registry) treeRootTask(taskID int64) (int64, store.Task, []int64, error) {
	root := taskID
	lowest := taskID
	seen := map[int64]bool{taskID: true}
	chain := []int64{taskID}
	cur := taskID
	fallback := func() (int64, store.Task, []int64, error) {
		t, err := reg.st.GetTask(lowest)
		if err != nil {
			return 0, store.Task{}, nil, fmt.Errorf("runs: start: resolve tree root of task %d: %w", taskID, err)
		}
		return lowest, t, chain, nil
	}
	for i := 0; i < treeRootWalkHopLimit; i++ {
		if reg.treeRootStoreRead != nil {
			reg.treeRootStoreRead()
		}
		t, err := reg.st.GetTask(cur)
		if err != nil {
			return 0, store.Task{}, nil, fmt.Errorf("runs: start: resolve tree root of task %d: %w", taskID, err)
		}
		if t.ParentTaskID == nil || *t.ParentTaskID == 0 {
			return root, t, chain, nil
		}
		parent := *t.ParentTaskID
		if seen[parent] {
			// Corrupt cycle: resolve to the lowest id seen so the same
			// cycle always maps to one deterministic root.
			return fallback()
		}
		seen[parent] = true
		if parent < lowest {
			lowest = parent
		}
		root = parent
		chain = append(chain, parent)
		cur = parent
	}
	// Chain deeper than the hop limit: treat it like a cycle, deterministically.
	return fallback()
}

// runningInTreeLocked counts StatusRunning runs whose treeRoot equals
// rootTaskID; callers must hold reg.mu. It locks each run's own mu
// briefly (never two at once).
func (reg *Registry) runningInTreeLocked(rootTaskID int64) int {
	n := 0
	for _, existing := range reg.runs {
		if existing.treeRoot != rootTaskID {
			continue
		}
		existing.mu.Lock()
		running := existing.status == StatusRunning
		existing.mu.Unlock()
		if running {
			n++
		}
	}
	return n
}

// runningInSubtreeLocked counts StatusRunning runs whose task is a STRICT
// descendant of callerTaskID (#1068, ADR-0027's "rooted at the caller's
// task" concurrency): the caller's own run (its task IS callerTaskID) never
// counts. Runs carry their ancestor chain from Start, so this is the same
// in-memory pass as runningInTreeLocked under the same reg.mu -- no second
// lock, no store read, and it can never disagree with the tree guard.
// Callers must hold reg.mu.
func (reg *Registry) runningInSubtreeLocked(callerTaskID int64) int {
	n := 0
	for _, existing := range reg.runs {
		if existing.taskID == callerTaskID {
			continue
		}
		// ancestors is immutable after Start's registration, so it is safe
		// to read under reg.mu without the run's own mu.
		descendant := false
		for _, id := range existing.ancestors {
			if id == callerTaskID {
				descendant = true
				break
			}
		}
		if !descendant {
			continue
		}
		existing.mu.Lock()
		running := existing.status == StatusRunning
		existing.mu.Unlock()
		if running {
			n++
		}
	}
	return n
}

// strictDescendantOf reports whether ancestors (a run's [task, ...root]
// chain, ancestors[0] being the run's own task) makes that task a strict
// descendant of callerTaskID: the caller's own task is never in its own
// subtree, so a start there is not a child launch (#1068).
func strictDescendantOf(ancestors []int64, callerTaskID int64) bool {
	if len(ancestors) == 0 || ancestors[0] == callerTaskID {
		return false
	}
	for _, id := range ancestors {
		if id == callerTaskID {
			return true
		}
	}
	return false
}
