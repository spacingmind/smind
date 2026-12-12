package wsapi

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/profiles"
	"github.com/spacingmind/smind/internal/runs/failure"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/testutil"
)

type stubProviderQuota struct {
	until map[string]time.Time
}

func (s *stubProviderQuota) ExhaustedUntil(provider string, now time.Time) (time.Time, bool) {
	u, ok := s.until[provider]
	return u, ok && u.After(now)
}

func (s *stubProviderQuota) ExhaustedProviders(now time.Time) map[string]time.Time {
	out := map[string]time.Time{}
	for p, u := range s.until {
		if u.After(now) {
			out[p] = u
		}
	}
	return out
}

// TestPreflight_ExpiredLogin_Refuses verifies AC1: an expired or missing
// provider login refuses task.create --profile and run.start before any
// process starts, naming the provider and the login command, while a provider
// with no reliable login signal reports "unknown" and does not refuse.
func TestPreflight_ExpiredLogin_Refuses(t *testing.T) {
	testutil.Integration(t)
	wm, db := newTestWorkspaceManager(t)
	task := newTestTask(t, wm, "")
	api, err := New(wm, newTestAccountsRegistry(t), newTestRunner(wm), db, "tok")
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	t.Cleanup(api.Close)
	srv := httptest.NewServer(api.Handler)
	t.Cleanup(srv.Close)
	ws := dialWS(t, srv, "tok")

	profs := profiles.New(db)
	prof, err := profs.Create(store.AgentProfile{
		Name:     "lead-claude",
		Provider: "claude-native",
	})
	if err != nil {
		t.Fatalf("create profile: %v", err)
	}

	// Before any auth failure: login is "unknown" and does not refuse profile.check.
	before := callWS(t, ws, "profile.check", map[string]any{"id": prof.ID})
	wantOK(t, before, "profile.check before auth_expired")
	var beforeRes preflightResult
	if err := json.Unmarshal(before.Result, &beforeRes); err != nil {
		t.Fatalf("decode profile.check: %v", err)
	}
	if !beforeRes.OK {
		t.Fatalf("profile.check before auth_expired: OK = false, checks = %+v", beforeRes.Checks)
	}
	foundUnknown := false
	for _, c := range beforeRes.Checks {
		if c.Name == "login" && c.Status == preflightUnknown {
			foundUnknown = true
		}
	}
	if !foundUnknown {
		t.Fatalf("expected login check status=unknown before auth failure, got %+v", beforeRes.Checks)
	}

	// Mark claude-native as recently auth_expired (the same signal Settings -> Providers uses).
	api.gate.onFailure("claude-native", "", failure.KindAuthExpired)

	// task.create with profileId refuses before creating any task.
	beforeTasks, err := db.ListTasksByWorkspace(task.WorkspaceID)
	if err != nil {
		t.Fatal(err)
	}
	createResp := callWS(t, ws, "task.create", map[string]any{
		"workspaceId": task.WorkspaceID,
		"title":       "should not be created",
		"profileId":   prof.ID,
	})
	wantErr(t, createResp, "claude-native")
	wantErr(t, createResp, "claude auth login")
	afterTasks, err := db.ListTasksByWorkspace(task.WorkspaceID)
	if err != nil {
		t.Fatal(err)
	}
	if len(afterTasks) != len(beforeTasks) {
		t.Fatalf("task.create created a task despite failed login preflight: before=%d after=%d", len(beforeTasks), len(afterTasks))
	}

	// run.start refuses before starting any process/run.
	sendResp := callWS(t, ws, "run.start", map[string]any{
		"taskId":    task.ID,
		"provider":  "claude-native",
		"profileId": prof.ID,
		"prompt":    "hello",
	})
	wantErr(t, sendResp, "auth_expired")
	wantErr(t, sendResp, "claude-native")
	wantErr(t, sendResp, "claude auth login")
	if runs := api.Runs.List(0); len(runs) != 0 {
		t.Fatalf("run.start started %d run(s) despite failed login preflight", len(runs))
	}
}

