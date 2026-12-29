package runs

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sync"

	"github.com/spacingmind/smind/internal/taskrunner"
	"github.com/spacingmind/smind/internal/toolsets"
)

// loopguard.go -- the two repeat guards of #1282, both default off:
//   - the repeat-loop breaker: a run whose last `window` finished tool calls
//     hold the same (tool, arguments, result) hash `repeats` times is stopped
//     with StopReasonLoopDetected, distinct from the time-based no_progress
//     flag (#1267);
//   - the parent/child exchange cap: at most N agent task_send exchanges
//     between one parent task and one child task per tree.

// StopReasonLoopDetected is the stop reason of a run the daemon ended because
// it kept repeating one tool call with the same arguments and result (#1282).
// The run ends done; continuing it unchanged would loop again, so it is not a
// needs-continue reason.
const StopReasonLoopDetected = "loop_detected"

// defaultLoopWindow is the number of finished tool calls the detector looks at
// when orchestration.loopWindow is unset.
const defaultLoopWindow = 20

// loopConfig is the detector's settings; repeats 0 = off.
type loopConfig struct {
	repeats, window int
}

// SetLoopDetector sets orchestration.loopRepeats and loopWindow (#1282).
// repeats <= 0 turns the detector off; a window below repeats (or unset) is
// raised to max(repeats, 20).
func (reg *Registry) SetLoopDetector(repeats, window int) {
	if repeats <= 0 {
		reg.loopCfg.Store(&loopConfig{})
		return
	}
	if window < repeats {
		window = max(repeats, defaultLoopWindow)
	}
	reg.loopCfg.Store(&loopConfig{repeats: repeats, window: window})
}

// loopState is one run's detector memory. Guarded by run.mu.
type loopState struct {
	calls  map[string]toolSig // tool call id -> what its earlier events carried
	recent []string           // hashes of the last window finished calls
}

type toolSig struct {
	name   string
	input  []byte
	result []byte
}

// noteToolEvent feeds one tool-call event to the run's detector and reports
// whether the repeat threshold was just reached. It never reads r.mu itself:
// the caller holds it.
func (st *loopState) noteToolEvent(cfg *loopConfig, e taskrunner.Event) bool {
	if e.ToolCallID == "" {
		return false
	}
	if st.calls == nil {
		st.calls = make(map[string]toolSig)
	}
	sig := st.calls[e.ToolCallID]
	if e.ToolName != "" {
		sig.name = e.ToolName
	}
	if len(e.ToolInput) > 0 {
		sig.input = e.ToolInput
	}
	// A partial update may carry the result before a status-only completion.
	if len(e.ToolResult) > 0 {
		sig.result = e.ToolResult
	}
	if e.ToolStatus != taskrunner.ToolStatusSuccess && e.ToolStatus != taskrunner.ToolStatusFailure {
		st.calls[e.ToolCallID] = sig
		return false
	}
	delete(st.calls, e.ToolCallID)
	h := sha256.New()
	fmt.Fprintf(h, "%s\x00%s\x00%s\x00%s", sig.name, sig.input, e.ToolStatus, sig.result)
	sum := hex.EncodeToString(h.Sum(nil))
	st.recent = append(st.recent, sum)
	if len(st.recent) > cfg.window {
		st.recent = st.recent[len(st.recent)-cfg.window:]
	}
	n := 0
	for _, x := range st.recent {
		if x == sum {
			n++
		}
	}
	return n >= cfg.repeats
}

// checkLoop is called from record for every event: it stops the run once the
// detector fires. Called with r.mu NOT held.
func (reg *Registry) checkLoop(r *run, e taskrunner.Event) {
	cfg := reg.loopCfg.Load()
	if cfg == nil || cfg.repeats <= 0 || e.Type != taskrunner.EventTypeToolCall {
		return
	}
	r.mu.Lock()
	if r.status != StatusRunning || r.loopDetected || !r.loop.noteToolEvent(cfg, e) {
		r.mu.Unlock()
		return
	}
	r.loopDetected = true
	if r.stopReason == "" || r.stopReason == "end_turn" {
		r.stopReason = StopReasonLoopDetected
	}
	cancel := r.cancel
	r.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// exchangeKey is one unordered parent/child task pair.
type exchangeKey struct{ lo, hi int64 }

type exchangeCounter struct {
	mu sync.Mutex
	n  map[exchangeKey]int
}

// SetMaxParentChildExchanges sets orchestration.maxParentChildExchanges
// (#1282): the most agent task_send exchanges one parent task and one of its
// child tasks may have in a tree. 0 (default) = no cap.
func (reg *Registry) SetMaxParentChildExchanges(n int) {
	if n < 0 {
		n = 0
	}
	reg.maxExchanges.Store(int64(n))
}

// ChargeExchange counts one agent send from task `from` to task `to` against
// the cap and refuses it once the pair has used it up. Only a send between a
// task and its direct parent or child counts; every other send, and any send
// while the cap is off, is free. The returned refund gives the exchange back
// when the send did not go through. The count is in memory: a daemon restart
// resets it.
func (reg *Registry) ChargeExchange(from, to int64) (refund func(), err error) {
	noop := func() {}
	limit := reg.maxExchanges.Load()
	if limit <= 0 || !reg.ToolOn(toolsets.SeatRules) || from == 0 || to == 0 || from == to {
		return noop, nil
	}
	parentOf := func(id int64) int64 {
		chain, err := reg.treeAncestorsOf(id)
		if err != nil || len(chain) < 2 {
			return 0
		}
		return chain[1]
	}
	if parentOf(to) != from && parentOf(from) != to {
		return noop, nil
	}
	key := exchangeKey{lo: min(from, to), hi: max(from, to)}
	c := &reg.exchanges
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.n == nil {
		c.n = make(map[exchangeKey]int)
	}
	if int64(c.n[key]) >= limit {
		return noop, fmt.Errorf("exchange cap reached: tasks #%d and #%d already exchanged %d messages in this tree (orchestration.maxParentChildExchanges); report to the Human instead of messaging again", from, to, limit)
	}
	c.n[key]++
	return func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		if c.n[key] > 0 {
			c.n[key]--
		}
	}, nil
}
