package wsapi

import (
	"encoding/json"
	"testing"

	"github.com/spacingmind/smind/internal/scratch"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/workspace"
)

func TestTaskCreate_WorktreeDefault_ProfileAndExplicitOverride(t *testing.T) {
	wm, db := newTestWorkspaceManager(t)
	sm := scratch.New(t.TempDir())
	wm.SetScratchManager(sm)
	wm.SetScratchCleaner(func(id int64) { _, _ = sm.Remove(id) })
	ws, err := wm.CreateWorkspace(newTestRepo(t), "repo", "hard", nil)
	if err != nil {
		t.Fatal(err)
	}
	orch := true
	prof, err := db.CreateAgentProfile(store.AgentProfile{Name: "supervisor", Provider: "glm", OrchestrationTools: &orch, ChildPolicy: "profiles"})
	if err != nil {
		t.Fatal(err)
	}
	srv := newTestWSServer(t, wm, newTestRunner(wm), db, "token")
	conn := dialWS(t, srv, "token")
	for _, tc := range []struct {
		name, mode, want string
		profile          int64
	}{
		{"default", "", "git", 0}, {"explicit", "none", "none", 0},
		{"supervisor", "", "none", prof.ID}, {"override", "git", "git", prof.ID},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resp := callWS(t, conn, "task.create", map[string]any{"workspaceId": ws.ID, "title": tc.name, "worktree": tc.mode, "profileId": tc.profile})
			wantOK(t, resp, "task.create")
			var task store.Task
			if err := json.Unmarshal(resp.Result, &task); err != nil {
				t.Fatal(err)
			}
			if task.WorktreeMode != tc.want {
				t.Fatalf("mode = %s want %s", task.WorktreeMode, tc.want)
			}
			if tc.want == "none" && (task.Branch != nil || task.WorktreePath == nil || *task.WorktreePath != sm.Dir(task.ID)) {
				t.Fatalf("scratch task = %+v", task)
			}
		})
	}
	// A human-created child must not acquire an implicit base ref in scratch mode.
	parent, err := wm.CreateTask(ws.ID, nil, "parent")
	if err != nil {
		t.Fatal(err)
	}
	wantOK(t, callWS(t, conn, "task.create", map[string]any{"workspaceId": ws.ID, "title": "child", "parentTaskId": parent.ID, "worktree": "none"}), "scratch child")
}

func TestGitActions_WorktreeNone_RefusedTyped(t *testing.T) {
	wm, db := newTestWorkspaceManager(t)
	wm.SetScratchManager(scratch.New(t.TempDir()))
	ws, err := wm.CreateWorkspace(newTestRepo(t), "repo", "hard", nil)
	if err != nil {
		t.Fatal(err)
	}
	task, err := wm.CreateTask(ws.ID, nil, "scratch", workspace.WithWorktreeMode("none"))
	if err != nil {
		t.Fatal(err)
	}
	srv := newTestWSServer(t, wm, newTestRunner(wm), db, "token")
	conn := dialWS(t, srv, "token")
	forbidFolderGit(t)
	for _, method := range []string{"task.files", "task.diff", "task.commit", "task.git", "task.prPreview", "task.push", "task.createPr", "task.updatePr", "task.stage", "task.setBase", "task.updateFromBase"} {
		resp := callWS(t, conn, method, map[string]any{"taskId": task.ID, "message": "msg", "author": "human", "path": "file", "staged": true, "baseRef": "main", "strategy": "merge", "title": "Scratch PR", "baseBranch": "main"})
		if resp.Error == nil || resp.Error.Code != "not_tracked" {
			t.Errorf("%s: %+v", method, resp.Error)
		}
	}
	resp := callWS(t, conn, "task.gitList", map[string]any{"workspaceId": ws.ID})
	if resp.Error == nil || resp.Error.Code != "not_tracked" {
		t.Fatalf("git list: %+v", resp.Error)
	}
}
