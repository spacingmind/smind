package runs

import (
	"context"
	"errors"
	"testing"

	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/workspace"
)

func Test_start_rechecks_the_workspace_vcs(t *testing.T) {
	for _, entry := range []string{"Start", "StartWhenBusy"} {
		t.Run(entry, func(t *testing.T) {
			for _, setupBusy := range []bool{false, true} {
				t.Run(map[bool]string{false: "idle", true: "before-busy-check"}[setupBusy], func(t *testing.T) {
					e, _ := newFolderEnv(t)
					task := e.task
					if setupBusy {
						if _, err := e.st.UpdateTaskSetup(task.ID, workspace.SetupRunning, "", ""); err != nil {
							t.Fatal(err)
						}
					}
					runGitT(t, *task.WorktreePath, "init")
					before, err := e.wm.GetWorkspace(task.WorkspaceID)
					if err != nil || before.Vcs != store.VcsNone {
						t.Fatalf("before start = %+v, %v", before, err)
					}
					if entry == "Start" {
						_, err = folderStart(e, context.Background(), task)
					} else {
						_, err = folderSend(e, task, WhenBusyReject)
					}
					if setupBusy {
						var busy *SetupBusyError
						if !errors.As(err, &busy) {
							t.Fatalf("start = %v, want setup busy", err)
						}
						if len(e.reg.List(0)) != 0 {
							t.Fatal("busy start registered a run")
						}
					} else if err != nil {
						t.Fatal(err)
					}
					after, err := e.wm.GetWorkspace(task.WorkspaceID)
					if err != nil || after.Vcs != store.VcsGit {
						t.Fatalf("workspace after %s = %+v, %v; want git", entry, after, err)
					}
					existing, err := e.wm.GetTask(task.ID)
					if err != nil || !existing.InPlace || existing.WorktreePath == nil || *existing.WorktreePath != *task.WorktreePath || existing.Branch != nil {
						t.Fatalf("task stopped running in place: %+v, %v", existing, err)
					}
				})
			}
		})
	}
}