// TestPreflight_InvalidThinkingVariant_Refuses verifies AC2: an unsupported
// thinking level refuses both task.create --profile and run.start with the
// valid options listed.
func TestPreflight_InvalidThinkingVariant_Refuses(t *testing.T) {
	testutil.Integration(t)
	wm, db := newTestWorkspaceManager(t)
	task := newTestTask(t, wm, "")
	api, err := New(wm, newTestAccountsRegistry(t), newTestRunner(wm), db, "tok")
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	t.Cleanup(api.Close)
	srv := httptest.NewServer(api.Handler)
	t.Cleanup(srv.Close)
	ws := dialWS(t, srv, "tok")

	// Case 1: GLM profile with unsupported thinking level "medium".
	glmProf, err := db.CreateAgentProfile(store.AgentProfile{
		Name:          "lead-glm",
		Provider:      "glm",
		ThinkingLevel: "medium",
	})
	if err != nil {
		t.Fatalf("create glm profile: %v", err)
	}
	resp := callWS(t, ws, "task.create", map[string]any{
		"workspaceId": task.WorkspaceID,
		"title":       "bad glm thinking",
		"profileId":   glmProf.ID,
	})
	wantErr(t, resp, "invalid_thinking_level")
	wantErr(t, resp, "valid options: none")

	resp = callWS(t, ws, "run.start", map[string]any{
		"taskId":        task.ID,
		"provider":      "glm",
		"profileId":     glmProf.ID,
		"thinkingLevel": "medium",
		"prompt":        "hi",
	})
	wantErr(t, resp, "invalid_thinking_level")
	wantErr(t, resp, "valid options: none")

	// Case 2: Claude profile with unsupported thinking level "minimal" lists supported options.
	claudeProf, err := db.CreateAgentProfile(store.AgentProfile{
		Name:          "lead-claude-bad-think",
		Provider:      "claude-native",
		ThinkingLevel: "minimal",
	})
	if err != nil {
		t.Fatalf("create claude profile: %v", err)
	}
	resp = callWS(t, ws, "run.start", map[string]any{
		"taskId":        task.ID,
		"provider":      "claude-native",
		"profileId":     claudeProf.ID,
		"thinkingLevel": "minimal",
		"prompt":        "hi",
	})
	wantErr(t, resp, "invalid_thinking_level")
	wantErr(t, resp, "supported:")
	wantErr(t, resp, "off, standard, extended")
}

// TestPreflight_ProfileNotChild_Refuses verifies AC3: a profile outside the
// caller's child profiles refuses both task.create --profile and run.start
// with that reason.
func TestPreflight_ProfileNotChild_Refuses(t *testing.T) {
	testutil.Integration(t)
	var allowed, outsider store.AgentProfile
	e := newAdmEnv(t, func(e *admEnv) store.AgentProfile {
		allowed = e.peer(t, "peer-allowed")
		outsider = e.peer(t, "peer-outsider")
		return e.mkProfile(t, seatProfile("supervisor", "profiles", allowed.ID))
	})

	ws := e.identified(t)

	// task.create with outsider profileId must refuse before creating any task.
	beforeTasks, err := e.db.ListTasksByWorkspace(e.seatTask.WorkspaceID)
	if err != nil {
		t.Fatal(err)
	}
	createResp := callWS(t, ws, "task.create", map[string]any{
		"workspaceId": e.seatTask.WorkspaceID,
		"title":       "disallowed profile child",
		"profileId":   outsider.ID,
	})
	wantErr(t, createResp, "profile_not_child")
	wantErr(t, createResp, "not one of your child profiles")
	afterTasks, err := e.db.ListTasksByWorkspace(e.seatTask.WorkspaceID)
	if err != nil {
		t.Fatal(err)
	}
	if len(afterTasks) != len(beforeTasks) {
		t.Fatalf("task.create created a task for non-child profile: before=%d after=%d", len(beforeTasks), len(afterTasks))
	}

	// run.start on a child task with outsider profileId also refuses.
	child := e.taskUnder(t, e.seatTask.ID, false)
	sendResp := callWS(t, ws, "run.start", launch(child.ID, outsider, nil))
	wantErr(t, sendResp, "not one of your child profiles")
}

