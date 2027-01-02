package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestDefault_OrchestrationMaxDepth pins the O2 depth guard's default
// ((removed 2026-12-09, see git history)): maxDepth 2 means a
// root task's grandchildren are the deepest allowed level.
func TestDefault_OrchestrationMaxDepth(t *testing.T) {
	t.Parallel()
	if got := Default().Orchestration.MaxDepth; got != 0 {
		t.Fatalf("Default().Orchestration.MaxDepth = %d, want 0", got)
	}
}

func TestLoad_LoggingRequestsDefaultAndOverride(t *testing.T) {
	home := t.TempDir()
	t.Setenv("SMIND_HOME", home)

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if !cfg.Logging.Requests {
		t.Fatalf("missing file: Logging.Requests = false, want default true")
	}

	if err := os.WriteFile(filepath.Join(home, "config.yaml"), []byte("logging:\n  requests: false\n"), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	cfg, err = Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.Logging.Requests {
		t.Fatalf("override: Logging.Requests = true, want false")
	}
}

// TestLoad_OrchestrationMaxDepthOverride proves orchestration.maxDepth is
// configured from config.yaml on top of the default, and that a missing
// file keeps the default.
func TestLoad_OrchestrationMaxDepthOverride(t *testing.T) {
	home := t.TempDir()
	t.Setenv("SMIND_HOME", home)

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if got := cfg.Orchestration.MaxDepth; got != 0 {
		t.Fatalf("missing file: MaxDepth = %d, want default 0", got)
	}

	if err := os.WriteFile(filepath.Join(home, "config.yaml"), []byte("orchestration:\n  maxDepth: 1\n"), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	cfg, err = Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if got := cfg.Orchestration.MaxDepth; got != 1 {
		t.Fatalf("override: MaxDepth = %d, want 1", got)
	}
}

func TestDefault_WorktreesConfig(t *testing.T) {
	t.Parallel()
	w := Default().Worktrees
	if w.SetupTimeoutSeconds != 600 || w.TeardownTimeoutSeconds != 120 {
		t.Fatalf("timeouts = %d/%d, want 600/120", w.SetupTimeoutSeconds, w.TeardownTimeoutSeconds)
	}
	if _, _, ok, err := w.Ports.PortRange(); ok || err != nil {
		t.Fatalf("default range ok=%v err=%v, want unset", ok, err)
	}
}

func TestLoad_WorktreesConfigOverride(t *testing.T) {
	home := t.TempDir()
	t.Setenv("SMIND_HOME", home)
	y := "worktrees:\n  ports:\n    range: \"31000-31999\"\n  setupTimeoutSeconds: 5\n  teardownTimeoutSeconds: 7\n"
	if err := os.WriteFile(filepath.Join(home, "config.yaml"), []byte(y), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	lo, hi, ok, err := cfg.Worktrees.Ports.PortRange()
	if err != nil || !ok || lo != 31000 || hi != 31999 {
		t.Fatalf("range = %d-%d ok=%v err=%v", lo, hi, ok, err)
	}
	if cfg.Worktrees.SetupTimeoutSeconds != 5 || cfg.Worktrees.TeardownTimeoutSeconds != 7 {
		t.Fatalf("timeouts = %+v", cfg.Worktrees)
	}
}

func TestLoad_WorktreesBadRangeRejected(t *testing.T) {
	for _, r := range []string{"500-600", "40000-31000", "abc", "1024-70000"} {
		home := t.TempDir()
		t.Setenv("SMIND_HOME", home)
		y := "worktrees:\n  ports:\n    range: \"" + r + "\"\n"
		if err := os.WriteFile(filepath.Join(home, "config.yaml"), []byte(y), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(); err == nil {
			t.Fatalf("range %q accepted, want error", r)
		}
	}
}

func TestLoad_GLMMaxTurns(t *testing.T) {
	home := t.TempDir()
	t.Setenv("SMIND_HOME", home)
	write := func(body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(home, "config.yaml"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	cfg, err := Load()
	if err != nil || cfg.Agents.GLM.MaxTurns != nil {
		t.Fatalf("missing file: MaxTurns = %v, err %v, want unset", cfg.Agents.GLM.MaxTurns, err)
	}
	write("agents:\n  glm:\n    maxTurns: 40\n")
	cfg, err = Load()
	if err != nil || cfg.Agents.GLM.MaxTurns == nil || *cfg.Agents.GLM.MaxTurns != 40 {
		t.Fatalf("MaxTurns = %v, err %v, want 40", cfg.Agents.GLM.MaxTurns, err)
	}
	for _, v := range []string{"0", "-3", "10001"} {
		write("agents:\n  glm:\n    maxTurns: " + v + "\n")
		if _, err := Load(); err == nil {
			t.Fatalf("maxTurns %s accepted, want a load error", v)
		}
	}
	write("agents:\n  glm:\n    maxTurns: 10000\n")
	if _, err := Load(); err != nil {
		t.Fatalf("maxTurns 10000: %v", err)
	}
}

// TestDefault_OrchestrationMaxConcurrentRunsPerTree pins the per-tree
// concurrency guard's default (PR-G).
func TestDefault_OrchestrationMaxConcurrentRunsPerTree(t *testing.T) {
	t.Parallel()
	if got := Default().Orchestration.MaxConcurrentRunsPerTree; got != 0 {
		t.Fatalf("Default().Orchestration.MaxConcurrentRunsPerTree = %d, want 0", got)
	}
}

// TestLoad_OrchestrationMaxConcurrentRunsPerTreeOverride proves the knob
// is configured from config.yaml; a missing file keeps the default.
func TestLoad_OrchestrationMaxConcurrentRunsPerTreeOverride(t *testing.T) {
	home := t.TempDir()
	t.Setenv("SMIND_HOME", home)

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if got := cfg.Orchestration.MaxConcurrentRunsPerTree; got != 0 {
		t.Fatalf("missing file: MaxConcurrentRunsPerTree = %d, want default 0", got)
	}

	if err := os.WriteFile(filepath.Join(home, "config.yaml"), []byte("orchestration:\n  maxConcurrentRunsPerTree: 2\n"), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	cfg, err = Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if got := cfg.Orchestration.MaxConcurrentRunsPerTree; got != 2 {
		t.Fatalf("override: MaxConcurrentRunsPerTree = %d, want 2", got)
	}
}

// TestLoad_OrchestrationLimitsZeroAndNegative: 0 loads (no limit), a
// negative value is rejected.
func TestLoad_OrchestrationLimitsZeroAndNegative(t *testing.T) {
	for _, key := range []string{"maxDepth", "maxConcurrentRunsPerTree"} {
		if _, err := loadOrchestrationYAML(t, "orchestration:\n  "+key+": 0\n"); err != nil {
			t.Fatalf("Load() with %s 0: %v", key, err)
		}
		if _, err := loadOrchestrationYAML(t, "orchestration:\n  "+key+": -1\n"); err == nil {
			t.Fatalf("Load() with %s -1 = nil error, want rejection", key)
		}
	}
}

func TestDefault_LogRotation(t *testing.T) {
	t.Parallel()
	got := Default().Log
	if got.MaxSizeMB != 10 || got.MaxFiles != 5 {
		t.Fatalf("Default().Log = %+v, want 10 MiB x 5 files", got)
	}
}

func TestLoad_LogRotationOverrideAndValidation(t *testing.T) {
	home := t.TempDir()
	t.Setenv("SMIND_HOME", home)
	write := func(body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(home, "config.yaml"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	write("log:\n  maxSizeMB: 2\n  maxFiles: 3\n")
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.Log.MaxSizeMB != 2 || cfg.Log.MaxFiles != 3 {
		t.Fatalf("Log = %+v, want 2 x 3", cfg.Log)
	}

	// A key left out keeps its default.
	write("log:\n  maxFiles: 7\n")
	if cfg, err = Load(); err != nil || cfg.Log.MaxSizeMB != 10 || cfg.Log.MaxFiles != 7 {
		t.Fatalf("partial override: %+v, %v", cfg.Log, err)
	}

	for _, bad := range []string{"log:\n  maxSizeMB: 0\n", "log:\n  maxFiles: 0\n", "log:\n  maxFiles: -1\n"} {
		write(bad)
		if _, err := Load(); err == nil {
			t.Errorf("Load() accepted %q", bad)
		}
	}
}

func TestLoadFile_ReadsAnotherUsersConfigWithoutMigrating(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path, []byte("server:\n  port: 5555\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadFile(path)
	if err != nil || cfg.Server.Port != 5555 {
		t.Fatalf("LoadFile = %+v, %v", cfg.Server, err)
	}
	if cfg, err := LoadFile(filepath.Join(dir, "missing.yaml")); err != nil || cfg.Server.Port != 4648 {
		t.Fatalf("missing file must give defaults: %+v, %v", cfg.Server, err)
	}
}

func TestDirFor_IsDotSmind(t *testing.T) {
	home := t.TempDir()
	if got := DirFor(home); got != filepath.Join(home, ".smind") {
		t.Errorf("DirFor = %s", got)
	}
}

func TestConfig_OrchestrationNotifyDefaults(t *testing.T) {
	home := t.TempDir()
	t.Setenv("SMIND_HOME", home)
	load := func(yaml string) (Config, error) {
		if err := os.WriteFile(filepath.Join(home, "config.yaml"), []byte(yaml), 0o600); err != nil {
			t.Fatalf("write config: %v", err)
		}
		return Load()
	}

	if d := Default().Orchestration; !d.NotifyParent || d.NotifyDebounceSeconds != 20 {
		t.Fatalf("Default() = %+v, want notifyParent true, debounce 20", d)
	}
	cfg, err := load("orchestration:\n  maxDepth: 2\n")
	if err != nil || !cfg.Orchestration.NotifyParent || cfg.Orchestration.NotifyDebounceSeconds != 20 {
		t.Fatalf("absent keys: %+v, %v, want true/20", cfg.Orchestration, err)
	}
	cfg, err = load("orchestration:\n  notifyParent: false\n  notifyDebounceSeconds: 0\n")
	if err != nil || cfg.Orchestration.NotifyParent || cfg.Orchestration.NotifyDebounceSeconds != 0 {
		t.Fatalf("explicit false/0: %+v, %v", cfg.Orchestration, err)
	}
	cfg, err = load("orchestration:\n  notifyParent: true\n  notifyDebounceSeconds: 45\n")
	if err != nil || !cfg.Orchestration.NotifyParent || cfg.Orchestration.NotifyDebounceSeconds != 45 {
		t.Fatalf("explicit true/45: %+v, %v", cfg.Orchestration, err)
	}
	if _, err := load("orchestration:\n  notifyDebounceSeconds: -1\n"); err == nil {
		t.Fatal("Load() accepted a negative notifyDebounceSeconds")
	}
}

func loadOrchestrationYAML(t *testing.T, yaml string) (Config, error) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("SMIND_HOME", home)
	if err := os.WriteFile(filepath.Join(home, "config.yaml"), []byte(yaml), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	return Load()
}

func TestStallAlertMinutesDefaultAndZero(t *testing.T) {
	if got := Default().Orchestration.StallAlertMinutes; got != 15 {
		t.Fatalf("Default() stallAlertMinutes = %d, want 15", got)
	}
	cfg, err := loadOrchestrationYAML(t, "orchestration:\n  maxDepth: 2\n")
	if err != nil || cfg.Orchestration.StallAlertMinutes != 15 {
		t.Fatalf("absent key: %d, %v, want 15", cfg.Orchestration.StallAlertMinutes, err)
	}
	cfg, err = loadOrchestrationYAML(t, "orchestration:\n  stallAlertMinutes: 0\n")
	if err != nil || cfg.Orchestration.StallAlertMinutes != 0 {
		t.Fatalf("explicit 0: %d, %v, want 0 (off)", cfg.Orchestration.StallAlertMinutes, err)
	}
	cfg, err = loadOrchestrationYAML(t, "orchestration:\n  stallAlertMinutes: 1\n")
	if err != nil || cfg.Orchestration.StallAlertMinutes != 1 {
		t.Fatalf("explicit 1: %d, %v", cfg.Orchestration.StallAlertMinutes, err)
	}
}

func TestStallAlertMinutesNegativeRejected(t *testing.T) {
	_, err := loadOrchestrationYAML(t, "orchestration:\n  stallAlertMinutes: -1\n")
	if err == nil || !strings.Contains(err.Error(), "orchestration.stallAlertMinutes must be >= 0, got -1") {
		t.Fatalf("Load() error = %v, want the stallAlertMinutes error", err)
	}
}

func TestProgressDigestSecondsDefaultAndValidation(t *testing.T) {
	if got := Default().Orchestration.ProgressDigestSeconds; got != 30 {
		t.Fatalf("Default() progressDigestSeconds = %d, want 30", got)
	}
	cfg, err := loadOrchestrationYAML(t, "orchestration:\n  progressDigestSeconds: 5\n")
	if err != nil || cfg.Orchestration.ProgressDigestSeconds != 5 {
		t.Fatalf("explicit 5: %d, %v", cfg.Orchestration.ProgressDigestSeconds, err)
	}
	_, err = loadOrchestrationYAML(t, "orchestration:\n  progressDigestSeconds: 0\n")
	if err == nil || !strings.Contains(err.Error(), "orchestration.progressDigestSeconds must be >= 1, got 0") {
		t.Fatalf("Load() error = %v, want the progressDigestSeconds error", err)
	}
}

// TestConfig_AutomationsDefaults pins ADR-0044's global switch: off by
// default, a $10 per-run ceiling, no opt-ins.
func TestConfig_AutomationsDefaults(t *testing.T) {
	a := Default().Automations
	if a.Enabled || a.Paused || a.AllowRemoteManage || a.AllowUnattendedModes || a.MaxBudgetUSD != 10 {
		t.Fatalf("Default().Automations = %+v", a)
	}
}

func TestWorktreesRoot_DefaultAndOverride(t *testing.T) {
	home := t.TempDir()
	t.Setenv("SMIND_HOME", home)
	uh := t.TempDir()
	t.Setenv("HOME", uh)
	got, err := WorktreesConfig{}.ResolveRoot()
	if err != nil || got != filepath.Join(home, "worktrees") {
		t.Fatalf("default = %q, %v", got, err)
	}
	got, err = WorktreesConfig{Root: "~/wt"}.ResolveRoot()
	if err != nil || got != filepath.Join(uh, "wt") {
		t.Fatalf("~ expansion = %q, %v", got, err)
	}
	if _, err := (WorktreesConfig{Root: "relative/x"}).ResolveRoot(); err == nil {
		t.Fatal("relative root accepted")
	}
}

func TestWorktreesRoot_RefusesUnsafe(t *testing.T) {
	home := t.TempDir()
	t.Setenv("SMIND_HOME", home)
	uh := t.TempDir()
	t.Setenv("HOME", uh)
	for _, r := range []string{"/", uh, "~", home, filepath.Dir(uh), filepath.Join(home, "wt"), filepath.Join(home, "worktrees", "x")} {
		if _, err := (WorktreesConfig{Root: r}).ResolveRoot(); err == nil {
			t.Errorf("root %q accepted", r)
		}
	}
	if _, err := (WorktreesConfig{Root: filepath.Join(home, "worktrees")}).ResolveRoot(); err != nil {
		t.Errorf("the default root spelled out refused: %v", err)
	}
	if err := os.WriteFile(filepath.Join(home, "config.yaml"), []byte("worktrees:\n  root: /\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(); err == nil {
		t.Error("Load accepted root /")
	}
}

func TestValidationConfig_ProfileDefaultsAndValidation(t *testing.T) {
	c := Default().Validation
	if len(c.Profiles) != 1 || c.Profiles[0] != "validator" || len(c.FreeValidatorWorkspaces) != 0 {
		t.Fatalf("defaults: %+v", c)
	}
	c.Profiles = []string{"peer-codex"}
	if c.Validate() == nil {
		t.Fatal("non-seat accepted")
	}
	c.Profiles = []string{"validator-"}
	if c.Validate() == nil {
		t.Fatal("empty suffix accepted")
	}
	c.Profiles = []string{"validator-codex", "validator"}
	c.FreeValidatorWorkspaces = []int64{4}
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	c.FreeValidatorWorkspaces = []int64{0}
	if c.Validate() == nil {
		t.Fatal("nonpositive workspace accepted")
	}
}

func TestValidationConfig_LoadProfileOverrides(t *testing.T) {
	home := t.TempDir()
	t.Setenv("SMIND_HOME", home)
	src := "validation:\n  profiles: [validator-codex, validator, validator-oc-iceman]\n  freeValidatorWorkspaces: [4]\n"
	if err := os.WriteFile(filepath.Join(home, "config.yaml"), []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := Load()
	if err != nil || len(c.Validation.Profiles) != 3 || c.Validation.Profiles[0] != "validator-codex" || len(c.Validation.FreeValidatorWorkspaces) != 1 || c.Validation.FreeValidatorWorkspaces[0] != 4 {
		t.Fatalf("config=%+v err=%v", c.Validation, err)
	}
}

func TestConfig_OrchestrationFollowDefaults(t *testing.T) {
	home := t.TempDir()
	t.Setenv("SMIND_HOME", home)
	load := func(yaml string) (Config, error) {
		if err := os.WriteFile(filepath.Join(home, "config.yaml"), []byte(yaml), 0o600); err != nil {
			t.Fatalf("write config: %v", err)
		}
		return Load()
	}
	d := Default().Orchestration.Follow
	if d.PendingLimitMinutes != 30 || !d.OnSend {
		t.Fatalf("Default().Orchestration.Follow = %+v, want 30 minutes and onSend true", d)
	}
	cfg, err := load("orchestration:\n  follow:\n    pendingLimitMinutes: 5\n    onSend: false\n")
	if err != nil || cfg.Orchestration.Follow.PendingLimitMinutes != 5 || cfg.Orchestration.Follow.OnSend {
		t.Fatalf("load follow = %+v, %v", cfg.Orchestration.Follow, err)
	}
	if _, err := load("orchestration:\n  follow:\n    pendingLimitMinutes: 0\n"); err == nil {
		t.Fatal("Load() accepted pendingLimitMinutes 0")
	}
}

func TestOrchestrationHealth_DefaultsOverrideAndValidation(t *testing.T) {
	cfg, err := loadOrchestrationYAML(t, "orchestration:\n  maxDepth: 2\n")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Orchestration.Health != DefaultHealth() || DefaultHealth().StaleMinutes != 15 || DefaultHealth().OverdueSMinutes != 120 ||
		DefaultHealth().OverdueMMinutes != 240 || DefaultHealth().OverdueLMinutes != 480 || DefaultHealth().OverdueValidatorMinutes != 45 {
		t.Fatalf("health = %+v, want the documented defaults", cfg.Orchestration.Health)
	}
	cfg, err = loadOrchestrationYAML(t, "orchestration:\n  health:\n    staleMinutes: 5\n")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Orchestration.Health.StaleMinutes != 5 || cfg.Orchestration.Health.OverdueMMinutes != 240 {
		t.Fatalf("health = %+v, want stale 5 and the other defaults kept", cfg.Orchestration.Health)
	}
	if _, err := loadOrchestrationYAML(t, "orchestration:\n  health:\n    overdueLMinutes: 0\n"); err == nil {
		t.Fatal("overdueLMinutes 0: want a load error")
	}
}

func TestHostWatchConfig_Validated(t *testing.T) {
	// 1. Defaults match #1451 Human decisions verbatim.
	wantDefault := HostWatchConfig{
		Seconds:          30,
		Load1Multiplier:  2,
		SustainedSamples: 2,
		FreeSpaceMinGB:   10,
		FreeSpaceMinPct:  5,
		DiskTPSMax:       0,
	}
	if got := Default().Orchestration.HostWatch; got != wantDefault {
		t.Fatalf("Default().Orchestration.HostWatch = %+v, want %+v", got, wantDefault)
	}

	// 2. Allowlist entries exist with live reload and matching defaults.
	for _, key := range []string{
		"orchestration.hostWatch.seconds",
		"orchestration.hostWatch.load1Multiplier",
		"orchestration.hostWatch.sustainedSamples",
		"orchestration.hostWatch.freeSpaceMinGB",
		"orchestration.hostWatch.freeSpaceMinPct",
		"orchestration.hostWatch.diskTpsMax",
	} {
		ck, ok := LookupConfigKey(key)
		if !ok {
			t.Fatalf("allowlist missing %q", key)
		}
		if ck.Reload != ReloadLive {
			t.Fatalf("allowlist %q Reload = %q, want %q", key, ck.Reload, ReloadLive)
		}
	}

	// 3. Valid load and reload from an isolated temp config file (never ~/.smind).
	cfgPath := filepath.Join(t.TempDir(), "config.yaml")
	validYAML := "orchestration:\n  hostWatch:\n    seconds: 15\n    load1Multiplier: 2.5\n    sustainedSamples: 3\n    freeSpaceMinGB: 20\n    freeSpaceMinPct: 8\n    diskTpsMax: 5000\n"
	if err := os.WriteFile(cfgPath, []byte(validYAML), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadFile(cfgPath)
	if err != nil {
		t.Fatalf("initial valid LoadFile: %v", err)
	}
	if cfg.Orchestration.HostWatch.Seconds != 15 ||
		cfg.Orchestration.HostWatch.Load1Multiplier != 2.5 ||
		cfg.Orchestration.HostWatch.SustainedSamples != 3 ||
		cfg.Orchestration.HostWatch.FreeSpaceMinGB != 20 ||
		cfg.Orchestration.HostWatch.FreeSpaceMinPct != 8 ||
		cfg.Orchestration.HostWatch.DiskTPSMax != 5000 {
		t.Fatalf("loaded hostWatch = %+v, want overridden values", cfg.Orchestration.HostWatch)
	}

	// 4. Invalid values rejected on both initial load and reload (overwriting the
	// same config file and re-loading, the exact path config.reload executes).
	invalidCases := []struct {
		name string
		yaml string
	}{
		{"seconds_below_5", "orchestration:\n  hostWatch:\n    seconds: 4\n"},
		{"seconds_zero", "orchestration:\n  hostWatch:\n    seconds: 0\n"},
		{"seconds_negative", "orchestration:\n  hostWatch:\n    seconds: -10\n"},
		{"load1Multiplier_negative", "orchestration:\n  hostWatch:\n    load1Multiplier: -1\n"},
		{"sustainedSamples_zero", "orchestration:\n  hostWatch:\n    sustainedSamples: 0\n"},
		{"sustainedSamples_negative", "orchestration:\n  hostWatch:\n    sustainedSamples: -2\n"},
		{"freeSpaceMinGB_negative", "orchestration:\n  hostWatch:\n    freeSpaceMinGB: -5\n"},
		{"freeSpaceMinPct_negative", "orchestration:\n  hostWatch:\n    freeSpaceMinPct: -1\n"},
		{"freeSpaceMinPct_over_100", "orchestration:\n  hostWatch:\n    freeSpaceMinPct: 101\n"},
		{"diskTpsMax_negative", "orchestration:\n  hostWatch:\n    diskTpsMax: -100\n"},
	}
	for _, tc := range invalidCases {
		t.Run("load_"+tc.name, func(t *testing.T) {
			if _, err := loadOrchestrationYAML(t, tc.yaml); err == nil {
				t.Fatalf("expected LoadFile error for %s", tc.name)
			}
		})
		t.Run("reload_"+tc.name, func(t *testing.T) {
			if err := os.WriteFile(cfgPath, []byte(tc.yaml), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := LoadFile(cfgPath); err == nil {
				t.Fatalf("expected reload LoadFile error for %s", tc.name)
			}
		})
	}
}
