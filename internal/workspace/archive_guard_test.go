//go:build !windows

package workspace

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestArchiveGuard_UnpushedCommitsRefused(t *testing.T) {
	e := newArchiveEnv(t)
	task := e.task(t, "unpushed")
	// Publish the branch, then add a commit that is not on its pushed branch.
	runGitT(t, e.repo, "push", "origin", *task.Branch)
	writeAndCommit(t, *task.WorktreePath, "more.txt", "more\n", "more work")
	reason, err := e.m.ArchiveGuard(task.ID)
	if err != nil {
		t.Fatalf("ArchiveGuard() error = %v", err)
	}
	if reason == "" {
		t.Fatal("ArchiveGuard() reason empty, want refusal for unpushed commits")
	}
	if !strings.Contains(reason, "not on its pushed branch") {
		t.Fatalf("ArchiveGuard() reason = %q, want it to name the unpushed-branch condition", reason)
	}
}

func TestArchiveGuard_UncommittedTrackedChangesRefused(t *testing.T) {
	e := newArchiveEnv(t)
	task := e.task(t, "dirty")
	// A tracked modification (not untracked) must block archive.
	if err := os.WriteFile(filepath.Join(*task.WorktreePath, "README.md"), []byte("changed\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	reason, err := e.m.ArchiveGuard(task.ID)
	if err != nil {
		t.Fatalf("ArchiveGuard() error = %v", err)
	}
	if reason == "" {
		t.Fatal("ArchiveGuard() reason empty, want refusal for uncommitted tracked changes")
	}
	if !strings.Contains(reason, "uncommitted tracked change") {
		t.Fatalf("ArchiveGuard() reason = %q, want it to name uncommitted tracked changes", reason)
	}
}

func TestArchiveGuard_UntrackedOnlyAllowed(t *testing.T) {
	e := newArchiveEnv(t)
	task := e.task(t, "untracked only")
	// Untracked files are not "uncommitted tracked changes" per the guard spec.
	if err := os.WriteFile(filepath.Join(*task.WorktreePath, "scratch.tmp"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	reason, err := e.m.ArchiveGuard(task.ID)
	if err != nil {
		t.Fatalf("ArchiveGuard() error = %v", err)
	}
	// May still be refused for unpushed commits (the task() helper commits).
	// So assert it's NOT refused for the tracked-change reason.
	if strings.Contains(reason, "uncommitted tracked change") {
		t.Fatalf("ArchiveGuard() reason = %q, untracked-only must not trigger tracked-change guard", reason)
	}
}
