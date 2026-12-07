package main

import (
	"strconv"
	"strings"
	"testing"
)

func TestWorkspaceModeCLI_ShowSetPreset(t *testing.T) {
	_, s := newTestProfileDaemon(t)
	repo := newTestRepo(t)
	var code int
	if out := captureStdout(t, func() { code = run([]string{"workspace", "create", repo, "W", "hard"}) }); code != 0 {
		t.Fatalf("workspace create = %d: %s", code, out)
	}
	wss, _ := s.ListWorkspaces()
	id := strconv.FormatInt(wss[0].ID, 10)

	out := captureStdout(t, func() { code = run([]string{"workspace", "mode", id}) })
	if code != 0 || !strings.Contains(out, "mode: supervised") {
		t.Fatalf("show = %d: %q", code, out)
	}
	out = captureStdout(t, func() { code = run([]string{"workspace", "mode", id, "steward"}) })
	if code != 0 || !strings.Contains(out, "mode: steward") {
		t.Fatalf("set steward = %d: %q", code, out)
	}
	out = captureStdout(t, func() { code = run([]string{"workspace", "preset", id, "team"}) })
	if code != 0 || !strings.Contains(out, "mode: supervised") || !strings.Contains(out, "preset: team") {
		t.Fatalf("preset team = %d: %q", code, out)
	}
	out = captureStdout(t, func() { code = run([]string{"workspace", "preset", id, "managed"}) })
	if code != 0 || !strings.Contains(out, "mode: steward") || !strings.Contains(out, "missing: a supervisor profile") {
		t.Fatalf("preset managed = %d: %q", code, out)
	}
	if code = run([]string{"workspace", "mode", id, "auto"}); code != 2 {
		t.Fatalf("an unknown mode exited %d, want 2", code)
	}
}
