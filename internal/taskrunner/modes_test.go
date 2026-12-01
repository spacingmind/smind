package taskrunner

import (
	"strings"
	"testing"

	"github.com/spacingmind/smind/internal/providers"
)

func modeIDs(modes []ModeInfo) []string {
	ids := make([]string, len(modes))
	for i, m := range modes {
		ids[i] = m.ID
	}
	return ids
}

func TestSupportedProviders_ModeCatalogs(t *testing.T) {
	t.Setenv("CLAUDE_CODE_USE_BEDROCK", "")
	t.Setenv("CLAUDE_CODE_USE_VERTEX", "")
	want := map[Provider]struct {
		modes       string
		defaultMode string
		autoAccept  bool
		live        bool
	}{
		ProviderClaudeNative: {"acceptEdits,default,plan,auto,bypassPermissions", "acceptEdits", false, true},
		ProviderCodexNative:  {"auto,full-access", "auto", false, false},
		ProviderGLM:          {"default", "default", true, true},
		ProviderKimi:         {"default", "default", true, true},
		"opencode":           {"default", "default", true, true},
		"copilot":            {"default", "default", true, true},
		"cline":              {"default", "default", true, true},
		"goose":              {"default", "default", true, true},
		"cursor":             {"default", "default", true, true},
		"antigravity":        {"default,full-access", "default", true, true},
	}
	for _, p := range SupportedProviders() {
		w := want[p.ID]
		if got := strings.Join(modeIDs(p.Modes), ","); got != w.modes {
			t.Errorf("%s modes = %s, want %s", p.ID, got, w.modes)
		}
		if p.DefaultMode != w.defaultMode || p.SupportsAutoAccept != w.autoAccept || p.LiveModeSwitch != w.live {
			t.Errorf("%s = default %q autoAccept %v live %v, want %+v", p.ID, p.DefaultMode, p.SupportsAutoAccept, p.LiveModeSwitch, w)
		}
	}
}

func TestCatalog_SupportsSteerFlags(t *testing.T) {
	for _, p := range SupportedProviders() {
		switch p.ID {
		case ProviderClaudeNative:
			if !p.SupportsSteer || !p.SupportsInterrupt {
				t.Errorf("claude-native steer=%v interrupt=%v, want both true", p.SupportsSteer, p.SupportsInterrupt)
			}
		case ProviderCodexNative:
			if !p.SupportsSteer || p.SupportsInterrupt {
				t.Errorf("codex-native steer=%v interrupt=%v, want steer only", p.SupportsSteer, p.SupportsInterrupt)
			}
		default:
			if p.SupportsSteer || p.SupportsInterrupt {
				t.Errorf("%s steer=%v interrupt=%v, want both false", p.ID, p.SupportsSteer, p.SupportsInterrupt)
			}
		}
	}

	reg := providers.New()
	if err := reg.Register(providers.Spec{ID: "claude-instance", Label: "Instance", Extends: providers.IDClaudeNative}); err != nil {
		t.Fatal(err)
	}
	if err := reg.Register(providers.Spec{ID: "custom-acp", Label: "Custom", Command: []string{"true"}}); err != nil {
		t.Fatal(err)
	}
	inst, ok := reg.Get("claude-instance")
	if !ok || !inst.SupportsSteer || !inst.SupportsInterrupt {
		t.Fatalf("instance flags = %+v, want steer and interrupt inherited", inst)
	}
	custom, ok := reg.Get("custom-acp")
	if !ok || custom.SupportsSteer || custom.SupportsInterrupt {
		t.Fatalf("custom ACP flags = steer %v interrupt %v, want both false", custom.SupportsSteer, custom.SupportsInterrupt)
	}
	info := infoFromSpec(inst)
	if !info.SupportsSteer || !info.SupportsInterrupt {
		t.Fatalf("catalog instance = steer %v interrupt %v", info.SupportsSteer, info.SupportsInterrupt)
	}
	cinfo := infoFromSpec(custom)
	if cinfo.SupportsSteer || cinfo.SupportsInterrupt {
		t.Fatalf("catalog custom = steer %v interrupt %v", cinfo.SupportsSteer, cinfo.SupportsInterrupt)
	}
}

func TestClaudeModes_AutoHiddenOnBedrockOrVertex(t *testing.T) {
	for _, env := range []string{"CLAUDE_CODE_USE_BEDROCK", "CLAUDE_CODE_USE_VERTEX"} {
		t.Run(env, func(t *testing.T) {
			t.Setenv("CLAUDE_CODE_USE_BEDROCK", "")
			t.Setenv("CLAUDE_CODE_USE_VERTEX", "")
			t.Setenv(env, "1")
			for _, m := range claudeModes() {
				if m.ID == ClaudeModeAuto {
					t.Fatalf("auto mode offered with %s=1", env)
				}
			}
		})
	}
}

