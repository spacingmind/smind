package wsapi

import (
	"context"

	"github.com/spacingmind/smind/internal/ghctx"
	"github.com/spacingmind/smind/internal/gitstate"
	"github.com/spacingmind/smind/internal/store"
)

// gitStateService is the subset of *gitstate.Service validationCIGate needs.
type gitStateService interface {
	Get(taskID int64) (gitstate.TaskGit, error)
	Refresh(taskID int64) (gitstate.TaskGit, error)
}

// validationCIGate reports CI state for commit sha on task taskID, used by
// validation.request. It refreshes the task's PR snapshot first so a stale
// cached "pending" (for example after `gh pr update-branch`) is not read.
// state is ""|success|failure|pending|none; hasRemote reports whether the
// workspace has a GitHub remote (false means the CI gate is inapplicable).
func validationCIGate(ctx context.Context, gitSvc gitStateService, gh *githubHolder, db *store.Store, taskID int64, sha string) (string, bool, error) {
	if gitSvc == nil || gh == nil || gh.c == nil || !ghctx.Available() {
		return "", false, nil
	}
	// Guard gh.c nil via reflection-free: rely on gh != nil; gh.c access is
	// inside ghctx.Available-gated path. (gh.c is unexported; keep simple.)
	tg, err := gitSvc.Refresh(taskID)
	if err != nil {
		tg, err = gitSvc.Get(taskID)
		if err != nil {
			// Not tracked / no git: unaffected.
			return "", false, nil
		}
	}
	if tg.PR == nil {
		// No PR: we can only know "has GitHub remote" by probing the repo.
		t, err := db.GetTask(taskID)
		if err != nil || t.WorktreePath == nil {
			return "", false, nil
		}
		if _, err := gh.c.Repo(ctx, *t.WorktreePath); err != nil {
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
