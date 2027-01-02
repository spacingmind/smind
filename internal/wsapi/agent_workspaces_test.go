package wsapi

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spacingmind/smind/internal/config"
	"github.com/spacingmind/smind/internal/store"
)

func TestAgentWorkspaceLifecycle(t *testing.T) {
	t.Setenv("SMIND_HOME", t.TempDir())
	if err := config.Set("tools.workspaces", "true"); err != nil {
		t.Fatal(err)
	}
	e := newIdentEnv(t, "hang")
	agent := e.identified(t)
	repo := newTestRepo(t)
	fake := t.TempDir()
	if err := os.Mkdir(filepath.Join(fake, ".git"), 0700); err != nil {
		t.Fatal(err)
	}
	for name, p := range map[string]map[string]any{
		"missing":       {"path": filepath.Join(repo, "missing"), "title": "missing"},
		"relative":      {"path": ".", "title": "relative"},
		"plain":         {"path": t.TempDir(), "title": "plain"},
		"empty git dir": {"path": fake, "title": "fake"},
		"new folder":    {"path": repo, "newFolder": map[string]string{"name": "new"}, "title": "new"},
		"empty title":   {"path": repo, "title": " "},
	} {
		t.Run(name, func(t *testing.T) {
			if r := callWS(t, agent, "agentWorkspace.create", p); r.Error == nil {
				t.Fatal("accepted invalid workspace")
			}
		})
	}
	wr := callWS(t, agent, "agentWorkspace.create", map[string]any{"path": repo, "title": "added"})
	wantOK(t, wr, "create")
	var w store.Workspace
	if err := json.Unmarshal(wr.Result, &w); err != nil || w.ID == 0 || w.Path != repo || w.Title != "added" || w.CreatedByClient != "run:"+e.runID {
		t.Fatalf("created %+v %v", w, err)
	}
	human := callWS(t, e.admin, "workspace.create", map[string]any{"path": newTestRepo(t), "title": "human", "clientId": "run:" + e.runID})
	wantOK(t, human, "human create")
	var h store.Workspace
	if err := json.Unmarshal(human.Result, &h); err != nil {
		t.Fatal(err)
	}
	rename := map[string]any{"id": h.ID, "title": "renamed"}
	wantOK(t, callWS(t, e.admin, "workspace.rename", rename), "human rename")
	if got, err := e.db.GetWorkspace(h.ID); err != nil || got.Title != "renamed" {
		t.Fatalf("rename: %+v %v", got, err)
	}
	for _, m := range []string{"workspace.rename", "workspace.create", "workspace.delete"} {
		wantForbidden(t, callWS(t, agent, m, rename), "not available")
	}
	task, err := e.wm.CreateTask(w.ID, nil, "work")
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(*task.WorktreePath, "scenario")
	if err := os.WriteFile(file, []byte("hang"), 0600); err != nil {
		t.Fatal(err)
	}
	run := startRun(t, e.admin, map[string]any{"taskId": task.ID, "provider": "glm", "prompt": "wait"})
	for _, method := range []string{"agentWorkspace.rename", "agentWorkspace.remove"} {
		t.Run(method, func(t *testing.T) {
			wantForbidden(t, callWS(t, agent, method, rename), "agent-created")
			r := callWS(t, agent, method, map[string]any{"id": w.ID, "title": "changed"})
			if r.Error == nil || !strings.Contains(r.Error.Message, "running") {
				t.Fatalf("expected busy refusal: %+v", r.Error)
			}
		})
	}
	if err := e.api.Runs.Stop(run.RunID); err != nil {
		t.Fatal(err)
	}
	waitRunEnd(t, e.api.Runs, run.RunID)
	wantOK(t, callWS(t, agent, "agentWorkspace.rename", map[string]any{"id": w.ID, "title": "new title"}), "rename")
	if got, err := e.db.GetWorkspace(w.ID); err != nil || got.Title != "new title" {
		t.Fatalf("rename: %+v %v", got, err)
	}
	wantOK(t, callWS(t, agent, "agentWorkspace.remove", map[string]any{"id": w.ID}), "remove")
	if _, err := e.db.GetWorkspace(w.ID); err == nil {
		t.Fatal("workspace still registered")
	}
	if data, err := os.ReadFile(file); err != nil || string(data) != "hang" {
		t.Fatalf("worktree changed: %s %v", data, err)
	}
	if _, err := os.Stat(filepath.Join(repo, ".git")); err != nil {
		t.Fatal(err)
	}
}
