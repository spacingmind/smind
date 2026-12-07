package wsmode

import (
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/spacingmind/smind/internal/permpolicy"
	"github.com/spacingmind/smind/internal/store"
	"gopkg.in/yaml.v3"
)

// Permission scopes (#1335): the eight groups onboarding asks about. Each
// answer (allow, ask or deny) generates policy rules that match by seat role
// and use the {worktree} and {taskBranch} placeholders. The floors and the
// money/infra scope are not scopes: they are fixed (see FixedFloors).
const (
	ScopeRead      = "read"
	ScopeWrite     = "write"
	ScopeRun       = "run"
	ScopeGitLocal  = "git-local"
	ScopeGitRemote = "git-remote"
	ScopeNetwork   = "network"
	ScopePackages  = "packages"
	ScopeHost      = "host"

	ValueAllow = "allow"
	ValueAsk   = "ask"
	ValueDeny  = "deny"
)

// Scope is one permission group as the UI, the CLI and the docs show it.
type Scope struct {
	ID     string   `json:"id"`
	Title  string   `json:"title"`
	Covers string   `json:"covers"`
	Values []string `json:"values"` // the answers this scope accepts
	// Defaults is the recommended answer per mode.
	Defaults map[string]string `json:"defaults"`

	seats []string
	cmds  []cmdSpec
	tools []string // file tools (path-scoped)
}

type cmdSpec struct {
	argv0, sub           string
	allowOnly, denyFlags []string
}

var (
	readSeats = []string{"lead", "peer", "validator", "supervisor"}
	workSeats = []string{"lead", "peer"}

	// noExec are the go/task flags that run another program or redirect the build.
	noExec = []string{"-exec", "-toolexec", "-overlay", "-modfile", "-C"}
)

func defaults(supervised, steward string) map[string]string {
	return map[string]string{Supervised: supervised, Steward: steward}
}

