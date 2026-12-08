package prwatch

import (
	"testing"

	"github.com/spacingmind/smind/internal/store"
)

func TestWatchSink_MarksHighAttention(t *testing.T) {
	r := newRig(t)
	w := r.watch(4)
	mk := func(name, payload string) store.PRWatchEvent {
		return store.PRWatchEvent{ID: 1, WatchID: w.ID, Event: name, Payload: payload}
	}
	for name, tc := range map[string]struct {
		ev   store.PRWatchEvent
		high bool
	}{
		"failed":   {mk(EvCheckFailed, `{}`), true},
		"conflict": {mk(EvConflict, `{}`), true},
		"merged":   {mk(EvMerged, `{}`), true},
		"changes":  {mk(EvReview, `{"reviewState":"changes_requested"}`), true},
		"approved": {mk(EvReview, `{"reviewState":"approved"}`), false},
		"comment":  {mk(EvComment, `{}`), false},
		"closed":   {mk(EvClosed, `{}`), false},
		"passed":   {mk(EvCheckPassed, `{}`), false},
	} {
		if _, att := Summary(4, tc.ev); (att == "high") != tc.high {
			t.Fatalf("%s: attention %q, high=%v", name, att, tc.high)
		}
	}
}
