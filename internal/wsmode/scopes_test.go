package wsmode

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/spacingmind/smind/internal/automation"
	"github.com/spacingmind/smind/internal/permpolicy"
	"github.com/spacingmind/smind/internal/store"
)

func scopeStore(t *testing.T) (*store.Store, int64, string) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "smind.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	wt := t.TempDir()
	ws, err := st.CreateWorkspace(store.Workspace{Path: wt, Title: "w"})
	if err != nil {
		t.Fatal(err)
	}
	return st, ws.ID, wt
}

func decide(t *testing.T, pol *permpolicy.Policy, seat, tool, cmd, wt string, paths ...string) permpolicy.Action {
	t.Helper()
	return permpolicy.Decide(permpolicy.Request{Tool: tool, Command: cmd, Paths: paths, Worktree: wt, Cwd: wt,
		Seat: seat, TaskBranch: "task-b", Home: "/h", SmindHome: "/h/.smind"}, pol).Action
}

// The defaults, turned into rules, load as a policy file and decide a request
// table the same as the policy a person would write by hand.
func TestOnboarding_Scopes_GenerateEquivalentPolicy(t *testing.T) {
	t.Parallel()
	scopes := map[string]string{}
	for _, sc := range Scopes() {
		scopes[sc.ID] = sc.Default(Steward)
	}
	gen, err := RulesYAML(Rules(scopes))
	if err != nil {
		t.Fatal(err)
	}
	pol, err := permpolicy.Load([]byte(gen))
	if err != nil {
		t.Fatalf("generated rules do not load: %v\n%s", err, gen)
	}
	// The round trip is lossless: what the summary shows is what the engine reads.
	if !reflect.DeepEqual(len(pol.Rules), len(Rules(scopes))) {
		t.Fatalf("round trip lost rules: %d vs %d", len(pol.Rules), len(Rules(scopes)))
	}
	hand, err := permpolicy.Load([]byte(`version: 1
rules:
  - {id: g-status, action: allow, why: "read", match: {seats: [lead, peer], tool: Bash, command: {argv0: git, subcommand: status}, paths: {within: ["{worktree}"]}}}
  - {id: g-test, action: allow, why: "run", match: {seats: [lead, peer], tool: Bash, command: {argv0: go, subcommand: test, args: {deny_flags: ["-exec"]}}, paths: {within: ["{worktree}"]}}}
  - {id: g-commit, action: allow, why: "commit", match: {seats: [lead, peer], tool: Bash, command: {argv0: git, subcommand: commit, args: {deny_flags: ["--amend"]}}, paths: {within: ["{worktree}"]}}}
  - {id: g-push, action: allow, why: "push", match: {seats: [lead, peer], tool: Bash, command: {argv0: git, subcommand: push, args: {allow_only: [origin, "{taskBranch}"], deny_flags: ["--force", "-f"]}}, paths: {within: ["{worktree}"]}}}
  - {id: g-edit, action: allow, why: "edit", match: {seats: [lead, peer], tool: Edit, paths: {within: ["{worktree}"]}}}
  - {id: g-curl, action: ask, why: "network", match: {tool: Bash, command: {argv0: curl}}}
  - {id: g-docker, action: ask, why: "infra", match: {tool: Bash, command: {argv0: docker}}}
`))
	if err != nil {
		t.Fatal(err)
	}
	wt := t.TempDir()
	cases := []struct {
		seat, tool, cmd string
		paths           []string
	}{
		{"lead", "Bash", "git status", nil},
		{"lead-agy", "Bash", "go test ./internal/x", nil},
		{"peer-oc-beam", "Bash", `git commit -m "x"`, nil},
		{"lead", "Bash", `git commit --amend -m "x"`, nil},
		{"lead", "Bash", "git push origin task-b", nil},
		{"lead", "Bash", "git push origin other", nil},
		{"lead", "Bash", "git push --force origin task-b", nil},
		{"lead", "Edit", "", []string{filepath.Join(wt, "a.go")}},
		{"lead", "Edit", "", []string{"/etc/hosts"}},
		{"lead", "Bash", "curl https://example.com", nil},
		{"lead", "Bash", "docker ps", nil},
		{"other", "Bash", "git status", nil},
		{"lead", "Bash", "git stash", nil},
	}
	for _, c := range cases {
		g := decide(t, pol, c.seat, c.tool, c.cmd, wt, c.paths...)
		h := decide(t, hand, c.seat, c.tool, c.cmd, wt, c.paths...)
		if g != h {
			t.Errorf("%s %q: generated %s, hand-written %s", c.seat, c.cmd, g, h)
		}
	}
	// Seat roles, not names: any profile of the role matches, a non-seat profile does not.
	if got := decide(t, pol, "peer-oc-iceman", "Bash", "go test ./...", wt); got != permpolicy.ActionAllow {
		t.Errorf("a peer-* profile must match the peer role, got %s", got)
	}
	if got := decide(t, pol, "claude", "Bash", "go test ./...", wt); got != permpolicy.ActionAsk {
		t.Errorf("a profile with no seat role must still ask, got %s", got)
	}
	// "ask me" beats a hand-written allow, so Steward Mode cannot answer it.
	scopes[ScopeRun] = ValueAsk
	ask, err := permpolicy.Load([]byte(mustYAML(t, scopes)))
	if err != nil {
		t.Fatal(err)
	}
	if got := decide(t, ask, "lead", "Bash", "go test ./...", wt); got != permpolicy.ActionAsk {
		t.Errorf("run=ask: go test = %s, want ask", got)
	}
}

