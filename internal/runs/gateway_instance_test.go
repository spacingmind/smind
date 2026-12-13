package runs

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/config"
	"github.com/spacingmind/smind/internal/providers"
	"github.com/spacingmind/smind/internal/taskrunner"
)

// gatewayModel is a built-in claude-native model that advertises the full
// effort table (low|medium|high|xhigh|max), so a gateway instance that
// inherits it must narrow it to the safe subset.
const gatewayModel = "claude-haiku-5-5"

// gatewayEnv is a daemon-shaped setup with a claude-native instance whose
// ANTHROPIC_BASE_URL points at a local fake gateway (#1061 AC10, AC13-AC15):
// the instance comes from a config.yaml through the same load, validate and
// register steps serve.go uses, runs go through Registry.Start (explicit vs
// inherited), and the fake claude CLI records its argv and calls the
// instance's base URL, so no real API is ever reached.
type gatewayEnv struct {
	*queuedTestEnv
	hits atomic.Int64
}

func newGatewayEnv(t *testing.T, extraYAML string) *gatewayEnv {
	t.Helper()
	e := &gatewayEnv{queuedTestEnv: newQueuedTestEnv(t, "echo-args")}
	gw := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Path == "/v1/messages" {
			e.hits.Add(1)
		}
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(gw.Close)

	home := t.TempDir()
	t.Setenv("SMIND_HOME", home) // the instance's private CLAUDE_CONFIG_DIR lives here
	path := filepath.Join(home, "config.yaml")
	yaml := "providers:\n  custom:\n" +
		"    - id: gw\n      extends: claude-native\n      env:\n        ANTHROPIC_BASE_URL: " + gw.URL + "\n" +
		"    - id: gw-own\n      extends: claude-native\n      env:\n        ANTHROPIC_BASE_URL: " + gw.URL + "\n" +
		"      models:\n        - id: gateway-only\n" + extraYAML
	if err := os.WriteFile(path, []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.LoadFile(path)
	if err != nil {
		t.Fatalf("LoadFile: %v", err)
	}
	if err := config.ValidateCustomProviders(cfg.Providers.Custom); err != nil {
		t.Fatalf("ValidateCustomProviders: %v", err)
	}
	reg := providers.New()
	if err := reg.SetCustom(config.ProviderSpecs(cfg.Providers.Custom)); err != nil {
		t.Fatalf("SetCustom: %v", err)
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	e.runner = taskrunner.New(e.wm,
		taskrunner.WithSessionStore(taskrunner.NewChatSessionStore(e.st)),
		taskrunner.WithProviderRegistry(reg),
		taskrunner.WithClaudeCLIPath(self))
	e.reg.SetStarter(e.wm, e.runner)
	return e
}

// start sends one prompt to provider on a fresh chat. It returns the run id
// once the run is done, or the Start error.
func (e *gatewayEnv) start(t *testing.T, provider taskrunner.Provider, mode string, level taskrunner.ThinkingLevel, model string, opts ...StartOption) (string, error) {
	t.Helper()
	chat, err := e.wm.CreateChat(e.task.ID, string(provider)+" "+mode+" "+string(level))
	if err != nil {
		t.Fatal(err)
	}
	opts = append([]StartOption{WithModel(model)}, opts...)
	id, err := e.reg.Start(context.Background(), e.wm, e.runner, e.task.ID, chat.ID, provider, "hi", taskrunner.PermissionSettings{Mode: mode}, level, opts...)
	if err != nil {
		return "", err
	}
	waitForStatus(t, e.reg, id, StatusDone, 15*time.Second)
	return id, nil
}

// argv is the fake CLI's argv of the run that just finished.
func (e *gatewayEnv) argv(t *testing.T) []string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(*e.task.WorktreePath, "args"))
	if err != nil {
		t.Fatalf("read args: %v", err)
	}
	return strings.Split(string(data), "\n")
}

func (e *gatewayEnv) note(t *testing.T, runID, sub string) bool {
	t.Helper()
	hist, _, err := e.reg.History(runID)
	if err != nil {
		t.Fatal(err)
	}
	for _, ev := range hist {
		if ev.Type == taskrunner.EventTypeSessionNote && strings.Contains(ev.Text, sub) {
			return true
		}
	}
	return false
}

