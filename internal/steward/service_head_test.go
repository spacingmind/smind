package steward

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/store"
)

func TestList_HeadOncePerTaskPerCall(t *testing.T) {
	svc := newTestService(t)
	taskID := seedTask(t, svc)
	now := time.Now().UTC()
	for i := 0; i < 3; i++ {
		_, err := svc.DB.InsertStewardReview(store.StewardReview{TaskID: taskID, TriggerKind: TriggerHuman, HeadSHA: "h1", CIState: "green", DigestJSON: digestWithGates(), Status: "done"}, now.Add(time.Duration(i)*time.Minute))
		if err != nil {
			t.Fatal(err)
		}
	}
	var heads atomic.Int64
	svc.Head = func(int64) (string, error) { heads.Add(1); return "h1", nil }
	svc.ContractSha = func(int64) string { return "" }
	views, err := svc.List(0, 200)
	if err != nil {
		t.Fatal(err)
	}
	if len(views) != 3 {
		t.Fatalf("len=%d want 3", len(views))
	}
	if n := heads.Load(); n != 1 {
		t.Fatalf("Head calls=%d want 1", n)
	}
}

func TestListCurrent_DedupesBeforeView(t *testing.T) {
	svc := newTestService(t)
	taskID := seedTask(t, svc)
	now := time.Now().UTC()
	for i := 0; i < 5; i++ {
		_, err := svc.DB.InsertStewardReview(store.StewardReview{TaskID: taskID, TriggerKind: TriggerHuman, HeadSHA: "h1", CIState: "green", DigestJSON: digestWithGates(), Status: "done"}, now.Add(time.Duration(i)*time.Minute))
		if err != nil {
			t.Fatal(err)
		}
	}
	var heads atomic.Int64
	svc.Head = func(int64) (string, error) { heads.Add(1); return "h1", nil }
	svc.ContractSha = func(int64) string { return "" }
	views, err := svc.ListCurrent(200)
	if err != nil {
		t.Fatal(err)
	}
	if len(views) != 1 {
		t.Fatalf("len=%d want 1", len(views))
	}
	if n := heads.Load(); n != 1 {
		t.Fatalf("Head calls=%d want 1", n)
	}
}

func TestListCurrent_EquivalentToListDedupeOnFixtureWithDuplicates(t *testing.T) {
	svc := newTestService(t)
	taskA := seedTask(t, svc)
	taskB := seedTask(t, svc)
	now := time.Now().UTC()
	for i := 0; i < 3; i++ {
		for _, taskID := range []int64{taskA, taskB} {
			_, err := svc.DB.InsertStewardReview(store.StewardReview{TaskID: taskID, TriggerKind: TriggerHuman, HeadSHA: "h" + string(rune('a'+i)), CIState: "green", DigestJSON: digestWithGates(), Status: "done"}, now.Add(time.Duration(i*2+int(taskID%2))*time.Minute))
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	svc.Head = func(int64) (string, error) { return "head-now", nil }
	svc.ContractSha = func(int64) string { return "" }

	// "before": list everything then dedupe to one current per task (old server shape).
	all, err := svc.List(0, 200)
	if err != nil {
		t.Fatal(err)
	}
	type slot struct {
		task    int64
		partial bool
	}
	seen := map[slot]bool{}
	var before []View
	for _, v := range all {
		sl := slot{task: v.TaskID, partial: v.Partial}
		if seen[sl] {
			continue
		}
		seen[sl] = true
		before = append(before, v)
	}

	after, err := svc.ListCurrent(200)
	if err != nil {
		t.Fatal(err)
	}
	if len(after) != len(before) {
		t.Fatalf("len after=%d before=%d", len(after), len(before))
	}
	for i := range after {
		if after[i].ID != before[i].ID || after[i].TaskID != before[i].TaskID || after[i].Verdict != before[i].Verdict || after[i].Status != before[i].Status || after[i].HeadSHA != before[i].HeadSHA {
			t.Fatalf("row %d: after=%+v before=%+v", i, after[i], before[i])
		}
	}
}
