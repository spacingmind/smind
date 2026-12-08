package prwatch

import (
	"log"

	"github.com/spacingmind/smind/internal/store"
)

// JournalSink appends one watch.pr journal event per poll per watch: the bus
// publishes it and the follow consumer tells the task's followers in one
// coalesced notice. Payloads carry ids and enums only.
type JournalSink struct{ DB *store.Store }

// Events implements Sink.
func (j JournalSink) Events(w store.PRWatch, evs []store.PRWatchEvent) {
	type ev struct {
		ID      int64  `json:"id"`
		Event   string `json:"event"`
		HeadSha string `json:"headSha,omitempty"`
		High    bool   `json:"high,omitempty"`
	}
	out := make([]ev, 0, len(evs))
	for _, e := range evs {
		_, att := Summary(w.PRNumber, e)
		out = append(out, ev{ID: e.ID, Event: e.Event, HeadSha: e.HeadSha, High: att == "high"})
	}
	payload := map[string]any{"watchId": w.ID, "prNumber": w.PRNumber, "repo": w.Repo, "events": out}
	if err := j.DB.JournalWatchPR(w.TaskID, payload); err != nil {
		log.Printf("prwatch %d: journal: %v", w.ID, err)
	}
}

// Completed implements Sink: the merged/closed event already told everyone.
func (JournalSink) Completed(store.PRWatch) {}
