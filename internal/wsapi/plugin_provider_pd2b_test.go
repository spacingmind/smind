package wsapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/plugins"
	"github.com/spacingmind/smind/internal/providers"
	"github.com/spacingmind/smind/internal/runs"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner"
)

// The wrapper marks launches and execs the suite's built ACP fakeagent.
func pd2bEnv(t *testing.T, scenario string) (*contribEnv, string) {
	t.Helper()
	marker := filepath.Join(t.TempDir(), "spawned")
	body := pluginAgentBody(
		fmt.Sprintf("#!/bin/sh\necho old >> %q\nexec %q modes:nodefault \"$@\"\n", marker, fakeACPAgentPath),
		fmt.Sprintf("@echo off\r\n>>\"%s\" echo old\r\n\"%s\" modes:nodefault %%*\r\nexit /b %%ERRORLEVEL%%\r\n", marker, fakeACPAgentPath))
	e := pd2bInstallEnv(t, body)
	if err := os.WriteFile(filepath.Join(*e.task.WorktreePath, "scenario"), []byte(scenario), 0600); err != nil {
		t.Fatal(err)
	}
	e.json(t, "provider.setSecret", localRC(), map[string]any{"instanceId": "acme/agent", "name": "ACME_API_KEY", "value": "test-key"})
	return e, marker
}

func pd2bUnavailable(t *testing.T, e *contribEnv, state string) {
	t.Helper()
	_, err := e.call("run.start", localRC(), map[string]any{"taskId": e.task.ID, "provider": "acme/agent", "prompt": "hello"})
	var typed interface {
		RPCCode() string
		RPCData() any
	}
	if !errors.As(err, &typed) || typed.RPCCode() != "provider_unavailable" {
		t.Fatalf("want typed provider_unavailable, got %T: %v", err, err)
	}
	want := map[string]string{"provider": "acme/agent", "plugin": "acme", "state": state}
	if !reflect.DeepEqual(typed.RPCData(), want) || !strings.Contains(err.Error(), "plugin acme") {
		t.Fatalf("error = %v, data = %#v", err, typed.RPCData())
	}
	rows, err := e.db.ListRunsByTask(e.task.ID, 100)
	if err != nil || len(rows) != 0 {
		t.Fatalf("refusal created run rows: %v, %v", rows, err)
	}
}

func TestSend_PluginProviderDisabled_ProviderUnavailable_Typed(t *testing.T) {
	e, marker := pd2bEnv(t, "reply")
	e.json(t, "plugin.disable", localRC(), map[string]any{"id": "acme"})
	pd2bUnavailable(t, e, "disabled")
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("agent spawned: %v", err)
	}
}

func TestSend_PluginProviderRemoved_ProviderUnavailable_NamesPlugin(t *testing.T) {
	e, marker := pd2bEnv(t, "reply")
	e.json(t, "plugin.remove", localRC(), map[string]any{"id": "acme"})
	pd2bUnavailable(t, e, "removed")
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("agent spawned: %v", err)
	}
}

func TestSend_PluginProviderUnavailable_ProfileAndAutomationUntouched(t *testing.T) {
	for _, state := range []string{"disabled", "removed"} {
		t.Run(state, func(t *testing.T) {
			e, _ := pd2bEnv(t, "reply")
			p, err := e.db.CreateAgentProfile(store.AgentProfile{Name: "human", Provider: "acme/agent", Model: "big", Notes: "keep these notes"})
			if err != nil {
				t.Fatal(err)
			}
			method := "plugin.disable"
			if state == "removed" {
				method = "plugin.remove"
			}
			e.json(t, method, localRC(), map[string]any{"id": "acme"})
			pd2bUnavailable(t, e, state)
			got, err := e.db.GetAgentProfile(p.ID)
			if err != nil || !reflect.DeepEqual(got, p) {
				t.Fatalf("profile changed: before=%+v after=%+v err=%v", p, got, err)
			}
		})
	}
}

func pd2bStart(t *testing.T, e *contribEnv) string {
	t.Helper()
	raw := e.json(t, "run.start", localRC(), map[string]any{"taskId": e.task.ID, "provider": "acme/agent", "prompt": "hello"})
	var res struct {
		RunID string `json:"runId"`
	}
	if err := json.Unmarshal([]byte(raw), &res); err != nil || res.RunID == "" {
		t.Fatalf("start: %s, %v", raw, err)
	}
	return res.RunID
}

