package workspace

import (
	"context"
	"strings"
	"testing"

	"github.com/spacingmind/smind/internal/sshtarget"
	"github.com/spacingmind/smind/internal/sshtarget/sshfake"
	"github.com/spacingmind/smind/internal/testutil"
)

// SSHTarget_DiffReadBack: a task of an SSH workspace gets its worktree on the
// remote host, nothing on the local disk, and its diff is read back over SSH
// against the base commit recorded at creation.
func TestSSHTarget_DiffReadBack(t *testing.T) {
	testutil.Integration(t)
	t.Parallel()
	m := newTestManager(t)
	fake := &sshfake.Runner{Diff: "diff --git a/main.go b/main.go\n+hello\n"}
	m.SetSSHRunner(fake)
	ws, err := m.CreateWorkspace(newTestRepo(t), "W", "hard", nil)
	if err != nil {
		t.Fatal(err)
	}
	target := sshtarget.Target{User: "alice", Host: "build.example.com", RepoPath: "/srv/repo"}
	if err := m.SetSSHTarget(ws.ID, target); err != nil {
		t.Fatal(err)
	}

	task, err := m.CreateTask(ws.ID, nil, "Fix it")
	if err != nil {
		t.Fatalf("CreateTask() = %v", err)
	}
	if task.WorktreePath == nil || !strings.HasPrefix(*task.WorktreePath, "/srv/.smind-worktrees/repo/fix-it-") {
		t.Fatalf("worktree path = %v, want a remote path", task.WorktreePath)
	}
	if task.BaseSha != sshfake.BaseSha {
		t.Fatalf("base sha = %q", task.BaseSha)
	}
	if dirExists(*task.WorktreePath) {
		t.Fatalf("remote worktree %s exists on the local disk", *task.WorktreePath)
	}

	diff, err := m.DiffCtx(context.Background(), task.ID)
	if err != nil || diff != fake.Diff {
		t.Fatalf("DiffCtx() = %q, %v; want the remote diff", diff, err)
	}
	calls := fake.Calls()
	last := calls[len(calls)-1]
	if last.Target != target || !strings.Contains(last.Cmd, "cd '"+*task.WorktreePath+"'") || !strings.Contains(last.Cmd, sshfake.BaseSha) {
		t.Fatalf("diff ran as %+v", last)
	}

	// Archiving checkpoints and removes the remote worktree, never a local path.
	if _, err := m.ArchiveTask(task.ID); err != nil {
		t.Fatalf("ArchiveTask() = %v", err)
	}
	calls = fake.Calls()
	if got := calls[len(calls)-1].Cmd; !strings.Contains(got, "worktree remove --force") || !strings.Contains(got, "smind checkpoint") {
		t.Fatalf("archive ran %q", got)
	}
}

func TestSSHTarget_RejectsHostileTarget(t *testing.T) {
	testutil.Integration(t)
	t.Parallel()
	m := newTestManager(t)
	ws, err := m.CreateWorkspace(newTestRepo(t), "W", "hard", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.SetSSHTarget(ws.ID, sshtarget.Target{Host: "-oProxyCommand=evil", RepoPath: "/r"}); err == nil {
		t.Fatal("hostile host accepted")
	}
	if _, ok, _ := m.SSHTarget(ws.ID); ok {
		t.Fatal("a rejected target was stored")
	}
}

func TestSSHTarget_PerTaskIsolationAndWorkspaceChanges(t *testing.T) {
	testutil.Integration(t)
	t.Parallel()
	m := newTestManager(t)
	fake := &sshfake.Runner{Diff: "diff --git a/x b/x\n+remote\n"}
	m.SetSSHRunner(fake)
	ws, err := m.CreateWorkspace(newTestRepo(t), "W", "hard", nil)
	if err != nil {
		t.Fatal(err)
	}

	// Pre-existing local task stays local even after workspace sets an SSH target.
	localTask, err := m.CreateTask(ws.ID, nil, "Local first")
	if err != nil {
		t.Fatal(err)
	}
	if m.IsSSHTask(localTask.ID) {
		t.Fatal("local task should not be marked SSH")
	}

	// Explicit task-level SSH target on a local workspace works independently.
	taskTarget := sshtarget.Target{User: "bob", Host: "oneoff.example.com", RepoPath: "/opt/repo"}
	explicitTask, err := m.CreateTask(ws.ID, nil, "Explicit SSH", WithSSHTarget(taskTarget))
	if err != nil {
		t.Fatalf("CreateTask(WithSSHTarget) = %v", err)
	}
	if !m.IsSSHTask(explicitTask.ID) {
		t.Fatal("explicit SSH task should be marked SSH")
	}

	// Now set and then clear a workspace-level SSH target.
	wsTarget := sshtarget.Target{User: "alice", Host: "build.example.com", RepoPath: "/srv/repo"}
	if err := m.SetSSHTarget(ws.ID, wsTarget); err != nil {
		t.Fatal(err)
	}
	inheritedTask, err := m.CreateTask(ws.ID, nil, "Inherited SSH")
	if err != nil {
		t.Fatal(err)
	}
	if err := m.ClearSSHTarget(ws.ID); err != nil {
		t.Fatal(err)
	}

	// Local task still diffs locally (empty diff, no SSH call); SSH tasks still
	// diff over SSH even after the workspace target was cleared.
	beforeCalls := len(fake.Calls())
	if d, err := m.DiffCtx(context.Background(), localTask.ID); err != nil || d != "" {
		t.Fatalf("local DiffCtx = %q, %v", d, err)
	}
	if len(fake.Calls()) != beforeCalls {
		t.Fatal("local task diff unexpectedly invoked SSH")
	}
	if d, err := m.DiffCtx(context.Background(), inheritedTask.ID); err != nil || d != fake.Diff {
		t.Fatalf("inherited SSH task DiffCtx after clear = %q, %v", d, err)
	}
	if d, err := m.DiffCtx(context.Background(), explicitTask.ID); err != nil || d != fake.Diff {
		t.Fatalf("explicit SSH task DiffCtx = %q, %v", d, err)
	}
}
