package main

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/workspace"
)

func Test_seed_review_skips_gitless_task_head(t *testing.T) {
	for _, inplace := range []bool{true, false} {
		t.Run(strconv.FormatBool(inplace), func(t *testing.T) {
			st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer st.Close()
			vcs := store.VcsNone
			if inplace {
				vcs = store.VcsGit
			}
			dir := t.TempDir()
			ws, err := st.CreateWorkspaceWithVcs(dir, "folder", "", vcs)
			if err != nil {
				t.Fatal(err)
			}
			task, err := st.CreateTask(store.Task{WorkspaceID: ws.ID, Title: "folder", Status: "created", InPlace: inplace, WorktreePath: &dir})
			if err != nil {
				t.Fatal(err)
			}
			bin := t.TempDir()
			marker := filepath.Join(bin, "called")
			if err := os.WriteFile(filepath.Join(bin, "git"), []byte("#!/bin/sh\necho git >> \""+marker+"\"\nexit 1\n"), 0755); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
			h := &harness{store: st, workDir: filepath.Join(t.TempDir(), "missing")}
			if _, err = h.seedReview([]string{strconv.FormatInt(task.ID, 10), "ACCEPTED"}); !errors.Is(err, workspace.ErrNoVCS) {
				t.Errorf("seed review: %v", err)
			}
			if _, err = os.Stat(marker); !os.IsNotExist(err) {
				t.Errorf("git ran: %v", err)
			}
		})
	}
}