func pd2bWait(t *testing.T, e *contribEnv, id string, pred func([]runs.Event, runs.RunStatus) bool) runs.RunStatus {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for {
		h, s, err := e.api.Runs.History(id)
		if err != nil {
			t.Fatal(err)
		}
		if pred(h, s) {
			return s
		}
		if time.Now().After(deadline) {
			t.Fatalf("waiting for run %s: %+v, history=%+v", id, s, h)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestHistory_UsageRowsSurviveRemove(t *testing.T) {
	e, _ := pd2bEnv(t, "usage in=11 out=7")
	id := pd2bStart(t, e)
	pd2bWait(t, e, id, func(_ []runs.Event, s runs.RunStatus) bool { return s.Status == runs.StatusDone })
	before := e.json(t, "usage.summary", localRC(), map[string]any{"scope": "runs", "groupBy": "provider"})
	if !strings.Contains(before, "acme/agent") {
		t.Fatalf("no usage before removal: %s", before)
	}
	e.json(t, "plugin.remove", localRC(), map[string]any{"id": "acme"})
	after := e.json(t, "usage.summary", localRC(), map[string]any{"scope": "runs", "groupBy": "provider"})
	if after != before {
		t.Fatalf("usage changed on remove: before=%s after=%s", before, after)
	}
}

func pd2bHeld(t *testing.T, e *contribEnv, id, text string) {
	t.Helper()
	pd2bWait(t, e, id, func(h []runs.Event, s runs.RunStatus) bool {
		for _, ev := range h {
			if strings.Contains(ev.Text, text) {
				return s.Status == runs.StatusRunning
			}
		}
		return false
	})
}

func TestPluginProvider_DisableMidRun_CLIExited_NoteNamesPlugin(t *testing.T) {
	e, _ := pd2bEnv(t, "hang")
	id := pd2bStart(t, e)
	pd2bHeld(t, e, id, "before hang")
	e.json(t, "plugin.disable", localRC(), map[string]any{"id": "acme"})
	s := pd2bWait(t, e, id, func(_ []runs.Event, s runs.RunStatus) bool { return s.Status != runs.StatusRunning })
	if s.Status != runs.StatusError || s.FailureKind != "cli_exited" {
		t.Fatalf("status: %+v", s)
	}
	h, _, err := e.api.Runs.History(id)
	if err != nil {
		t.Fatal(err)
	}
	for _, ev := range h {
		if ev.Type == taskrunner.EventTypeSessionNote && strings.Contains(ev.Text, "plugin acme") {
			return
		}
	}
	t.Fatalf("missing plugin session note: %+v", h)
}

func TestPluginProvider_UpdateApplied_InFlightRunFinishesOnOldChild(t *testing.T) {
	e, marker := pd2bEnv(t, "hold")
	id := pd2bStart(t, e)
	pd2bHeld(t, e, id, "before hold")
	src := t.TempDir()
	manifest := `{"id":"acme","name":"Acme","version":"1.0.1","api":1,"engines":{"smind":">=0.1.0"},"contributes":{"providers":[{"id":"agent","label":"Acme agent","icon":"Bot","acp":{"command":["` + pluginAgentRel() + `","--acp"],"secretEnv":[{"name":"ACME_API_KEY","label":"Acme key","required":true}]},"models":[{"id":"big","default":true}],"modes":[{"id":"ask"}]}]}}`
	for name, body := range map[string]string{"smind-plugin.json": manifest, pluginAgentRel(): pluginAgentBody("#!/bin/sh\necho NEW >> '"+marker+"'\nexit 1\n", "@>>\""+marker+"\" echo NEW\r\n@exit /b 1\r\n")} {
		path := filepath.Join(src, name)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0755); err != nil {
			t.Fatal(err)
		}
	}
	res, err := e.call("plugin.update", localRC(), map[string]any{"id": "acme", "source": src})
	if err != nil {
		t.Fatal(err)
	}
	if u, ok := res.(plugins.UpdateResult); !ok || !u.Applied || u.Info.Version != "1.0.1" {
		t.Fatalf("update: %+v", res)
	}
	if err := os.WriteFile(filepath.Join(*e.task.WorktreePath, "release"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	pd2bWait(t, e, id, func(_ []runs.Event, s runs.RunStatus) bool { return s.Status == runs.StatusDone })
	raw, err := os.ReadFile(marker)
	if err != nil || strings.ReplaceAll(string(raw), "\r\n", "\n") != "old\n" { // cmd's echo ends lines with CRLF
		t.Fatalf("child launches: %q, %v", raw, err)
	}
}

// Unlike the broad provider helper, this fixture never enables lazy probes of
// locally installed model CLIs. Only the plugin's fakeagent may execute.
func pd2bInstallEnv(t *testing.T, body string) *contribEnv {
	t.Helper()
	home := t.TempDir()
	t.Setenv("SMIND_HOME", home)
	if err := os.WriteFile(filepath.Join(home, "config.yaml"), []byte("plugins:\n  enabled: true\n"), 0600); err != nil {
		t.Fatal(err)
	}
	wm, db := newTestWorkspaceManager(t)
	task := newTestTask(t, wm, "")
	runner := taskrunner.New(wm, taskrunner.WithProviderSecrets(db))
	api, err := New(wm, newTestAccountsRegistry(t), runner, db, "tok")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(api.Close)
	t.Cleanup(func() { providers.Default().SetPlugins(nil) })
	e := &contribEnv{api: api, db: db, task: task, home: home}
	src := t.TempDir()
	manifest := `{"id":"acme","name":"Acme","version":"1.0.0","api":1,"engines":{"smind":">=0.1.0"},"contributes":{"providers":[{"id":"agent","label":"Acme agent","icon":"Bot","acp":{"command":["` + pluginAgentRel() + `","--acp"],"secretEnv":[{"name":"ACME_API_KEY","label":"Acme key","required":true}]},"models":[{"id":"big","default":true}],"modes":[{"id":"ask"}]}]}}`
	for name, content := range map[string]string{"smind-plugin.json": manifest, pluginAgentRel(): body} {
		p := filepath.Join(src, name)
		if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0755); err != nil {
			t.Fatal(err)
		}
	}
	res, err := e.call("plugin.install", localRC(), map[string]any{"source": src})
	if err != nil {
		t.Fatal(err)
	}
	e.json(t, "plugin.enable", localRC(), map[string]any{"id": "acme", "confirm": res.(plugins.Info).Consent.Fingerprint})
	return e
}
