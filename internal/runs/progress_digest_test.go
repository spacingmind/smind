package runs

import (
	"strings"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/taskrunner"
)

// TestProgress_DigestRateLimited: one run emits at most one running
// run.progress summary per progressDigestSeconds; the closing summary always
// goes out. Named scenario Progress_DigestRateLimited (#1275).
func TestProgress_DigestRateLimited(t *testing.T) {
	reg := &Registry{runs: map[string]*run{}}
	reg.SetProgressDigest(time.Minute)
	r := &run{id: "r1", taskID: 7, status: StatusRunning}
	r.recentToolCalls = []toolCallTarget{
		{key: "bash\x00sleep 90", kind: progressReadCommand, at: time.Unix(990, 0)},
		{key: "bash\x00sleep 90", kind: progressReadCommand, at: time.Unix(991, 0)},
		{key: "bash\x00sleep 90", kind: progressReadCommand, at: time.Unix(992, 0)},
	}
	base := time.Unix(1000, 0)

	first := reg.progressSummaryLocked(r, base, false)
	if first == nil {
		t.Fatal("first running summary was dropped; the stream would stay empty")
	}
	if len(first.Calls) != 3 || first.Calls[0].Kind != "r" {
		t.Fatalf("summary calls = %+v, want the 3 read calls", first.Calls)
	}
	if got := reg.progressSummaryLocked(r, base.Add(30*time.Second), false); got != nil {
		t.Fatalf("second running summary inside the digest interval: %+v", got)
	}
	if got := reg.progressSummaryLocked(r, base.Add(61*time.Second), false); got == nil {
		t.Fatal("running summary after the digest interval was dropped")
	}
	if got := reg.progressSummaryLocked(r, base.Add(62*time.Second), true); got == nil {
		t.Fatal("closing summary was dropped")
	} else if got.State != "done" {
		t.Fatalf("closing summary state = %q, want done", got.State)
	}
}

// TestProgress_DigestPayloadIsBounded: the summary of a full window with a
// long closing text stays inside the journal's payload bound.
func TestProgress_DigestPayloadIsBounded(t *testing.T) {
	reg := &Registry{runs: map[string]*run{}}
	reg.SetProgressDigest(time.Minute)
	r := &run{id: "r1", taskID: 7, status: StatusRunning}
	for i := 0; i < noProgressWindow; i++ {
		r.recentToolCalls = append(r.recentToolCalls, toolCallTarget{
			key: "bash\x00" + string(make([]byte, 512)), kind: progressReadCommand, at: time.Unix(int64(i), 0),
		})
	}
	r.history = []Event{{Type: taskrunner.EventTypeText, Text: strings.Repeat("x", 4000)}}
	s := reg.progressSummaryLocked(r, time.Unix(100, 0), true)
	if s == nil {
		t.Fatal("closing summary was dropped")
	}
	b := mustJSON(t, s)
	if len(b) > 2048 {
		t.Fatalf("summary is %d bytes, want <= 2048", len(b))
	}
}
