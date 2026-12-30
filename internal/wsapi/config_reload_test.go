package wsapi

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/config"
)

func TestConfigReload_TreeLimit_AppliesWithoutRestart(t *testing.T) {
	e := newProcEnv(t)
	os.WriteFile(filepath.Join(e.home, "config.yaml"), []byte("orchestration:\n  maxConcurrentRunsPerTree: 6\n"), 0o600)
	raw, _ := json.Marshal(nil)
	res, err := e.api.hs["config.reload"](context.Background(), localRC(), raw)
	if err != nil {
		t.Fatal(err)
	}
	m := res.(map[string]any)
	if !slices.Contains(m["applied"].([]string), "orchestration.maxConcurrentRunsPerTree") {
		t.Fatalf("not applied: %+v", m)
	}
	if e.api.Runs.MaxConcurrentRunsPerTree() != 6 {
		t.Fatalf("limit not applied: got %d", e.api.Runs.MaxConcurrentRunsPerTree())
	}
	_ = config.Default()
}

func TestConfigReload_RestartOnlyKey_ReportedNotApplied(t *testing.T) {
	e := newProcEnv(t)
	os.WriteFile(filepath.Join(e.home, "config.yaml"), []byte("fleet:\n  enabled: true\n"), 0o600)
	raw, _ := json.Marshal(nil)
	res, err := e.api.hs["config.reload"](context.Background(), localRC(), raw)
	if err != nil {
		t.Fatal(err)
	}
	m := res.(map[string]any)
	if !slices.Contains(m["restartRequired"].([]string), "fleet.enabled") {
		t.Fatalf("not restartRequired: %+v", m)
	}
	if slices.Contains(m["applied"].([]string), "fleet.enabled") {
		t.Fatalf("applied restart-only: %+v", m)
	}
}

func TestConfigReload_EnvOverride_ReportedOverrideControlled(t *testing.T) {
	t.Setenv("SMIND_BROWSER_DISABLED", "1")
	e := newProcEnv(t)
	os.WriteFile(filepath.Join(e.home, "config.yaml"), []byte("browser:\n  disabled: false\n"), 0o600)
	raw, _ := json.Marshal(nil)
	res, err := e.api.hs["config.reload"](context.Background(), localRC(), raw)
	if err != nil {
		t.Fatal(err)
	}
	m := res.(map[string]any)
	if !slices.Contains(m["overrideControlled"].([]string), "browser.disabled") {
		t.Fatalf("not overrideControlled: %+v", m)
	}
}

func TestConfigReload_HandlerError_RollsBack(t *testing.T) {
	e := newProcEnv(t)
	os.WriteFile(filepath.Join(e.home, "config.yaml"), []byte("orchestration:\n  maxDepth: 5\n"), 0o600)
	e.api.ConfigReloadHandlers = map[string]func(*API, string, string, string, config.Config) error{
		"orchestration.maxDepth": func(a *API, _, _, newVal string, _ config.Config) error {
			n, _ := strconv.Atoi(newVal)
			a.wm.SetMaxDepth(n)
			if n == 5 {
				return errors.New("boom")
			}
			return nil
		},
	}
	raw, _ := json.Marshal(nil)
	res, err := e.api.hs["config.reload"](context.Background(), localRC(), raw)
	if err != nil {
		t.Fatal(err)
	}
	m := res.(map[string]any)
	if !slices.Contains(m["failed"].([]string), "orchestration.maxDepth") {
		t.Fatalf("not failed: %+v", m)
	}
	if e.api.wm.MaxDepth() != config.Default().Orchestration.MaxDepth {
		t.Fatalf("rollback failed: got %d", e.api.wm.MaxDepth())
	}
}

func TestConfigReload_HumanOnly(t *testing.T) {
	e := newProcEnv(t)
	raw, _ := json.Marshal(nil)
	_, err := e.api.hs["config.reload"](context.Background(), agentRC(), raw)
	if err == nil {
		t.Fatal("expected refusal")
	}
}

func TestConfigReload_RestartOnlyKey_StaysPendingAcrossReloads(t *testing.T) {
	e := newProcEnv(t)
	os.WriteFile(filepath.Join(e.home, "config.yaml"), []byte("fleet:\n  enabled: true\n"), 0o600)
	raw, _ := json.Marshal(nil)
	for i := 0; i < 2; i++ {
		res, err := e.api.hs["config.reload"](context.Background(), localRC(), raw)
		if err != nil {
			t.Fatal(err)
		}
		m := res.(map[string]any)
		if !slices.Contains(m["restartRequired"].([]string), "fleet.enabled") {
			t.Fatalf("reload %d: not restartRequired: %+v", i, m)
		}
	}
}

func TestConfigReload_EmptyPreviousValue_ComparedAsEmpty(t *testing.T) {
	e := newProcEnv(t)
	e.api.configPrev["orchestration.maxConcurrentRunsPerTree"] = ""
	os.WriteFile(filepath.Join(e.home, "config.yaml"), []byte("plugins:\n  enabled: true\norchestration:\n  maxConcurrentRunsPerTree: 4\n"), 0o600)
	raw, _ := json.Marshal(nil)
	res, err := e.api.hs["config.reload"](context.Background(), localRC(), raw)
	if err != nil {
		t.Fatal(err)
	}
	m := res.(map[string]any)
	if !slices.Contains(m["applied"].([]string), "orchestration.maxConcurrentRunsPerTree") {
		t.Fatalf("not applied: %+v", m)
	}
}

func TestConfigReload_Concurrent_NoRace(t *testing.T) {
	e := newProcEnv(t)
	os.WriteFile(filepath.Join(e.home, "config.yaml"), []byte("plugins:\n  enabled: true\n"), 0o600)
	raw, _ := json.Marshal(nil)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			if _, err := e.api.hs["config.reload"](context.Background(), localRC(), raw); err != nil {
				t.Errorf("reload: %v", err)
			}
		}()
	}
	close(start)
	wg.Wait()
}

func TestRunHealth_ThresholdsReloadLive(t *testing.T) {
	e := newProcEnv(t)
	if got := e.api.healthLimits.Get(); got.Stale != 15*time.Minute || got.OverdueS != 2*time.Hour || got.OverdueValid != 45*time.Minute {
		t.Fatalf("default thresholds = %+v", got)
	}
	os.WriteFile(filepath.Join(e.home, "config.yaml"), []byte("orchestration:\n  health:\n    staleMinutes: 5\n    overdueSMinutes: 30\n"), 0o600)
	raw, _ := json.Marshal(nil)
	res, err := e.api.hs["config.reload"](context.Background(), localRC(), raw)
	if err != nil {
		t.Fatal(err)
	}
	applied := res.(map[string]any)["applied"].([]string)
	if !slices.Contains(applied, "orchestration.health.staleMinutes") || !slices.Contains(applied, "orchestration.health.overdueSMinutes") {
		t.Fatalf("not applied: %+v", res)
	}
	got := e.api.healthLimits.Get()
	if got.Stale != 5*time.Minute || got.OverdueS != 30*time.Minute || got.OverdueM != 4*time.Hour {
		t.Fatalf("thresholds after reload = %+v, want stale 5m, S 30m, M unchanged 4h", got)
	}
}
