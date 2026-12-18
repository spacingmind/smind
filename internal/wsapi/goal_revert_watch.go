package wsapi

// goal_revert_watch.go -- the goal runner counts reverts of a goal's merged
// work, for the autonomy evidence on the goal page (#1587).
//
// A goal's merged work is the merged pull requests of its linked tasks (their
// PR watches saw a merge). At most once per revertWatchEvery for a goal, the
// runner lists each workspace repository's merged pull requests titled
// `Revert "<title>"` (GitHub's Revert button) and, only when there are any,
// reads the titles of the goal's merged pull requests there that are not yet
// known reverted; a match is recorded for good. A look that reached every
// repository is recorded as the goal's newest check, so the page shows
// reverts as measured only after one. The look only reads: it never starts
// or sends anything.

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/spacingmind/smind/internal/forge"
	"github.com/spacingmind/smind/internal/goal"
	"github.com/spacingmind/smind/internal/store"
)

// revertWatchEvery is the shortest gap between two looks for one goal.
const revertWatchEvery = 6 * time.Hour

// revertWatchLimit caps the revert pull requests one look reads per repo.
const revertWatchLimit = 100

// revertWatch looks for reverts of goals' merged pull requests. forge and now
// are seams the tests replace.
type revertWatch struct {
	db    *store.Store
	forge func() forge.Provider
	now   func() time.Time
	every time.Duration

	mu       sync.Mutex
	lastLook map[int64]time.Time
}

func newRevertWatch(db *store.Store, prov func() forge.Provider) *revertWatch {
	return &revertWatch{db: db, forge: prov, now: time.Now, every: revertWatchEvery, lastLook: map[int64]time.Time{}}
}

// revertedTitle is the title of a pull request that GitHub's Revert button
// makes for a pull request titled title.
func revertedTitle(title string) string {
	return `Revert "` + title + `"`
}

// look checks goal g once. It returns how many new reverts it recorded.
func (w *revertWatch) look(ctx context.Context, g goal.Goal) (int, error) {
	if w == nil {
		return 0, nil
	}
	now := w.now()
	w.mu.Lock()
	if last, ok := w.lastLook[g.ID]; ok && now.Sub(last) < w.every {
		w.mu.Unlock()
		return 0, nil
	}
	w.lastLook[g.ID] = now
	w.mu.Unlock()

	var fp forge.Provider
	if w.forge != nil {
		fp = w.forge()
	}
	rl, ok := fp.(forge.RevertLister)
	if fp == nil || !ok {
		return 0, nil // not measurable: the check stays unrecorded
	}
	merged, err := w.db.GoalMergedPRs(g.ID)
	if err != nil {
		return 0, err
	}
	known, err := w.db.GoalRevertedPRs(g.ID)
	if err != nil {
		return 0, err
	}
	byWorkspace := map[int64][]store.GoalMergedPR{}
	var order []int64
	for _, p := range merged {
		if known[store.GoalPRKey(p.Repo, p.Number)] {
			continue
		}
		if _, seen := byWorkspace[p.WorkspaceID]; !seen {
			order = append(order, p.WorkspaceID)
		}
		byWorkspace[p.WorkspaceID] = append(byWorkspace[p.WorkspaceID], p)
	}
	found := 0
	var errs []error
	for _, wsID := range order {
		n, err := w.lookWorkspace(ctx, fp, rl, g.ID, wsID, byWorkspace[wsID], now)
		found += n
		if err != nil {
			errs = append(errs, fmt.Errorf("workspace %d: %w", wsID, err))
		}
	}
	if len(errs) > 0 {
		return found, errors.Join(errs...)
	}
	return found, w.db.SetGoalRevertsCheckedAt(g.ID, now)
}

// lookWorkspace matches the revert pull requests of workspace wsID's repo
// against prs, the goal's merged pull requests there not yet known reverted.
// A pull request of another repository than the workspace's is left alone.
func (w *revertWatch) lookWorkspace(ctx context.Context, fp forge.Provider, rl forge.RevertLister, goalID, wsID int64, prs []store.GoalMergedPR, now time.Time) (int, error) {
	ws, err := w.db.GetWorkspace(wsID)
	if err != nil {
		return 0, err
	}
	dir := strings.TrimSpace(ws.Path)
	if dir == "" {
		return 0, nil
	}
	reverts, err := rl.MergedReverts(ctx, dir, revertWatchLimit)
	if err != nil {
		return 0, err
	}
	if len(reverts) == 0 {
		return 0, nil
	}
	byTitle := map[string]int{}
	for _, it := range reverts {
		if _, dup := byTitle[it.Title]; !dup {
			byTitle[it.Title] = it.Number
		}
	}
	repo, err := fp.Repo(ctx, dir)
	if err != nil {
		return 0, err
	}
	found := 0
	for _, p := range prs {
		if !strings.EqualFold(p.Repo, repo.NameWithOwner) {
			continue
		}
		pr, err := fp.PR(ctx, dir, p.Number)
		if err != nil {
			return found, err
		}
		by, ok := byTitle[revertedTitle(pr.Title)]
		if !ok || strings.TrimSpace(pr.Title) == "" || by == p.Number {
			continue
		}
		if err := w.db.RecordGoalRevert(goalID, p.Repo, p.Number, by, now); err != nil {
			return found, err
		}
		found++
	}
	return found, nil
}
