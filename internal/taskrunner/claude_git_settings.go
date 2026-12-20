package taskrunner

import (
	"encoding/json"

	"github.com/spacingmind/smind/internal/secretdeny"
)

// claudeCodeModeEnv is Claude Code's experimental Code Mode opt-in switch.
// Claude Code treats a "0" in any layer (shell env, ~/.claude/settings.json,
// --settings, or managed settings) as a hard off switch even if another layer
// sets "1". smind pins it to "0" on every Claude launch until Code Mode is
// supported and verified on the Agent SDK stream-json path (issues #1105, #1224).
const claudeCodeModeEnv = "CLAUDE_CODE_EXPERIMENTAL_CODE_MODE"

// claudeSettings returns the inline --settings JSON for a claude-native run:
// permissions.deny for smind's own secrets under home (every mode: the CLI
// enforces deny rules in bypassPermissions too), permissions.ask for the host
// floor in every mode (ClaudeHostFloorAskRules), and, except in
// bypassPermissions (the Human's own per-run choice, ADR-0019), permissions.ask making the Claude CLI itself ask before every always-ask
// git/gh operation. The rules
// ride only on this run's command line: no settings file is written. The CLI
// applies `ask` rules in auto and acceptEdits too, where it would otherwise
// run `git push` silently (auto) or by its own allow logic, and routes the ask
// through --permission-prompt-tool to the permission decider, which annotates
// the card (gitrules.go).
//
// It also pins CLAUDE_CODE_EXPERIMENTAL_CODE_MODE=0 so a seat never inherits a
// user's global Code Mode opt-in (issues #1105, #1224); smind's claude-native
// path is not validated against Code Mode.
//
// Limit: --settings is fixed when the CLI starts. A live switch into
// bypassPermissions (SetPermissionMode) keeps asking for these operations
// until the next turn respawns the CLI (the CLI applies ask rules in bypass
// too), and a live switch out of bypass has no rules until the next turn; the
// decider still annotates whatever the CLI does escalate.
func claudeSettings(mode, home string, secretEnvNames []string) string {
	perms := map[string]any{"deny": append(secretdeny.Rules(home), secretdeny.EnvRules(home, secretEnvNames)...)}
	// The host floor (#1259) asks in EVERY mode, bypassPermissions included:
	// the CLI escalates these to the permission decider, which never
	// auto-approves them.
	ask := []string(nil)
	if mode != ClaudeModeBypass {
		ask = ClaudeAlwaysAskRules()
	}
	perms["ask"] = append(ask, ClaudeHostFloorAskRules()...)
	b, err := json.Marshal(map[string]any{
		"permissions": perms,
		"env":         map[string]string{claudeCodeModeEnv: "0"},
	})
	if err != nil {
		return ""
	}
	return string(b)
}

// hostInstallPatterns are the command prefixes that install tools on the host.
var hostInstallPatterns = []string{
	"playwright install", "npx playwright install", "bunx playwright install",
	"npm install -g", "npm i -g", "pnpm add -g", "bun add -g",
	"brew install", "brew upgrade", "pip install", "pip3 install", "pipx install",
	"go install", "cargo install", "uv tool install",
}

// ClaudeHostFloorAskRules are the `permissions.ask` patterns for what a task
// may never do to the host without the Human (#1259): stop, start or replace
// the daemon, kill processes, replace the installed binary, install tools on
// the host (#1381), and change smind
// config, profiles, grants or policy. They are sent in every mode, bypass
// included. They are the CLI-side half; the permission decider and the policy
// floor (internal/permpolicy) judge what the CLI escalates.
func ClaudeHostFloorAskRules() []string {
	var out []string
	for _, w := range []string{
		"smind stop", "smind serve", "smind restart", "smind start", "smind uninstall", "smind update",
		"smind upgrade", "smind set-password", "smind config set", "smind config reload",
		"smind profile create", "smind profile update", "smind profile rm", "smind profile delete",
		"smind profile seed", "smind permission", "smind policy init", "smind policy set",
		"smind workspace policy",
	} {
		out = append(out, "Bash("+w+":*)", "Bash(*"+w+"*)")
	}
	for _, c := range []string{"launchctl", "kill", "pkill", "killall", "systemctl"} {
		out = append(out, "Bash("+c+":*)", "Bash(*"+c+" *)")
	}
	// Host-touching installs (#1381): they write outside the task worktree
	// (browser caches, global prefixes, GOBIN, ~/.cargo). In-worktree installs
	// (`bun install`, `npm ci`) are not listed.
	for _, w := range hostInstallPatterns {
		out = append(out, "Bash("+w+":*)", "Bash(*"+w+"*)")
	}
	out = append(out, "Bash(*/.local/bin/*)", "Edit(~/.local/bin/**)", "Edit(~/.smind/**)")
	return out
}
