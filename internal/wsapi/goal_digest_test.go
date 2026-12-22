package wsapi

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/config"
	"github.com/spacingmind/smind/internal/goal"
	"github.com/spacingmind/smind/internal/push"
	"github.com/spacingmind/smind/internal/store"
)

type digestEnv struct {
	db     *store.Store
	d      *goalDigester
	ws     store.Workspace
	events []Event
	pokes  int
	now    time.Time
}

// newDigestEnv is a store with one workspace and a digester due at 00:00,
// so every pass is past the Human-set time.
func newDigestEnv(t *testing.T) *digestEnv {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "smind.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	ws, err := db.CreateWorkspace(store.Workspace{Title: "repo", Path: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	e := &digestEnv{db: db, ws: ws, now: time.Now()}
	e.d = newGoalDigester(db, func(ev Event) { e.events = append(e.events, ev) }, func() { e.pokes++ })
	e.d.now = func() time.Time { return e.now }
	e.d.at = config.DigestTime{On: true}
	return e
}

// activeGoal makes an active goal linked to a new task in the workspace.
func (e *digestEnv) activeGoal(t *testing.T, title string) goal.Goal {
	t.Helper()
	g, err := e.db.CreateGoal(nil, goal.Fields{Title: title})
	if err != nil {
		t.Fatal(err)
	}
	if g, _, err = e.db.SetGoalState(g.ID, goal.StateActive); err != nil {
		t.Fatal(err)
	}
	task, err := e.db.CreateTask(store.Task{WorkspaceID: e.ws.ID, Title: "work for " + title})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.db.LinkGoalTask(g.ID, task.ID, "test"); err != nil {
		t.Fatal(err)
	}
	return g
}

