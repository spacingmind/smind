package main

import (
	"errors"
	"os"
	"path/filepath"

	"github.com/spacingmind/smind/internal/config"
	"github.com/spacingmind/smind/internal/permpolicy"
)

// The fast tools child's per-path check (#1296). It lives outside the mcp*.go
// files on purpose: it reads the policy file locally to refuse a path, and
// never exposes the rules, a rule id or a policy daemon method to the agent.

// errFastDenied is what a refused path says; the floor or rule id is left out
// so a refusal does not describe the policy to the agent.
var errFastDenied = errors.New("refused by the permission policy")

// fastPolicyEnabled reports whether the policy file's rules apply
// (steward.policy.enabled), read on every call like the daemon does. A test
// replaces it.
var fastPolicyEnabled = func() bool {
	cfg, err := config.Load()
	return err == nil && cfg.Steward.Policy.Enabled
}

// errFastNotAllowed is what a check command nothing allows says: fast_check
// runs only what the policy file allows without asking.
var errFastNotAllowed = errors.New("not allowed without asking: run it with your own shell tool instead")

// fastCommandCheck returns fast_check's per-command check (#1653): the command
// is decided as a Bash request in the worktree, and only an allow runs it. A
// deny or an ask (which includes every command while the policy is off, since
// nothing then allows a command) refuses it.
func fastCommandCheck(root, smindHome, runID string) func(command string) error {
	home, _ := os.UserHomeDir()
	eng := permpolicy.NewEngine(permpolicy.Options{
		Path:      filepath.Join(smindHome, "steward", "policy.yaml"),
		Enabled:   fastPolicyEnabled,
		Home:      home,
		SmindHome: smindHome,
	})
	return func(command string) error {
		req := permpolicy.Request{Tool: "Bash", Command: command, Cwd: root, Worktree: root, RunID: runID}
		var d permpolicy.Decision
		if fastPolicyEnabled() {
			d = eng.Explain(req).Decision
		} else {
			d = permpolicy.Decide(eng.Fill(req), nil)
		}
		switch d.Action {
		case permpolicy.ActionAllow:
			return nil
		case permpolicy.ActionDeny:
			return errFastDenied
		default:
			return errFastNotAllowed
		}
	}
}

// fastEditCheck returns fast_edit's per-path check (#1654): the path is
// decided as an Edit request in the worktree. A deny refuses it, and so does
// an ask the permission floor or a policy rule gives; the plain ask nothing
// matched does not, since the fast_edit call itself already went through the
// provider's permission gate.
func fastEditCheck(root, smindHome, runID string) func(abs string) error {
	home, _ := os.UserHomeDir()
	eng := permpolicy.NewEngine(permpolicy.Options{
		Path:      filepath.Join(smindHome, "steward", "policy.yaml"),
		Enabled:   fastPolicyEnabled,
		Home:      home,
		SmindHome: smindHome,
	})
	return func(abs string) error {
		req := permpolicy.Request{Tool: "Edit", Paths: []string{abs}, Cwd: root, Worktree: root, RunID: runID}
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
			return errFastNotAllowedEdit
		}
		return nil
	}
}

// errFastNotAllowedEdit is what a path the policy wants asked about says.
var errFastNotAllowedEdit = errors.New("not allowed without asking: edit it with your own edit tool instead")

// fastPolicyCheck returns the per-path check: the permission floor always,
// plus the policy file's rules when the policy is on. Only a deny refuses;
// fast tools read, so an ask or no answer is not a reason to stop. The file
// is re-read when it changes, so a human edit applies to the next call.
func fastPolicyCheck(root, smindHome, runID string) func(abs string) error {
	home, _ := os.UserHomeDir()
	eng := permpolicy.NewEngine(permpolicy.Options{
		Path:      filepath.Join(smindHome, "steward", "policy.yaml"),
		Enabled:   fastPolicyEnabled,
		Home:      home,
		SmindHome: smindHome,
	})
	return func(abs string) error {
		req := permpolicy.Request{Tool: "Read", Paths: []string{abs}, Cwd: root, Worktree: root, RunID: runID}
		var d permpolicy.Decision
		if fastPolicyEnabled() {
			d = eng.Explain(req).Decision
		} else {
			d = permpolicy.Decide(eng.Fill(req), nil)
		}
		if d.Action == permpolicy.ActionDeny {
			return errFastDenied
		}
		return nil
	}
}
