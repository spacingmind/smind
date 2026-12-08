package inbox

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/store"
)

func TestConnectivity_DownRaisesInboxItem(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "smind.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	now := time.Date(2026, 12, 8, 15, 0, 0, 0, time.UTC)
	s := &Service{
		DB:  db,
		Now: func() time.Time { return now },
		ConnectivityDown: func() []ConnectivityDown {
			return []ConnectivityDown{{Host: "opencode.ai", Provider: "opencode-go", Since: now.Add(-10 * time.Minute)}}
		},
	}
	items, err := s.List(Filter{})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("len(items) = %d, want 1", len(items))
	}
	it := items[0]
	if it.Kind != KindConnectivityDown {
		t.Fatalf("kind = %q, want %q", it.Kind, KindConnectivityDown)
	}
	if it.Attention != "high" {
		t.Fatalf("attention = %q, want high", it.Attention)
	}
	if it.Summary != "Provider unreachable since 2026-12-08 14:50 UTC" {
		t.Fatalf("summary = %q", it.Summary)
	}
}