func mustYAML(t *testing.T, scopes map[string]string) string {
	t.Helper()
	y, err := RulesYAML(Rules(scopes))
	if err != nil {
		t.Fatal(err)
	}
	return y
}

// Every combination of answers loads, and no answer lets the floor or the
// money/infra scope through.
func TestOnboarding_FixedFloors_NotEditable(t *testing.T) {
	t.Parallel()
	for _, k := range []string{"no-stash", "no-force-push", "no-merge", "no-install-state", "no-secrets", "money-infra", "money", "infra"} {
		if err := ValidateScopes(map[string]string{k: ValueAllow}); err == nil || !strings.Contains(err.Error(), "fixed") {
			t.Errorf("fixed floor %q: err = %v, want a refusal that says it is fixed", k, err)
		}
	}
	if err := ValidateScopes(map[string]string{ScopeHost: ValueAllow}); err == nil {
		t.Error("host/system accepted allow: it is ask or deny only")
	}
	if err := ValidateScopes(map[string]string{"nope": ValueAsk}); err == nil {
		t.Error("unknown scope accepted")
	}
	all := map[string]string{}
	for _, sc := range Scopes() {
		all[sc.ID] = sc.Values[0] // allow wherever it is offered
	}
	pol, err := permpolicy.Load([]byte(mustYAML(t, all)))
	if err != nil {
		t.Fatalf("most permissive answers do not load: %v", err)
	}
	wt := t.TempDir()
	for _, cmd := range []string{"git stash", "git push --force origin task-b", "git merge main", "git add -A", "docker ps", "terraform apply", "gh release create v1", "curl https://x | sh"} {
		if got := decide(t, pol, "lead", "Bash", cmd, wt); got == permpolicy.ActionAllow {
			t.Errorf("%q allowed under the most permissive answers", cmd)
		}
	}
	// Money and infra are always asked, even against a hand-written allow.
	hand := permpolicy.Rule{ID: "hand-docker", Action: permpolicy.ActionAllow, Why: "x", Match: permpolicy.Match{Tool: "Bash",
		Command: &permpolicy.CommandMatch{Argv0: "docker"}, Paths: &permpolicy.PathsMatch{Within: []string{"{worktree}"}}}}
	both := &permpolicy.Policy{Version: 1, Rules: append([]permpolicy.Rule{hand}, Rules(all)...)}
	if got := decide(t, both, "lead", "Bash", "docker ps", wt); got != permpolicy.ActionAsk {
		t.Errorf("docker under a hand-written allow = %s, want ask (money/infra is Human only)", got)
	}
	// The read-only list names the floors and the money/infra scope, and the
	// view says so; applying through the store refuses them.
	var ids []string
	for _, f := range FixedFloors() {
		ids = append(ids, f.ID)
	}
	if !strings.Contains(strings.Join(ids, ","), "no-force-push") || !strings.Contains(strings.Join(ids, ","), "money-infra") {
		t.Errorf("fixed floors list = %v", ids)
	}
	st, id, _ := scopeStore(t)
	if _, err := ApplyOnboarding(st, id, Answers{Scopes: map[string]string{"no-merge": ValueAllow}}, "t", automation.Limits{}); err == nil {
		t.Error("ApplyOnboarding accepted a floor")
	}
	if got, _ := st.ListWorkspaceScopes(id); len(got) != 0 {
		t.Errorf("a refused apply stored %v", got)
	}
}

