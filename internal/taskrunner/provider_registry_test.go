package taskrunner

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/spacingmind/smind/internal/providers"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/workspace"
)

// customRunner is a Runner over its own registry holding specs, spawning real
// processes from the registry's commands (no client seam).
func customRunner(t *testing.T, wm *workspace.Manager, specs ...providers.Spec) (*Runner, *providers.Registry) {
	t.Helper()
	reg := providers.New()
	if err := reg.SetCustom(specs); err != nil {
		t.Fatal(err)
	}
	return New(wm, WithProviderRegistry(reg)), reg
}

func claudeInstanceRunner(t *testing.T, wm *workspace.Manager, specs ...providers.Spec) *Runner {
	t.Helper()
	r := claudeNativeRunner(t, wm)
	reg := providers.New()
	if err := reg.SetCustom(specs); err != nil {
		t.Fatal(err)
	}
	r.registry = reg
	return r
}

func newScenarioTask(t *testing.T, wm *workspace.Manager) store.Task {
	t.Helper()
	task := newTestTaskUnder(t, wm)
	if err := os.WriteFile(filepath.Join(*task.WorktreePath, "scenario"), []byte("echo-args"), 0o644); err != nil {
		t.Fatal(err)
	}
	return task
}

func TestInstances_TwoClaudeInstancesRunConcurrentlyWithOwnConfigDirs(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	_, wm, _ := newTestStoreAndManager(t)
	r := claudeInstanceRunner(t, wm,
		providers.Spec{ID: "claude-a", Extends: providers.IDClaudeNative, Env: map[string]string{"CLAUDE_CONFIG_DIR": "/inst/a"}},
		providers.Spec{ID: "claude-b", Extends: providers.IDClaudeNative, Env: map[string]string{"CLAUDE_CONFIG_DIR": "/inst/b"}},
	)
	type run struct {
		provider Provider
		dir      string
		task     store.Task
	}
	runs := []run{
		{provider: "claude-a", dir: "/inst/a", task: newScenarioTask(t, wm)},
		{provider: "claude-b", dir: "/inst/b", task: newScenarioTask(t, wm)},
	}
	start := make(chan struct{})
	var wg sync.WaitGroup
	for _, rn := range runs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			events := make(chan Event)
			errCh := make(chan error, 1)
			go func() {
				errCh <- r.RunPrompt(context.Background(), rn.task.ID, rn.task.ID, rn.provider, "hi", denyAllDecider{}, PermissionSettings{}, "", testClaudeModel, events)
			}()
			drainEvents(events)
			if err := <-errCh; err != nil {
				t.Errorf("RunPrompt(%s) error = %v", rn.provider, err)
			}
		}()
	}
	close(start)
	wg.Wait()

	for _, rn := range runs {
		if got := readEnvDump(t, *rn.task.WorktreePath); got != rn.dir {
			t.Errorf("%s: CLAUDE_CONFIG_DIR = %q, want %q", rn.provider, got, rn.dir)
		}
		if h, ok := r.sessionStore.Get(rn.task.ID); !ok || h.Provider != rn.provider {
			t.Errorf("%s: session handle = %+v, %v", rn.provider, h, ok)
		}
	}
}