func argFlag(args []string, name string) (string, bool) {
	for i, a := range args {
		if a == name {
			if i+1 < len(args) {
				return args[i+1], true
			}
			return "", true
		}
		if v, ok := strings.CutPrefix(a, name+"="); ok {
			return v, true
		}
	}
	return "", false
}

func catalogModel(cat taskrunner.ProviderInfo, id string) (taskrunner.ModelInfo, bool) {
	for _, m := range cat.Models {
		if m.ID == id {
			return m, true
		}
	}
	return taskrunner.ModelInfo{}, false
}

func catalogMode(cat taskrunner.ProviderInfo, id string) (taskrunner.ModeInfo, bool) {
	for _, m := range cat.Modes {
		if m.ID == id {
			return m, true
		}
	}
	return taskrunner.ModeInfo{}, false
}

// TestGatewayInstance_EffortAndAutoGateEndToEnd exercises the gateway-instance
// rows of #1061 that no live gateway was available for: a claude-native
// instance with a custom ANTHROPIC_BASE_URL (a local httptest fake) offers
// and sends only low|medium|high, refuses an explicit xhigh/max, drops an
// inherited one with a note, sends no effort for a model it cannot resolve,
// refuses an explicit auto with the reason, drops an inherited auto to
// acceptEdits with a note, and leaves bypass unchanged.
func TestGatewayInstance_EffortAndAutoGateEndToEnd(t *testing.T) {
	t.Setenv("CLAUDE_CODE_USE_BEDROCK", "")
	t.Setenv("CLAUDE_CODE_USE_VERTEX", "")
	e := newGatewayEnv(t, "")

	t.Run("catalog offers only the safe effort subset and a disabled auto", func(t *testing.T) {
		cat, ok := e.runner.ProviderCatalogFor("gw")
		if !ok {
			t.Fatal("no catalog for the gateway instance")
		}
		m, ok := catalogModel(cat, gatewayModel)
		if !ok {
			t.Fatalf("gateway instance does not list %s", gatewayModel)
		}
		var ids []string
		for _, eff := range m.Efforts {
			ids = append(ids, eff.ID)
		}
		if got := strings.Join(ids, ","); got != "low,medium,high" {
			t.Fatalf("%s efforts on the gateway = %s, want low,medium,high", gatewayModel, got)
		}
		auto, ok := catalogMode(cat, taskrunner.ClaudeModeAuto)
		if !ok || !auto.Disabled || !strings.Contains(auto.DisabledReason, "allowGatewayAuto") {
			t.Fatalf("auto = %+v (listed %v), want listed, disabled, with the reason", auto, ok)
		}
		bypass, ok := catalogMode(cat, taskrunner.ClaudeModeBypass)
		if !ok || bypass.Disabled || !bypass.AutoApproves {
			t.Fatalf("bypass = %+v (listed %v), want offered and unchanged", bypass, ok)
		}
		// The built-in provider in the same daemon is not narrowed.
		builtin, _ := e.runner.ProviderCatalogFor(taskrunner.ProviderClaudeNative)
		bm, _ := catalogModel(builtin, gatewayModel)
		if len(bm.Efforts) != 5 {
			t.Fatalf("built-in %s efforts = %+v, want the full table", gatewayModel, bm.Efforts)
		}
		if a, _ := catalogMode(builtin, taskrunner.ClaudeModeAuto); a.Disabled {
			t.Fatalf("built-in auto = %+v, want offered", a)
		}
	})

	t.Run("explicit high is sent to the CLI pointed at the gateway", func(t *testing.T) {
		before := e.hits.Load()
		if _, err := e.start(t, "gw", "", taskrunner.ThinkingLevelHigh, gatewayModel); err != nil {
			t.Fatalf("Start: %v", err)
		}
		if v, ok := argFlag(e.argv(t), "--effort"); !ok || v != "high" {
			t.Fatalf("--effort = %q present=%v, want high", v, ok)
		}
		if e.hits.Load() == before {
			t.Fatal("the CLI did not reach the instance's ANTHROPIC_BASE_URL")
		}
	})

	for _, level := range []taskrunner.ThinkingLevel{taskrunner.ThinkingLevelXHigh, taskrunner.ThinkingLevelMax} {
		t.Run("explicit "+string(level)+" is refused naming the safe subset", func(t *testing.T) {
			_, err := e.start(t, "gw", "", level, gatewayModel)
			if err == nil {
				t.Fatalf("explicit %s on the gateway started, want a refusal", level)
			}
			_, supported, _ := strings.Cut(err.Error(), "supported: ")
			if !strings.HasSuffix(supported, "low, medium, high)") || strings.Contains(supported, "xhigh") || strings.Contains(supported, "max") {
				t.Fatalf("err = %v, want a refusal whose supported list ends at low, medium, high", err)
			}
		})
		t.Run("inherited "+string(level)+" is dropped with a note", func(t *testing.T) {
			id, err := e.start(t, "gw", "", level, gatewayModel, WithInheritedLevel())
			if err != nil {
				t.Fatalf("Start: %v", err)
			}
			if _, ok := argFlag(e.argv(t), "--effort"); ok {
				t.Fatalf("--effort sent for an inherited %s: %v", level, e.argv(t))
			}
			if !e.note(t, id, "using the provider default") {
				t.Fatalf("no drop note for the inherited %s", level)
			}
		})
	}

	t.Run("a model the instance cannot resolve sends no effort", func(t *testing.T) {
		if _, err := e.start(t, "gw-own", "", taskrunner.ThinkingLevelMedium, "gateway-only", WithInheritedLevel()); err != nil {
			t.Fatalf("Start: %v", err)
		}
		if _, ok := argFlag(e.argv(t), "--effort"); ok {
			t.Fatalf("--effort sent for an unresolved model: %v", e.argv(t))
		}
	})

	t.Run("explicit auto is refused with the reason", func(t *testing.T) {
		_, err := e.start(t, "gw", taskrunner.ClaudeModeAuto, "", gatewayModel)
		if err == nil || !strings.Contains(err.Error(), "allowGatewayAuto") {
			t.Fatalf("err = %v, want the gateway auto refusal", err)
		}
	})

	t.Run("inherited auto drops to acceptEdits with a note", func(t *testing.T) {
		id, err := e.start(t, "gw", taskrunner.ClaudeModeAuto, "", gatewayModel, WithInheritedLevel())
		if err != nil {
			t.Fatalf("Start: %v", err)
		}
		if v, _ := argFlag(e.argv(t), "--permission-mode"); v != taskrunner.ClaudeModeAcceptEdits {
			t.Fatalf("--permission-mode = %q, want acceptEdits (never more permissive)", v)
		}
		if !e.note(t, id, "allowGatewayAuto") {
			t.Fatal("no note naming why auto was dropped")
		}
	})

	t.Run("bypass is unchanged", func(t *testing.T) {
		if _, err := e.start(t, "gw", taskrunner.ClaudeModeBypass, "", gatewayModel); err != nil {
			t.Fatalf("Start: %v", err)
		}
		if v, _ := argFlag(e.argv(t), "--permission-mode"); v != taskrunner.ClaudeModeBypass {
			t.Fatalf("--permission-mode = %q, want bypassPermissions", v)
		}
	})
}

