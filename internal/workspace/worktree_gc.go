package workspace

import (
	"fmt"

	"github.com/spacingmind/smind/internal/forge"
	"github.com/spacingmind/smind/internal/gitstate"
	"github.com/spacingmind/smind/internal/store"
)

// GCFacts is what the worktree GC (#1425) reads about one task. It comes from
// local git and the cached PR snapshot only: no network, no forge call.
type GCFacts struct {
	// HasWorktree is false for in-place, worktree-none and gitless tasks:
	// there is no checkout to reclaim, so the GC leaves them alone.
	HasWorktree bool
	Branch      string
	BranchOwned bool
	// Merged is gitstate's merged state (merged, unmerged, unknown).
	Merged string
	// PRState is the cached PR's state (open, merged, closed), "" when no PR
	// is known for the branch.
	PRState string
	// AheadOfBase is the number of commits beyond the integration branch, nil
	// when git could not say.
	AheadOfBase *int
	// SinceFork is the number of commits the branch made past its fork point
	// (base_sha): 0 means it holds no commit of its own, even when it has been
	// merged. nil when git could not say.
	SinceFork *int
}

// TaskGCFacts returns the facts the GC decides on, recomputed from git.
func (m *Manager) TaskGCFacts(id int64) (GCFacts, error) {
	if m.taskGitless(id) {
		return GCFacts{}, nil
	}
	t, err := m.store.GetTask(id)
	if err != nil {
		return GCFacts{}, fmt.Errorf("gc facts: %w", err)
	}
	if t.ArchivedAt != nil || t.InPlace || t.IsWorktreeNone() || t.WorktreePath == nil || t.Branch == nil {
		return GCFacts{}, nil
	}
	ws, err := m.store.GetWorkspace(t.WorkspaceID)
	if err != nil {
		return GCFacts{}, fmt.Errorf("gc facts: %w", err)
	}
	f := GCFacts{HasWorktree: dirExists(*t.WorktreePath), Branch: *t.Branch, BranchOwned: t.BranchOwned, Merged: gitstate.MergedUnknown}
	g, err := m.freshGit(t, ws)
	if err != nil {
		return f, fmt.Errorf("gc facts: %w", err)
	}
	if g.Merged != nil {
		f.Merged = g.Merged.State
	}
	if g.PR != nil {
		f.PRState = g.PR.State
	}
	if g.Commits != nil {
		f.AheadOfBase = g.Commits.AheadOfBase
		f.SinceFork = g.Commits.SinceFork
	}
	return f, nil
}

// GCPRLookup is the one bounded forge lookup the GC may spend on a task that
// otherwise qualifies but has no known PR (the git state service's own lookup,
// with its floor and budget). It reports the PR state afterwards ("" when none
// is known).
func (m *Manager) GCPRLookup(id int64) string {
	m.LookupMergedPR(id)
	f, err := m.TaskGCFacts(id)
	if err != nil {
		return ""
	}
	if f.PRState == "" && f.Merged == gitstate.MergedMerged {
		return forge.PRStateMerged
	}
	return f.PRState
}

// ArchiveForGC archives task id for the worktree GC. It re-runs the archive
// guard (no uncommitted tracked changes, no commits off the pushed branch) and
// refuses with its reason; it never forces. The task is archived first, by a
// conditional update that loses to a keep marker (store.ErrTaskKept); the
// worktree and branch are touched only after it succeeded. The branch is deleted afterwards
// only when it holds no commit of its own: smind created it, it is not ahead
// of its base, nobody else has it checked out, and its tip did not move
// during the archive (the checkpoint commit counts as a commit of its own).
// deletedBranch reports whether `git branch -D` ran.
func (m *Manager) ArchiveForGC(id int64) (deletedBranch bool, err error) {
	reason, err := m.ArchiveGuard(id)
	if err != nil {
		return false, err
	}
	if reason != "" {
		return false, fmt.Errorf("archive guard: %s", reason)
	}
	t, err := m.store.GetTask(id)
	if err != nil {
		return false, fmt.Errorf("archive task: %w", err)
	}
	ws, err := m.store.GetWorkspace(t.WorkspaceID)
	if err != nil {
		return false, fmt.Errorf("archive task %d: %w", id, err)
	}
	branch := ""
	if t.Branch != nil {
		branch = *t.Branch
	}
	own := ""
	if t.WorktreePath != nil {
		own = *t.WorktreePath
	}
	deletable := false
	tip := ""
	if branch != "" && t.BranchOwned && !t.InPlace && !t.IsWorktreeNone() && !branchCheckedOutElsewhere(ws.Path, branch, own) {
		if g, gerr := m.freshGit(t, ws); gerr == nil && g.Commits != nil && g.Commits.SinceFork != nil && *g.Commits.SinceFork == 0 &&
			g.Commits.AheadOfBase != nil && *g.Commits.AheadOfBase == 0 {
			deletable = true
			tip = gitHeadSha(ws.Path, "refs/heads/"+branch)
		}
	}
	// The commit point: one conditional update that archives only while the task
	// has no keep marker, so a keep set at any time before it wins. The
	// checkpoint, worktree removal and branch deletion all come after it, so a
	// kept task loses nothing.
	changed, err := m.store.ArchiveTaskUnlessKept(id)
	if err != nil {
		return false, err
	}
	if !changed {
		return false, fmt.Errorf("archive task %d: already archived", id)
	}
	// The archive transaction also recorded the cleanup as pending. A failure
	// from here leaves it there: a later sweep retries CleanupForGC.
	if at, gerr := m.store.GetTask(id); gerr == nil {
		if n := m.getNotifier(); n != nil {
			n.NotifyTaskArchived(at)
		}
		m.notifyTask(at)
	}
	if err := m.checkpointAndRemoveWorktree(t); err != nil {
		return false, fmt.Errorf("task %d: %w: %v", id, store.ErrCleanupPending, err)
	}
	m.closedScratch(id)
	if err := m.store.ClearGCCleanup(id); err != nil {
		return false, fmt.Errorf("task %d: %w: cleanup done but not recorded: %v", id, store.ErrCleanupPending, err)
	}
	if !deletable || tip == "" {
		return false, nil
	}
	if !m.deleteBranch(ws, branch, tip, false) {
		return false, nil
	}
	if _, err := m.store.SetTaskBranchDeleted(id); err != nil {
		return true, fmt.Errorf("archive task %d: branch deleted but not recorded: %w", id, err)
	}
	return true, nil
}

// CleanupForGC retries the worktree cleanup of a task the GC already archived
// (a checkpoint or removal failed the first time). It never re-decides the
// archive and never forces: it is the same checkpoint-then-remove step, which
// is idempotent (an already-removed worktree is a no-op). The branch is left
// alone on a retry. On success the task leaves the pending list.
func (m *Manager) CleanupForGC(id int64) error {
	t, err := m.store.GetTask(id)
	if err != nil {
		return fmt.Errorf("cleanup task %d: %w", id, err)
	}
	if t.ArchivedAt == nil {
		return fmt.Errorf("cleanup task %d: not archived", id)
	}
	if err := m.checkpointAndRemoveWorktree(t); err != nil {
		return err
	}
	m.closedScratch(id)
	return m.store.ClearGCCleanup(id)
}
