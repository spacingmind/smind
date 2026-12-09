package runs

import (
	"hash/fnv"
	"time"
)

// Progress summaries (E6 of Discussion #1229, #1275). A running run appends a
// compact run.progress row to the E0 journal at most once per
// orchestration.progressDigestSeconds, plus one closing summary when it ends.
// The progress consumer (progress_consumer.go) rebuilds the detector window
// from these rows and derives liveness, the #1210 flags and stall from them;
// nothing polls the run's in-memory state for that.
//
// The payload is bounded by events.MaxPayloadBytes: the window holds at most
// noProgressWindow calls, each a hash of the tool target (equality is all the
// detector needs) plus its kind and time, and the closing text is clipped.

// defaultProgressDigest is the least time between two running summaries of one
// run when nothing sets orchestration.progressDigestSeconds.
const defaultProgressDigest = 30 * time.Second

// ProgressCall is one tool call of the window in a summary. Key is a hash of
// the tool name and normalized input: the consumer only compares keys.
type ProgressCall struct {
	Key  string    `json:"k"`
	Kind string    `json:"kind"` // "r" read/command, "w" write, "d" dispatch
	At   time.Time `json:"at"`
}

// ProgressSummary is the run.progress payload.
type ProgressSummary struct {
	RunID  string `json:"runId"`
	TaskID int64  `json:"taskId"`
	// State is "running" for a periodic summary, "done" for the closing one.
	State string `json:"state"`
	// Calls is the run's current detector window, oldest first.
	Calls []ProgressCall `json:"calls,omitempty"`
	// LastText is the closing turn's last assistant text (done only), clipped;
	// the consumer reads it for waiting_decision.
	LastText string `json:"lastText,omitempty"`
	// OrchestratorWake and Dispatched are the closing summary's wake facts:
	// an orchestrator wake that dispatched no child is wake_no_dispatch.
	OrchestratorWake bool `json:"orchestratorWake,omitempty"`
	Dispatched       bool `json:"dispatched,omitempty"`
	// StuckAfterSeconds is the run's stuck-after threshold at emission: the
	// consumer judges the repeat streak against it.
	StuckAfterSeconds int64     `json:"stuckAfterSec,omitempty"`
	At                time.Time `json:"at"`
}

// ProgressSink journals one summary. serve wires it to the store; nil drops
// summaries (tests without a daemon, a registry not attached to a journal).
type ProgressSink func(ProgressSummary)

// SetProgressSink installs the summary sink (nil clears it).
func (reg *Registry) SetProgressSink(fn ProgressSink) {
	if fn == nil {
		reg.progressSink.Store(nil)
		return
	}
	reg.progressSink.Store(&fn)
}

// SetProgressDigest sets the least time between two running summaries. <= 0
// keeps the default.
func (reg *Registry) SetProgressDigest(d time.Duration) {
	if d <= 0 {
		d = defaultProgressDigest
	}
	reg.progressDigest.Store(int64(d))
}

// progressKindCode maps a detector kind onto its one-letter payload code.
func progressKindCode(k progressKind) string {
	switch k {
	case progressWrite:
		return "w"
	case progressDispatch:
		return "d"
	}
	return "r"
}

// progressKindFromCode is the consumer's inverse of progressKindCode.
func progressKindFromCode(code string) progressKind {
	switch code {
	case "w":
		return progressWrite
	case "d":
		return progressDispatch
	}
	return progressReadCommand
}

// progressCallKey hashes a tool target key: equality of the hash stands in for
// equality of the (bounded but up to 512 byte) key, and the payload stays small.
func progressCallKey(key string) string {
	h := fnv.New32a()
	_, _ = h.Write([]byte(key))
	return fmtHex32(h.Sum32())
}

func fmtHex32(v uint32) string {
	const digits = "0123456789abcdef"
	var out [8]byte
	for i := 7; i >= 0; i-- {
		out[i] = digits[v&0xf]
		v >>= 4
	}
	return string(out[:])
}

// progressSummaryLocked builds the summary of r at now, or nil when the rate
// limit holds it back. final forces the closing summary (one per run, outside
// the periodic limit). r.mu must be held.
func (reg *Registry) progressSummaryLocked(r *run, now time.Time, final bool) *ProgressSummary {
	if !final {
		if interval := time.Duration(reg.progressDigest.Load()); interval > 0 && now.Sub(r.lastProgressSummaryAt) < interval {
			return nil
		}
	}
	r.lastProgressSummaryAt = now
	s := &ProgressSummary{
		RunID:             r.id,
		TaskID:            r.taskID,
		State:             ProgressStateRunning,
		StuckAfterSeconds: int64(r.stuckAfter / time.Second),
		At:                now.UTC(),
	}
	for _, c := range r.recentToolCalls {
		s.Calls = append(s.Calls, ProgressCall{Key: progressCallKey(c.key), Kind: progressKindCode(c.kind), At: c.at.UTC()})
	}
	if final {
		s.State = ProgressStateDone
		s.LastText = clipProgress(lastAssistantText(r.history), 512)
		s.OrchestratorWake = isOrchestratorWake(r.prompt, r.origin)
		s.Dispatched = hasChildDispatch(r.history)
	}
	return s
}

// emitProgress hands one summary to the sink, if any.
func (reg *Registry) emitProgress(s *ProgressSummary) {
	if s == nil {
		return
	}
	if fn := reg.progressSink.Load(); fn != nil {
		(*fn)(*s)
	}
}
