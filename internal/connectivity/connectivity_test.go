package connectivity

import (
	"testing"
	"time"
)

func TestTracker_MarkDownKeepsSinceAndMarkUpTransitions(t *testing.T) {
	tr := New()
	now := time.Date(2026, 12, 8, 15, 0, 0, 0, time.UTC)
	tr.SetNow(func() time.Time { return now })

	var downs, ups int
	tr.OnDown(func(HostState) { downs++ })
	tr.OnUp(func(HostState) { ups++ })

	first, ok := tr.MarkDown("opencode.ai", "opencode-go", "ENOTFOUND")
	if !ok || first.Host != "opencode.ai" || first.Provider != "opencode-go" || !first.Since.Equal(now) {
		t.Fatalf("first MarkDown = %+v, %v", first, ok)
	}
	now = now.Add(time.Minute)
	second, ok := tr.MarkDown("opencode.ai", "", "still down")
	if ok {
		t.Fatal("a second MarkDown must not report a transition")
	}
	if !second.Since.Equal(first.Since) {
		t.Fatalf("Since moved: %v -> %v", first.Since, second.Since)
	}
	if second.Provider != "opencode-go" || second.LastErr != "still down" {
		t.Fatalf("second MarkDown = %+v", second)
	}
	if downs != 1 || ups != 0 {
		t.Fatalf("callbacks downs=%d ups=%d, want 1/0", downs, ups)
	}

	up, ok := tr.MarkUp("opencode.ai")
	if !ok || up.State != StateOK || up.LastErr != "" {
		t.Fatalf("MarkUp = %+v, %v", up, ok)
	}
	if _, ok := tr.MarkUp("opencode.ai"); ok {
		t.Fatal("MarkUp of an already-ok host must not report a transition")
	}
	if downs != 1 || ups != 1 {
		t.Fatalf("callbacks downs=%d ups=%d, want 1/1", downs, ups)
	}
	if tr.IsDown("opencode.ai") {
		t.Fatal("host is still down after MarkUp")
	}
}

func TestTracker_EmptyHostIsIgnoredAndSnapshotSorts(t *testing.T) {
	tr := New()
	if st, ok := tr.MarkDown("", "p", "e"); ok || st != (HostState{}) {
		t.Fatalf("MarkDown(\"\") = %+v, %v; want zero, false", st, ok)
	}
	if _, ok := tr.MarkUp(""); ok {
		t.Fatal("MarkUp(\"\") must report no transition")
	}
	tr.MarkDown("b.example", "p2", "e")
	tr.MarkDown("a.example", "p1", "e")
	snap := tr.Snapshot()
	if len(snap) != 2 || snap[0].Host != "a.example" || snap[1].Host != "b.example" {
		t.Fatalf("Snapshot() = %+v, want [a.example b.example]", snap)
	}
	down := tr.Down()
	if len(down) != 2 || down[0].Host != "a.example" {
		t.Fatalf("Down() = %+v", down)
	}
}
