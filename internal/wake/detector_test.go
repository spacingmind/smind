package wake

import (
	"testing"
	"time"
)

func TestWake_TimeJump_TriggersReconcileOnce(t *testing.T) {
	now := time.Now()
	d := New(time.Minute, func() time.Time { return now }, nil)
	called := 0
	d.Reconcile = func(string) { called++ }
	// first tick establishes baseline
	if d.Tick() {
		t.Fatal("first tick should not trigger")
	}
	now = now.Add(5 * time.Minute)
	if !d.Tick() {
		t.Fatal("jump should trigger")
	}
	if called != 1 {
		t.Fatalf("called = %d, want 1", called)
	}
	// second tick with small gap does not trigger
	now = now.Add(time.Second)
	if d.Tick() {
		t.Fatal("small gap should not trigger")
	}
	if called != 1 {
		t.Fatalf("called = %d, want 1", called)
	}
}
