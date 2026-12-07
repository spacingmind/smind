package wsapi

import (
	"context"
	"encoding/json"
	"path/filepath"
	"slices"
	"testing"

	"github.com/spacingmind/smind/internal/config"
	"github.com/spacingmind/smind/internal/store"
)

type modeHarness struct {
	db *store.Store
	hs map[string]handlerFunc
	ws store.Workspace
}

func newModeHarness(t *testing.T) *modeHarness {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "smind.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	ws, err := db.CreateWorkspace(store.Workspace{Path: t.TempDir(), Title: "w"})
	if err != nil {
		t.Fatal(err)
	}
	old := configAutomations
	configAutomations = func() config.AutomationsConfig { return config.AutomationsConfig{MaxBudgetUSD: 10} }
	t.Cleanup(func() { configAutomations = old })
	return &modeHarness{db: db, hs: workspaceModeHandlers(db), ws: ws}
}

func (h *modeHarness) call(t *testing.T, method string, rc *requestContext, params map[string]any) (json.RawMessage, error) {
	t.Helper()
	params["workspaceId"] = h.ws.ID
	raw, _ := json.Marshal(params)
	out, err := h.hs[method](context.Background(), rc, raw)
	if err != nil {
		return nil, err
	}
	b, _ := json.Marshal(out)
	return b, nil
}

func atMachine() *requestContext {
	return &requestContext{local: true, channel: ChannelLoopback, strictLocal: true}
}

