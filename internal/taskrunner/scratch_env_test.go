package taskrunner

import (
	"context"
	"strings"
	"testing"

	"github.com/spacingmind/smind/internal/scratch"
	"github.com/spacingmind/smind/internal/store"
)

// lastEnvEntry returns the last "NAME=" line of an environment dump the
// fake agents write (os.Environ() joined by newlines): duplicate names are
// possible when a launch prepends entries after the inherited environment,
// and the last one is the value that wins.
func lastEnvEntry(t *testing.T, env, name string) string {
	t.Helper()
	last := ""
	for _, line := range strings.Split(env, "\n") {
		if strings.HasPrefix(line, name+"=") {
			last = line
		}
	}
	if last == "" {
		t.Fatalf("agent environment has no %s entry:\n%s", name, env)
	}
	return last
}

// AC1: a TMPDIR pinned in the provider env wins over the scratch entry
// (scratch entries are prepended; last entry wins).
func TestLaunchEnv_PinnedTmpdirWins(t *testing.T) {
	r, _, task := newClaudeMcpEnv(t)
	WithScratch(scratch.New(t.TempDir()))(r)
	r.SetProviderEnv(ProviderClaudeNative, "TMPDIR", "/pinned/tmp")

	if err := runInstance(t, r, task, ProviderClaudeNative); err != nil {
		t.Fatalf("RunPrompt() error = %v", err)
	}
	if got := lastEnvEntry(t, readLaunchEnv(t, task), "TMPDIR"); got != "TMPDIR=/pinned/tmp" {
		t.Fatalf("TMPDIR = %q, want the pinned /pinned/tmp (last wins)", got)
	}
}

// AC2: a provider-pinned cache var wins over the shared-cache entry.
func TestSharedCaches_DoesNotOverrideExisting(t *testing.T) {
	r, _, task := newClaudeMcpEnv(t)
	WithSharedCaches(scratch.SharedCaches{"GOCACHE": "/shared/gocache"})(r)
	r.SetProviderEnv(ProviderClaudeNative, "GOCACHE", "/mine")

	if err := runInstance(t, r, task, ProviderClaudeNative); err != nil {
		t.Fatalf("RunPrompt() error = %v", err)
	}
	if got := lastEnvEntry(t, readLaunchEnv(t, task), "GOCACHE"); got != "GOCACHE=/mine" {
		t.Fatalf("GOCACHE = %q, want the pinned /mine (last wins)", got)
	}
}

// runScratchTurn drives one provider-agnostic RunPrompt turn of provider
// (no decider, no model) and fails the test on error.
func runScratchTurn(t *testing.T, r *Runner, task store.Task, provider Provider) {
	t.Helper()
	events := make(chan Event)
	errCh := make(chan error, 1)
	go func() {
		errCh <- r.RunPrompt(context.Background(), task.ID, task.ID, provider, "hi", nil, PermissionSettings{}, "", "", events)
	}()
	drainEvents(events)
	if err := <-errCh; err != nil {
		t.Fatalf("RunPrompt() error = %v", err)
	}
}
