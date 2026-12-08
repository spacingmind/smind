package prwatch

import (
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/forge"
	"github.com/spacingmind/smind/internal/inbox"
	"github.com/spacingmind/smind/internal/store"
)

func inboxOf(r *rig) *inbox.Service {
	return &inbox.Service{DB: r.db, Now: func() time.Time { return r.now },
		PRChanges: func() []inbox.PRChange { return Changes(r.db) },
		AckPR:     Ack(r.db, func() time.Time { return r.now })}
}

func prItems(t *testing.T, s *inbox.Service) []inbox.Item {
	t.Helper()
	s.Invalidate() // the watch.pr journal event pokes the inbox in the daemon
	items, err := s.List(inbox.Filter{Kinds: []string{inbox.KindPR}})
	if err != nil {
		t.Fatal(err)
	}
	return items
}

func TestWatchInbox_DerivesAndLeaves(t *testing.T) {
	r := newRig(t)
	w := r.watch(7)
	s := inboxOf(r)
	if got := prItems(t, s); len(got) != 0 {
		t.Fatalf("an item with no events: %+v", got)
	}
	r.f.open = []forge.PR{pr(7, "a", forge.ChecksFailure, 2)}
	r.tick(0)
	items := prItems(t, s)
	if len(items) != 1 || items[0].Kind != inbox.KindPR || items[0].Attention != "high" || items[0].Summary != "PR #7: CI failed (2 checks)" || items[0].Links.WatchID != w.ID {
		t.Fatalf("failed row: %+v", items)
	}
	// Green again clears the failed row on its own; the pass itself never lists.
	r.f.open = []forge.PR{pr(7, "a", forge.ChecksSuccess, 0)}
	r.tick(6 * time.Minute)
	if got := prItems(t, s); len(got) != 0 {
		t.Fatalf("green again must clear the row: %+v", got)
	}
	// A conflict lists; ending the watch (task archived, unwatch) removes it.
	c := pr(7, "a", forge.ChecksSuccess, 0)
	c.Mergeable = forge.MergeableConflicting
	r.f.open = []forge.PR{c}
	r.tick(6 * time.Minute)
	if got := prItems(t, s); len(got) != 1 || got[0].Summary != "PR #7: merge conflict with develop" {
		t.Fatalf("conflict row: %+v", got)
	}
	if ok, _ := r.db.EndPRWatch(w.TaskID, store.PRWatchEnded, r.now); !ok {
		t.Fatal("end watch")
	}
	if got := prItems(t, s); len(got) != 0 {
		t.Fatalf("an ended watch still derives: %+v", got)
	}
}

func TestWatchInbox_ResolveAdvancesCursor(t *testing.T) {
	r := newRig(t)
	w := r.watch(8)
	s := inboxOf(r)
	r.f.open = []forge.PR{pr(8, "a", forge.ChecksFailure, 1)}
	r.tick(0)
	items := prItems(t, s)
	if len(items) != 1 {
		t.Fatalf("items = %+v", items)
	}
	if err := s.Resolve([]string{items[0].Key}, "human"); err != nil {
		t.Fatal(err)
	}
	got, _ := r.db.GetPRWatch(w.ID)
	if got.AckedEventID == 0 {
		t.Fatal("resolve did not advance the acknowledged cursor")
	}
	if left := prItems(t, s); len(left) != 0 {
		t.Fatalf("resolved row still derives: %+v", left)
	}
	if still := Changes(r.db); len(still) != 0 {
		t.Fatalf("an acknowledged change still derives (the cursor, not just the row state, must move): %+v", still)
	}
	// The next change is a new item.
	r.f.open = []forge.PR{pr(8, "b", forge.ChecksFailure, 3)}
	r.tick(6 * time.Minute)
	if next := prItems(t, s); len(next) != 1 || next[0].Key == items[0].Key {
		t.Fatalf("next change: %+v", next)
	}
	// Merged: one high row that stays until acknowledged, then the watch is done.
	m := pr(8, "b", forge.ChecksFailure, 3)
	m.State = forge.PRStateMerged
	r.f.open = nil
	r.f.byNumber[8] = m
	r.tick(6 * time.Minute)
	last := prItems(t, s)
	if len(last) != 1 || last[0].Summary != "PR #8: merged" || last[0].Attention != "high" {
		t.Fatalf("merged row: %+v", last)
	}
	if done, _ := r.db.GetPRWatch(w.ID); done.Status != store.PRWatchCompleted || r.sink.completed != 1 {
		t.Fatalf("watch status %q completed=%d", done.Status, r.sink.completed)
	}
}
