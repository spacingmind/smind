package runs

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/plugins"
	"github.com/spacingmind/smind/internal/providers"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner"
)

func pluginFallbackEnv(t *testing.T, active bool) *queuedTestEnv {
	t.Helper()
	e := newQueuedTestEnv(t, "")
	catalog := providers.New()
	if active {
		root := t.TempDir()
		if err := os.MkdirAll(filepath.Join(root, "bin"), 0755); err != nil {
			t.Fatal(err)
		}
		raw, err := os.ReadFile(fakeACPAgentPath)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "bin", "agent"), raw, 0755); err != nil {
			t.Fatal(err)
		}
		problems := catalog.SetPlugins(map[string][]providers.Spec{"beta": {{ID: "beta/agent", Plugin: "beta", Label: "Beta", Runner: providers.RunnerACP, Command: []string{"bin/agent", "modes:session"}, CommandForm: "path", PluginRoot: root, PluginData: t.TempDir(), Modes: []providers.Mode{{ID: "default"}}, DefaultMode: "default"}}})
		if len(problems) > 0 {
			t.Fatal(problems)
		}
	}
	e.runner = taskrunner.New(e.wm, taskrunner.WithProviderRegistry(catalog))
	e.reg.SetStarter(e.wm, e.runner)
	return e
}

func pluginFallbackProfiles(t *testing.T, e *queuedTestEnv, owner *string, named bool) store.AgentProfile {
	t.Helper()
	var fbID *int64
	if named {
		fb, err := e.st.CreateAgentProfile(store.AgentProfile{Name: "plugin backup", Provider: "beta/agent"})
		if err != nil {
			t.Fatal(err)
		}
		fbID = &fb.ID
	}
	p := store.AgentProfile{Name: "main", Provider: "glm", Owner: owner, OnRateLimit: "fallback", FallbackProfileID: fbID}
	if owner != nil {
		p.ID = store.OwnedIDBase
		e.st.SetOverlay(pluginProfileOverlay{profile: p})
	} else {
		var err error
		p, err = e.st.CreateAgentProfile(p)
		if err != nil {
			t.Fatal(err)
		}
	}
	return p
}

type pluginProfileOverlay struct {
	profile store.AgentProfile
}

func (o pluginProfileOverlay) OwnedProfile(id int64) (store.AgentProfile, bool) {
	return o.profile, id == o.profile.ID
}
func (o pluginProfileOverlay) OwnedProfiles() []store.AgentProfile {
	return []store.AgentProfile{o.profile}
}
func (o pluginProfileOverlay) OwnedMcp() []store.McpServer       { return nil }
func (o pluginProfileOverlay) OwnedMcpForRun() []store.McpServer { return nil }

func TestFailover_PluginProviderOnlyWhenProfileNamesIt(t *testing.T) {
	for _, named := range []bool{false, true} {
		t.Run(map[bool]string{false: "unnamed", true: "explicit"}[named], func(t *testing.T) {
			e := pluginFallbackEnv(t, true)
			p := pluginFallbackProfiles(t, e, nil, named)
			r := e.failedRun(t, "failed", failedOpts{profileID: p.ID})
			e.reg.applyRateLimitPolicy(r, futureFail(time.Hour))
			if !named {
				if chats := extraChats(t, e, e.task.ID); len(chats) != 0 {
					t.Fatalf("implicit plugin fallback: %+v", chats)
				}
				return
			}
			row := successorRow(t, e, r.id)
			waitUntil(t, "successor terminal", func() bool {
				_, s, err := e.reg.History(row.ID)
				if err != nil {
					return false
				}
				if s.Status == StatusError {
					t.Fatalf("successor failed: %+v", s)
				}
				return s.Status == StatusDone
			})
			if row.Provider != "beta/agent" || row.ProfileID != *p.FallbackProfileID {
				t.Fatalf("successor: %+v", row)
			}
		})
	}
}

func assertPluginFallbackSkipped(t *testing.T, e *queuedTestEnv, r *run, wants ...string) {
	t.Helper()
	if chats := extraChats(t, e, e.task.ID); len(chats) != 0 {
		t.Fatalf("skipped fallback created chats: %+v", chats)
	}
	h, _, err := e.reg.History(r.id)
	if err != nil {
		t.Fatal(err)
	}
	for _, ev := range h {
		if ev.Type != taskrunner.EventTypeSessionNote {
			continue
		}
		all := true
		for _, want := range wants {
			all = all && strings.Contains(ev.Text, want)
		}
		if all {
			return
		}
	}
	t.Fatalf("no session note containing %v: %+v", wants, h)
}

func TestProfile_PluginOwnedMayNotFallbackToOtherPluginProvider(t *testing.T) {
	e := pluginFallbackEnv(t, true)
	owner := "alpha"
	p := pluginFallbackProfiles(t, e, &owner, true)
	r := e.failedRun(t, "failed", failedOpts{profileID: p.ID})
	e.reg.applyRateLimitPolicy(r, futureFail(time.Hour))
	assertPluginFallbackSkipped(t, e, r, "plugin alpha", "plugin beta")

	// Exercise the private validateProfileSpec through its real install path.
	src := t.TempDir()
	manifest := `{"id":"alpha","name":"Alpha","version":"1.0.0","api":1,"engines":{"smind":">=0.1.0"},"contributes":{"profiles":["profile.json"]}}`
	for name, body := range map[string]string{"smind-plugin.json": manifest, "profile.json": `{"name":"foreign","provider":"beta/agent"}`} {
		if err := os.WriteFile(filepath.Join(src, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	manager := plugins.New(plugins.Options{Home: t.TempDir(), Store: e.st, Version: "1.0.0", Enabled: func() bool { return true }})
	_, err := manager.Install(context.Background(), src)
	if err == nil || !strings.Contains(err.Error(), "alpha") || !strings.Contains(err.Error(), "beta/agent") {
		t.Fatalf("cross-plugin profile validation: %v", err)
	}
}

func TestFailover_NamedPluginProviderUnavailable_SkippedWithNote(t *testing.T) {
	e := pluginFallbackEnv(t, false)
	p := pluginFallbackProfiles(t, e, nil, true)
	r := e.failedRun(t, "failed", failedOpts{profileID: p.ID})
	e.reg.applyRateLimitPolicy(r, futureFail(time.Hour))
	assertPluginFallbackSkipped(t, e, r, "plugin beta", "unavailable")
}
