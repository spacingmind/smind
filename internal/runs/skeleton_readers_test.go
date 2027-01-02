package runs

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/taskrunner"
)

// Reader equivalence for skeleton form (ADR-0053, the #810 discipline). The
// same stream is stored twice as a finished run, once one row per event
// ("full", how every run was stored) and once collapsed by the finalizer
// ("skel"). Each test names what the reader consumes, runs it on both and
// compares. What the skeleton drops is thinking text (read back as a
// placeholder) and the middle of payloads over 8 KiB; everything else must be
// identical.

var bigHeredoc = "cat > f <<'EOF'\n" + strings.Repeat("secret body line\n", 90) + "EOF\necho done" // ~1.5 KB

func skelStream(extra ...Event) []Event {
	in, _ := json.Marshal(map[string]string{"command": bigHeredoc})
	s := []Event{{Type: taskrunner.EventTypeUserMessage, Text: "go"}}
	s = append(s, chunks(think, 4, "t")...)
	s = append(s, chunks(txt, 5, "answer ")...)
	s = append(s, Event{Type: taskrunner.EventTypeToolCall, ToolCallID: "h", ToolName: "Bash", ToolStatus: taskrunner.ToolStatusRunning, ToolInput: in},
		Event{Type: taskrunner.EventTypeToolCall, ToolCallID: "h", ToolName: "Bash", ToolStatus: taskrunner.ToolStatusSuccess, ToolResult: payload(3000)})
	s = append(s, extra...)
	s = append(s, chunks(txt, 4, "final ")...)
	return append(s, Event{Type: taskrunner.EventTypeDone, StopReason: "end_turn"})
}

// canonSkel is canon with thinking rows reduced to a marker: their text is the
// one thing the skeleton does not keep.
func canonSkel(t testing.TB, evs []Event) []canonItem {
	out := canonStream(t, evs)
	for i := range out {
		if out[i].Type == taskrunner.EventTypeThinking {
			out[i].Text = "<thinking>"
		}
	}
	return out
}

type skelPair struct {
	e         *histEnv
	reg       *Registry // fresh: both runs are read from the store
	full, skl string
}

func newSkelPair(t *testing.T, stream []Event, old bool) *skelPair {
	return newSkelPairShrink(t, stream, old, true)
}

func newSkelPairShrink(t *testing.T, stream []Event, old, mustShrink bool) *skelPair {
	t.Helper()
	e := newHistEnv(t)
	started := time.Now().Add(-time.Hour).UTC()
	if old {
		started = time.Now().Add(-60 * 24 * time.Hour).UTC()
		if _, err := e.st.ArchiveTask(e.task.ID); err != nil {
			t.Fatal(err)
		}
	}
	seedFinished(t, e.st, e.task.ID, "full", started, stream)
	seedFinished(t, e.st, e.task.ID, "skel", started, stream)
	if err := Skeletonize(e.st, "skel"); err != nil {
		t.Fatal(err)
	}
	if sk, _ := e.st.GetRunSkeleton("skel"); sk.SkeletonAt == nil {
		t.Fatal("fixture: the run was not converted")
	}
	fr, _ := e.st.ListRunEventsRaw("full")
	sr, _ := e.st.ListRunEventsRaw("skel")
	if mustShrink && len(sr) >= len(fr) {
		t.Fatalf("fixture: %d skeleton rows vs %d full rows", len(sr), len(fr))
	}
	return &skelPair{e: e, reg: newTestRegistry(t, e.st), full: "full", skl: "skel"}
}

// The 30-day prune consumes (PR C): a full run's rows, final text and
// excerpts; a skeleton run's excerpt tier only -- its rows, final text and
// usage stay, so readers keep serving the skeleton.
func TestSkeletonReader_RetentionPrune(t *testing.T) {
	p := newSkelPair(t, skelStream(), true)
	pruner := NewPruner(p.reg, p.e.st, func() int { return 30 })
	pruner.pause, pruner.batch = 0, 50
	rowsBefore := eventCount(t, p.e.st, p.skl)
	rep, err := pruner.Run(context.Background())
	if err != nil || rep.Runs != 1 || rep.ExcerptRuns != 1 || rep.ExcerptRows == 0 {
		t.Fatalf("prune = %+v, %v; want the full run's rows and the skeleton's excerpts", rep, err)
	}
	if txt, _ := p.e.st.GetRunFinalText(p.full); !strings.HasPrefix(txt, "final 0final 1") {
		t.Fatalf("full run final text = %q", txt)
	}
	if n := eventCount(t, p.e.st, p.full); n != 0 {
		t.Fatalf("%s: %d rows left", p.full, n)
	}
	if n := eventCount(t, p.e.st, p.skl); n != rowsBefore {
		t.Fatalf("%s: %d rows left, want the %d it had", p.skl, n, rowsBefore)
	}
	if txt, _ := p.e.st.GetRunFinalText(p.skl); txt != "" {
		t.Fatalf("%s: final text = %q, want none (its rows keep the text)", p.skl, txt)
	}
	if row, _ := p.e.st.GetRun(p.skl); row.HistoryPrunedAt != nil {
		t.Fatalf("%s was marked history-pruned", p.skl)
	}
	var left int
	if err := p.e.st.DB().QueryRow(`SELECT COUNT(*) FROM run_excerpts`).Scan(&left); err != nil || left != 0 {
		t.Fatalf("%d excerpts left after the prune (%v)", left, err)
	}
}
