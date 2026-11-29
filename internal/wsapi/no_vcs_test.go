package wsapi

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/workspace"
)

func forbidFolderGit(t *testing.T) {
	t.Helper()
	bin := t.TempDir()
	marker := filepath.Join(bin, "called")
	if e := os.WriteFile(filepath.Join(bin, "git"), []byte("#!/bin/sh\necho \"$@\" >> \""+marker+"\"\nexit 1\n"), 0755); e != nil {
		t.Fatal(e)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	t.Cleanup(func() {
		if _, e := os.Stat(marker); !os.IsNotExist(e) {
			t.Errorf("git ran: %v", e)
		}
	})
}

func Test_workspace_create_accepts_a_folder_without_git_over_the_wire(t *testing.T) {
	wm, db := newTestWorkspaceManager(t)
	srv := newTestWSServer(t, wm, newTestRunner(wm), db, "token")
	conn := dialWS(t, srv, "token")
	forbidFolderGit(t)
	dir := t.TempDir()
	resp := callWS(t, conn, "workspace.create", map[string]any{"path": dir, "title": "folder"})
	wantOK(t, resp, "workspace.create")
	var ws store.Workspace
	if e := json.Unmarshal(resp.Result, &ws); e != nil {
		t.Fatal(e)
	}
	if ws.ID == 0 || ws.Vcs != store.VcsNone {
		t.Fatalf("workspace: %s", resp.Result)
	}
	resp = callWS(t, conn, "task.create", map[string]any{"workspaceId": ws.ID, "title": "folder task"})
	wantOK(t, resp, "task.create")
	var task store.Task
	if e := json.Unmarshal(resp.Result, &task); e != nil {
		t.Fatal(e)
	}
	if !task.InPlace || task.Branch != nil {
		t.Fatalf("task: %s", resp.Result)
	}
}

func Test_git_methods_on_an_in_place_task_answer_not_tracked(t *testing.T) {
	wm, db := newTestWorkspaceManager(t)
	ws, e := wm.CreateWorkspace(t.TempDir(), "folder", "", nil)
	if e != nil {
		t.Fatal(e)
	}
	task, e := wm.CreateTask(ws.ID, nil, "folder")
	if e != nil {
		t.Fatal(e)
	}
	srv := newTestWSServer(t, wm, newTestRunner(wm), db, "token")
	conn := dialWS(t, srv, "token")
	forbidFolderGit(t)
	for _, method := range []string{"task.files", "task.diff", "task.commit", "task.git", "task.prPreview", "task.stage", "task.setBase"} {
		resp := callWS(t, conn, method, map[string]any{"taskId": task.ID, "message": "msg", "author": "human", "path": "file", "staged": true, "baseRef": "main"})
		if resp.Error == nil || resp.Error.Code != "not_tracked" {
			t.Errorf("%s: %+v", method, resp.Error)
		}
	}
	// The collectors must refuse before their git helpers, even if .git appears.
	if e := os.Mkdir(filepath.Join(ws.Path, ".git"), 0755); e != nil {
		t.Fatal(e)
	}
	val := newValidationService(db, nil)
	if _, e := val.Head(task.ID); !errors.Is(e, workspace.ErrNoVCS) {
		t.Errorf("validation head: %v", e)
	}
	steward := newStewardService(db, nil, val)
	if _, e := steward.Head(task.ID); !errors.Is(e, workspace.ErrNoVCS) {
		t.Errorf("steward head: %v", e)
	}
	collector := newStewardCollector(db, val, nil)
	if _, e := collector.collect(context.Background(), task.ID, ""); !errors.Is(e, workspace.ErrNoVCS) {
		t.Errorf("collect: %v", e)
	}
	resp := callWS(t, conn, "steward.review", map[string]any{"taskId": task.ID})
	if resp.Error == nil || resp.Error.Code != "not_tracked" {
		t.Errorf("review: %+v", resp.Error)
	}
	resp = callWS(t, conn, "validation.request", map[string]any{"taskId": task.ID})
	if resp.Error == nil || resp.Error.Code != "not_tracked" {
		t.Errorf("validation request: %+v", resp.Error)
	}
}

func Test_readiness_skips_the_tracked_env_check_without_git(t *testing.T) {
	wm, db := newTestWorkspaceManager(t)
	ws, e := wm.CreateWorkspace(t.TempDir(), "folder", "", nil)
	if e != nil {
		t.Fatal(e)
	}
	// Metadata is authoritative even if an agent later adds .git.
	if e := os.Mkdir(filepath.Join(ws.Path, ".git"), 0755); e != nil {
		t.Fatal(e)
	}
	forbidFolderGit(t)
	srv := newTestWSServer(t, wm, newTestRunner(wm), db, "token")
	conn := dialWS(t, srv, "token")
	wantOK(t, callWS(t, conn, "workspace.readiness", map[string]any{"workspaceId": ws.ID}), "readiness")
}

func Test_fleet_git_metadata_and_ref_fetch_skip_gitless_workspaces(t *testing.T) {
	wm, db := newTestWorkspaceManager(t)
	ws, e := wm.CreateWorkspace(t.TempDir(), "folder", "", nil)
	if e != nil {
		t.Fatal(e)
	}
	forbidFolderGit(t)
	src := &fleetSource{db: db, ws: wm}
	if got := src.meta(ws); got.repoURL != "" || got.defaultBranch != "" {
		t.Fatalf("git metadata: %+v", got)
	}
	backend := &fleetBackend{db: db}
	if _, e := backend.CreateTask(ws.ID, "remote", "main", ""); !errors.Is(e, workspace.ErrNoVCS) {
		t.Fatalf("fetch without git: %v", e)
	}
}
