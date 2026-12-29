package main

import (
	"bytes"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/spacingmind/smind/internal/accounts"
	"github.com/spacingmind/smind/internal/auth"
	"github.com/spacingmind/smind/internal/config"
	"github.com/spacingmind/smind/internal/profiles"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/workspace"
	"github.com/spacingmind/smind/internal/wsapi"
)

// newTestProfileDaemon starts a real wsapi.Handler-backed test server and
// writes a config.yaml pointing dialDaemon at it, mirroring
// TestRunAccountAddDispatchesCredentialFromStdin's setup. Returns the
// store (for asserting on stored profiles directly) and a func to capture
// what the CLI printed to stdout while running fn.
func newTestProfileDaemon(t *testing.T) (home string, s *store.Store) {
	t.Helper()
	home = t.TempDir()
	t.Setenv("SMIND_HOME", home)

	s, err := store.Open(filepath.Join(t.TempDir(), "smind.db"))
	if err != nil {
		t.Fatalf("store.Open() error = %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	registry := accounts.New(s)
	token, err := auth.LoadOrCreateToken(home)
	if err != nil {
		t.Fatalf("LoadOrCreateToken() error = %v", err)
	}
	api, err := wsapi.New(workspace.New(s), registry, nil, s, token)
	if err != nil {
		t.Fatalf("wsapi.New() error = %v", err)
	}
	t.Cleanup(api.Close)
	l := config.DefaultLearning()
	api.SetLearning(wsapi.LearningDeps{Config: func() wsapi.LearningConfig {
		return wsapi.LearningConfig{Enabled: true, ProbationRuns: l.ProbationRuns, DailyBudgetUSD: l.DailyBudgetUSD, DailyBudgetTokens: l.DailyBudgetTokens}
	}})
	srv := httptest.NewServer(api.Handler)
	t.Cleanup(srv.Close)
	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatalf("parse server URL: %v", err)
	}
	if err := os.WriteFile(filepath.Join(home, "config.yaml"), []byte("server:\n  port: "+u.Port()+"\n"), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	return home, s
}

func TestRunProfileAddPrintsCreatedRow(t *testing.T) {
	_, s := newTestProfileDaemon(t)

	var code int
	out := captureStdout(t, func() {
		code = run([]string{"profile", "add", "UI work", "claude-native", "--mode=plan"})
	})
	if code != 0 {
		t.Fatalf("run(profile add) = %d, want 0; stdout: %s", code, out)
	}
	if !bytes.Contains([]byte(out), []byte("UI work")) {
		t.Fatalf("stdout = %q, want it to contain the created profile's name", out)
	}

	list, err := profiles.New(s).List()
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	if len(list) != 1 || list[0].Name != "UI work" || list[0].Provider != "claude-native" || list[0].PermissionMode != "plan" {
		t.Fatalf("stored profiles = %+v, want one UI work/claude-native/plan profile", list)
	}
}

func TestRunProfileAddInvalidProviderExitsNonzero(t *testing.T) {
	newTestProfileDaemon(t)

	var code int
	out := captureStdout(t, func() {
		code = run([]string{"profile", "add", "x", "not-a-real-provider"})
	})
	if code == 0 {
		t.Fatalf("run(profile add, bad provider) = 0, want nonzero; stdout: %s", out)
	}
}

func TestRunProfileLsListsAddedProfile(t *testing.T) {
	newTestProfileDaemon(t)

	if code := run([]string{"profile", "add", "UI work", "claude-native"}); code != 0 {
		t.Fatalf("run(profile add) = %d, want 0", code)
	}

	var code int
	out := captureStdout(t, func() {
		code = run([]string{"profile", "ls"})
	})
	if code != 0 {
		t.Fatalf("run(profile ls) = %d, want 0", code)
	}
	if !bytes.Contains([]byte(out), []byte("UI work")) {
		t.Fatalf("profile ls output = %q, want it to list the added profile", out)
	}
}

func TestRunProfileRmRemovesProfile(t *testing.T) {
	_, s := newTestProfileDaemon(t)

	var code int
	addOut := captureStdout(t, func() {
		code = run([]string{"profile", "add", "throwaway", "claude-native"})
	})
	if code != 0 {
		t.Fatalf("run(profile add) = %d, want 0", code)
	}
	list, err := profiles.New(s).List()
	if err != nil || len(list) != 1 {
		t.Fatalf("List() = %+v, %v, want one profile; add output: %s", list, err, addOut)
	}
	id := list[0].ID

	if code := run([]string{"profile", "rm", strconv.FormatInt(id, 10)}); code != 0 {
		t.Fatalf("run(profile rm) = %d, want 0", code)
	}

	after, err := profiles.New(s).List()
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	if len(after) != 0 {
		t.Fatalf("stored profiles after rm = %+v, want none", after)
	}
}

// TestRunProfileAddRejectsRemovedApprovalPolicyFlag proves the removed
// --approval-policy flag exits 2 pointing at --mode (ADR-0019), without
// ever creating a profile.
func TestRunProfileAddRejectsRemovedApprovalPolicyFlag(t *testing.T) {
	_, s := newTestProfileDaemon(t)
	var code int
	stderr := captureStderr(t, func() {
		code = run([]string{"profile", "add", "x", "claude-native", "--approval-policy", "manual"})
	})
	if code != 2 || !strings.Contains(stderr, "--mode") {
		t.Fatalf("run(profile add --approval-policy) = %d, stderr %q; want 2 mentioning --mode", code, stderr)
	}
	if list, _ := profiles.New(s).List(); len(list) != 0 {
		t.Fatalf("stored profiles = %+v, want none", list)
	}
}

// TestRunProfileAddAutoAcceptForms proves every accepted spelling of the
// boolean --auto-accept flag works: bare (true), =true, and =false -- the
// `=value` form previously leaked a stray `true` positional that tripped
// the flag parser.
func TestRunProfileAddAutoAcceptForms(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		want bool
	}{
		{"bare", []string{"profile", "add", "bare", "glm", "--auto-accept"}, true},
		{"equals true", []string{"profile", "add", "eqtrue", "glm", "--auto-accept=true"}, true},
		{"equals false", []string{"profile", "add", "eqfalse", "glm", "--auto-accept=false"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, s := newTestProfileDaemon(t)
			var code int
			captureStdout(t, func() { code = run(tc.args) })
			if code != 0 {
				t.Fatalf("run(%v) = %d, want 0", tc.args, code)
			}
			list, err := profiles.New(s).List()
			if err != nil || len(list) != 1 {
				t.Fatalf("List() = %+v, %v, want one profile", list, err)
			}
			if list[0].AutoAccept != tc.want {
				t.Fatalf("stored AutoAccept = %v, want %v", list[0].AutoAccept, tc.want)
			}
		})
	}
}

// TestRunProfileAddAutoAcceptRejectsNonBoolean proves a non-boolean
// --auto-accept value exits 2 with a clear message, without creating a
// profile.
func TestRunProfileAddAutoAcceptRejectsNonBoolean(t *testing.T) {
	_, s := newTestProfileDaemon(t)
	var code int
	stderr := captureStderr(t, func() {
		code = run([]string{"profile", "add", "x", "glm", "--auto-accept=yes"})
	})
	if code != 2 || !strings.Contains(stderr, "not a boolean") {
		t.Fatalf("run(profile add --auto-accept=yes) = %d, stderr %q; want 2 mentioning boolean", code, stderr)
	}
	if list, _ := profiles.New(s).List(); len(list) != 0 {
		t.Fatalf("stored profiles = %+v, want none", list)
	}
}

// TestProfile_ModelFlag: `profile add --model` stores the model, `profile
// ls` shows it in a MODEL column, and a malformed model exits nonzero.
func TestProfile_ModelFlag(t *testing.T) {
	_, s := newTestProfileDaemon(t)

	var code int
	captureStdout(t, func() {
		code = run([]string{"profile", "add", "Cheap", "claude-native", "--model", "haiku"})
	})
	if code != 0 {
		t.Fatalf("run(profile add --model) = %d, want 0", code)
	}
	captureStdout(t, func() {
		code = run([]string{"profile", "add", "Opus", "claude-native", "--model=claude-opus-5-5"})
	})
	if code != 0 {
		t.Fatalf("run(profile add --model=) = %d, want 0", code)
	}
	list, err := profiles.New(s).List()
	if err != nil || len(list) != 2 || list[0].Model != "haiku" || list[1].Model != "claude-opus-5-5" {
		t.Fatalf("stored profiles = %+v, %v, want models haiku and claude-opus-5-5", list, err)
	}

	var out string
	out = captureStdout(t, func() { code = run([]string{"profile", "ls"}) })
	if code != 0 || !strings.Contains(out, "MODEL") || !strings.Contains(out, "haiku") || !strings.Contains(out, "claude-opus-5-5") {
		t.Fatalf("profile ls = %d, %q, want a MODEL column listing both models", code, out)
	}

	stderr := captureStderr(t, func() {
		captureStdout(t, func() { code = run([]string{"profile", "add", "Bad", "claude-native", "--model", "has space"}) })
	})
	if code == 0 || !strings.Contains(stderr, "model") {
		t.Fatalf("run(profile add --model 'has space') = %d, stderr %q, want a rejection naming the model", code, stderr)
	}
}
