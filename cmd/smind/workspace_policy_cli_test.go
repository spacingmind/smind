package main

import (
	"strconv"
	"strings"
	"testing"
)

func TestWorkspacePolicyCLI_ShowSetClear(t *testing.T) {
	_, s := newTestProfileDaemon(t)
	repo := newTestRepo(t)
	var code int
	out := captureStdout(t, func() { code = run([]string{"workspace", "create", repo, "W", "hard"}) })
	if code != 0 {
		t.Fatalf("workspace create = %d: %s", code, out)
	}
	wss, _ := s.ListWorkspaces()
	id := strconv.FormatInt(wss[0].ID, 10)

	out = captureStdout(t, func() { code = run([]string{"workspace", "policy", "show", id}) })
	if code != 0 || !strings.Contains(out, "dataClass: private") {
		t.Fatalf("show = %d: %q", code, out)
	}

	out = captureStdout(t, func() {
		code = run([]string{"workspace", "policy", "set", id, "--data-class", "open-source", "--deny-providers", "glm", "--default-model", "m1"})
	})
	if code != 0 || !strings.Contains(out, "dataClass: open-source") {
		t.Fatalf("set = %d: %q", code, out)
	}
	if !strings.Contains(out, "denyProviders: glm") || !strings.Contains(out, "defaultModel: m1") {
		t.Fatalf("set out = %q", out)
	}

	out = captureStdout(t, func() { code = run([]string{"workspace", "policy", "clear", id}) })
	if code != 0 || !strings.Contains(out, "dataClass: private") {
		t.Fatalf("clear = %d: %q", code, out)
	}
	if !strings.Contains(out, "denyProviders:") || strings.Contains(out, "denyProviders: glm") {
		t.Fatalf("clear out = %q", out)
	}
}
