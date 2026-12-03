package runs

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/scratch"
	"github.com/spacingmind/smind/internal/workspace"
)

func TestRun_WorktreeNone_ScratchCwdAndEmptyProvenance(t *testing.T) {
	for _, initialized := range []bool{false, true} {
		t.Run(map[bool]string{false: "empty", true: "git_init_in_scratch"}[initialized], func(t *testing.T) {
			wm, st := newTestWorkspaceManager(t)
			sm := scratch.New(t.TempDir())
			wm.SetScratchManager(sm)
			ws, err := wm.CreateWorkspace(newTestRepo(t), "repo", "hard", nil)
			if err != nil {
				t.Fatal(err)
			}
			task, err := wm.CreateTask(ws.ID, nil, "scratch", workspace.WithWorktreeMode("none"))
			if err != nil {
				t.Fatal(err)
			}
			dir := sm.Dir(task.ID)
			if initialized {
				runGitT(t, dir, "init")
				runGitT(t, dir, "-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "--allow-empty", "-m", "scratch")
			}
			if err := os.WriteFile(filepath.Join(dir, "scenario"), []byte("hang"), 0600); err != nil {
				t.Fatal(err)
			}
			reg := newTestRegistry(t, st)
			runner := newTestRunner(wm)
			id := provStart(t, reg, wm, runner, task)
			waitForHistoryLen(t, reg, id, 1, 5*time.Second)
			if _, err := os.Stat(filepath.Join(dir, "session-init-method")); err != nil {
				t.Fatalf("agent did not run in scratch: %v", err)
			}
			if err := reg.Stop(id); err != nil {
				t.Fatal(err)
			}
			waitForStatus(t, reg, id, StatusStopped, 5*time.Second)
			// Capture runs at both boundaries even when scratch contains its own git repo.
			row, err := st.GetRun(id)
			if err != nil {
				t.Fatal(err)
			}
			if row.BaseSHA != nil || row.HeadSHA != nil || row.Dirty != nil {
				t.Fatalf("scratch git provenance: %+v", row)
			}
			r := &run{id: id, taskID: task.ID, worktree: dir}
			reg.captureProvenance(context.Background(), r, true)
			if r.baseSHA != nil {
				t.Fatal("scratch capture was not skipped")
			}
		})
	}
}