// TestPreflight_SeatNotInPolicy_Warns verifies AC4: a lead/validator seat
// absent from every permission policy rule warns (does not refuse) in
// task.create and run.start results, while a covered seat produces no warning.
func TestPreflight_SeatNotInPolicy_Warns(t *testing.T) {
	testutil.Integration(t)
	home := t.TempDir()
	t.Setenv("SMIND_HOME", home)
	policyDir := filepath.Join(home, "steward")
	if err := os.MkdirAll(policyDir, 0o700); err != nil {
		t.Fatal(err)
	}
	policyYAML := `version: 1
rules:
  - id: lead-codex-test
    action: allow
    why: "Only lead-codex is listed"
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

	wm, db := newTestWorkspaceManager(t)
	task := newTestTask(t, wm, "")
	api, err := New(wm, newTestAccountsRegistry(t), newTestRunner(wm), db, "tok")
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	t.Cleanup(api.Close)
	srv := httptest.NewServer(api.Handler)
	t.Cleanup(srv.Close)
	ws := dialWS(t, srv, "tok")

	profs := profiles.New(db)
	missingLead, err := profs.Create(store.AgentProfile{Name: "lead-agy", Provider: "glm"})
	if err != nil {
		t.Fatal(err)
	}
	coveredLead, err := profs.Create(store.AgentProfile{Name: "lead-codex", Provider: "glm"})
	if err != nil {
		t.Fatal(err)
	}

	// task.create with missingLead warns, does not refuse.
	createResp := callWS(t, ws, "task.create", map[string]any{
		"workspaceId": task.WorkspaceID,
		"title":       "missing seat task",
		"profileId":   missingLead.ID,
	})
	wantOK(t, createResp, "task.create missing policy seat")
	var created struct {
		ID       int64    `json:"ID"`
		Warnings []string `json:"warnings"`
	}
	if err := json.Unmarshal(createResp.Result, &created); err != nil {
		t.Fatalf("decode task.create: %v", err)
	}
	if !strings.Contains(strings.Join(created.Warnings, " "), "lead-agy") ||
		!strings.Contains(strings.Join(created.Warnings, " "), "ask a human") {
		t.Fatalf("task.create warnings = %v, want warning naming lead-agy and asking a human", created.Warnings)
	}

	// run.start with missingLead warns, does not refuse.
	sendResp := callWS(t, ws, "run.start", map[string]any{
		"taskId":    task.ID,
		"provider":  "glm",
		"profileId": missingLead.ID,
		"prompt":    "hi",
	})
	wantOK(t, sendResp, "run.start missing policy seat")
	var started runStartResult
	if err := json.Unmarshal(sendResp.Result, &started); err != nil {
		t.Fatalf("decode run.start: %v", err)
	}
	if !strings.Contains(strings.Join(started.Warnings, " "), "lead-agy") ||
		!strings.Contains(strings.Join(started.Warnings, " "), "ask a human") {
		t.Fatalf("run.start warnings = %v, want warning naming lead-agy and asking a human", started.Warnings)
	}

	// Covered seat produces no policy warning.
	checkCovered := callWS(t, ws, "profile.check", map[string]any{"id": coveredLead.ID})
	wantOK(t, checkCovered, "profile.check covered seat")
	var coveredRes preflightResult
	if err := json.Unmarshal(checkCovered.Result, &coveredRes); err != nil {
		t.Fatalf("decode profile.check: %v", err)
	}
	if len(coveredRes.Warnings) != 0 {
		t.Fatalf("covered seat warnings = %v, want none", coveredRes.Warnings)
	}
}

// TestPreflight_PlanWindowExhausted_Warns verifies that when a provider's plan
// window is known exhausted, preflight warns with the reset time and does not
// refuse the send.
func TestPreflight_PlanWindowExhausted_Warns(t *testing.T) {
	testutil.Integration(t)
	wm, db := newTestWorkspaceManager(t)
	task := newTestTask(t, wm, "")
	api, err := New(wm, newTestAccountsRegistry(t), newTestRunner(wm), db, "tok")
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	t.Cleanup(api.Close)
	srv := httptest.NewServer(api.Handler)
	t.Cleanup(srv.Close)
	ws := dialWS(t, srv, "tok")

	resetAt := time.Now().UTC().Add(45 * time.Minute).Truncate(time.Second)
	api.Runs.SetProviderQuota(&stubProviderQuota{
		until: map[string]time.Time{"glm": resetAt},
	})

	prof, err := profiles.New(db).Create(store.AgentProfile{Name: "peer-glm", Provider: "glm"})
	if err != nil {
		t.Fatal(err)
	}

	// profile.check reports a plan_window warning with the reset time.
	chkResp := callWS(t, ws, "profile.check", map[string]any{"id": prof.ID})
	wantOK(t, chkResp, "profile.check plan window exhausted")
	var chkRes preflightResult
	if err := json.Unmarshal(chkResp.Result, &chkRes); err != nil {
		t.Fatalf("decode profile.check: %v", err)
	}
	if !chkRes.OK {
		t.Fatalf("plan window exhaustion should warn, not fail: %+v", chkRes)
	}
	wantReset := resetAt.Format(time.RFC3339)
	if !strings.Contains(strings.Join(chkRes.Warnings, " "), wantReset) {
		t.Fatalf("profile.check warnings = %v, want reset time %s", chkRes.Warnings, wantReset)
	}

	// run.start warns with the reset time and still starts the run.
	sendResp := callWS(t, ws, "run.start", map[string]any{
		"taskId":    task.ID,
		"provider":  "glm",
		"profileId": prof.ID,
		"prompt":    "hi",
	})
	wantOK(t, sendResp, "run.start plan window exhausted")
	var started runStartResult
	if err := json.Unmarshal(sendResp.Result, &started); err != nil {
		t.Fatalf("decode run.start: %v", err)
	}
	if !strings.Contains(strings.Join(started.Warnings, " "), wantReset) {
		t.Fatalf("run.start warnings = %v, want reset time %s", started.Warnings, wantReset)
	}
}

// TestPreflight_ChatProviderMismatch_Refuses verifies that sending a different
// provider to an already-bound chat refuses in preflight with a clear fix hint.
func TestPreflight_ChatProviderMismatch_Refuses(t *testing.T) {
	testutil.Integration(t)
	wm, db := newTestWorkspaceManager(t)
	task := newTestTask(t, wm, "")
	chat, err := wm.DefaultChat(task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := wm.BindChatProvider(chat.ID, "glm"); err != nil {
		t.Fatal(err)
	}

	api, err := New(wm, newTestAccountsRegistry(t), newTestRunner(wm), db, "tok")
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	t.Cleanup(api.Close)
	srv := httptest.NewServer(api.Handler)
	t.Cleanup(srv.Close)
	ws := dialWS(t, srv, "tok")

	resp := callWS(t, ws, "run.start", map[string]any{
		"taskId":   task.ID,
		"chatId":   chat.ID,
		"provider": "claude-native",
		"prompt":   "hi",
	})
	wantErr(t, resp, "chat_provider_mismatch")
	wantErr(t, resp, "smind task chat new")
}
