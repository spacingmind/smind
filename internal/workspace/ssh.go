package workspace

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/spacingmind/smind/internal/sshtarget"
	"github.com/spacingmind/smind/internal/store"
)

// sshOpTimeout bounds one remote git operation.
const sshOpTimeout = 2 * time.Minute

// SetSSHRunner replaces the SSH transport (tests inject a fake; the default is
// the system ssh client). Nil-safe like SetNotifier.
func (m *Manager) SetSSHRunner(r sshtarget.Runner) {
	if m == nil {
		return
	}
	m.sshMu.Lock()
	m.sshRunner = r
	m.sshMu.Unlock()
}

func (m *Manager) getSSHRunner() sshtarget.Runner {
	m.sshMu.Lock()
	defer m.sshMu.Unlock()
	if m.sshRunner == nil {
		return sshtarget.ExecRunner{}
	}
	return m.sshRunner
}

// SSHTarget returns the workspace's SSH target; ok is false for a local one.
func (m *Manager) SSHTarget(workspaceID int64) (t sshtarget.Target, ok bool, err error) {
	row, ok, err := m.store.GetWorkspaceSSHTarget(workspaceID)
	if err != nil || !ok {
		return sshtarget.Target{}, false, err
	}
	t = sshtarget.Target{User: row.User, Host: row.Host, Port: row.Port, RepoPath: row.RepoPath, Claude: row.Claude}
	if err := t.Validate(); err != nil {
		return sshtarget.Target{}, false, fmt.Errorf("workspace %d: %w", workspaceID, err)
	}
	return t, true, nil
}

// SetSSHTarget names t as the workspace's SSH target after validating it.
func (m *Manager) SetSSHTarget(workspaceID int64, t sshtarget.Target) error {
	if _, err := m.store.GetWorkspace(workspaceID); err != nil {
		return fmt.Errorf("set ssh target: %w", err)
	}
	if err := t.Validate(); err != nil {
		return err
	}
	return m.store.SetWorkspaceSSHTarget(store.WorkspaceSSHTarget{
		WorkspaceID: workspaceID, Host: t.Host, User: t.User, Port: t.Port, RepoPath: t.RepoPath, Claude: t.Claude,
	})
}

// ClearSSHTarget makes the workspace local again for new tasks. Existing SSH
// tasks keep their own recorded target so they can still run, diff and archive.
func (m *Manager) ClearSSHTarget(workspaceID int64) error {
	return m.store.ClearWorkspaceSSHTarget(workspaceID)
}

// TaskSSHTarget returns the SSH target bound to taskID at creation time; ok is
// false for a local task.
func (m *Manager) TaskSSHTarget(taskID int64) (t sshtarget.Target, ok bool, err error) {
	row, ok, err := m.store.GetTaskSSHTarget(taskID)
	if err != nil || !ok {
		return sshtarget.Target{}, false, err
	}
	t = sshtarget.Target{User: row.User, Host: row.Host, Port: row.Port, RepoPath: row.RepoPath, Claude: row.Claude}
	if err := t.Validate(); err != nil {
		return sshtarget.Target{}, false, fmt.Errorf("task %d: %w", taskID, err)
	}
	return t, true, nil
}

// IsSSHTask reports whether taskID is bound to an SSH target.
func (m *Manager) IsSSHTask(taskID int64) bool {
	if m == nil {
		return false
	}
	_, ok, err := m.store.GetTaskSSHTarget(taskID)
	return err == nil && ok
}

// createSSHTask creates the task's worktree on the remote machine. The task row
// carries the remote worktree path and the base commit; nothing is created on
// the local disk. Port allocation, setup scripts and PR/ref modes are not part
// of the first SSH scope.
func (m *Manager) createSSHTask(ws store.Workspace, spaceID *int64, title string, p createTaskParams, target sshtarget.Target) (store.Task, error) {
	if p.baseRef != "" || p.branch != "" || p.prSupplied {
		return store.Task{}, fmt.Errorf("create task: baseRef, branch and prNumber are not supported on SSH targets")
	}
	if p.parentTaskID != nil {
		if err := m.validateParentDepth(ws.ID, *p.parentTaskID); err != nil {
			return store.Task{}, err
		}
	}
	name := slugify(title) + "-" + strconv.FormatInt(taskStamp(), 36)
	branch := "smind/task-" + name
	ctx, cancel := context.WithTimeout(context.Background(), sshOpTimeout)
	defer cancel()
	wt, err := sshtarget.Provision(ctx, m.getSSHRunner(), target, name, branch)
	if err != nil {
		return store.Task{}, fmt.Errorf("create task worktree: %w", err)
	}
	row := store.Task{
		WorkspaceID:  ws.ID,
		SpaceID:      spaceID,
		ParentTaskID: p.parentTaskID,
		Title:        title,
		Status:       "created",
		WorktreePath: &wt.Path,
		Branch:       &wt.Branch,
		BaseSha:      wt.BaseSha,
		BranchOwned:  true,
	}
	t, err := m.store.CreateTask(row)
	if err != nil {
		_ = sshtarget.Remove(ctx, m.getSSHRunner(), target, wt.Path)
		return store.Task{}, fmt.Errorf("create task: %w", err)
	}
	if err := m.store.SetTaskSSHTarget(store.TaskSSHTarget{
		TaskID: t.ID, Host: target.Host, User: target.User, Port: target.Port, RepoPath: target.RepoPath, Claude: target.Claude,
	}); err != nil {
		_ = sshtarget.Remove(ctx, m.getSSHRunner(), target, wt.Path)
		_ = m.store.DeleteTask(t.ID)
		return store.Task{}, fmt.Errorf("create task %d: %w", t.ID, err)
	}
	if _, err := m.createDefaultChat(t.ID); err != nil {
		return store.Task{}, fmt.Errorf("create task %d: %w", t.ID, err)
	}
	if n := m.getNotifier(); n != nil {
		n.NotifyTaskCreated(t)
	}
	m.notifyTask(t)
	return t, nil
}

// sshDiff reads the task's changes back from the remote worktree.
func (m *Manager) sshDiff(ctx context.Context, t store.Task, target sshtarget.Target) (string, error) {
	if t.WorktreePath == nil {
		return "", fmt.Errorf("task diff %d: task has no worktree", t.ID)
	}
	ctx, cancel := context.WithTimeout(ctx, sshOpTimeout)
	defer cancel()
	diff, err := sshtarget.Diff(ctx, m.getSSHRunner(), target, *t.WorktreePath, t.BaseSha)
	if err != nil {
		return "", fmt.Errorf("task diff %d: %w", t.ID, err)
	}
	return diff, nil
}

// removeSSHWorktree checkpoints and removes an SSH task's remote worktree.
// handled is false for a task that is not on an SSH target.
func (m *Manager) removeSSHWorktree(t store.Task) (handled bool, err error) {
	target, ok, err := m.TaskSSHTarget(t.ID)
	if err != nil {
		return true, fmt.Errorf("task %d: %w", t.ID, err)
	}
	if !ok || t.WorktreePath == nil {
		return false, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), sshOpTimeout)
	defer cancel()
	if err := sshtarget.Remove(ctx, m.getSSHRunner(), target, *t.WorktreePath); err != nil {
		return true, fmt.Errorf("task %d: %w", t.ID, err)
	}
	return true, nil
}
