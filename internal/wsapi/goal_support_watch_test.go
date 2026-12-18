package wsapi

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/forge"
	"github.com/spacingmind/smind/internal/goal"
)

// supportForge answers issue searches and Discussions created after a time.
type supportForge struct {
	forge.Provider
	issues, discussions []int
	queries             []string
}

func (f *supportForge) Search(_ context.Context, _, kind, query string, _ int) (forge.SearchResult, error) {
	f.queries = append(f.queries, kind+" "+query)
	var out []forge.Item
	for _, n := range f.issues {
		out = append(out, forge.Item{Number: n})
	}
	return forge.SearchResult{Items: out}, nil
}

func (f *supportForge) NewDiscussions(_ context.Context, _ string, _ time.Time, _ int) ([]forge.Item, error) {
	var out []forge.Item
	for _, n := range f.discussions {
		out = append(out, forge.Item{Number: n})
	}
	return out, nil
}

// TestSupportSeatFor_PackSeatTaskOnly: the seat task is the linked task whose
// newest run was the Support pack's own seat profile, never a user profile
// of the same name or another pack's seat.
func TestSupportSeatFor_PackSeatTaskOnly(t *testing.T) {
	e := newSupportEnv(t)
	seat, ok, err := supportSeatFor(e.db)(e.goalID)
	if err != nil || !ok {
		t.Fatalf("seat: %v, %v", ok, err)
	}
	if seat.TaskID != e.seat.ident.taskID || seat.ProfileID == 0 || seat.Dir == "" {
		t.Fatalf("seat = %+v, want task %d", seat, e.seat.ident.taskID)
	}
	other, ok, err := supportSeatFor(e.db)(e.otherGoal)
	if err != nil || !ok || other.TaskID != e.elsewhere.ident.taskID {
		t.Fatalf("other goal seat = %+v, %v, %v", other, ok, err)
	}
	g, err := e.db.CreateGoal(nil, goal.Fields{Title: "No seat"})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok, err := supportSeatFor(e.db)(g.ID); err != nil || ok {
		t.Fatalf("goal without a seat: %v, %v", ok, err)
	}
}

// TestSupportWatch_NewItemsOnlyOneRun: the first look only sets the
// watermark; a look with nothing new starts nothing; new issues and
// Discussions start one run that names them; a busy seat starts nothing and
// keeps the watermark; looks closer than the gap are skipped.
func TestSupportWatch_NewItemsOnlyOneRun(t *testing.T) {
	e := newRunnerEnv(t)
	g, task := e.active(t, goal.Fields{Title: "Answer support", Pack: "support"})
	f := &supportForge{}
	clock := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	var prompts []string
	busy := false
	w := &supportWatch{
		db:    e.db,
		forge: func() forge.Provider { return f },
		seat: func(id int64) (supportSeatTask, bool, error) {
			return supportSeatTask{TaskID: task.ID, ProfileID: 9, Dir: "/r"}, id == g.ID, nil
		},
		start: func(_ supportSeatTask, prompt string) (bool, error) {
			if busy {
				return false, nil
			}
			prompts = append(prompts, prompt)
			return true, nil
		},
		now:      func() time.Time { return clock },
		every:    supportWatchEvery,
		lastLook: map[int64]time.Time{},
	}
	look := func() string {
		t.Helper()
		next, err := w.look(context.Background(), g)
		if err != nil {
			t.Fatal(err)
		}
		clock = clock.Add(supportWatchEvery)
		return next
	}

	f.issues = []int{7}
	if next := look(); next != "" || len(prompts) != 0 || len(f.queries) != 0 {
		t.Fatalf("first look: next %q, prompts %d, queries %v", next, len(prompts), f.queries)
	}
	if at, ok, err := e.db.GoalSupportSeenAt(g.ID); err != nil || !ok || !at.Equal(clock.Add(-supportWatchEvery)) {
		t.Fatalf("watermark %v, %v, %v", at, ok, err)
	}

	f.issues = nil
	if next := look(); next != "" || len(prompts) != 0 {
		t.Fatalf("nothing new: next %q, prompts %d", next, len(prompts))
	}
	if q := f.queries[len(f.queries)-1]; !strings.Contains(q, "is:issue created:>2026-12-18T10:00:00Z") {
		t.Fatalf("query %q", q)
	}

	f.issues, f.discussions = []int{12, 13}, []int{4}
	busy = true
	if next := look(); next != "" || len(prompts) != 0 {
		t.Fatalf("busy seat: next %q, prompts %d", next, len(prompts))
	}
	if at, _, _ := e.db.GoalSupportSeenAt(g.ID); !at.Equal(time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)) {
		t.Fatalf("busy look moved the watermark to %v", at)
	}

	busy = false
	lookAt := clock
	next := look()
	if next != "Start the Support seat for 2 new issues and 1 new Discussion." || len(prompts) != 1 {
		t.Fatalf("new items: next %q, prompts %d", next, len(prompts))
	}
	if p := prompts[0]; !strings.Contains(p, "GitHub issues #12, #13.") || !strings.Contains(p, "GitHub Discussions #4.") || !strings.Contains(p, "goal_draft") {
		t.Fatalf("prompt %q", p)
	}
	if at, _, _ := e.db.GoalSupportSeenAt(g.ID); !at.Equal(lookAt) {
		t.Fatalf("watermark %v, want %v", at, lookAt)
	}

	// A second look within the gap reads nothing.
	clock = clock.Add(-supportWatchEvery + time.Minute)
	queries := len(f.queries)
	if next := look(); next != "" || len(f.queries) != queries {
		t.Fatalf("look within the gap: next %q, queries %d", next, len(f.queries)-queries)
	}
}

// TestGoalRunner_StartsSupportSeat: a runner pass wakes the Support seat for
// new items and says so in the pass's next work.
func TestGoalRunner_StartsSupportSeat(t *testing.T) {
	e := newRunnerEnv(t)
	g, task := e.active(t, goal.Fields{Title: "Answer support", Pack: "support"})
	f := &supportForge{issues: []int{3}}
	started := 0
	clock := time.Now()
	e.r.support = &supportWatch{
		db:    e.db,
		forge: func() forge.Provider { return f },
		seat: func(int64) (supportSeatTask, bool, error) {
			return supportSeatTask{TaskID: task.ID, ProfileID: 9, Dir: "/r"}, true, nil
		},
		start:    func(supportSeatTask, string) (bool, error) { started++; return true, nil },
		now:      func() time.Time { return clock },
		every:    time.Minute,
		lastLook: map[int64]time.Time{},
	}
	if err := e.db.SetGoalSupportSeenAt(g.ID, clock.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	e.r.passAll(context.Background(), goal.PassEvent)
	if started != 1 {
		t.Fatalf("started %d runs, want 1", started)
	}
	ps := e.passes(t, g.ID)
	if len(ps) != 1 || !strings.Contains(ps[0].Next, "Start the Support seat for 1 new issue.") {
		t.Fatalf("passes %+v", ps)
	}
}