// scopeTable is the catalog, in the order the screens show it.
var scopeTable = []Scope{
	{ID: ScopeRead, Title: "Read", Covers: "Read files in the workspace, git status/log/diff/show, gh pr/issue view",
		Values: []string{ValueAllow, ValueAsk}, Defaults: defaults(ValueAllow, ValueAllow), seats: readSeats,
		tools: []string{"Read", "Grep", "Glob"},
		cmds: []cmdSpec{
			{argv0: "ls"}, {argv0: "cat"}, {argv0: "head"}, {argv0: "tail"}, {argv0: "wc"}, {argv0: "grep"}, {argv0: "rg"}, {argv0: "pwd"}, {argv0: "cd"},
			{argv0: "git", sub: "status"}, {argv0: "git", sub: "log"}, {argv0: "git", sub: "diff"}, {argv0: "git", sub: "show"},
			{argv0: "git", sub: "rev-parse"}, {argv0: "git", sub: "ls-files"},
			{argv0: "gh", sub: "pr view"}, {argv0: "gh", sub: "pr diff"}, {argv0: "gh", sub: "pr checks"}, {argv0: "gh", sub: "issue view"},
		}},
	{ID: ScopeWrite, Title: "Write (worktree)", Covers: "Edit or create files in the task worktree, formatters",
		Values: []string{ValueAllow, ValueAsk}, Defaults: defaults(ValueAllow, ValueAllow), seats: workSeats,
		tools: []string{"Edit", "Write", "MultiEdit", "NotebookEdit"},
		cmds:  []cmdSpec{{argv0: "gofmt"}, {argv0: "goimports"}, {argv0: "mkdir"}, {argv0: "touch"}}},
	{ID: ScopeRun, Title: "Run (worktree)", Covers: "Tests, builds, linters and package scripts inside the worktree",
		Values: []string{ValueAllow, ValueAsk}, Defaults: defaults(ValueAllow, ValueAllow), seats: workSeats,
		cmds: []cmdSpec{
			{argv0: "go", sub: "test", denyFlags: noExec}, {argv0: "go", sub: "build", denyFlags: noExec}, {argv0: "go", sub: "vet", denyFlags: noExec},
			{argv0: "task", sub: "test", denyFlags: noExec}, {argv0: "task", sub: "lint", denyFlags: noExec}, {argv0: "task", sub: "build", denyFlags: noExec},
			{argv0: "bun", sub: "run", denyFlags: noExec}, {argv0: "bun", sub: "test", denyFlags: noExec}, {argv0: "bunx", sub: "tsc", denyFlags: noExec},
		}},
	{ID: ScopeGitLocal, Title: "Git (local)", Covers: "git add, commit (no amend), branch and switch on the task branch",
		Values: []string{ValueAllow, ValueAsk}, Defaults: defaults(ValueAllow, ValueAllow), seats: workSeats,
		cmds: []cmdSpec{
			{argv0: "git", sub: "add"}, {argv0: "git", sub: "commit", denyFlags: []string{"--amend"}},
			{argv0: "git", sub: "switch", denyFlags: []string{"-C", "--force-create"}},
			{argv0: "git", sub: "restore"},
		}},
	{ID: ScopeGitRemote, Title: "Git (remote)", Covers: "Push the task's own branch (never forced) and open a PR",
		Values: []string{ValueAllow, ValueAsk}, Defaults: defaults(ValueAsk, ValueAllow), seats: workSeats,
		cmds: []cmdSpec{
			{argv0: "git", sub: "push", allowOnly: []string{"origin", "{taskBranch}"},
				denyFlags: []string{"-f", "--force", "--force-with-lease", "--delete", "--mirror", "--all", "--tags"}},
			{argv0: "gh", sub: "pr create"},
		}},
	{ID: ScopeNetwork, Title: "Network", Covers: "curl, wget and other fetches from the network",
		Values: []string{ValueAllow, ValueAsk, ValueDeny}, Defaults: defaults(ValueAsk, ValueAsk), seats: workSeats,
		cmds: []cmdSpec{{argv0: "curl"}, {argv0: "wget"}}},
	{ID: ScopePackages, Title: "Packages", Covers: "go get, bun add, npm install and other dependency changes",
		Values: []string{ValueAllow, ValueAsk, ValueDeny}, Defaults: defaults(ValueAsk, ValueAsk), seats: workSeats,
		cmds: []cmdSpec{
			{argv0: "go", sub: "get"}, {argv0: "go", sub: "mod tidy"}, {argv0: "bun", sub: "add"}, {argv0: "bun", sub: "install"},
			{argv0: "npm", sub: "install"}, {argv0: "pnpm", sub: "add"}, {argv0: "pnpm", sub: "install"}, {argv0: "pip", sub: "install"}, {argv0: "cargo", sub: "add"},
		}},
	{ID: ScopeHost, Title: "Host / system", Covers: "Writes outside the worktree, other worktrees, system tools (sudo, launchctl, kill)",
		Values: []string{ValueAsk, ValueDeny}, Defaults: defaults(ValueAsk, ValueAsk),
		cmds: []cmdSpec{
			{argv0: "sudo"}, {argv0: "su"}, {argv0: "doas"}, {argv0: "launchctl"}, {argv0: "systemctl"}, {argv0: "kill"}, {argv0: "pkill"},
			{argv0: "killall"}, {argv0: "chmod"}, {argv0: "chown"}, {argv0: "crontab"}, {argv0: "osascript"}, {argv0: "brew"},
		}},
}

// moneyInfraCommands are always asked, whatever the scopes say (Human only).
var moneyInfraCommands = []cmdSpec{
	{argv0: "docker"}, {argv0: "podman"}, {argv0: "kubectl"}, {argv0: "helm"}, {argv0: "terraform"}, {argv0: "tofu"},
	{argv0: "gcloud"}, {argv0: "aws"}, {argv0: "az"}, {argv0: "wrangler"}, {argv0: "cf"}, {argv0: "gh", sub: "release"},
}

// Scopes returns the catalog (copies; callers cannot change it).
func Scopes() []Scope {
	out := make([]Scope, len(scopeTable))
	copy(out, scopeTable)
	return out
}

