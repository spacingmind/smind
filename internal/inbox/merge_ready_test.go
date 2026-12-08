package inbox

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/store"
)

func TestValidatedHead_InboxActionEnqueuesWithExpectedHeadOid(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "smind.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	now := time.Now()
	svc := &Service{
		DB:        db,
		Now:       func() time.Time { return now },
		TaskTitle: func(int64) string { return "T" },
		MergeReady: func() []MergeReady {
			return []MergeReady{{TaskID: 7, PRNumber: 42, ExpectedHeadOID: "abc123def4567890", ValidationID: 9, At: now}}
		},
	}
	items, err := svc.List(Filter{})
	if err != nil {
		t.Fatal(err)
	}
	var found *Item
	for i := range items {
		if items[i].Kind == KindMergeReady {
			found = &items[i]
			break
		}
	}
	if found == nil {
		t.Fatalf("no merge_ready item in %+v", items)
	}
	if found.Action == nil {
		t.Fatal("merge_ready item has no action")
	}
	if found.Action.ExpectedHeadOID != "abc123def4567890" {
		t.Fatalf("action.expectedHeadOid = %q, want abc123def4567890", found.Action.ExpectedHeadOID)
	}
	if found.Action.Target != "merge_queue" {
		t.Fatalf("action.target = %q, want merge_queue", found.Action.Target)
	}
	if found.Attention != "high" {
		t.Fatalf("attention = %q, want high", found.Attention)
	}
}
