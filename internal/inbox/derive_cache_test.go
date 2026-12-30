package inbox

import (
	"sync/atomic"
	"testing"

	"github.com/spacingmind/smind/internal/validation"
)

func TestInbox_CountListFingerprint_OneDerivePerPoke(t *testing.T) {
	f := newFx(t)
	f.svc.noCache = false
	var derives atomic.Int64
	f.svc.Validations = func() ([]validation.View, error) { derives.Add(1); return f.views, nil }

	if _, err := f.svc.Count(); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.List(Filter{}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Fingerprint(); err != nil {
		t.Fatal(err)
	}
	// One source call = one derive.
	if n := derives.Load(); n != 1 {
		t.Fatalf("source calls=%d want 1 (one derive)", n)
	}

	// A poke invalidates the cache; the next read derives again.
	f.svc.Invalidate()
	if _, err := f.svc.Count(); err != nil {
		t.Fatal(err)
	}
	if n := derives.Load(); n != 2 {
		t.Fatalf("source calls=%d want 2 (two derives total)", n)
	}
}
