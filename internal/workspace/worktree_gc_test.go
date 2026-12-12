//go:build !windows

package workspace

import (
	"strings"
	"testing"

	"github.com/spacingmind/smind/internal/forge"
)

func gcBranchExists(t *testing.T, repo, branch string) bool {
	t.Helper()
	return gitRefCommitExists(repo, "refs/heads/"+branch)
}

// A merged branch with pushed commits is archived, its worktree is gone and
// the branch is kept: it holds commits of its own (#1425: only commit-less
// branches are deleted).
func TestArchiveForGC_KeepsBranchWithCommits(t *testing.T) {
	e := newArchiveEnv(t)
	task := e.task(t, "merged work")
	runGitT(t, e.repo, "push", "origin", *task.Branch)
	e.mergeIntoOrigin(t, task)
	deleted, err := e.m.ArchiveForGC(task.ID)
	if err != nil {
		t.Fatalf("ArchiveForGC() error = %v", err)
	}
	if deleted {
		t.Fatal("a branch with commits of its own must not be deleted")
	}
	if !gcBranchExists(t, e.repo, *task.Branch) {
		t.Fatal("branch with commits was deleted")
	}
	got, _ := e.m.GetTask(task.ID)
	if got.ArchivedAt == nil || dirExists(*task.WorktreePath) {
		t.Fatalf("task not archived or worktree still there: %+v", got)
	}
}

// A smind-owned branch with no commit beyond its base is deleted with the task.
func TestArchiveForGC_DeletesCommitlessBranch(t *testing.T) {
	e := newArchiveEnv(t)
	task, err := e.m.CreateTask(e.ws.ID, nil, "empty")
	if err != nil {
		t.Fatal(err)
	}
	f, err := e.m.TaskGCFacts(task.ID)
	if err != nil || f.AheadOfBase == nil || *f.AheadOfBase != 0 {
		t.Fatalf("facts = %+v, err = %v, want 0 commits ahead", f, err)
	}
	deleted, err := e.m.ArchiveForGC(task.ID)
	if err != nil || !deleted {
		t.Fatalf("ArchiveForGC() = %v, %v, want branch deleted", deleted, err)
	}
	if gcBranchExists(t, e.repo, *task.Branch) {
		t.Fatal("commit-less branch still exists")
	}
	got, _ := e.m.GetTask(task.ID)
	if got.BranchDeletedAt == nil {
		t.Fatal("branch_deleted_at not recorded")
	}
}

// The guard still refuses: commits not on the pushed branch, nothing archived.
func TestArchiveForGC_GuardRefuses(t *testing.T) {
	e := newArchiveEnv(t)
	task := e.task(t, "unpushed")
	runGitT(t, e.repo, "push", "origin", *task.Branch)
	writeAndCommit(t, *task.WorktreePath, "more.txt", "more\n", "more")
	_, err := e.m.ArchiveForGC(task.ID)
	if err == nil || !strings.Contains(err.Error(), "not on its pushed branch") {
		t.Fatalf("ArchiveForGC() error = %v, want the guard refusal", err)
	}
	got, _ := e.m.GetTask(task.ID)
	if got.ArchivedAt != nil || !dirExists(*task.WorktreePath) {
		t.Fatal("a refused task was archived")
	}
}

// Facts read the cached PR state and merged state; they never need the forge.
func TestTaskGCFacts_PRState(t *testing.T) {
	e := newArchiveEnv(t)
	task := e.task(t, "pr facts")
	e.withPR(forge.PRStateOpen)
	f, err := e.m.TaskGCFacts(task.ID)
	if err != nil || f.PRState != forge.PRStateOpen || !f.HasWorktree || f.Branch == "" {
		t.Fatalf("facts = %+v, err = %v", f, err)
	}
}