// ScopeByID finds a scope.
func ScopeByID(id string) (Scope, bool) {
	for _, s := range scopeTable {
		if s.ID == id {
			return s, true
		}
	}
	return Scope{}, false
}

// Default is the recommended answer of a scope for a mode.
func (s Scope) Default(mode string) string {
	if v, ok := s.Defaults[mode]; ok {
		return v
	}
	return s.Defaults[Supervised]
}

// Accepts reports whether v is an answer this scope allows.
func (s Scope) Accepts(v string) bool {
	for _, x := range s.Values {
		if x == v {
			return true
		}
	}
	return false
}

// FixedFloor is one line of the read-only list onboarding shows: a floor rule
// or the money/infra scope. None of them can be changed from here.
type FixedFloor struct {
	ID     string `json:"id"`
	Covers string `json:"covers"`
	Level  string `json:"level"` // "denied" | "human-only"
}

// FixedFloors lists the compiled floors and the money/infra scope.
func FixedFloors() []FixedFloor {
	var out []FixedFloor
	for _, f := range permpolicy.FloorList() {
		out = append(out, FixedFloor{ID: f.ID, Covers: f.Reason, Level: "denied"})
	}
	return append(out, FixedFloor{ID: "money-infra", Level: "human-only",
		Covers: "deploys, cloud and container CLIs, releases: the Human decides, in every mode"})
}

// ValidateScopes checks scope names and values; a floor or money/infra name is
// refused with its own message, never silently ignored.
func ValidateScopes(in map[string]string) error {
	for k, v := range in {
		if k == "money-infra" || k == "money" || k == "infra" {
			return fmt.Errorf("scope %q is fixed: money and infra stay Human only", k)
		}
		for _, f := range permpolicy.FloorList() {
			if k == f.ID {
				return fmt.Errorf("%q is a fixed floor and cannot be changed", k)
			}
		}
		sc, ok := ScopeByID(k)
		if !ok {
			return fmt.Errorf("unknown scope %q", k)
		}
		if !sc.Accepts(v) {
			return fmt.Errorf("scope %q does not accept %q (use %s)", k, v, strings.Join(sc.Values, ", "))
		}
	}
	return nil
}

var idSan = regexp.MustCompile(`[^a-z0-9]+`)

func ruleID(parts ...string) string {
	id := strings.Trim(idSan.ReplaceAllString(strings.ToLower(strings.Join(parts, "-")), "-"), "-")
	if len(id) > 64 {
		id = id[:64]
	}
	return id
}

// Rules generates the policy rules for a set of scope answers. Allow rules are
// narrow: the seat roles that work in a worktree, the exact command, and
// paths.within {worktree}. Ask and deny rules carry no seat or path scope, so
// they also cover a hand-written allow and any seat. The money/infra asks are
// always included. The result passes permpolicy.Load (Rules is checked by
// the Onboarding_Scopes tests).
func Rules(scopes map[string]string) []permpolicy.Rule {
	var out []permpolicy.Rule
	ids := make([]string, 0, len(scopes))
	for k := range scopes {
		ids = append(ids, k)
	}
	sort.Strings(ids)
	for _, id := range ids {
		sc, ok := ScopeByID(id)
		if !ok || !sc.Accepts(scopes[id]) {
			continue
		}
		act := permpolicy.Action(scopes[id])
		why := fmt.Sprintf("%s scope: %s", sc.Title, scopes[id])
		for _, t := range sc.tools {
			m := permpolicy.Match{Tool: t}
			if act == permpolicy.ActionAllow {
				m.Seats = sc.seats
				m.Paths = &permpolicy.PathsMatch{Within: []string{"{worktree}"}}
			}
			out = append(out, permpolicy.Rule{ID: ruleID("scope", id, "tool", t), Action: act, Why: why, Match: m})
		}
		for _, c := range sc.cmds {
			out = append(out, commandRule(ruleID("scope", id, c.argv0, c.sub), act, why, c, sc.seats))
		}
	}
	if len(scopes) > 0 {
		for _, c := range moneyInfraCommands {
			out = append(out, commandRule(ruleID("floor-money-infra", c.argv0, c.sub), permpolicy.ActionAsk,
				"Money and infra stay Human only", c, nil))
		}
	}
	return out
}

