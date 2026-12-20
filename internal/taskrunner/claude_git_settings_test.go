package taskrunner

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/spacingmind/smind/internal/config"
)

func decodeAskSettings(t *testing.T, raw string) map[string]any {
	t.Helper()
	var s map[string]any
	if err := json.Unmarshal([]byte(raw), &s); err != nil {
		t.Fatalf("settings %q: %v", raw, err)
	}
	return s
}

// TestClaudeSettings_AskRulesUnchanged: every mode but bypass gets exactly the
// always-ask rules under permissions.ask next to permissions.deny; bypass has
// no ask rules.
func TestClaudeSettings_AskRulesUnchanged(t *testing.T) {
	t.Parallel()
	want := ClaudeAlwaysAskRules()
	for _, mode := range []string{ClaudeModeAuto, ClaudeModeAcceptEdits, ClaudeModeDefault, ClaudeModePlan} {
		s := decodeAskSettings(t, claudeSettings(mode, t.TempDir(), nil))
		if _, ok := s["permissions"]; !ok {
			t.Fatalf("%s: top-level keys = %v, want permissions", mode, s)
		}
		perms, _ := s["permissions"].(map[string]any)
		if len(perms) != 2 || perms["deny"] == nil {
			t.Fatalf("%s: permissions keys = %v, want ask and deny (no allow)", mode, perms)
		}
		var got []string
		for _, v := range perms["ask"].([]any) {
			got = append(got, v.(string))
		}
		if !reflect.DeepEqual(got, append(append([]string(nil), want...), ClaudeHostFloorAskRules()...)) {
			t.Fatalf("%s: ask = %v, want the git rules then the host floor rules", mode, got)
		}
	}
	bypass := decodeAskSettings(t, claudeSettings(ClaudeModeBypass, t.TempDir(), nil))["permissions"].(map[string]any)
	if bypass["deny"] == nil {
		t.Fatalf("bypass permissions = %v, want deny", bypass)
	}
}

// TestClaudeSettings_BypassKeepsFloorAskRules: bypassPermissions carries no git
// ask rules (the Human's own choice) but still asks for the host floor: the
// daemon, the installed binary, and smind config.
func TestClaudeSettings_BypassKeepsFloorAskRules(t *testing.T) {
	t.Parallel()
	perms := decodeAskSettings(t, claudeSettings(ClaudeModeBypass, t.TempDir(), nil))["permissions"].(map[string]any)
	var got []string
	for _, v := range perms["ask"].([]any) {
		got = append(got, v.(string))
	}
	if !reflect.DeepEqual(got, ClaudeHostFloorAskRules()) {
		t.Fatalf("bypass ask = %v, want exactly the host floor rules", got)
	}
	for _, want := range []string{"Bash(smind stop:*)", "Bash(smind serve:*)", "Bash(launchctl:*)", "Edit(~/.local/bin/**)"} {
		found := false
		for _, g := range got {
			found = found || g == want
		}
		if !found {
			t.Errorf("bypass ask rules lack %q", want)
		}
	}
}

