package runs

import (
	"fmt"
	"sync"

	"github.com/spacingmind/smind/internal/providers"
	"github.com/spacingmind/smind/internal/taskrunner"
)

// MaxPolicyDeniesPerRule is how many times one policy rule (a floor id or a
// standing rule id) may deny a tool call in ONE run before the run is
// cancelled with that rule in its end cause (#1505). Below it, a deny is an
// ordinary tool-denied answer: the agent is told the rule and the reason and
// picks another way. The deny itself never changes: the command does not run.
const MaxPolicyDeniesPerRule = 3

// policyDenyState is a run's policy-deny bookkeeping. Guarded by mu.
type policyDenyState struct {
	mu     sync.Mutex
	counts map[string]int
	// last is the most recent unconsumed deny: set by the decider, consumed
	// when the turn ends.
	last *policyDeny
	// capped retains the first rule to reach the limit for the entire run.
	capped *policyDeny
}

type policyDeny struct {
	rule   string
	reason string
	count  int
}

// noteDeny counts one deny of rule and remembers it as the latest.
func (s *policyDenyState) noteDeny(rule, reason string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.counts == nil {
		s.counts = map[string]int{}
	}
	s.counts[rule]++
	s.last = &policyDeny{rule: rule, reason: reason, count: s.counts[rule]}
	if s.capped == nil && s.last.count >= MaxPolicyDeniesPerRule {
		s.capped = s.last
	}
}

// take returns and clears the latest deny (nil when none).
func (s *policyDenyState) take() *policyDeny {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.capped != nil {
		return s.capped
	}
	d := s.last
	s.last = nil
	return d
}

// ContinuesAfterPolicyDeny reports whether a run of this runner keeps going
// after a policy deny by being resumed. ACP agents such as OpenCode end the
// turn with stop reason "cancelled" when a permission is rejected, so smind
// resumes the chat with a message naming the rule. claude-native already
// returns the deny message to the model as a tool result and keeps working;
// codex declines and keeps working; grok keeps its previous behaviour (no
// resume is attempted: it is not known to cancel on a deny).
func ContinuesAfterPolicyDeny(runner providers.Runner) bool {
	return runner == providers.RunnerACP
}

// denyContinueMessage is the prompt that resumes a turn a deny cut short.
func denyContinueMessage(d *policyDeny) string {
	return fmt.Sprintf("Your last tool call was NOT run: it was denied by policy rule %s (%s). The rule is not negotiable and the same call will be denied again. Do not retry it; pick another way to reach the goal and continue the task.", d.rule, d.reason)
}

// denyContinuePrompt repeats the task context on every continuation. Resume
// capability alone is insufficient: even a supported session load can fail
// and the runner then starts a fresh session. Keep the original delivered
// prompt (including seeds) stable rather than nesting earlier warnings.
func (r *run) denyContinuePrompt(original, warning string) string {
	r.mu.Lock()
	latest := ""
	for i := len(r.history) - 1; i >= 0; i-- {
		e := r.history[i]
		if e.Type == taskrunner.EventTypeUserMessage ||
			(e.Type == taskrunner.EventTypeUserSteer && e.Steer != nil &&
				(e.Steer.State == steerStateSent || e.Steer.State == steerStateEchoed)) {
			latest = e.Text
			break
		}
	}
	r.mu.Unlock()
	msg := "Original task context:\n" + original
	if latest != "" && latest != r.prompt && latest != original {
		msg += "\n\nLast user message:\n" + latest
	}
	return msg + "\n\n" + warning
}

// denyCapError is the end cause of a run cancelled by repeated denies.
func denyCapError(d *policyDeny) error {
	return fmt.Errorf("cancelled: policy rule %s denied %d tool calls in this run (limit %d): %s", d.rule, d.count, MaxPolicyDeniesPerRule, d.reason)
}

// runnerKind is the runner type of the run's provider.
func (r *run) runnerKind() providers.Runner {
	if r.runner != nil {
		if spec, ok := r.runner.ProviderSpecFor(r.provider); ok {
			return spec.Runner
		}
	}
	if spec, ok := providers.Default().Get(string(r.provider)); ok {
		return spec.Runner
	}
	return ""
}

// onCancelledDone is called for a turn that ended with stop reason
// "cancelled". It reports what drive should do: resume (msg set), end the run
// with capErr, or neither (the old behaviour: the run ends as the provider
// said).
func (r *run) onCancelledDone() (resume string, capErr error) {
	d := r.denies.take()
	if d == nil || !ContinuesAfterPolicyDeny(r.runnerKind()) {
		return "", nil
	}
	r.mu.Lock()
	stopped := r.stopRequested
	r.mu.Unlock()
	if stopped || r.ctx.Err() != nil {
		return "", nil
	}
	if d.count >= MaxPolicyDeniesPerRule {
		return "", denyCapError(d)
	}
	return denyContinueMessage(d), nil
}
