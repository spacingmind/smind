package gitstate

import (
	"context"
	"sync"
	"testing"
	"time"
)

// Concurrent cold Gets of one task run one compute, not one each (#1373).
func Test_Gitstate_ColdGet_Singleflight(t *testing.T) {
	src := newFakeSource(task(1, "abc"))
	r := &countRunner{}
	release := make(chan struct{})
	r.hook = func(ctx context.Context, args []string) {
		select {
		case <-release:
		case <-ctx.Done():
		}
	}
	s := newSvc(t, src, r, &fakeInterest{}, newClock(), nil)

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := s.Get(1); err != nil {
				t.Error(err)
			}
		}()
	}
	time.Sleep(150 * time.Millisecond)
	close(release)
	wg.Wait()
	solo := r.total()

	// One more cold task alone defines the cost of a single compute.
	r2 := &countRunner{}
	s2 := newSvc(t, newFakeSource(task(1, "abc")), r2, &fakeInterest{}, newClock(), nil)
	if _, err := s2.Get(1); err != nil {
		t.Fatal(err)
	}
	if solo != r2.total() {
		t.Fatalf("8 concurrent cold Gets ran %d git calls, one Get runs %d", solo, r2.total())
	}
}
