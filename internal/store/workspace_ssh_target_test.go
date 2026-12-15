package store

import (
	"path/filepath"
	"testing"
)

func TestWorkspaceAndTaskSSHTargets(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "smind.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })

	ws, err := s.CreateWorkspace(Workspace{Path: t.TempDir(), Title: "ws"})
	if err != nil {
		t.Fatal(err)
	}

	if _, ok, err := s.GetWorkspaceSSHTarget(ws.ID); err != nil || ok {
		t.Fatalf("initial GetWorkspaceSSHTarget = ok:%v err:%v, want false, nil", ok, err)
	}

	wantWS := WorkspaceSSHTarget{
		WorkspaceID: ws.ID,
		Host:        "gpu.example.com",
		User:        "alice",
		Port:        2222,
		RepoPath:    "/srv/repo",
		Claude:      "/usr/local/bin/claude",
	}
	if err := s.SetWorkspaceSSHTarget(wantWS); err != nil {
		t.Fatal(err)
	}
	gotWS, ok, err := s.GetWorkspaceSSHTarget(ws.ID)
	if err != nil || !ok {
		t.Fatalf("GetWorkspaceSSHTarget = %+v, %v, %v", gotWS, ok, err)
	}
	if gotWS.Host != wantWS.Host || gotWS.User != wantWS.User || gotWS.Port != wantWS.Port || gotWS.RepoPath != wantWS.RepoPath || gotWS.Claude != wantWS.Claude {
		t.Fatalf("GetWorkspaceSSHTarget mismatch: got %+v want %+v", gotWS, wantWS)
	}

	task, err := s.CreateTask(Task{WorkspaceID: ws.ID, Title: "t1", Status: "created"})
	if err != nil {
		t.Fatal(err)
	}
	wantTask := TaskSSHTarget{
		TaskID:   task.ID,
		Host:     "worker.example.com",
		User:     "bob",
		Port:     2200,
		RepoPath: "/opt/repo",
	}
	if err := s.SetTaskSSHTarget(wantTask); err != nil {
		t.Fatal(err)
	}
	gotTask, ok, err := s.GetTaskSSHTarget(task.ID)
	if err != nil || !ok {
		t.Fatalf("GetTaskSSHTarget = %+v, %v, %v", gotTask, ok, err)
	}
	if gotTask.Host != wantTask.Host || gotTask.User != wantTask.User || gotTask.Port != wantTask.Port || gotTask.RepoPath != wantTask.RepoPath {
		t.Fatalf("GetTaskSSHTarget mismatch: got %+v want %+v", gotTask, wantTask)
	}

	if err := s.ClearWorkspaceSSHTarget(ws.ID); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := s.GetWorkspaceSSHTarget(ws.ID); err != nil || ok {
		t.Fatalf("after clear GetWorkspaceSSHTarget = ok:%v err:%v", ok, err)
	}
	// Task binding survives workspace clear, and cascades on task delete.
	if _, ok, err := s.GetTaskSSHTarget(task.ID); err != nil || !ok {
		t.Fatalf("task target should survive workspace clear: ok:%v err:%v", ok, err)
	}
	if err := s.DeleteTask(task.ID); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := s.GetTaskSSHTarget(task.ID); err != nil || ok {
		t.Fatalf("task target should cascade delete: ok:%v err:%v", ok, err)
	}
}
