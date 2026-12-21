package main

import (
	"errors"
	"os"
	"path/filepath"

	"github.com/spacingmind/smind/internal/permpolicy"
)

// The smind-code child's per-call policy checks (#1695). Like fast_policy.go
// and lazy_policy.go, this lives outside mcp*.go so policy loading never
// exposes rules, rule IDs, or daemon policy methods to the agent.

// errCodeDenied is the generic policy refusal returned to scripts: it never
// reveals floor IDs, rule IDs, or policy text.
var errCodeDenied = errors.New("refused by the permission policy")

// codePolicyEnabled reports whether the policy file's rules apply
// (steward.policy.enabled). Tests may replace it.
var codePolicyEnabled = func() bool {
	return fastPolicyEnabled()
}

func newCodePolicyEngine(smindHome string) *permpolicy.Engine {
	home, _ := os.UserHomeDir()
	return permpolicy.NewEngine(permpolicy.Options{
		Path:      filepath.Join(smindHome, "steward", "policy.yaml"),
		Enabled:   codePolicyEnabled,
		Home:      home,
		SmindHome: smindHome,
	})
}

func decideCodePolicy(eng *permpolicy.Engine, req permpolicy.Request) permpolicy.Decision {
	if codePolicyEnabled() {
		return eng.Explain(req).Decision
	}
	return permpolicy.Decide(eng.Fill(req), nil)
}

func canonicalCodeRoot(root string) string {
	if abs, err := filepath.Abs(root); err == nil {
		root = abs
	}
	if real, err := filepath.EvalSymlinks(root); err == nil {
		root = real
	}
	return filepath.Clean(root)
}

// codeReadCheck decides whether a resolved path inside the worktree may be
// read by search/read/outline/list. Only a deny refuses (the floor always
// applies, plus policy deny rules when enabled).
func codeReadCheck(root, smindHome, runID string) func(abs string) error {
	root = canonicalCodeRoot(root)
	eng := newCodePolicyEngine(smindHome)
	return func(abs string) error {
		d := decideCodePolicy(eng, permpolicy.Request{
			Tool: "Read", Paths: []string{abs}, Cwd: root, Worktree: root, RunID: runID,
		})
		if d.Action == permpolicy.ActionDeny {
			return errCodeDenied
		}
		return nil
	}
}

// codeEditCheck decides whether a resolved path inside the worktree may be
// written by edit(). A deny refuses it, and so does an ask triggered by the
// permission floor or an explicit policy rule; a plain unmatched ask passes
// since code_run itself went through the provider's permission gate.
func codeEditCheck(root, smindHome, runID string) func(abs string) error {
	root = canonicalCodeRoot(root)
	eng := newCodePolicyEngine(smindHome)
	return func(abs string) error {
		d := decideCodePolicy(eng, permpolicy.Request{
			Tool: "Edit", Paths: []string{abs}, Cwd: root, Worktree: root, RunID: runID,
		})
		switch {
		case d.Action == permpolicy.ActionDeny:
			return errCodeDenied
		case d.Action == permpolicy.ActionAsk && (d.FloorID != "" || d.RuleID != ""):
			return errCodeDenied
		}
		return nil
	}
}

// codeCommandCheck decides whether check() may run a shell command in the
// worktree as a Bash request. Only an explicit allow runs it; deny or ask
// (including all commands when the policy is off) is refused with a generic
// error.
func codeCommandCheck(root, smindHome, runID string) func(command string) error {
	root = canonicalCodeRoot(root)
	eng := newCodePolicyEngine(smindHome)
	return func(command string) error {
		d := decideCodePolicy(eng, permpolicy.Request{
			Tool: "Bash", Command: command, Cwd: root, Worktree: root, RunID: runID,
		})
		if d.Action == permpolicy.ActionAllow {
			return nil
		}
		return errCodeDenied
	}
}
