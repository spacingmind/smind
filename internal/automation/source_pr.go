package automation

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/spacingmind/smind/internal/store"
)

// prWatchHeader opens every github.pr prompt: "[pr watch #<id>]".
const prWatchHeader = "[pr watch #"

// defaultPREvents are the changes that fire a follow-up unless the human
// narrowed or widened the filter: the ones that ask a task to act.
var defaultPREvents = []string{"check_failed", "review", "comment", "conflict"}

// PRSource is the github.pr source (#1385): it reads the events the PR watch
// poller stored for the watch of the automation's target task. It makes NO
// forge call of its own (the watch poller is the only network caller), so the
// follow-up lane adds nothing to the call budget. The first poll primes the
// cursor at the newest event: enabling a follow-up never replays history.
type PRSource struct{ DB *store.Store }

// NewPRSource builds the github.pr source over st.
func NewPRSource(st *store.Store) *PRSource { return &PRSource{DB: st} }

// Kind implements Source.
func (s *PRSource) Kind() string { return KindPR }

func wantedPREvents(d Def) map[string]bool {
	list := d.Signal.PREvents
	if len(list) == 0 {
		list = defaultPREvents
	}
	m := make(map[string]bool, len(list))
	for _, e := range list {
		m[e] = true
	}
	return m
}

func (s *PRSource) watch(a store.Automation) (store.PRWatch, bool, error) {
	if a.TargetTaskID == nil {
		return store.PRWatch{}, false, nil
	}
	w, err := s.DB.ActivePRWatchForTask(*a.TargetTaskID)
	if errors.Is(err, sql.ErrNoRows) {
		return store.PRWatch{}, false, nil
	}
	return w, err == nil, err
}

// prSignalFields are the only payload fields a github.pr signal carries: ids,
// enums, handles and capped check names. Review bodies, comment bodies and
// check logs are not on the list, so even a row that held one could not leak it.
var prSignalFields = []string{"repo", "prNumber", "prUrl", "baseRef", "mergeable", "failedCount", "checks", "reviewAuthor", "reviewState", "commentAuthor"}

func signalOfPR(w store.PRWatch, ev store.PRWatchEvent) Signal {
	stored := map[string]any{}
	_ = json.Unmarshal([]byte(ev.Payload), &stored)
	payload := map[string]any{}
	for _, k := range prSignalFields {
		if v, ok := stored[k]; ok {
			payload[k] = v
		}
	}
	payload["watchId"] = w.ID
	payload["event"] = ev.Event
	payload["headSha"] = ev.HeadSha
	return Signal{Kind: KindPR, Fingerprint: ev.Fingerprint, Payload: payload}
}

// Poll implements Source.
func (s *PRSource) Poll(_ context.Context, a store.Automation, d Def, _ time.Time) (PollResult, error) {
	w, ok, err := s.watch(a)
	if err != nil {
		return PollResult{}, fmt.Errorf("pr watch: %w", err)
	}
	if !ok {
		return PollResult{Cursor: a.PollCursor}, nil
	}
	all, err := s.DB.ListPRWatchEvents(w.ID, 0)
	if err != nil {
		return PollResult{}, err
	}
	var head int64
	for _, e := range all {
		head = max(head, e.ID)
	}
	if a.PollCursor == "" {
		return PollResult{Cursor: strconv.FormatInt(head, 10)}, nil
	}
	after, err := strconv.ParseInt(a.PollCursor, 10, 64)
	if err != nil || after < 0 {
		return PollResult{Cursor: strconv.FormatInt(head, 10)}, nil
	}
	want := wantedPREvents(d)
	var out []Signal
	for _, e := range all {
		if e.ID <= after {
			continue
		}
		if want[e.Event] {
			out = append(out, signalOfPR(w, e))
		}
	}
	return PollResult{Signals: out, Cursor: strconv.FormatInt(max(head, after), 10)}, nil
}

// Latest implements Source: the newest stored event of a wanted kind (a
// human's fire now).
func (s *PRSource) Latest(_ context.Context, a store.Automation, d Def) (Signal, error) {
	w, ok, err := s.watch(a)
	if err != nil {
		return Signal{}, err
	}
	if !ok {
		return Signal{}, fmt.Errorf("the task has no active PR watch")
	}
	all, err := s.DB.ListPRWatchEvents(w.ID, 0)
	if err != nil {
		return Signal{}, err
	}
	want := wantedPREvents(d)
	for i := len(all) - 1; i >= 0; i-- {
		if want[all[i].Event] {
			return signalOfPR(w, all[i]), nil
		}
	}
	return Signal{}, fmt.Errorf("the watch has no matching event yet")
}