// TestClaudeAskRulesCoverEveryAlwaysAskClass is the drift test: each sample
// command is an always-ask class for the matcher, its rule ID has a CLI
// pattern entry, and every entry is exercised by a sample.
func TestClaudeAskRulesCoverEveryAlwaysAskClass(t *testing.T) {
	t.Parallel()
	samples := map[string]string{
		"git-push":             "git push origin main",
		"gh-pr-create":         "gh pr create --title x",
		"gh-pr-merge":          "gh pr merge 1",
		"git-reset-hard":       "git reset --hard HEAD",
		"git-branch-delete":    "git branch -D topic",
		"git-clean":            "git clean -fd",
		"git-checkout-discard": "git checkout -- f",
		"git-restore":          "git restore .",
		"git-stash-drop":       "git stash drop",
		"git-stash-clear":      "git stash clear",
		"git-commit-amend":     "git commit --amend",
	}
	inTable := map[string]bool{}
	for _, r := range claudeAskRules {
		inTable[r.ID] = true
	}
	for id, cmd := range samples {
		r := ClassifyGitCommand(cmd)
		if r == nil || r.Class != GitClassAlwaysAsk || r.ID != id {
			t.Fatalf("%q classifies as %+v, want always-ask %s", cmd, r, id)
		}
		if !inTable[id] {
			t.Fatalf("always-ask class %s has no claudeAskRules entry", id)
		}
	}
	for id := range inTable {
		if _, ok := samples[id]; !ok {
			t.Fatalf("claudeAskRules entry %s is not an always-ask class", id)
		}
	}
	rules := strings.Join(ClaudeAlwaysAskRules(), "\n")
	for _, p := range []string{"Bash(git push:*)", "Bash(*git * push*)", "Bash(*gh pr create*)", "Bash(*git reset*--hard*)", "Bash(*git commit*--amend*)"} {
		if !strings.Contains(rules, p) {
			t.Fatalf("rules missing %s:\n%s", p, rules)
		}
	}
}

// TestRunClaude_GitAskSettingsReachTheCLI (fakeclaude): the launch argv carries
// --settings with the rules in auto/acceptEdits, none in bypass, and the MCP
// config flags of the same launch are untouched.
func TestRunClaude_GitAskSettingsReachTheCLI(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		mode string
		want bool
	}{
		{ClaudeModeAuto, true},
		{ClaudeModeAcceptEdits, true},
		{"", true},
		{ClaudeModeBypass, true}, // deny rules only
	} {
		t.Run("mode="+tc.mode, func(t *testing.T) {
			t.Parallel()
			r, st, task := newClaudeMcpEnv(t)
			registerUserSmind(t, st)
			events := make(chan Event)
			errCh := make(chan error, 1)
			go func() {
				errCh <- r.RunPrompt(policyCtx(&McpPolicy{}), task.ID, task.ID, ProviderClaudeNative, "hi", denyAllDecider{}, PermissionSettings{Mode: tc.mode}, "", testClaudeModel, events)
			}()
			drainEvents(events)
			if err := <-errCh; err != nil {
				t.Fatalf("RunPrompt() error = %v", err)
			}
			data, err := os.ReadFile(filepath.Join(*task.WorktreePath, "args"))
			if err != nil {
				t.Fatal(err)
			}
			args := strings.Split(string(data), "\n")
			v, ok := flagValue(args, "--settings")
			if ok != tc.want {
				t.Fatalf("--settings present = %v, want %v (args %q)", ok, tc.want, args)
			}
			if ok {
				if v != claudeSettings(tc.mode, config.Dir(), nil) {
					t.Fatalf("--settings = %q, want %q", v, claudeSettings(tc.mode, config.Dir(), nil))
				}
				if strings.Count(string(data), "--settings") != 1 {
					t.Fatalf("--settings passed more than once: %q", args)
				}
			}
			// The MCP launch plumbing is preserved next to --settings.
			if !hasFlag(args, "--mcp-config") || !hasFlag(args, "--strict-mcp-config") {
				t.Fatalf("mcp flags lost: %q", args)
			}
		})
	}
}

func denyList(t *testing.T, settings string) []string {
	t.Helper()
	perms := decodeAskSettings(t, settings)["permissions"].(map[string]any)
	var out []string
	for _, v := range perms["deny"].([]any) {
		out = append(out, v.(string))
	}
	return out
}

func hasRule(rules []string, want string) bool {
	for _, r := range rules {
		if r == want {
			return true
		}
	}
	return false
}