// TestGatewayInstance_OptInReenablesAuto: with the human's allowGatewayAuto
// set in config.yaml, the same gateway instance offers auto and launches it,
// while the effort subset still applies.
func TestGatewayInstance_OptInReenablesAuto(t *testing.T) {
	t.Setenv("CLAUDE_CODE_USE_BEDROCK", "")
	t.Setenv("CLAUDE_CODE_USE_VERTEX", "")
	e := newGatewayEnv(t, "    - id: gw-opt\n      extends: claude-native\n      allowGatewayAuto: true\n      env:\n        ANTHROPIC_BASE_URL: http://127.0.0.1:1\n")
	cat, ok := e.runner.ProviderCatalogFor("gw-opt")
	if !ok {
		t.Fatal("no catalog for the opted-in instance")
	}
	if auto, ok := catalogMode(cat, taskrunner.ClaudeModeAuto); !ok || auto.Disabled {
		t.Fatalf("auto = %+v (listed %v), want offered after the opt-in", auto, ok)
	}
	if m, _ := catalogModel(cat, gatewayModel); len(m.Efforts) != 3 {
		t.Fatalf("efforts = %+v, want the safe subset still", m.Efforts)
	}
	if _, err := e.start(t, "gw-opt", taskrunner.ClaudeModeAuto, "", gatewayModel); err != nil {
		t.Fatalf("Start: %v", err)
	}
	if v, _ := argFlag(e.argv(t), "--permission-mode"); v != taskrunner.ClaudeModeAuto {
		t.Fatalf("--permission-mode = %q, want auto", v)
	}
}
