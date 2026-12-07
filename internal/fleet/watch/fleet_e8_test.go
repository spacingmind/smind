package watch

import (
	"testing"

	"github.com/spacingmind/smind/internal/fleet/client"
	"github.com/spacingmind/smind/internal/fleet/wire"
	"github.com/spacingmind/smind/internal/runs"
)

func TestFleetWatch_OldPeer_FallsBackToPoll(t *testing.T) {
	// WatchRun returns method-not-found (old peer) then watcher must fall back to Wait.
	obs := newObserver(done) // poll path script
	obs.watchScript = []watchStep{{err: &client.Error{Code: "method_not_found", Message: "method not found: fleet.run.watch"}}}
	e := newEnv(t, true, nil, obs)
	e.start(t)
	e.settle(t)

	got := e.not.got()
	if len(got) != 1 || got[0].Kind != runs.RemoteFinished {
		t.Fatalf("notices = %+v, want one finished", got)
	}
	if obs.watchCalls < 1 {
		t.Fatalf("watchCalls=%d want >=1", obs.watchCalls)
	}
	if obs.calls < 1 {
		t.Fatalf("wait calls=%d want >=1 (fallback to poll)", obs.calls)
	}
}

func TestFleetWatch_ResumeFromJournalSeq(t *testing.T) {
	// First watch returns a journal seq cursor and not done. Second returns done.
	// After a simulated drop (transient error) the watcher must resume from the last journal seq.
	obs := newObserver() // no poll script
	obs.watchScript = []watchStep{
		{res: wire.RunWatchResult{RunID: "rr-1", State: "running", JournalSeq: 7, Done: false}},
		{err: &client.Error{Code: client.CodeTimeout}}, // drop
		{res: wire.RunWatchResult{RunID: "rr-1", State: "done", JournalSeq: 9, Done: true, StopReason: "done"}},
	}
	e := newEnv(t, true, nil, obs)
	e.start(t)
	e.settle(t)

	got := e.not.got()
	if len(got) != 1 || got[0].Kind != runs.RemoteFinished || got[0].Host != "box" {
		t.Fatalf("notices = %+v, want one finished from box", got)
	}
	// afterSeq progression: 0 (initial) -> 7 (after first response) -> 7 (retry after timeout kept cursor) -> 7
	seqs := obs.afterSeqs
	if len(seqs) < 3 {
		t.Fatalf("afterSeqs=%v want >=3", seqs)
	}
	if seqs[0] != 0 {
		t.Fatalf("first afterSeq=%d want 0", seqs[0])
	}
	if seqs[1] != 7 {
		t.Fatalf("second afterSeq=%d want 7 (resume from journal seq)", seqs[1])
	}
	if seqs[2] != 7 {
		t.Fatalf("third afterSeq=%d want 7 (resume after drop)", seqs[2])
	}
}

func TestFleetFollow_RemoteFinish_ReachesLocalFollower(t *testing.T) {
	// A remote run finishes; the watcher observes it via journal watch and delivers
	// one notice to the local follower (child-event queue) with provenance.
	obs := newObserver()
	obs.watchScript = []watchStep{
		{res: wire.RunWatchResult{RunID: "rr-1", State: "running", JournalSeq: 5, Done: false}},
		{res: wire.RunWatchResult{RunID: "rr-1", State: "done", JournalSeq: 8, Done: true, StopReason: "done"}},
	}
	obs.status = wire.RunStatus{RunID: "rr-1", State: "done", StopReason: "done"}
	e := newEnv(t, true, nil, obs)
	e.start(t)
	e.settle(t)

	got := e.not.got()
	if len(got) != 1 {
		t.Fatalf("notices=%+v want exactly 1", got)
	}
	n := got[0]
	if n.Kind != runs.RemoteFinished {
		t.Fatalf("kind=%q want finished", n.Kind)
	}
	if n.Host != "box" || n.RemoteTaskID != remoteTask || n.RunID != "rr-1" {
		t.Fatalf("provenance wrong: %+v", n)
	}
	if n.State != "done" {
		t.Fatalf("state=%q want done", n.State)
	}
}
