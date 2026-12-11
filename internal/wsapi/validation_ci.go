package wsapi

import (
	"context"
	"errors"
	"fmt"

	"github.com/spacingmind/smind/internal/forge"
	"github.com/spacingmind/smind/internal/ghctx"
	"github.com/spacingmind/smind/internal/gitstate"
	"github.com/spacingmind/smind/internal/store"
)

// gitStateService is the subset of *gitstate.Service validationCIGate needs.
type gitStateService interface {
	Get(taskID int64) (gitstate.TaskGit, error)
	Refresh(taskID int64) (gitstate.TaskGit, error)
}

// ciForge is the minimal forge surface validationCIGate needs so tests can
// inject a fake forge without depending on a real gh binary on PATH.
type ciForge interface {
	Available() bool
	Repo(ctx context.Context, dir string) (forge.Repo, error)
}

type ghCIForge struct{ h *githubHolder }

func (g ghCIForge) Available() bool {
	return g.h != nil && g.h.c != nil && ghctx.Available()
}

func (g ghCIForge) Repo(ctx context.Context, dir string) (forge.Repo, error) {
	return g.h.c.Repo(ctx, dir)
}

// ciGateInapplicableErr reports whether a gitstate.Service.Refresh error means
// the CI gate does not apply to this task (not tracked, gitless / no git, no
// worktree, or no GitHub remote) rather than a transient or unknown failure
// that must fail closed.
func ciGateInapplicableErr(err error) bool {
	if errors.Is(err, gitstate.ErrNotTracked) {
		return true
	}
	var fe *forge.Error
	if errors.As(err, &fe) && fe.Code == forge.CodeNoRemote {
		return true
	}
	var pe *forge.PRError
	if errors.As(err, &pe) && pe.Code == forge.CodeTaskNoWorktree {
		return true
	}
	return false
}

// validationCIGate reports CI state for commit sha on task taskID, used by
// validation.request. It refreshes the task's PR snapshot first so a stale
// cached "pending" (for example after `gh pr update-branch`) is not read, and
// fails closed if CI state cannot be refreshed rather than silently falling
// back to a stale cached snapshot.
// state is ""|success|failure|pending|none; hasRemote reports whether the
// workspace has a GitHub remote (false means the CI gate is inapplicable).
func validationCIGate(ctx context.Context, gitSvc gitStateService, f ciForge, db *store.Store, taskID int64, sha string) (string, bool, error) {
	if gitSvc == nil || f == nil || !f.Available() {
		return "", false, nil
	}
	tg, err := gitSvc.Refresh(taskID)
	if err != nil {
		if ciGateInapplicableErr(err) {
			return "", false, nil
		}
		return "", true, fmt.Errorf("could not refresh CI state: %w", err)
	}
	if tg.PR != nil && tg.PR.Stale != "" {
		return "", true, fmt.Errorf("could not refresh CI state: cached PR snapshot is stale (%s)", tg.PR.Stale)
	}
	if tg.PR == nil {
		// No PR: we can only know "has GitHub remote" by probing the repo.
		if db == nil {
			return "", false, nil
		}
		t, err := db.GetTask(taskID)
		if err != nil || t.WorktreePath == nil {
			return "", false, nil
		}
		if _, err := f.Repo(ctx, *t.WorktreePath); err != nil {
			return "", false, nil
		}
		return "none", true, nil
	}
	if tg.PR.HeadSha != sha {
		return "none", true, nil
	}
	if tg.PR.Checks == nil {
		return "none", true, nil
	}
	switch tg.PR.Checks.State {
	case "success":
		return "success", true, nil
	case "failure":
		return "failure", true, nil
	case "pending":
		return "pending", true, nil
	default:
		return "none", true, nil
	}
}
