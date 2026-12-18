package wsapi

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/forge"
	"github.com/spacingmind/smind/internal/goal"
	"github.com/spacingmind/smind/internal/prwatch"
	"github.com/spacingmind/smind/internal/store"
)

// revertForge answers the repo, PR titles and merged revert PRs of one repo.
type revertForge struct {
	forge.Provider
	titles  map[int]string
	reverts []forge.Item
	fail    error
	lists   int
	prReads int
}

func (f *revertForge) Repo(context.Context, string) (forge.Repo, error) {
	return forge.Repo{Host: "github.com", NameWithOwner: "acme/site"}, nil
}

func (f *revertForge) PR(_ context.Context, _ string, n int) (forge.PR, error) {
	f.prReads++
	return forge.PR{Number: n, Title: f.titles[n]}, nil
}

func (f *revertForge) MergedReverts(context.Context, string, int) ([]forge.Item, error) {
	f.lists++
	return f.reverts, f.fail
}

func TestPRWatchMergedEventMatchesStore(t *testing.T) {
	if store.PRWatchEventMerged != prwatch.EvMerged {
		t.Fatalf("store merged event %q, prwatch %q", store.PRWatchEventMerged, prwatch.EvMerged)
	}
}

// TestRevertWatch_CountsRevertsOfMergedWork: a goal's merged PR whose title
// has a merged `Revert "<title>"` PR is recorded once; reverts read as
// measured only after a complete look; a failed list records no check; looks
// closer than the gap read nothing.
func TestRevertWatch_CountsRevertsOfMergedWork(t *testing.T) {
	e := newRunnerEnv(t)
	g, task := e.active(t, goal.Fields{Title: "Ship the site"})
	now := time.Now().UTC()
	merge := func(taskID int64, n int) {
		t.Helper()
		w, _, err := e.db.CreatePRWatch(store.PRWatch{TaskID: taskID, WorkspaceID: task.WorkspaceID, Repo: "acme/site", PRNumber: n, CreatedBy: "auto", Status: "active", PollMinutes: 5}, now)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := e.db.InsertPRWatchEvent(store.PRWatchEvent{WatchID: w.ID, Fingerprint: "m", Event: prwatch.EvMerged, Payload: "{}"}, now); err != nil {
			t.Fatal(err)
		}
	}
	merge(task.ID, 10)
	_, second := e.active(t, goal.Fields{Title: "Other"})
	if _, err := e.db.LinkGoalTask(g.ID, second.ID, "local"); err != nil {
		t.Fatal(err)
	}
	merge(second.ID, 11)

	f := &revertForge{
		titles:  map[int]string{10: "feat: add login", 11: "fix: header"},
		reverts: []forge.Item{{Number: 20, Title: `Revert "feat: add login"`}, {Number: 21, Title: `Revert "something else"`}},
		fail:    errors.New("gh: timeout"),
	}
	clock := now
	w := &revertWatch{db: e.db, forge: func() forge.Provider { return f }, now: func() time.Time { return clock }, every: revertWatchEvery, lastLook: map[int64]time.Time{}}

	// A failed list records nothing.
	if _, err := w.look(context.Background(), g); err == nil {
		t.Fatal("want the list's error")
	}
	if ev, _ := e.db.GoalEvidence(g.ID); ev.RevertsMeasured || ev.MergedPRs != 2 {
		t.Fatalf("after a failed look = %+v", ev)
	}

	f.fail = nil
	clock = clock.Add(revertWatchEvery)
	found, err := w.look(context.Background(), g)
	if err != nil || found != 1 {
		t.Fatalf("look: found %d, %v", found, err)
	}
	ev, err := e.db.GoalEvidence(g.ID)
	if err != nil || !ev.RevertsMeasured || ev.MergedPRs != 2 || ev.RevertedPRs != 1 {
		t.Fatalf("evidence = %+v, %v", ev, err)
	}

	// Within the gap nothing is read.
	lists := f.lists
	clock = clock.Add(time.Minute)
	if found, err := w.look(context.Background(), g); err != nil || found != 0 || f.lists != lists {
		t.Fatalf("look within the gap: %d, %v, lists %d", found, err, f.lists-lists)
	}

	// The next look reads only the PR not yet known reverted, and no titles
	// at all when the repo has no revert PRs.
	clock = clock.Add(revertWatchEvery)
	reads := f.prReads
	if found, err := w.look(context.Background(), g); err != nil || found != 0 || f.prReads != reads+1 {
		t.Fatalf("second look: %d, %v, reads %d", found, err, f.prReads-reads)
	}
	f.reverts = nil
	clock = clock.Add(revertWatchEvery)
	reads = f.prReads
	if _, err := w.look(context.Background(), g); err != nil || f.prReads != reads {
		t.Fatalf("look without reverts read %d titles, %v", f.prReads-reads, err)
	}
}

// TestRevertWatch_NoListerNotMeasured: a provider that cannot list reverts
// leaves reverts unmeasured.
func TestRevertWatch_NoListerNotMeasured(t *testing.T) {
	e := newRunnerEnv(t)
	g, _ := e.active(t, goal.Fields{Title: "Ship the site"})
	w := newRevertWatch(e.db, func() forge.Provider { return &supportForge{} })
	if _, err := w.look(context.Background(), g); err != nil {
		t.Fatal(err)
	}
	if ev, _ := e.db.GoalEvidence(g.ID); ev.RevertsMeasured {
		t.Fatalf("evidence = %+v", ev)
	}
}
