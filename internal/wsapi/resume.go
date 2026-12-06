package wsapi

import (
	"context"
	"fmt"

	"github.com/spacingmind/smind/internal/events"
)

// Client resume (E2 of the event-driven core, #1273). A client that kept the
// last journal seq it applied reconnects with events.subscribe {afterSeq}. The
// payloads of the live bus are rebuilt from the current tables (the E1
// decision), so the missed rows are not replayed as payloads: the server sends
// ONE `resume` notification naming what changed by id, and the client refetches
// only the query keys those ids touch. Below the retention floor (or past the
// head, or with too many rows to list) it sends `resync` instead.

// TopicResume is the synthetic notification that answers a resuming subscribe:
// {fromSeq, seq, changes}. It is not a subscribable topic.
const TopicResume = "resume"

const (
	// resumeMaxRows bounds one resume: more rows than this means the client
	// is too far behind for a useful list, and it gets resync instead.
	resumeMaxRows = 5000

	resyncBelowFloor = "floor"
	resyncTooMany    = "tooMany"
)

// resumeChange names one thing that changed while the client was away: the
// wsapi topic of the journal kind and the ids on its row. Topic+ids are unique
// within one resume.
type resumeChange struct {
	Topic       string `json:"topic"`
	WorkspaceID int64  `json:"workspaceId,omitempty"`
	TaskID      int64  `json:"taskId,omitempty"`
	RunID       string `json:"runId,omitempty"`
	ChatID      int64  `json:"chatId,omitempty"`
	SpaceID     int64  `json:"spaceId,omitempty"`
}

// resumePayload is the payload of the resume notification. Seq is the journal
// head the answer is complete up to: the client's new last-applied seq.
type resumePayload struct {
	FromSeq int64          `json:"fromSeq"`
	Seq     int64          `json:"seq"`
	Changes []resumeChange `json:"changes"`
}

// subscribeParams are the params of events.subscribe.
type subscribeParams struct {
	Topics   []string `json:"topics"`
	AfterSeq *int64   `json:"afterSeq"`
}

// resume answers a subscribe on a journal-fed bus. It returns whether seqs on
// this connection are journal seqs (the client tracks them only then) and the
// journal head. With after set it also queues the resume or resync
// notification on sub, which the pump writes in order with the live events.
func (j *journalBus) resume(ctx context.Context, sub *subscriber, topics []string, after *int64) (journal bool, head int64, err error) {
	if !j.bus.journal.Load() {
		return false, 0, nil
	}
	db := j.db.DB()
	if head, err = events.Head(ctx, db); err != nil {
		return false, 0, fmt.Errorf("journal head: %w", err)
	}
	if after == nil {
		return true, head, nil
	}
	floor, err := events.Floor(ctx, db)
	if err != nil {
		return false, 0, fmt.Errorf("journal floor: %w", err)
	}
	// A seq below the floor lost rows to pruning; one above the head is from a
	// journal this daemon does not have (a restored or replaced database).
	if *after < floor || *after > head {
		sub.offerControl(Event{Topic: TopicResync, Seq: head, Payload: resyncPayload{Seq: head, Reason: resyncBelowFloor}})
		return true, head, nil
	}
	rows, err := events.ReadRange(ctx, db, *after, head, resumeMaxRows+1)
	if err != nil {
		return false, 0, fmt.Errorf("journal read: %w", err)
	}
	if len(rows) > resumeMaxRows {
		sub.offerControl(Event{Topic: TopicResync, Seq: head, Payload: resyncPayload{Seq: head, Reason: resyncTooMany}})
		return true, head, nil
	}
	want := make(map[string]bool, len(topics))
	for _, t := range topics {
		want[t] = true
	}
	seen := map[resumeChange]bool{}
	changes := []resumeChange{}
	for _, e := range rows {
		k, ok := events.KindInfo(e.Kind)
		if !ok || !want[k.Topic] {
			continue
		}
		c := resumeChange{Topic: k.Topic, WorkspaceID: e.WorkspaceID, TaskID: e.TaskID, RunID: e.RunID, ChatID: e.ChatID, SpaceID: rowInt(rowPayload(e), "spaceId")}
		if seen[c] {
			continue
		}
		seen[c] = true
		changes = append(changes, c)
	}
	sub.offerControl(Event{Topic: TopicResume, Seq: head, Payload: resumePayload{FromSeq: *after, Seq: head, Changes: changes}})
	return true, head, nil
}
