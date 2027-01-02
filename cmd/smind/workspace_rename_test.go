package main

import (
	"strconv"
	"strings"
	"testing"

	"github.com/spacingmind/smind/internal/store"
)

func TestWorkspaceRenameCLI(t *testing.T) {
	_, db := newTestProfileDaemon(t)
	w, err := db.CreateWorkspace(store.Workspace{Title: "old", Path: newTestRepo(t), RoutingPolicy: "hard"})
	if err != nil {
		t.Fatal(err)
	}
	id := strconv.FormatInt(w.ID, 10)
	for _, args := range [][]string{{id, " "}, {"bad", "new"}, {id}} {
		if code := cmdWorkspaceRename(args); code != 2 {
			t.Fatalf("%v returned %d", args, code)
		}
	}
	var code int
	out := captureStdout(t, func() { code = run([]string{"workspace", "rename", id, "new title"}) })
	if code != 0 || !strings.Contains(out, "new title") {
		t.Fatalf("rename returned %d %q", code, out)
	}
	if got, err := db.GetWorkspace(w.ID); err != nil || got.Title != "new title" || got.Path != w.Path {
		t.Fatalf("renamed %+v %v", got, err)
	}
}
