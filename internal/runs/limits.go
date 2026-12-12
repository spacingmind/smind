package runs

import (
	"strings"
	"time"

	"github.com/spacingmind/smind/internal/profiles"
	"github.com/spacingmind/smind/internal/providers"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner"
)

// limits.go -- the per-profile per-run limits of ADR-0027 R5 (#1068): the
// wire shape a run payload reports (what was capped, and which of those
// this provider cannot enforce), and the daemon-side budget stop for
// providers with no budget flag (GLM and every ACP agent except Claude).

// RunLimits is the limit contract of one run (#1068), additive on the run
// payload: nil when the profile set no limit, so an old client loses
// nothing. MaxConcurrentRuns is not here: it caps the CALLER's subtree,
// not this run, and is reported on the profile payload instead.
type RunLimits struct {
	// MaxTurns caps this run's turns; 0 (omitted) = no cap. It is never
	// enforced on codex-native (see NotEnforced).
	MaxTurns int64 `json:"maxTurns,omitempty"`
	// BudgetUSD caps this run's reported spend; nil (omitted) = no cap.
	// Claude enforces it with the CLI's own flag; everywhere else the
	// daemon stops the run at the first usage event whose reported cost
	// exceeds it -- and reports budget_usd in NotEnforced when the run
	// finished without ever reporting a cost (never estimated, ADR-0020).
	BudgetUSD *float64 `json:"budgetUsd,omitempty"`
	// NotEnforced names the caps this provider cannot enforce, so nothing
	// is ever faked: "max_turns" (codex-native) and "budget_usd" (a
	// finished non-Claude run that reported no cost).
	NotEnforced []string `json:"notEnforced,omitempty"`
}

// The NotEnforced vocabulary (#1068).
const (
	NotEnforcedMaxTurns = "max_turns"
	NotEnforcedBudget   = "budget_usd"
)

// StopReasonBudgetExceeded is the stop reason of a run the daemon ended at
// the next usage event whose reported cost exceeded the profile's budget
// (#1068): the run ends done (the agent process was cut off cleanly), and
// the disposition reads needs-continue (it is already in
// needsContinueStopReasons) -- raise the budget and "continue".
const StopReasonBudgetExceeded = "budget_exceeded"

// runLimitsOf builds the immutable RunLimits one run carries from its
// profile, or nil when the profile set nothing (the exact legacy shape).
func runLimitsOf(p store.AgentProfile) *RunLimits {
	if p.MaxTurns == nil && p.BudgetUSD == nil {
		return nil
	}
	l := &RunLimits{}
	if p.MaxTurns != nil {
		l.MaxTurns = *p.MaxTurns
	}
	if p.BudgetUSD != nil {
		v := *p.BudgetUSD
		l.BudgetUSD = &v
	}
	return l
}

// notEnforced computes the honest per-run "not enforced" list at read time
// (#1068, ADR-0027 §3's "reported, never faked"):
//   - max_turns on codex-native: the CLI has no per-run turn flag smind can
//     pass, so the cap is reported, not faked;
//   - budget_usd on a finished non-Claude run whose budget never fired
//     because no usage event carried a cost (cost nil: unreported usage is
//     never estimated, ADR-0020). A Claude budget is the CLI's own flag, so
//     it is enforced even when the run reports no cost.
func (l *RunLimits) notEnforced(provider taskrunner.Provider, status Status, cost *float64) []string {
	if l == nil {
		return nil
	}
	kind, known := providers.Default().Get(string(provider))
	var out []string
	if l.MaxTurns > 0 && known && kind.Runner == providers.RunnerCodex {
		out = append(out, NotEnforcedMaxTurns)
	}
	if l.BudgetUSD != nil && status != StatusRunning && known && kind.Runner != providers.RunnerClaude && cost == nil {
		out = append(out, NotEnforcedBudget)
	}
	return out
}