func TestValidatePermissionSettings(t *testing.T) {
	claude, _ := ProviderInfoFor(ProviderClaudeNative)
	codex, _ := ProviderInfoFor(ProviderCodexNative)
	glm, _ := ProviderInfoFor(ProviderGLM)
	discovered := glm
	discovered.ModesDiscovered = true
	discovered.Modes = []ModeInfo{{ID: "default"}, {ID: "accept_edits"}}

	cases := []struct {
		name    string
		catalog ProviderInfo
		s       PermissionSettings
		wantErr string
	}{
		{"empty mode is default", claude, PermissionSettings{}, ""},
		{"known claude mode", claude, PermissionSettings{Mode: "plan"}, ""},
		{"unknown claude mode lists valid ids", claude, PermissionSettings{Mode: "auto-safe"}, "valid: acceptEdits"},
		{"autoAccept on claude", claude, PermissionSettings{AutoAccept: true}, "autoAccept is not supported"},
		{"autoAccept on codex", codex, PermissionSettings{AutoAccept: true}, "autoAccept is not supported"},
		{"autoAccept on glm", glm, PermissionSettings{AutoAccept: true}, ""},
		{"undiscovered acp accepts any id", glm, PermissionSettings{Mode: "whatever"}, ""},
		{"discovered acp rejects unknown id", discovered, PermissionSettings{Mode: "whatever"}, "valid: default, accept_edits"},
		{"discovered acp accepts advertised id", discovered, PermissionSettings{Mode: "accept_edits"}, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidatePermissionSettings(tc.catalog, tc.s)
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("err = %v, want nil", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("err = %v, want containing %q", err, tc.wantErr)
			}
		})
	}
}

func TestModeAutoApproves(t *testing.T) {
	claude, _ := ProviderInfoFor(ProviderClaudeNative)
	codex, _ := ProviderInfoFor(ProviderCodexNative)
	glm, _ := ProviderInfoFor(ProviderGLM)
	cases := []struct {
		catalog ProviderInfo
		s       PermissionSettings
		want    bool
	}{
		{claude, PermissionSettings{}, false},
		{claude, PermissionSettings{Mode: ClaudeModeAcceptEdits}, false},
		{claude, PermissionSettings{Mode: ClaudeModeBypass}, true},
		{claude, PermissionSettings{Mode: ClaudeModeAuto}, true},
		{codex, PermissionSettings{Mode: CodexModeFullAccess}, true},
		{codex, PermissionSettings{Mode: CodexModeAuto}, false},
		{glm, PermissionSettings{AutoAccept: true}, true},
		{glm, PermissionSettings{Mode: "bypass_permissions"}, true},
		{glm, PermissionSettings{Mode: "accept_edits"}, false},
	}
	for _, tc := range cases {
		if got := ModeAutoApproves(tc.catalog, tc.s); got != tc.want {
			t.Errorf("ModeAutoApproves(%s, %+v) = %v, want %v", tc.catalog.ID, tc.s, got, tc.want)
		}
	}
}

func TestModeAutoApproves_GLMAcceptEditsIsNotAutoApproving(t *testing.T) {
	catalog := ProviderInfo{
		ID:          ProviderGLM,
		DefaultMode: "default",
		Modes: []ModeInfo{
			{ID: "default"},
			{ID: "accept_edits"},
			{ID: "bypass_permissions", AutoApproves: true},
		},
	}
	if ModeAutoApproves(catalog, PermissionSettings{Mode: "accept_edits"}) {
		t.Error("accept_edits auto-approves, want false")
	}
	if !ModeAutoApproves(catalog, PermissionSettings{Mode: "bypass_permissions"}) {
		t.Error("bypass_permissions does not auto-approve, want true")
	}
}

// TestValidatePermissionSettings_AutoAcceptHintsAtTheProvidersOwnModes: the
// refusal of autoAccept on a provider that has its own auto-approving modes
// (ADR-0019) names them, instead of leaving the caller at a dead end.
func TestValidatePermissionSettings_AutoAcceptHintsAtTheProvidersOwnModes(t *testing.T) {
	claude, _ := ProviderInfoFor(ProviderClaudeNative)
	codex, _ := ProviderInfoFor(ProviderCodexNative)
	for _, tc := range []struct {
		catalog ProviderInfo
		want    string
	}{
		{claude, "bypassPermissions"},
		{codex, "full-access"},
	} {
		err := ValidatePermissionSettings(tc.catalog, PermissionSettings{AutoAccept: true})
		if err == nil || !strings.Contains(err.Error(), "autoAccept is not supported") || !strings.Contains(err.Error(), "--mode") || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %v, want the unsupported message naming mode %q", tc.catalog.ID, err, tc.want)
		}
	}
	// A provider with no auto-approving mode gets the bare message.
	bare := ProviderInfo{ID: "x", Modes: []ModeInfo{{ID: "default"}}}
	if err := ValidatePermissionSettings(bare, PermissionSettings{AutoAccept: true}); err == nil || strings.Contains(err.Error(), "--mode") {
		t.Errorf("bare provider: err = %v, want the message without a --mode hint", err)
	}
}