func commandRule(id string, act permpolicy.Action, why string, c cmdSpec, seats []string) permpolicy.Rule {
	cm := &permpolicy.CommandMatch{Argv0: c.argv0, Subcommand: c.sub}
	m := permpolicy.Match{Tool: "Bash", Command: cm}
	if act == permpolicy.ActionAllow {
		m.Seats = seats
		cm.Args = permpolicy.ArgsMatch{AllowOnly: c.allowOnly, DenyFlags: c.denyFlags}
		m.Paths = &permpolicy.PathsMatch{Within: []string{"{worktree}"}}
	}
	return permpolicy.Rule{ID: id, Action: act, Why: why, Match: m}
}

// RulesYAML renders rules as a policy file body (what the summary screen and
// the CLI show, and what permpolicy.Load reads back). Empty fields are left out.
func RulesYAML(rules []permpolicy.Rule) (string, error) {
	docs := make([]ruleDoc, 0, len(rules))
	for _, r := range rules {
		d := ruleDoc{ID: r.ID, Action: r.Action, Why: r.Why}
		d.Match.Seats, d.Match.Workspaces, d.Match.Tool = r.Match.Seats, r.Match.Workspaces, r.Match.Tool
		if c := r.Match.Command; c != nil {
			d.Match.Command = &cmdDoc{Argv0: c.Argv0, Subcommand: c.Subcommand}
			d.Match.Command.Args.AllowOnly, d.Match.Command.Args.DenyFlags = c.Args.AllowOnly, c.Args.DenyFlags
		}
		d.Match.Paths = r.Match.Paths
		docs = append(docs, d)
	}
	b, err := yaml.Marshal(struct {
		Version int       `yaml:"version"`
		Rules   []ruleDoc `yaml:"rules"`
	}{1, docs})
	return string(b), err
}

type ruleDoc struct {
	ID     string            `yaml:"id"`
	Action permpolicy.Action `yaml:"action"`
	Why    string            `yaml:"why"`
	Match  struct {
		Seats      []string               `yaml:"seats,omitempty"`
		Workspaces []string               `yaml:"workspaces,omitempty"`
		Tool       string                 `yaml:"tool,omitempty"`
		Command    *cmdDoc                `yaml:"command,omitempty"`
		Paths      *permpolicy.PathsMatch `yaml:"paths,omitempty"`
	} `yaml:"match"`
}

type cmdDoc struct {
	Argv0      string `yaml:"argv0"`
	Subcommand string `yaml:"subcommand,omitempty"`
	Args       struct {
		AllowOnly []string `yaml:"allow_only,omitempty"`
		DenyFlags []string `yaml:"deny_flags,omitempty"`
	} `yaml:"args,omitempty"`
}

// EffectiveScopes is every scope's value for a workspace: the stored answer, or
// the default of the mode. Configured says whether onboarding ever stored one.
func EffectiveScopes(st *store.Store, workspaceID int64, mode string) (vals map[string]string, stored map[string]string, err error) {
	stored, err = st.ListWorkspaceScopes(workspaceID)
	if err != nil {
		return nil, nil, err
	}
	vals = map[string]string{}
	for _, sc := range scopeTable {
		if v, ok := stored[sc.ID]; ok && sc.Accepts(v) {
			vals[sc.ID] = v
		} else {
			vals[sc.ID] = sc.Default(mode)
		}
	}
	return vals, stored, nil
}

// WorkspaceRules is the engine hook: the rules a workspace's stored scopes
// generate (none when onboarding never ran or the store fails).
func WorkspaceRules(st *store.Store) func(int64) []permpolicy.Rule {
	return func(workspaceID int64) []permpolicy.Rule {
		stored, err := st.ListWorkspaceScopes(workspaceID)
		if err != nil || len(stored) == 0 {
			return nil
		}
		return Rules(stored)
	}
}
