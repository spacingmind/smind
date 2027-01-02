package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestSteward_PolicyDisabledByDefaultAndReadFromYAML proves the policy
// engine's switch is off unless a human writes it on (ADR-0047 §2): with no
// steward block the permission path is unchanged, and -- like every other
// section, whose loader is not strict -- an unknown key under steward.policy
// is ignored rather than fatal.
func TestSteward_PolicyDisabledByDefaultAndReadFromYAML(t *testing.T) {
	home := t.TempDir()
	t.Setenv("SMIND_HOME", home)

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.Steward.Policy.Enabled {
		t.Fatal("no steward block: policy enabled, want off by default")
	}

	if err := os.WriteFile(filepath.Join(home, "config.yaml"), []byte("steward:\n  policy:\n    enabled: true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err = Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if !cfg.Steward.Policy.Enabled {
		t.Fatal("steward.policy.enabled: true not read")
	}

	if err := os.WriteFile(filepath.Join(home, "config.yaml"), []byte("steward:\n  policy:\n    enabled: true\n    bogus: 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err = Load()
	if err != nil {
		t.Fatalf("Load() with an unknown key under steward.policy: %v", err)
	}
	if !cfg.Steward.Policy.Enabled {
		t.Fatal("an unknown key under steward.policy dropped the enabled value")
	}
}

// loadStewardYAML writes yaml as the home config.yaml and loads it, the same
// path a human edit takes.
func loadStewardYAML(t *testing.T, yaml string) (Config, error) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("SMIND_HOME", home)
	if err := os.WriteFile(filepath.Join(home, "config.yaml"), []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	return Load()
}

// A config.yaml that still has the keys of Steward reviews and saved
// workflows loads, with the policy engine on.
func TestStewardConfig_LoadsRetiredReviewAndWorkflowKeys(t *testing.T) {
	cfg, err := loadStewardYAML(t, `steward:
  enabled: true
  policy:
    enabled: true
  autoReview: [smind, web]
  modeMaxPerHour: 30
tools:
  workflows: true
  goals: true
`)
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.Steward.Policy.Enabled || cfg.Steward.ModeMaxPerHour != 30 || !cfg.Tools.Goals {
		t.Fatalf("steward = %+v, tools = %+v, want the policy engine, the cap and goals read", cfg.Steward, cfg.Tools)
	}
}

func TestStewardConfig_RejectsNegativeModeCap(t *testing.T) {
	if _, err := loadStewardYAML(t, "steward:\n  modeMaxPerHour: -1\n"); err == nil || !strings.Contains(err.Error(), "steward.modeMaxPerHour") {
		t.Fatalf("err = %v, want steward.modeMaxPerHour refused", err)
	}
}
