package main

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/spacingmind/smind/internal/accounts"
	"github.com/spacingmind/smind/internal/auth"
	"github.com/spacingmind/smind/internal/profiles"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner"
	"github.com/spacingmind/smind/internal/testutil"
	"github.com/spacingmind/smind/internal/workspace"
	"github.com/spacingmind/smind/internal/wsapi"
)

// TestProfileCheck_CLI verifies AC5 (`smind profile check <id>`) and AC4
// (`smind task send` prints preflight warnings to stderr).
func TestProfileCheck_CLI(t *testing.T) {
	testutil.Integration(t)
	home := t.TempDir()
	t.Setenv("SMIND_HOME", home)

	policyDir := filepath.Join(home, "steward")
	if err := os.MkdirAll(policyDir, 0o700); err != nil {
		t.Fatal(err)
	}
	policyYAML := `version: 1
rules:
  - id: lead-codex-only
    action: allow
    why: "Only lead-codex is covered"
    match:
      seats: [lead-codex]
      tool: Bash
      command:
        argv0: go
        subcommand: test
      paths:
        within: ["{worktree}"]
`
	if err := os.WriteFile(filepath.Join(policyDir, "policy.yaml"), []byte(policyYAML), 0o600); err != nil {
		t.Fatal(err)
	}

	s, err := store.Open(filepath.Join(t.TempDir(), "smind.db"))
	if err != nil {
		t.Fatalf("store.Open() error = %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	wm := workspace.New(s)
	runner := taskrunner.New(wm)
	registry := accounts.New(s)
	token, err := auth.LoadOrCreateToken(home)
	if err != nil {
		t.Fatalf("LoadOrCreateToken() error = %v", err)
	}
	api, err := wsapi.New(wm, registry, runner, s, token)
	if err != nil {
		t.Fatalf("wsapi.New() error = %v", err)
	}
	t.Cleanup(api.Close)
	srv := httptest.NewServer(api.Handler)
	t.Cleanup(srv.Close)
	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatalf("parse server URL: %v", err)
	}
	if err := os.WriteFile(filepath.Join(home, "config.yaml"), []byte("server:\n  port: "+u.Port()+"\n"), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}

	profs := profiles.New(s)
	warnProf, err := profs.Create(store.AgentProfile{
		Name:     "lead-new",
		Provider: "glm",
	})
	if err != nil {
		t.Fatal(err)
	}
	badProf, err := s.CreateAgentProfile(store.AgentProfile{
		Name:          "lead-bad-think",
		Provider:      "glm",
		ThinkingLevel: "medium",
	})
	if err != nil {
		t.Fatal(err)
	}

	// 1. Human-readable output for a profile with a policy warning: exits 0 and shows WARN.
	var code int
	out := captureStdout(t, func() {
		code = run([]string{"profile", "check", strconv.FormatInt(warnProf.ID, 10)})
	})
	if code != 0 {
		t.Fatalf("profile check (warn) exit = %d, want 0; stdout:\n%s", code, out)
	}
	if !strings.Contains(out, "WARN") || !strings.Contains(out, "policy_seat") || !strings.Contains(out, "lead-new") {
		t.Fatalf("profile check (warn) stdout = %q, want WARN policy_seat mentioning lead-new", out)
	}

	// 2. JSON output for the same profile.
	out = captureStdout(t, func() {
		code = run([]string{"profile", "check", strconv.FormatInt(warnProf.ID, 10), "--json"})
	})
	if code != 0 {
		t.Fatalf("profile check --json exit = %d, want 0; stdout:\n%s", code, out)
	}
	var parsed profileCheckResult
	if err := json.Unmarshal([]byte(out), &parsed); err != nil {
		t.Fatalf("decode profile check --json: %v\nraw: %s", err, out)
	}
	if !parsed.OK || len(parsed.Warnings) == 0 {
		t.Fatalf("profile check --json = %+v, want OK=true and non-empty Warnings", parsed)
	}

	// 3. Failing profile (invalid thinking level) exits 1 and prints FAIL.
	out = captureStdout(t, func() {
		code = run([]string{"profile", "check", strconv.FormatInt(badProf.ID, 10)})
	})
	if code != 1 {
		t.Fatalf("profile check (fail) exit = %d, want 1; stdout:\n%s", code, out)
	}
	if !strings.Contains(out, "FAIL") || !strings.Contains(out, "thinking") {
		t.Fatalf("profile check (fail) stdout = %q, want FAIL thinking", out)
	}
}

// TestTaskSend_SeatNotInPolicy_CLIWarns verifies AC4's CLI surface: `smind task send`
// prints the policy-seat warning to stderr and still starts the run.
func TestTaskSend_SeatNotInPolicy_CLIWarns(t *testing.T) {
	testutil.Integration(t)
	client, taskID := hangingTask(t)
	policyDir := filepath.Join(os.Getenv("SMIND_HOME"), "steward")
	if err := os.MkdirAll(policyDir, 0o700); err != nil {
		t.Fatal(err)
	}
	policyYAML := `version: 1
rules:
  - id: lead-codex-only
    action: allow
    why: "Only lead-codex is covered"
    match:
      seats: [lead-codex]
      tool: Bash
      command:
        argv0: go
        subcommand: test
      paths:
        within: ["{worktree}"]
`
	if err := os.WriteFile(filepath.Join(policyDir, "policy.yaml"), []byte(policyYAML), 0o600); err != nil {
		t.Fatal(err)
	}
	var prof store.AgentProfile
	if err := client.Call(context.Background(), "profile.create", map[string]any{
		"name": "lead-unlisted", "provider": "glm",
	}, &prof); err != nil {
		t.Fatalf("profile.create: %v", err)
	}

	code, stdout, stderr := sendCaptured(t, []string{"task", "send", taskID, "hello", "--profile", strconv.FormatInt(prof.ID, 10), "--detach"})
	if code != 0 {
		t.Fatalf("task send exit = %d, want 0; stderr = %q", code, stderr)
	}
	runID := strings.TrimSpace(stdout)
	defer stopRun(t, client, runID)
	if !strings.Contains(stderr, "warning:") || !strings.Contains(stderr, "lead-unlisted") || !strings.Contains(stderr, "ask a human") {
		t.Fatalf("task send stderr = %q, want warning naming lead-unlisted and asking a human", stderr)
	}
}
