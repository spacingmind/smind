package main

import (
	"errors"
	"os"
	"path/filepath"

	"github.com/spacingmind/smind/internal/permpolicy"
)

// The lazy proxy's per-call check (#1283). Like the fast tools' checks it
// lives outside the mcp*.go files: it reads the policy file locally and never
// describes the rules to the agent.

// errLazyNotAllowed is what a proxied tool the policy wants asked about says.
var errLazyNotAllowed = errors.New("not allowed without asking: this tool needs a human's approval, which the lazy proxy cannot ask for")

// lazyToolCheck returns the check for a proxied MCP call, decided as a request
// for the tool's own name (mcp__<server>__<tool>). A deny refuses it, and so
// does an ask the permission floor or a policy rule gives; the plain ask
// nothing matched does not, since the lazy_call itself already went through
// the provider's permission gate.
func lazyToolCheck(root, smindHome, runID string) func(fullName string) error {
	home, _ := os.UserHomeDir()
	eng := permpolicy.NewEngine(permpolicy.Options{
		Path:      filepath.Join(smindHome, "steward", "policy.yaml"),
		Enabled:   fastPolicyEnabled,
		Home:      home,
		SmindHome: smindHome,
	})
	return func(fullName string) error {
		req := permpolicy.Request{Tool: fullName, Cwd: root, Worktree: root, RunID: runID}
		var d permpolicy.Decision
		if fastPolicyEnabled() {
			d = eng.Explain(req).Decision
		} else {
			d = permpolicy.Decide(eng.Fill(req), nil)
		}
		switch {
		case d.Action == permpolicy.ActionDeny:
			return errFastDenied
		case d.Action == permpolicy.ActionAsk && (d.FloorID != "" || d.RuleID != ""):
			return errLazyNotAllowed
		}
		return nil
	}
}