// TestClaudeSettings_DenyRulesForSmindSecrets: Read/Edit/Write for each secret
// of THAT home, the plugin data dirs, and the Bash readers.
func TestClaudeSettings_DenyRulesForSmindSecrets(t *testing.T) {
	t.Parallel()
	home := "/srv/smind-home"
	for _, mode := range []string{ClaudeModeAuto, ClaudeModeDefault, ClaudeModeBypass} {
		rules := denyList(t, claudeSettings(mode, home, nil))
		for _, f := range []string{"token", "config.yaml", "relay-keypair.json", "smind.db", "smind.db-wal", "smind.db-shm"} {
			for _, tool := range []string{"Read", "Edit", "Write"} {
				if want := tool + "(//srv/smind-home/" + f + ")"; !hasRule(rules, want) {
					t.Fatalf("%s: missing %s in %v", mode, want, rules)
				}
			}
		}
		for _, want := range []string{
			"Read(//srv/smind-home/plugins/*/data/**)",
			"Bash(cat /srv/smind-home/token*)",
			"Bash(head /srv/smind-home/smind.db-wal*)",
			"Bash(base64 /srv/smind-home/config.yaml*)",
			"Bash(sqlite3 /srv/smind-home/smind.db*)",
		} {
			if !hasRule(rules, want) {
				t.Fatalf("%s: missing %s in %v", mode, want, rules)
			}
		}
	}
}

// TestClaudeSettings_DenyRules_DoNotCoverWorktrees: no rule is a prefix of, or
// a wildcard over, a path inside $SMIND_HOME/worktrees.
func TestClaudeSettings_DenyRules_DoNotCoverWorktrees(t *testing.T) {
	t.Parallel()
	home := "/srv/smind-home"
	wt := "/srv/smind-home/worktrees/1/task/src/main.go"
	for _, r := range denyList(t, claudeSettings(ClaudeModeAuto, home, nil)) {
		if _, arg, ok := strings.Cut(strings.TrimSuffix(r, ")"), "("); ok {
			arg = strings.TrimPrefix(arg, "/") // Read(//abs) -> /abs
			if i := strings.LastIndex(arg, " "); i >= 0 {
				arg = arg[i+1:] // Bash(cat /abs*) -> /abs*
			}
			if strings.Contains(arg, "worktrees") {
				t.Fatalf("rule %s mentions worktrees", r)
			}
			if ok, _ := filepath.Match(arg, wt); ok {
				t.Fatalf("rule %s matches worktree path %s", r, wt)
			}
			if p := strings.TrimSuffix(arg, "**"); p != arg && strings.HasPrefix(wt, p) {
				t.Fatalf("rule %s covers worktree path %s", r, wt)
			}
			if p := strings.TrimSuffix(arg, "*"); p != arg && strings.HasPrefix(wt, p) {
				t.Fatalf("rule %s covers worktree path %s", r, wt)
			}
		}
	}
}

// TestClaudeSettings_DenyRules_FollowSmindHomeOverride: two homes, two
// disjoint rule sets; and RunPrompt resolves SMIND_HOME at launch.
func TestClaudeSettings_DenyRules_FollowSmindHomeOverride(t *testing.T) {
	a := denyList(t, claudeSettings(ClaudeModeAuto, "/srv/home-a", nil))
	b := denyList(t, claudeSettings(ClaudeModeAuto, "/srv/home-b", nil))
	if !hasRule(a, "Read(//srv/home-a/token)") || hasRule(a, "Read(//srv/home-b/token)") {
		t.Fatalf("home-a rules wrong: %v", a)
	}
	if !hasRule(b, "Read(//srv/home-b/token)") || hasRule(b, "Read(//srv/home-a/token)") {
		t.Fatalf("home-b rules wrong: %v", b)
	}
	t.Setenv("SMIND_HOME", "/srv/home-c")
	if !hasRule(denyList(t, claudeSettings(ClaudeModeAuto, config.Dir(), nil)), "Read(//srv/home-c/token)") {
		t.Fatal("config.Dir() override not reflected")
	}
}

