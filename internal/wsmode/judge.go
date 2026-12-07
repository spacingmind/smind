package wsmode

import "context"

// ScopeJudge is the daemon's built-in Steward judgement: the Approver only
// calls it for a request StewardScope already placed inside the task worktree,
// away from every floor and Human-only scope, so it allows and says why in one
// line. A model-backed seat plugs in behind the same Judge interface and may
// also deny on the brief.
func ScopeJudge(_ context.Context, in JudgeInput) (Verdict, error) {
	what := in.Summary
	if what == "" {
		what = in.Request.Tool
	}
	return Verdict{Allow: true, Reason: "stays inside the task worktree and no floor or Human-only scope applies: " + oneLine(what)}, nil
}
