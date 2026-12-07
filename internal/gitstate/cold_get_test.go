package gitstate

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/store"
)

// slowSource counts workspace reads (compute makes them) and holds each one
// until released.
type slowSource struct {
	*fakeSource
	reads   atomic.Int32
	release chan struct{}
}

func (s *slowSource) GetWorkspace(id int64) (store.Workspace, error) {
	s.reads.Add(1)
	<-s.release
	return s.fakeSource.GetWorkspace(id)
}

// Concurrent cold Gets of one task do the work of one Get, not eight (#1373).
func Test_Gitstate_ColdGet_Singleflight(t *testing.T) {
	// One Get alone sets the baseline number of source reads.
	solo := &slowSource{fakeSource: newFakeSource(task(1, "abc")), release: make(chan struct{})}
	close(solo.release)
	if _, err := newSvc(t, solo, &countRunner{}, &fakeInterest{}, newClock(), nil).Get(1); err != nil {
		t.Fatal(err)
	}
	baseline := solo.reads.Load()
	if baseline == 0 {
		t.Fatal("baseline read nothing; the test would be vacuous")
	}

	src := &slowSource{fakeSource: newFakeSource(task(1, "abc")), release: make(chan struct{})}
	s := newSvc(t, src, &countRunner{}, &fakeInterest{}, newClock(), nil)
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
	time.Sleep(200 * time.Millisecond)
	close(src.release)
	wg.Wait()
	// A Get reads once for its gitless check and, only when it computes,
	// once more: 8 Gets sharing one compute read 7 + baseline times.
	if got, want := src.reads.Load(), 7+baseline; got != want {
		t.Fatalf("8 concurrent cold Gets read the workspace %d times, want %d (one shared compute)", got, want)
	}
}
