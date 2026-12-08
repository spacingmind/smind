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
