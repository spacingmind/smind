package browser

import "testing"

// TestForgetTabLocked_DropsSnapshotRefs pins #1376: closing a tab must not
// leave its snapshot refs behind.
func TestForgetTabLocked_DropsSnapshotRefs(t *testing.T) {
	t.Parallel()
	s := &Session{tabs: map[string]*tabState{"t1": {}, "t2": {}}, snapRefs: map[string]map[string]int64{}}
	s.setRefs("t1", map[string]int64{"e1": 1})
	s.setRefs("t2", map[string]int64{"e1": 2})
	s.mu.Lock()
	s.forgetTabLocked("t1")
	s.mu.Unlock()
	if _, ok := s.snapRefs["t1"]; ok {
		t.Fatal("snapRefs[t1] survived tab removal")
	}
	if len(s.refsFor("t2")) != 1 {
		t.Fatal("other tab's refs were dropped")
	}
}
