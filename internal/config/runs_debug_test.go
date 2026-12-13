package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestConfig_RunsAndDebug(t *testing.T) {
	home := t.TempDir()
	t.Setenv("SMIND_HOME", home)
	t.Setenv(EnvPprof, "")
	t.Setenv(EnvRunHistoryBudgetMB, "")
	write := func(body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(home, "config.yaml"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Runs.HistoryBudgetMB != 64 || cfg.Debug.Pprof {
		t.Fatalf("defaults = %+v / %+v, want 64 MB and pprof off", cfg.Runs, cfg.Debug)
	}

	write("runs:\n  historyBudgetMB: 128\ndebug:\n  pprof: true\n")
	if cfg, err = Load(); err != nil || cfg.Runs.HistoryBudgetMB != 128 || !cfg.Debug.Pprof {
		t.Fatalf("file values = %+v %+v, %v", cfg.Runs, cfg.Debug, err)
	}

	for _, bad := range []string{"-5", "0"} {
		write("runs:\n  historyBudgetMB: " + bad + "\n")
		if _, err := Load(); err == nil || !strings.Contains(err.Error(), "runs.historyBudgetMB") {
			t.Fatalf("historyBudgetMB %s: err = %v, want a rejection", bad, err)
		}
	}

	write("runs:\n  historyBudgetMB: 32\n")
	t.Setenv(EnvRunHistoryBudgetMB, "256")
	t.Setenv(EnvPprof, "1")
	if cfg, err = Load(); err != nil || cfg.Runs.HistoryBudgetMB != 256 || !cfg.Debug.Pprof {
		t.Fatalf("env override = %+v %+v, %v", cfg.Runs, cfg.Debug, err)
	}
	t.Setenv(EnvRunHistoryBudgetMB, "junk")
	if cfg, _ = Load(); cfg.Runs.HistoryBudgetMB != 32 {
		t.Fatalf("a bad env value must leave the file value, got %d", cfg.Runs.HistoryBudgetMB)
	}
}

func TestConfig_RetentionDays(t *testing.T) {
	home := t.TempDir()
	t.Setenv("SMIND_HOME", home)
	t.Setenv(EnvRunHistoryRetentionDays, "")
	write := func(body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(home, "config.yaml"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if cfg, err := Load(); err != nil || cfg.Runs.HistoryRetentionDays != 30 {
		t.Fatalf("default = %d, %v, want 30", cfg.Runs.HistoryRetentionDays, err)
	}
	write("runs:\n  historyRetentionDays: 0\n")
	if cfg, err := Load(); err != nil || cfg.Runs.HistoryRetentionDays != 0 {
		t.Fatalf("0 (forever) = %d, %v", cfg.Runs.HistoryRetentionDays, err)
	}
	write("runs:\n  historyRetentionDays: -1\n")
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "runs.historyRetentionDays") {
		t.Fatalf("negative: err = %v", err)
	}
	write("runs:\n  historyRetentionDays: 90\n")
	t.Setenv(EnvRunHistoryRetentionDays, "7")
	if cfg, _ := Load(); cfg.Runs.HistoryRetentionDays != 7 {
		t.Fatalf("env override = %d, want 7", cfg.Runs.HistoryRetentionDays)
	}
	t.Setenv(EnvRunHistoryRetentionDays, "0")
	if cfg, _ := Load(); cfg.Runs.HistoryRetentionDays != 0 {
		t.Fatalf("env 0 = %d, want 0 (forever)", cfg.Runs.HistoryRetentionDays)
	}
	for _, bad := range []string{"-3", "junk"} {
		t.Setenv(EnvRunHistoryRetentionDays, bad)
		if cfg, _ := Load(); cfg.Runs.HistoryRetentionDays != 90 {
			t.Fatalf("bad env %q must leave the file value, got %d", bad, cfg.Runs.HistoryRetentionDays)
		}
	}
}

// TestConfig_RunMemoryCaps: runs.memoryMax and runs.swapMax are off by
// default (#1141), take systemd's size syntax and reject anything else.
func TestConfig_RunMemoryCaps(t *testing.T) {
	home := t.TempDir()
	t.Setenv("SMIND_HOME", home)
	write := func(body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(home, "config.yaml"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	cfg, err := Load()
	if err != nil || cfg.Runs.MemoryMax != "" || cfg.Runs.SwapMax != "" {
		t.Fatalf("default = %q/%q, %v; want both caps off", cfg.Runs.MemoryMax, cfg.Runs.SwapMax, err)
	}
	write("runs:\n  memoryMax: 4g\n  swapMax: \"0\"\n")
	if cfg, err = Load(); err != nil || cfg.Runs.MemoryMax != "4G" || cfg.Runs.SwapMax != "0" {
		t.Fatalf("file values = %q/%q, %v", cfg.Runs.MemoryMax, cfg.Runs.SwapMax, err)
	}
	write("runs:\n  memoryMax: 50%\n")
	if cfg, err = Load(); err != nil || cfg.Runs.MemoryMax != "50%" {
		t.Fatalf("percentage = %q, %v", cfg.Runs.MemoryMax, err)
	}
	for _, bad := range []string{"memoryMax: 4GB", "memoryMax: lots", "swapMax: -1", "memoryMax: 0%"} {
		write("runs:\n  " + bad + "\n")
		key := "runs." + strings.SplitN(bad, ":", 2)[0]
		if _, err := Load(); err == nil || !strings.Contains(err.Error(), key) {
			t.Fatalf("%s: err = %v, want a rejection naming %s", bad, err, key)
		}
	}
}
