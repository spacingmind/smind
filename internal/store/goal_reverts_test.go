package store

import (
	"testing"
	"time"
)

// A goal's merged pull requests come from its linked tasks' PR watches that
// saw a merge; reverts count once the runner looked, and only for those.
func TestGoalEvidence_Reverts(t *testing.T) {
	t.Parallel()
	e := newGoalSpendEnv(t)
	g := activeGoal(t, e.s, "Ship the site")
	other := e.goal(t, nil, "Other", nil)
	now := time.Now().UTC()
	watch := func(goalID int64, number int, merged bool) {
		t.Helper()
		tk := e.task(t, nil)
		if _, err := e.s.LinkGoalTask(goalID, tk.ID, "local"); err != nil {
			t.Fatal(err)
		}
		w, _, err := e.s.CreatePRWatch(PRWatch{TaskID: tk.ID, WorkspaceID: e.ws.ID, Repo: "acme/site", PRNumber: number, CreatedBy: "auto", Status: "active", PollMinutes: 5}, now)
		if err != nil {
			t.Fatal(err)
		}
		if merged {
			if _, _, err := e.s.InsertPRWatchEvent(PRWatchEvent{WatchID: w.ID, Fingerprint: "m", Event: PRWatchEventMerged, Payload: "{}"}, now); err != nil {
				t.Fatal(err)
			}
		}
	}
	watch(g.ID, 10, true)
	watch(g.ID, 11, true)
	watch(g.ID, 12, false) // open: not merged work
	watch(other.ID, 13, true)

	ev, err := e.s.GoalEvidence(g.ID)
	if err != nil {
		t.Fatal(err)
	}
	if ev.RevertsMeasured || ev.MergedPRs != 2 || ev.RevertedPRs != 0 {
		t.Fatalf("before a look = %+v", ev)
	}
	prs, err := e.s.GoalMergedPRs(g.ID)
	if err != nil || len(prs) != 2 || prs[0].Number != 10 || prs[1].Number != 11 || prs[0].Repo != "acme/site" || prs[0].WorkspaceID != e.ws.ID {
		t.Fatalf("merged = %+v, %v", prs, err)
	}

	for range 2 { // a second record of the same revert changes nothing
		if err := e.s.RecordGoalRevert(g.ID, "acme/site", 11, 20, now); err != nil {
			t.Fatal(err)
		}
	}
	if err := e.s.SetGoalRevertsCheckedAt(g.ID, now); err != nil {
		t.Fatal(err)
	}
	ev, err = e.s.GoalEvidence(g.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !ev.RevertsMeasured || ev.MergedPRs != 2 || ev.RevertedPRs != 1 {
		t.Fatalf("after a look = %+v", ev)
	}
	if ev, _ := e.s.GoalEvidence(other.ID); ev.RevertsMeasured || ev.MergedPRs != 1 || ev.RevertedPRs != 0 {
		t.Fatalf("other goal = %+v", ev)
	}
}
