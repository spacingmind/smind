package wsapi

import (
	"context"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/spacingmind/smind/internal/attach"
	"github.com/spacingmind/smind/internal/ghctx"
)

// fakeForgeBins puts a `gh` and a `git` that leave a marker first on PATH.
func fakeForgeBins(t *testing.T) string {
	t.Helper()
	bin := t.TempDir()
	marker := filepath.Join(bin, "called")
	for _, name := range []string{"gh", "git"} {
		script := "#!/bin/sh\necho " + name + " >> \"" + marker + "\"\nexit 1\n"
		if err := os.WriteFile(filepath.Join(bin, name), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	return marker
}

func Test_forge_search_and_attach_skip_folders_without_git(t *testing.T) {
	wm, db := newTestWorkspaceManager(t)
	ws, err := wm.CreateWorkspace(t.TempDir(), "folder", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	task, err := wm.CreateTask(ws.ID, nil, "folder")
	if err != nil {
		t.Fatal(err)
	}
	marker := fakeForgeBins(t)
	var calls atomic.Int32
	stub := func(context.Context, string, ...string) (string, error) {
		calls.Add(1)
		return "", errors.New("must not run")
	}
	api, err := New(wm, newTestAccountsRegistry(t), newTestRunner(wm), db, "tok")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(api.Close)
	gh := &githubHolder{c: ghctx.New(ghctx.WithRunner(stub))}
	api.SetGithubClient(gh.c)
	srv := httptest.NewServer(api.Handler)
	t.Cleanup(srv.Close)
	conn := dialWS(t, srv, "tok")

	for _, params := range []map[string]any{
		{"taskId": task.ID, "kind": "pr", "query": "x"},
		{"workspaceId": ws.ID, "kind": "issue", "query": "x"},
	} {
		resp := callWS(t, conn, "forge.search", params)
		if resp.Error == nil || resp.Error.Code != "not_tracked" {
			t.Errorf("forge.search %v: %+v", params, resp.Error)
		}
	}
	_, err = fetchForgeSnapshot(context.Background(), wm, gh, task.ID, "github", "pr", 7, "")
	var ae *attach.Error
	if !errors.As(err, &ae) || ae.Code != "not_tracked" {
		t.Errorf("fetchForgeSnapshot err = %v", err)
	}
	if calls.Load() != 0 {
		t.Errorf("gh stub ran %d times", calls.Load())
	}
	if _, statErr := os.Stat(marker); !os.IsNotExist(statErr) {
		t.Errorf("a fake gh/git ran: %v", statErr)
	}
}