func TestPreset_Managed_ConfiguresSupervisorSentinelSteward(t *testing.T) {
	h := newModeHarness(t)
	mk := func(name, model string) store.AgentProfile {
		p, err := h.db.CreateAgentProfile(store.AgentProfile{Name: name, Provider: "claude-native", PermissionMode: "default", Model: model})
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	sup, lead, peer, val, stw := mk("supervisor", "claude-sonnet-5-5"), mk("lead-claude", ""), mk("peer-glm", ""), mk("validator-codex", ""), mk("steward", "")
	_ = stw
	out, err := h.call(t, "workspace.mode.applyPreset", atMachine(), map[string]any{"preset": "managed"})
	if err != nil {
		t.Fatal(err)
	}
	var res struct {
		Mode    string `json:"mode"`
		Preset  string `json:"preset"`
		Applied struct {
			SupervisorProfileID  int64    `json:"supervisorProfileId"`
			ChildProfileIDs      []int64  `json:"childProfileIds"`
			StewardProfileID     int64    `json:"stewardProfileId"`
			SentinelAutomationID int64    `json:"sentinelAutomationId"`
			MergeRule            string   `json:"mergeRule"`
			Missing              []string `json:"missing"`
		} `json:"applied"`
	}
	if err := json.Unmarshal(out, &res); err != nil {
		t.Fatal(err)
	}
	// Mode: Managed defaults to Steward Mode, recorded in the workspace's row.
	if m, _ := h.db.GetWorkspaceMode(h.ws.ID); m.Mode != store.ModeSteward || m.Preset != "managed" || m.MergeRule != store.MergeRuleRule {
		t.Fatalf("stored mode = %+v", m)
	}
	if res.Mode != "steward" || res.Applied.StewardProfileID == 0 || len(res.Applied.Missing) != 0 {
		t.Fatalf("result = %+v", res)
	}
	// Supervisor: the child allowlist is the lead, peer and validator profiles.
	got, _ := h.db.GetAgentProfile(sup.ID)
	want := []int64{lead.ID, peer.ID, val.ID}
	if got.ChildPolicy != "profiles" || !slices.Equal(got.ChildProfileIDs, want) || got.OrchestrationTools == nil || !*got.OrchestrationTools {
		t.Fatalf("supervisor = policy %q children %v tools %v, want profiles %v", got.ChildPolicy, got.ChildProfileIDs, got.OrchestrationTools, want)
	}
	// Sentinel: a cron automation on the supervisor, created disabled.
	a, err := h.db.GetAutomation(res.Applied.SentinelAutomationID)
	if err != nil || a.SignalKind != "cron" || a.WorkspaceID != h.ws.ID || a.Enabled {
		t.Fatalf("sentinel = %+v, %v", a, err)
	}
	// Re-applying refreshes the same automation, never a second one.
	if _, err := h.call(t, "workspace.mode.applyPreset", atMachine(), map[string]any{"preset": "managed"}); err != nil {
		t.Fatal(err)
	}
	if rows, _ := h.db.ListAutomations(); len(rows) != 1 {
		t.Fatalf("automations = %d after a second apply, want 1", len(rows))
	}
}

func TestPreset_MissingSupervisorIsReportedNotInvented(t *testing.T) {
	h := newModeHarness(t)
	out, err := h.call(t, "workspace.mode.applyPreset", atMachine(), map[string]any{"preset": "managed"})
	if err != nil {
		t.Fatal(err)
	}
	var res struct {
		Applied struct {
			Missing []string `json:"missing"`
		} `json:"applied"`
	}
	_ = json.Unmarshal(out, &res)
	if len(res.Applied.Missing) < 2 {
		t.Fatalf("missing = %v, want the supervisor and steward profiles named", res.Applied.Missing)
	}
	if rows, _ := h.db.ListAutomations(); len(rows) != 0 {
		t.Fatal("a Sentinel was created without a supervisor profile")
	}
}

func TestPreset_SoloAndTeam_StaySupervised(t *testing.T) {
	h := newModeHarness(t)
	for _, name := range []string{"solo", "team"} {
		if _, err := h.call(t, "workspace.mode.set", atMachine(), map[string]any{"mode": "steward"}); err != nil {
			t.Fatal(err)
		}
		if _, err := h.call(t, "workspace.mode.applyPreset", atMachine(), map[string]any{"preset": name}); err != nil {
			t.Fatal(err)
		}
		if m, _ := h.db.GetWorkspaceMode(h.ws.ID); m.Mode != store.ModeSupervised || m.Preset != name || m.MergeRule != store.MergeRuleHuman {
			t.Fatalf("%s: stored mode = %+v", name, m)
		}
	}
	if _, err := h.call(t, "workspace.mode.applyPreset", atMachine(), map[string]any{"preset": "nope"}); err == nil {
		t.Fatal("an unknown preset was accepted")
	}
}

func TestWorkspaceMode_RPC_HumanOnly(t *testing.T) {
	h := newModeHarness(t)
	agent := &requestContext{runScoped: true, local: true, channel: ChannelLoopback, strictLocal: true}
	relay := &requestContext{local: false, channel: ChannelLoopback}
	proxied := &requestContext{local: true, channel: ChannelLoopback}
	for _, m := range workspaceModeMethods {
		for label, rc := range map[string]*requestContext{"agent": agent, "nil": nil} {
			if _, err := h.call(t, m, rc, map[string]any{"mode": "steward", "preset": "managed", "requestId": "x"}); err == nil {
				t.Errorf("%s accepted a %s caller", m, label)
			}
		}
		if m == "workspace.mode.get" || m == "workspace.permissions.get" {
			continue
		}
		for label, rc := range map[string]*requestContext{"relay": relay, "proxied": proxied} {
			if _, err := h.call(t, m, rc, map[string]any{"mode": "steward", "preset": "managed", "requestId": "x"}); err == nil {
				t.Errorf("%s accepted a %s caller", m, label)
			}
		}
	}
	if got, _ := h.db.GetWorkspaceMode(h.ws.ID); got.Mode != store.ModeSupervised {
		t.Fatalf("a refused call changed the mode to %q", got.Mode)
	}
	if _, err := h.call(t, "workspace.mode.set", atMachine(), map[string]any{"mode": "auto"}); err == nil {
		t.Fatal("an unknown mode was accepted")
	}
	if _, err := h.call(t, "workspace.mode.set", atMachine(), map[string]any{"mode": "steward"}); err != nil {
		t.Fatal(err)
	}
	out, err := h.call(t, "workspace.mode.get", relay, map[string]any{})
	if err != nil {
		t.Fatalf("a non-agent reads the mode: %v", err)
	}
	var v struct {
		Mode    string `json:"mode"`
		Presets []struct {
			Name        string `json:"name"`
			Description string `json:"description"`
		} `json:"presets"`
	}
	_ = json.Unmarshal(out, &v)
	if v.Mode != "steward" || len(v.Presets) != 3 || v.Presets[0].Description == "" {
		t.Fatalf("view = %+v", v)
	}
}

func TestWorkspacePermissions_RPC_ApplyIsHumanOnlyAndKeepsUnchanged(t *testing.T) {
	h := newModeHarness(t)
	agent := &requestContext{runScoped: true, local: true, channel: ChannelLoopback, strictLocal: true}
	relay := &requestContext{local: false, channel: ChannelLoopback}
	p := map[string]any{"scopes": map[string]string{"network": "allow"}}
	for label, rc := range map[string]*requestContext{"agent": agent, "nil": nil, "relay": relay} {
		if _, err := h.call(t, "workspace.permissions.apply", rc, p); err == nil {
			t.Errorf("apply accepted a %s caller", label)
		}
	}
	if got, _ := h.db.ListWorkspaceScopes(h.ws.ID); len(got) != 0 {
		t.Fatalf("a refused apply stored %v", got)
	}
	if _, err := h.call(t, "workspace.permissions.get", agent, map[string]any{}); err == nil {
		t.Error("get accepted an agent")
	}
	if _, err := h.call(t, "workspace.permissions.apply", atMachine(), map[string]any{"scopes": map[string]string{"no-merge": "allow"}}); err == nil {
		t.Error("a floor was accepted")
	}
	if _, err := h.call(t, "workspace.permissions.apply", atMachine(), p); err != nil {
		t.Fatal(err)
	}
	out, err := h.call(t, "workspace.permissions.get", relay, map[string]any{"preview": map[string]any{"scopes": map[string]string{"git-remote": "allow"}}})
	if err != nil {
		t.Fatal(err)
	}
	var v struct {
		Configured bool   `json:"configured"`
		Rules      string `json:"rules"`
		Scopes     []struct {
			ID, Value string
		} `json:"scopes"`
	}
	_ = json.Unmarshal(out, &v)
	if !v.Configured || len(v.Scopes) != 8 || v.Rules == "" {
		t.Fatalf("view = %+v", v)
	}
	if got, _ := h.db.ListWorkspaceScopes(h.ws.ID); got["git-remote"] != "ask" || got["network"] != "allow" {
		t.Fatalf("a preview changed the stored answers: %v", got)
	}
}
