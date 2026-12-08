package wsapi

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/store"
)

// TestWatch_CreatePrAutoWatches: task.createPr makes the task that opened the
// PR watch it, in the notification lane (#1385 AC10).
func TestWatch_CreatePrAutoWatches(t *testing.T) {
	t.Parallel()
	e := newPREnv(t)
	e.commit("a.txt", "a\n", "change")
	if _, err := e.create(nil); err != nil {
		t.Fatalf("task.createPr: %v", err)
	}
	w, err := e.db.ActivePRWatchForTask(e.task.ID)
	if err != nil {
		t.Fatalf("no watch after createPr: %v", err)
	}
	if w.CreatedBy != "auto" || w.Repo != "acme/repo" || w.PRNumber != 7 || w.Status != store.PRWatchActive {
		t.Fatalf("watch = %+v", w)
	}
}

func prWatchCall(t *testing.T, h *prWatchHost, rc *requestContext, method string, params map[string]any) (any, error) {
	t.Helper()
	raw, _ := json.Marshal(params)
	return prWatchHandlers(h)[method](context.Background(), rc, raw)
}

func wantWatchForbidden(t *testing.T, err error, what string) {
	t.Helper()
	var re *rpcCodeError
	if err == nil {
		t.Fatalf("%s: allowed, want forbidden", what)
	}
	if ok := asRPCCode(err, &re); !ok || re.code != codeForbidden {
		t.Fatalf("%s: %v, want forbidden", what, err)
	}
}

func asRPCCode(err error, out **rpcCodeError) bool {
	for err != nil {
		if re, ok := err.(*rpcCodeError); ok {
			*out = re
			return true
		}
		u, ok := err.(interface{ Unwrap() error })
		if !ok {
			return false
		}
		err = u.Unwrap()
	}
	return false
}

// TestWatchAuthority_WhoMayDoWhat walks the watch RPCs and the agent allowlist:
// a human and a relay session may watch and unwatch, an agent may watch its OWN
// task's PR and nothing else, an automation-started run may not watch, and
// arming a follow-up (an automation.* call) is human + local only.
func TestWatchAuthority_WhoMayDoWhat(t *testing.T) {
	t.Parallel()
	wm, db := newTestWorkspaceManager(t)
	own := newTestTask(t, wm, "")
	other := newTestTask(t, wm, "")
	for _, task := range []store.Task{own, other} {
		if err := db.SetTaskPR(task.ID, "github", "acme/repo", 10+task.ID, "https://github.com/acme/repo/pull/1", "b"); err != nil {
			t.Fatal(err)
		}
	}
	h := &prWatchHost{db: db, now: time.Now}

	// The agent allowlist: pr.watch is the ONLY watch-related method on it.
	var agentPR []string
	for _, m := range RunScopedMethods {
		if strings.HasPrefix(m, "pr.") || strings.HasPrefix(m, "automation.") {
			agentPR = append(agentPR, m)
		}
	}
	if !slices.Equal(agentPR, []string{prWatchRunScoped}) {
		t.Fatalf("pr/automation methods on RunScopedMethods = %v, want only pr.watch", agentPR)
	}
	for _, m := range prWatchMethods {
		if _, ok := prWatchHandlers(h)[m]; !ok {
			t.Fatalf("%s has no handler", m)
		}
	}

	agent := func(task store.Task) *requestContext {
		return &requestContext{runScoped: true, local: true, ident: runIdentity{taskID: task.ID, runID: "run-x"}}
	}
	// An agent watches its own task (the id defaults to it) but no other.
	if _, err := prWatchCall(t, h, agent(own), "pr.watch", map[string]any{}); err != nil {
		t.Fatalf("agent own watch: %v", err)
	}
	_, err := prWatchCall(t, h, agent(own), "pr.watch", map[string]any{"taskId": other.ID})
	wantWatchForbidden(t, err, "agent watching another task")
	_, err = prWatchCall(t, h, agent(own), "pr.unwatch", map[string]any{"taskId": own.ID})
	wantWatchForbidden(t, err, "agent unwatch")
	_, err = prWatchCall(t, h, agent(own), "pr.watches", map[string]any{})
	wantWatchForbidden(t, err, "agent list")
	if w, err := db.ActivePRWatchForTask(own.ID); err != nil || !strings.HasPrefix(w.CreatedBy, "run:") {
		t.Fatalf("agent watch = %+v, %v", w, err)
	}

	// A human (direct, local) and a relay session may watch and unwatch.
	if _, err := prWatchCall(t, h, &requestContext{local: true}, "pr.watch", map[string]any{"taskId": other.ID}); err != nil {
		t.Fatalf("human watch: %v", err)
	}
	if _, err := prWatchCall(t, h, &requestContext{local: false, deviceID: "phone"}, "pr.unwatch", map[string]any{"taskId": other.ID}); err != nil {
		t.Fatalf("relay unwatch: %v", err)
	}
	if _, err := prWatchCall(t, h, &requestContext{local: false, deviceID: "phone"}, "pr.watch", map[string]any{"taskId": other.ID}); err != nil {
		t.Fatalf("relay watch: %v", err)
	}
	if w, _ := db.ActivePRWatchForTask(other.ID); w.CreatedBy != "relay:phone" {
		t.Fatalf("relay watch created_by = %q", w.CreatedBy)
	}

	// A run an automation started may not watch, even its own task.
	auto := newTestTask(t, wm, "")
	if err := db.SetTaskPR(auto.ID, "github", "acme/repo", 99, "https://github.com/acme/repo/pull/99", "b"); err != nil {
		t.Fatal(err)
	}
	a, err := db.InsertAutomation(store.Automation{Name: "x", WorkspaceID: auto.WorkspaceID, SignalKind: "cron"})
	if err != nil {
		t.Fatal(err)
	}
	row, err := db.InsertAutomationAudit(store.AutomationAudit{AutomationID: a.ID, SignalKind: "cron", Fingerprint: "f", Decision: store.AuditFire, CreatedAt: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.SetAutomationAuditTask(row.ID, auto.ID, "run-a"); err != nil {
		t.Fatal(err)
	}
	_, err = prWatchCall(t, h, agent(auto), "pr.watch", map[string]any{})
	wantWatchForbidden(t, err, "an automation-started task watching")

	// The follow-up (automation.*) is human + local: refused for an agent and
	// for a relay session.
	guarded := automationHumanLocal("automation.create", func(context.Context, *requestContext, json.RawMessage) (any, error) { return nil, nil })
	_, err = guarded(context.Background(), agent(own), nil)
	wantWatchForbidden(t, err, "agent arming a follow-up")
	_, err = guarded(context.Background(), &requestContext{local: false, deviceID: "phone"}, nil)
	wantWatchForbidden(t, err, "relay arming a follow-up")

	// Not a human-only RPC pair for the watch itself: neither is an automation
	// method nor a follow-up method.
	for _, m := range prWatchMethods {
		if strings.Contains(m, "followUp") || strings.Contains(m, "merge") || strings.Contains(m, "push") {
			t.Fatalf("watch method %q looks like a follow-up, merge or push", m)
		}
	}
}