func (e *digestEnv) raise(t *testing.T, g goal.Goal, k goal.DecisionKind) store.GoalDecision {
	t.Helper()
	nd := goal.NewDecision{Kind: k, Question: "What should happen to " + g.Title + "?"}
	if k == goal.DecisionBudget {
		b := 10.0
		nd.BudgetUSD = &b
	}
	d, err := e.db.RaiseGoalDecision(g.ID, nd, "test")
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestDigest_OnePerDay(t *testing.T) {
	e := newDigestEnv(t)
	g := e.activeGoal(t, "Ship v2")
	draft := e.raise(t, g, goal.DecisionDraftApproval)
	stalled := e.raise(t, g, goal.DecisionStalled)

	// Two seconds back, so the budget decision raised below is strictly after
	// the first digest even where the clock ticks coarsely (Windows) or the
	// store keeps whole seconds.
	e.now = time.Now().Add(-2 * time.Second)
	if got := e.d.digestDue(e.now); got != 1 {
		t.Fatalf("first pass wrote %d digests, want 1", got)
	}
	if e.pokes != 1 {
		t.Fatalf("inbox pokes = %d, want 1", e.pokes)
	}
	e.raise(t, g, goal.DecisionBudget)
	if got := e.d.digestDue(e.now.Add(time.Minute)); got != 0 {
		t.Fatalf("second pass the same day wrote %d digests, want 0", got)
	}
	if _, saved, err := e.db.SaveGoalDigest(e.ws.ID, localDay(e.now), goal.Digest{}, e.now); err != nil || saved {
		t.Fatalf("a second digest for the same day was saved (%v, %v)", saved, err)
	}

	items := goalDigestItems(e.db)
	if len(items) != 1 || items[0].WorkspaceTitle != "repo" || items[0].Day != localDay(e.now) {
		t.Fatalf("inbox digests = %+v, want one for repo today", items)
	}
	body := items[0].Body
	if len(body.Goals) != 1 || body.Goals[0].GoalID != g.ID {
		t.Fatalf("digest goals = %+v, want Ship v2 only", body.Goals)
	}
	dg := body.Goals[0]
	if len(dg.Drafts) != 1 || dg.Drafts[0].ID != draft.ID || len(dg.Waiting) != 1 || dg.Waiting[0].ID != stalled.ID {
		t.Fatalf("digest waiting/drafts = %+v / %+v", dg.Waiting, dg.Drafts)
	}
	if !strings.Contains(strings.Join(dg.Moved, "\n"), "asked you: stalled") {
		t.Fatalf("digest moved lines miss the new decision: %q", dg.Moved)
	}
	if s := body.Summary(); !strings.Contains(s, "Ship v2: ") || !strings.Contains(s, "1 waiting on you") || !strings.Contains(s, "1 drafts to approve") {
		t.Fatalf("digest summary = %q", s)
	}

	// The next day, the budget decision raised since is news.
	if got := e.d.digestDue(e.now.Add(24 * time.Hour)); got != 1 {
		t.Fatalf("next day wrote %d digests, want 1", got)
	}
}

func TestDigest_SkippedWhenNoChange(t *testing.T) {
	e := newDigestEnv(t)
	g := e.activeGoal(t, "Quiet goal")
	e.raise(t, g, goal.DecisionDraftApproval)
	e.now = time.Now()
	if got := e.d.digestDue(e.now); got != 1 {
		t.Fatalf("first day wrote %d digests, want 1", got)
	}
	// Nothing moves, the draft is still open: no digest the next day.
	if got := e.d.digestDue(e.now.Add(24 * time.Hour)); got != 0 {
		t.Fatalf("a day with no change wrote %d digests, want 0", got)
	}
	if e.pokes != 1 {
		t.Fatalf("inbox pokes = %d, want 1", e.pokes)
	}

	// Off means no digest at all, and a time not yet reached waits.
	e.d.at = config.DigestTime{}
	if got := e.d.digestDue(e.now.Add(48 * time.Hour)); got != 0 {
		t.Fatalf("digest off wrote %d", got)
	}
	local := e.now.Local()
	e.d.at = config.DigestTime{On: true, Hour: 23, Minute: 59}
	early := time.Date(local.Year(), local.Month(), local.Day(), 0, 1, 0, 0, local.Location()).Add(72 * time.Hour)
	if got := e.d.digestDue(early); got != 0 {
		t.Fatalf("digest before its time wrote %d", got)
	}
}

func TestStalledAlert_RateLimited(t *testing.T) {
	e := newDigestEnv(t)
	g := e.activeGoal(t, "Stuck goal")
	other := e.activeGoal(t, "Other goal")
	e.raise(t, g, goal.DecisionStalled)
	e.raise(t, g, goal.DecisionPlanApproval) // not an alert kind

	if got := e.d.alert(e.now); got != 1 {
		t.Fatalf("first alert pass sent %d, want 1", got)
	}
	e.raise(t, g, goal.DecisionStalled)
	if got := e.d.alert(e.now.Add(time.Minute)); got != 0 {
		t.Fatalf("a second stalled alert the same day sent %d, want 0", got)
	}
	e.raise(t, g, goal.DecisionBudget)
	e.raise(t, other, goal.DecisionStalled)
	if got := e.d.alert(e.now.Add(2 * time.Minute)); got != 2 {
		t.Fatalf("budget alert and another goal's alert sent %d, want 2", got)
	}
	if first, err := e.db.NoteGoalAlert(g.ID, string(goal.DecisionStalled), "2099-01-01"); err != nil || !first {
		t.Fatalf("a new day must alert again (%v, %v)", first, err)
	}

	if len(e.events) != 3 {
		t.Fatalf("published %d alerts, want 3", len(e.events))
	}
	in, ok := pushInput(e.events[0])
	if !ok || in.Kind != push.KindError || !in.Daemon || in.Title != "Goal stalled" || in.Summary != "Stuck goal" ||
		!strings.HasPrefix(in.Key, "goal_alert:") {
		t.Fatalf("stalled alert push = %+v (ok %v)", in, ok)
	}
}
