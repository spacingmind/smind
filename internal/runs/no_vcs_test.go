package runs

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/store"
)

func Test_in_place_provenance_spawns_no_git(t *testing.T) {
	for _, inplace := range []bool{true, false} {
		t.Run(map[bool]string{true: "in_place", false: "workspace_none"}[inplace], func(t *testing.T) {
			wm, st := newTestWorkspaceManager(t)
			ws, err := wm.CreateWorkspace(t.TempDir(), "folder", "", nil)
			if err != nil {
				t.Fatal(err)
			}
			var task store.Task
			if inplace {
				task, err = wm.CreateTask(ws.ID, nil, "folder")
				if err == nil {
					err = st.SetWorkspaceVcs(ws.ID, store.VcsGit)
				}
			} else {
				// Defend legacy metadata too: workspace none without the task flag.
				task, err = st.CreateTask(store.Task{WorkspaceID: ws.ID, Title: "legacy", Status: "created", WorktreePath: &ws.Path})
			}
			if err != nil {
				t.Fatal(err)
			}
			// Even after git init, the persisted in-place flag forbids git.
			if err = os.Mkdir(filepath.Join(ws.Path, ".git"), 0755); err != nil {
				t.Fatal(err)
			}
			bin := t.TempDir()
			marker := filepath.Join(bin, "called")
			if err = os.WriteFile(filepath.Join(bin, "git"), []byte("#!/bin/sh\necho \"$@\" >> \""+marker+"\"\nexit 1\n"), 0755); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
			reg := newTestRegistry(t, st)
			row, err := st.CreateRun(store.Run{ID: "gitless", TaskID: task.ID, Provider: "glm", Status: "running", StartedAt: time.Now()})
			if err != nil {
				t.Fatal(err)
			}
			r := &run{id: row.ID, taskID: task.ID, worktree: ws.Path}
			reg.captureProvenance(context.Background(), r, true)
			reg.captureProvenance(context.Background(), r, false)
			got, err := st.GetRun(row.ID)
			if err != nil {
				t.Fatal(err)
			}
			if got.BaseSHA != nil || got.HeadSHA != nil || got.Dirty != nil || r.baseSHA != nil || r.headSHA != nil || r.dirty != nil {
				t.Fatalf("provenance recorded for gitless task: %+v", got)
			}
			if _, err = os.Stat(marker); !os.IsNotExist(err) {
				t.Fatalf("git ran: %v", err)
			}
		})
	}
}
