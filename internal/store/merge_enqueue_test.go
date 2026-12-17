package store

import "testing"

// A workspace auto-enqueues until the Human turns it off, and the audit keeps
// one row per head and outcome: a skip that repeats on every pass stays one
// row, and a head is tried once.
func TestAutoEnqueue_SettingAndAudit(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ws, err := s.CreateWorkspace(Workspace{Path: t.TempDir(), Title: "W"})
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.GetAutoEnqueue(ws.ID)
	if err != nil || !got.Enabled || got.Set {
		t.Fatalf("default = %+v, %v; want on and unset", got, err)
	}
	if got, err = s.SetAutoEnqueue(ws.ID, false, "local"); err != nil || got.Enabled || !got.Set || got.UpdatedBy != "local" {
		t.Fatalf("after off = %+v, %v", got, err)
	}
	if _, err := s.SetAutoEnqueue(ws.ID+100, true, "local"); err == nil {
		t.Fatal("set on a missing workspace")
	}
	skip := EnqueueAudit{TaskID: 7, PRNumber: 12, HeadSHA: "abc", Outcome: EnqueueOutcomeSkipped, Reason: "checks are still pending"}
	for i, want := range []bool{true, false} {
		if added, err := s.RecordEnqueueAudit(skip); err != nil || added != want {
			t.Fatalf("skip %d: added = %v, %v; want %v", i, added, err, want)
		}
	}
	if tried, _ := s.EnqueueAttempted(7, 12, "abc"); tried {
		t.Fatal("a skip counted as an attempt")
	}
	if _, err := s.RecordEnqueueAudit(EnqueueAudit{TaskID: 7, PRNumber: 12, HeadSHA: "abc", Outcome: EnqueueOutcomeEnqueued}); err != nil {
		t.Fatal(err)
	}
	if tried, _ := s.EnqueueAttempted(7, 12, "abc"); !tried {
		t.Fatal("the enqueue did not count as an attempt")
	}
	if tried, _ := s.EnqueueAttempted(7, 12, "def"); tried {
		t.Fatal("a new head counted as attempted")
	}
	rows, err := s.ListEnqueueAudit(7, 10)
	if err != nil || len(rows) != 2 {
		t.Fatalf("audit = %+v, %v; want 2 rows", rows, err)
	}
	if err := s.DeleteWorkspace(ws.ID); err != nil {
		t.Fatal(err)
	}
}