// TestClaudeSettings_CodeModeKillSwitch: the inline --settings always pins
// CLAUDE_CODE_EXPERIMENTAL_CODE_MODE=0 so seats never inherit a global Code
// Mode opt-in (issues #1105, #1224). The key is present in every mode.
func TestClaudeSettings_CodeModeKillSwitch(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"", ClaudeModeAuto, ClaudeModeAcceptEdits, ClaudeModeDefault, ClaudeModePlan, ClaudeModeBypass} {
		s := decodeAskSettings(t, claudeSettings(mode, t.TempDir(), nil))
		env, _ := s["env"].(map[string]any)
		if got, _ := env[claudeCodeModeEnv].(string); got != "0" {
			t.Fatalf("mode %q: %s = %q, want %q (settings=%v)", mode, claudeCodeModeEnv, got, "0", s)
		}
	}
}

// TestClaudeProfile_CodeModeDefault_ExplicitlyOff (issue #1105): even when the
// daemon process inherits CLAUDE_CODE_EXPERIMENTAL_CODE_MODE=1 from a user's
// global environment, a default claude-native run passes --settings with
// CLAUDE_CODE_EXPERIMENTAL_CODE_MODE=0 so Code Mode cannot silently activate.
func TestClaudeProfile_CodeModeDefault_ExplicitlyOff(t *testing.T) {
	t.Setenv(claudeCodeModeEnv, "1")
	r, st, task := newClaudeMcpEnv(t)
	registerUserSmind(t, st)
	events := make(chan Event)
	errCh := make(chan error, 1)
	go func() {
		errCh <- r.RunPrompt(policyCtx(&McpPolicy{}), task.ID, task.ID, ProviderClaudeNative, "hi", denyAllDecider{}, PermissionSettings{Mode: ClaudeModeAcceptEdits}, "", testClaudeModel, events)
	}()
	drainEvents(events)
	if err := <-errCh; err != nil {
		t.Fatalf("RunPrompt() error = %v", err)
	}
	data, err := os.ReadFile(filepath.Join(*task.WorktreePath, "args"))
	if err != nil {
		t.Fatal(err)
	}
	v, ok := flagValue(strings.Split(string(data), "\n"), "--settings")
	if !ok {
		t.Fatalf("missing --settings flag in args %q", string(data))
	}
	s := decodeAskSettings(t, v)
	env, _ := s["env"].(map[string]any)
	if got, _ := env[claudeCodeModeEnv].(string); got != "0" {
		t.Fatalf("--settings env[%s] = %q, want %q (settings=%v)", claudeCodeModeEnv, got, "0", s)
	}
}

// TestClaudeSettings_InstallPatternsAskInEveryMode: each host-touching install
// pattern asks in every mode, bypass included (#1381).
func TestClaudeSettings_InstallPatternsAskInEveryMode(t *testing.T) {
	t.Parallel()
	patterns := []string{
		"playwright install", "npx playwright install", "bunx playwright install",
		"npm install -g", "npm i -g", "pnpm add -g", "bun add -g",
		"brew install", "brew upgrade", "pip install", "pip3 install", "pipx install",
		"go install", "cargo install", "uv tool install",
	}
	for _, mode := range []string{ClaudeModeAuto, ClaudeModeAcceptEdits, ClaudeModeDefault, ClaudeModePlan, ClaudeModeBypass} {
		perms := decodeAskSettings(t, claudeSettings(mode, t.TempDir(), nil))["permissions"].(map[string]any)
		have := map[string]bool{}
		for _, v := range perms["ask"].([]any) {
			have[v.(string)] = true
		}
		for _, w := range patterns {
			for _, rule := range []string{"Bash(" + w + ":*)", "Bash(*" + w + "*)"} {
				if !have[rule] {
					t.Errorf("%s: ask rules lack %q", mode, rule)
				}
			}
		}
	}
}

// TestClaudeSettings_WorktreeBunInstallNotAsked: in-worktree installs and an
// ordinary command are not caught by any install rule.
func TestClaudeSettings_WorktreeBunInstallNotAsked(t *testing.T) {
	t.Parallel()
	for _, rule := range ClaudeHostFloorAskRules() {
		for _, bad := range []string{"bun install", "npm ci", "go test", "bun run test"} {
			if strings.Contains(rule, bad) {
				t.Errorf("rule %q would ask for %q", rule, bad)
			}
		}
	}
}
