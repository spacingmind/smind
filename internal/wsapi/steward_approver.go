package wsapi

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spacingmind/smind/internal/crash"
	"github.com/spacingmind/smind/internal/profiles"
	"github.com/spacingmind/smind/internal/steward"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner"
	"github.com/spacingmind/smind/internal/wsmode"
)

// stewardModeCompleter runs one isolated, tool-free model turn using the
// configured "steward" profile so wsmode.ModelJudge can judge an in-worktree
// ask against the task brief (#1338). Any missing profile, missing model,
// unsupported provider, or runner error returns an error so the Approver logs
// steward_error and falls back to asking the Human.
func stewardModeCompleter(profReg *profiles.Registry, runner *taskrunner.Runner, smindHome string) wsmode.CompleteFunc {
	return func(ctx context.Context, _ int64, systemPrompt, userPrompt string) (string, error) {
		if profReg == nil || runner == nil {
			return "", fmt.Errorf("steward approver is not wired")
		}
		prof, err := findStewardProfile(profReg)
		if err != nil {
			return "", err
		}
		if strings.TrimSpace(prof.Model) == "" {
			return "", fmt.Errorf("profile %q has no model configured", steward.SeatProfileName)
		}
		base := filepath.Join(smindHome, "steward", "approve-cwd")
		if err := os.MkdirAll(base, 0o700); err != nil {
			return "", fmt.Errorf("steward approver cwd base: %w", err)
		}
		dir, err := os.MkdirTemp(base, "ask-*")
		if err != nil {
			return "", fmt.Errorf("steward approver cwd: %w", err)
		}
		defer os.RemoveAll(dir)
		if err := os.Chmod(dir, 0o700); err != nil {
			return "", fmt.Errorf("steward approver chmod cwd: %w", err)
		}

		events := make(chan taskrunner.Event, 32)
		errCh := make(chan error, 1)
		crash.GoThen("wsapi.stewardModeCompleter", func() {
			errCh <- runner.RunPromptIsolatedInDir(
				ctx, dir, taskrunner.Provider(prof.Provider), userPrompt, prof.Model,
				taskrunner.IsolationOptions{
					SystemPrompt: systemPrompt,
					MaxTurns:     1,
					Timeout:      wsmode.DefaultModelJudgeTimeout,
				},
				events,
			)
		}, func() {
			// The runner closes events while unwinding, so the reader below
			// would wait on errCh forever without this value.
			errCh <- fmt.Errorf("steward approver: the model turn panicked")
		})
		var collected []taskrunner.Event
		for ev := range events {
			collected = append(collected, ev)
		}
		if err := <-errCh; err != nil {
			return "", err
		}
		return taskrunner.FinalText(collected), nil
	}
}

func findStewardProfile(profReg *profiles.Registry) (store.AgentProfile, error) {
	ps, err := profReg.List()
	if err != nil {
		return store.AgentProfile{}, err
	}
	for _, p := range ps {
		if p.Name == steward.SeatProfileName {
			return p, nil
		}
	}
	return store.AgentProfile{}, fmt.Errorf("no %q profile: run `smind profile seed roles`", steward.SeatProfileName)
}