// checkRunBudget is the daemon-side budget stop (#1068): called from the
// run's event forwarder on every usage event. A reported cost over the
// profile budget stops the run with StopReasonBudgetExceeded (status done
// via finish's budget rule, disposition needs-continue). An event with no
// reported cost never stops anything -- unreported usage is never
// estimated (ADR-0020). Budget 0 (unset) never stops.
func (reg *Registry) checkRunBudget(r *run, u *taskrunner.Usage) {
	if u == nil || u.CostUSD == nil {
		return
	}
	r.mu.Lock()
	var budget float64
	if r.limits != nil && r.limits.BudgetUSD != nil {
		budget = *r.limits.BudgetUSD
	}
	if budget <= 0 || r.status != StatusRunning || r.budgetExceeded || *u.CostUSD <= budget {
		r.mu.Unlock()
		return
	}
	r.budgetExceeded = true
	if r.stopReason == "" || r.stopReason == "end_turn" {
		r.stopReason = StopReasonBudgetExceeded
	}
	cancel := r.cancel
	r.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// writeScopeOverlap returns the advisory warning lines for starting a run
// with scope in a tree whose live runs already hold overlapping scopes
// (#1068, R8). A warning is never a rejection; a race between two
// concurrent starts may let both warn or neither, which the advisory
// contract accepts.
func (reg *Registry) writeScopeOverlap(taskID int64, scope []string) []string {
	if len(scope) == 0 {
		return nil
	}
	root, err := reg.treeRootOf(taskID)
	if err != nil {
		return nil
	}
	reg.mu.Lock()
	overlapping := make([]string, 0, 2)
	for _, existing := range reg.runs {
		if existing.treeRoot != root || existing.taskID == taskID || len(existing.writeScope) == 0 {
			continue
		}
		existing.mu.Lock()
		running := existing.status == StatusRunning
		existing.mu.Unlock()
		if !running {
			continue
		}
		if shared := overlapPaths(scope, existing.writeScope); len(shared) > 0 {
			overlapping = append(overlapping, strings.Join(shared, ", "))
		}
	}
	reg.mu.Unlock()
	if len(overlapping) == 0 {
		return nil
	}
	return []string{"write scope overlaps a live run in this tree: " + strings.Join(overlapping, "; ")}
}

// overlapPaths returns the paths of a and b that overlap by prefix
// semantics: one equals the other, or is a directory prefix of it.
func overlapPaths(a, b []string) []string {
	var shared []string
	for _, x := range a {
		for _, y := range b {
			if x == y || strings.HasPrefix(x, y+"/") || strings.HasPrefix(y, x+"/") {
				shared = append(shared, x)
				break
			}
		}
	}
	return shared
}

// handoffSummaryOf copies a stored handoff row to its wire shape, with the
// review attached when one was recorded.
func handoffSummaryOf(h store.RunHandoff) *RunHandoff {
	out := &RunHandoff{
		Outcome:        h.Outcome,
		Summary:        h.Summary,
		Candidate:      h.Candidate,
		Verification:   h.Verify,
		ResidualRisk:   h.ResidualRisk,
		Ownership:      h.Ownership,
		Evidence:       h.Evidence,
		Consequence:    h.Consequence,
		DecisionNeeded: h.DecisionNeeded,
		OpenQuestions:  h.OpenQuestions,
		SubmittedAt:    h.SubmittedAt,
	}
	if h.ReviewOutcome != "" {
		out.Review = &HandoffReview{Outcome: h.ReviewOutcome, Reason: h.ReviewReason, At: h.ReviewedAt}
	}
	return out
}

// RunHandoff is the wire shape of a run's structured handoff (#1068),
// additive on the run payload. The three signal fields are empty for a
// delivered outcome.
type RunHandoff struct {
	Outcome        string                    `json:"outcome"`
	Summary        string                    `json:"summary"`
	Candidate      store.HandoffCandidate    `json:"candidate"`
	Verification   store.HandoffVerification `json:"verification"`
	ResidualRisk   string                    `json:"residualRisk"`
	Ownership      string                    `json:"ownership"`
	Evidence       string                    `json:"evidence,omitempty"`
	Consequence    string                    `json:"consequence,omitempty"`
	DecisionNeeded string                    `json:"decisionNeeded,omitempty"`
	OpenQuestions  []string                  `json:"openQuestions,omitempty"`
	SubmittedAt    time.Time                 `json:"submittedAt"`
	// Review is the Lead's accepted/rejected record (handoff_review): a
	// report on the work with no permission effect. nil until recorded.
	Review *HandoffReview `json:"review,omitempty"`
}

// HandoffReview is the Lead's recorded review of a handoff.
type HandoffReview struct {
	Outcome string     `json:"outcome"` // accepted | rejected
	Reason  string     `json:"reason"`
	At      *time.Time `json:"at,omitempty"`
}

// profileContract resolves a run's per-run limits, its contract-run flag and
// its stuck-after (E6, #1275) from the profile the run was launched with
// (#1068): (nil, false, 0) for no profile, a missing profile (deleted:
// history, never a contract), or a profile that sets nothing -- the exact
// legacy shape. A store error fails closed (the run starts, as today, with no
// limits).
func (reg *Registry) profileContract(profileID int64) (*RunLimits, bool, time.Duration, error) {
	if profileID == 0 {
		return nil, false, 0, nil
	}
	p, err := reg.st.GetAgentProfile(profileID)
	if err != nil {
		return nil, false, 0, nil
	}
	fallback := time.Duration(reg.noProgressNanos.Load())
	return runLimitsOf(p), profileHasContract(p), profiles.StuckAfter(p, fallback), nil
}

// SubmitHandoff stores a validated handoff for its own run (#1066 R6,
// #1068) and flips the in-memory flag the disposition reads. The row is
// written even when the run is no longer in memory (history).
func (reg *Registry) SubmitHandoff(h store.RunHandoff) error {
	if err := reg.st.UpsertRunHandoff(h); err != nil {
		return err
	}
	reg.mu.Lock()
	r, ok := reg.runs[h.RunID]
	reg.mu.Unlock()
	if ok {
		r.mu.Lock()
		r.hasHandoff = true
		r.handoff = handoffSummaryOf(h)
		r.mu.Unlock()
	}
	return nil
}

// ReviewHandoff records the Lead's accepted/rejected plus its reason on the
// run's handoff row (#1068) and mirrors it onto the in-memory copy when
// the run is still held. A review is a report, never a permission.
func (reg *Registry) ReviewHandoff(runID, outcome, reason string, at time.Time) error {
	if err := reg.st.SetRunHandoffReview(runID, outcome, reason, at); err != nil {
		return err
	}
	reg.mu.Lock()
	r, ok := reg.runs[runID]
	reg.mu.Unlock()
	if ok {
		r.mu.Lock()
		if r.handoff != nil {
			at := at
			r.handoff.Review = &HandoffReview{Outcome: outcome, Reason: reason, At: &at}
		}
		r.mu.Unlock()
	}
	return nil
}

// runHandoffView returns the run's handoff as the wire shape, for the
// in-memory status path (nil when none was submitted in this process).
func (r *run) runHandoffView() *RunHandoff {
	if !r.hasHandoff || r.handoff == nil {
		return nil
	}
	out := *r.handoff
	return &out
}