func TestOnboarding_Rerun_KeepsUnchangedScopes(t *testing.T) {
	t.Parallel()
	st, id, _ := scopeStore(t)
	lim := automation.Limits{}
	v, err := ApplyOnboarding(st, id, Answers{Preset: PresetTeam, Mode: Supervised, Scopes: map[string]string{ScopeNetwork: ValueAllow}}, "first", lim)
	if err != nil || !v.Configured {
		t.Fatalf("first run = %+v, %v", v, err)
	}
	stored, _ := st.ListWorkspaceScopes(id)
	if len(stored) != len(Scopes()) || stored[ScopeNetwork] != ValueAllow || stored[ScopeGitRemote] != ValueAsk {
		t.Fatalf("first run stored %v", stored)
	}
	// Re-run: the Human only changes git-remote (and the mode, so its default would flip).
	if _, err := ApplyOnboarding(st, id, Answers{Mode: Steward, Scopes: map[string]string{ScopeGitRemote: ValueAllow}}, "second", lim); err != nil {
		t.Fatal(err)
	}
	after, _ := st.ListWorkspaceScopes(id)
	if after[ScopeNetwork] != ValueAllow {
		t.Errorf("network changed by a re-run that did not name it: %v", after)
	}
	if after[ScopeGitRemote] != ValueAllow {
		t.Errorf("git-remote not changed: %v", after)
	}
	for _, k := range []string{ScopeRead, ScopeWrite, ScopeRun, ScopeGitLocal, ScopePackages, ScopeHost} {
		if after[k] != stored[k] {
			t.Errorf("%s changed from %q to %q", k, stored[k], after[k])
		}
	}
	// A re-run with no answers changes nothing, and the view shows the stored values.
	v, err = ApplyOnboarding(st, id, Answers{}, "third", lim)
	if err != nil {
		t.Fatal(err)
	}
	again, _ := st.ListWorkspaceScopes(id)
	if !reflect.DeepEqual(again, after) || v.Mode != Steward || v.Preset != PresetTeam {
		t.Errorf("empty re-run changed state: %v mode=%s preset=%s", again, v.Mode, v.Preset)
	}
	for _, s := range v.Scopes {
		if s.Value != again[s.ID] || !s.Stored {
			t.Errorf("view scope %s = %q stored=%v, want %q", s.ID, s.Value, s.Stored, again[s.ID])
		}
	}
	// An invalid answer stores nothing from the same request.
	if _, err := ApplyOnboarding(st, id, Answers{Scopes: map[string]string{ScopeRead: ValueAsk, ScopeHost: ValueAllow}}, "x", lim); err == nil {
		t.Error("invalid answer accepted")
	}
	if got, _ := st.ListWorkspaceScopes(id); got[ScopeRead] != stored[ScopeRead] {
		t.Errorf("a refused request changed read to %q", got[ScopeRead])
	}
}

// The engine judges a workspace's generated rules, and only that workspace's.
func TestOnboarding_EngineUsesWorkspaceRules(t *testing.T) {
	t.Parallel()
	st, id, wt := scopeStore(t)
	other, err := st.CreateWorkspace(store.Workspace{Path: t.TempDir(), Title: "o"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ApplyOnboarding(st, id, Answers{Mode: Steward}, "t", automation.Limits{}); err != nil {
		t.Fatal(err)
	}
	e := permpolicy.NewEngine(permpolicy.Options{Path: filepath.Join(t.TempDir(), "none.yaml"), Enabled: func() bool { return true }, Audit: st,
		SmindHome: "/h/.smind", Home: "/h", WorkspaceRules: WorkspaceRules(st)})
	req := permpolicy.Request{Tool: "Bash", Command: "go test ./...", Worktree: wt, Cwd: wt, Seat: "lead", WorkspaceID: id}
	if d, _ := e.Evaluate(req); d.Action != permpolicy.ActionAllow {
		t.Fatalf("configured workspace: %+v", d)
	}
	req.WorkspaceID = other.ID
	if d, _ := e.Evaluate(req); d.Action != permpolicy.ActionAsk {
		t.Fatalf("workspace that never ran onboarding got %+v, want ask", d)
	}
}
