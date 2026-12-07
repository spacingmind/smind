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

func TestWorkspacePermissions_CLI_PrintsAndSetsScope(t *testing.T) {
	_, s := newTestProfileDaemon(t)
	repo := newTestRepo(t)
	var code int
	if out := captureStdout(t, func() { code = run([]string{"workspace", "create", repo, "W", "hard"}) }); code != 0 {
		t.Fatalf("workspace create = %d: %s", code, out)
	}
	wss, _ := s.ListWorkspaces()
	id := strconv.FormatInt(wss[0].ID, 10)

	out := captureStdout(t, func() { code = run([]string{"workspace", "permissions", id}) })
	for _, want := range []string{"SCOPE", "git-remote", "network", "no-force-push", "onboarding has not run"} {
		if code != 0 || !strings.Contains(out, want) {
			t.Fatalf("print = %d, missing %q in:\n%s", code, want, out)
		}
	}
	out = captureStdout(t, func() { code = run([]string{"workspace", "permissions", id, "network", "allow"}) })
	if code != 0 || !strings.Contains(out, "network") || !strings.Contains(out, "allow") || strings.Contains(out, "onboarding has not run") {
		t.Fatalf("set network = %d:\n%s", code, out)
	}
	if got, _ := s.ListWorkspaceScopes(wss[0].ID); got["network"] != "allow" || got["read"] != "allow" {
		t.Fatalf("stored scopes = %v", got)
	}
	out = captureStdout(t, func() { code = run([]string{"workspace", "permissions", id, "--rules"}) })
	if code != 0 || !strings.Contains(out, "scope-network-curl") {
		t.Fatalf("--rules = %d:\n%s", code, out)
	}
	// Fixed floors and bad values are refused and store nothing.
	for _, bad := range [][]string{{"no-merge", "allow"}, {"money-infra", "allow"}, {"host", "allow"}, {"bogus", "ask"}} {
		if code = run(append([]string{"workspace", "permissions", id}, bad...)); code == 0 {
			t.Errorf("%v accepted", bad)
		}
	}
	if code = run([]string{"workspace", "permissions"}); code != 2 {
		t.Errorf("no id exited %d, want 2", code)
	}
}
