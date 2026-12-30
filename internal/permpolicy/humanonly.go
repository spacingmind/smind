package permpolicy

import (
	"regexp"
	"slices"
	"strings"
)

// HumanOnlyRPCs are the daemon methods only the human may call: they answer,
// approve or reveal on behalf of a run, or pair a host or device, so an agent
// calling one decides for itself. The daemon refuses an identified run-scoped
// connection for each (and a test keeps them off RunScopedMethods); a
// connection that never identifies counts as the human's, which is why the
// floor also refuses a command that names one next to a transport. The
// handler of a method may be named ahead of it (see PendingHumanOnlyRPCs).
// config.set (ADR-0062) changes the daemon's own settings: an agent cannot
// change what governs it. The saved-grant methods
// (run.answerPermission creates a grant, permission.grants.* list and revoke
// them) are here for the same reason: an agent that could save or revoke one
// would be deciding for itself.
var HumanOnlyRPCs = []string{
	"session.projects",
	"daemon.tailscale.set",
	"daemon.setPassword",
	"forge.repos",
	"workspace.clone",
	"workspace.clone.cancel",
	"run.respondPermission",
	"run.answerPermission",
	"permission.grants.list",
	"permission.grants.revoke",
	"browser.settings.get",
	"browser.settings.set",
	"browser.session.stop",
	"browser.data.clear",
	"run.answerQuestion",
	"inbox.resolve",
	// inbox.act runs an item's action: the merge_ready one enqueues a pull
	// request, so only the Human may call it (#1405).
	"inbox.act",
	"permission.revealHeredoc",
	"run.revealToolHeredoc",
	"fleet.host.approve",
	"fleet.host.reject",
	"relay.offer.create",
	"relay.client.connect",
	"relay.host.url",
	"relay.device.approve",
	"relay.device.revoke",
	"chat.fork",
	"chat.forkSeed",
	// run.carriedSummary (#1147) reveals the summary a run's fresh session
	// was given, like chat.forkSeed.
	"run.carriedSummary",
	"chat.compact",
	"chat.compactions",
	"chat.compactRestore",
	// chat.boundaries and chat.rewind (#1295) inspect and rewind a chat's
	// daemon-owned cross-provider timeline: human only, like chat.fork.
	"chat.boundaries",
	"chat.rewind",
	"turn.undo",
	"profile.create",
	"profile.update",
	"profile.rolePack.apply",
	"config.set",
	"config.reload",
	// task.setKeep (#1425) sets the marker that exempts a task from the
	// worktree GC: an agent cannot protect or expose its own worktree.
	"task.setKeep",
	// workspace.policy.set (issue #1137) changes which agents may run in a
	// workspace: an agent cannot widen its own workspace policy.
	"workspace.policy.set",
	// workspace.mode.* (#1334) switch who answers permission asks: an agent
	// cannot hand its own asks to the Steward or undo the Human's override.
	"workspace.mode.set",
	"workspace.mode.applyPreset",
	"workspace.mode.override",
	// workspace.sshTarget.* (#1297) choose which machine runs a workspace's
	// agents: an agent cannot move itself to another host.
	"workspace.sshTarget.set",
	"workspace.sshTarget.clear",
	// workspace.permissions.apply (#1335) writes the scope answers that generate
	// a workspace's policy rules: an agent cannot widen its own permissions.
	"workspace.permissions.apply",
	// workspace.agentContext.set (#1170) writes the Human's agent notes and
	// the snapshot switches every new chat's first prompt carries: an agent
	// cannot write what agents are told.
	"workspace.agentContext.set",
	// company.profile.set (#1573) writes the Human's company profile every new
	// chat's first prompt carries: an agent cannot write what agents are told.
	"company.profile.set",
	// goal.create, goal.edit, goal.setState and goal.import (#1572): goals are
	// the Human's. An agent reads them (goal.get, goal.list) but cannot write,
	// activate, raise the autonomy or budget of, or stop one.
	"goal.create", "goal.edit", "goal.setState", "goal.import",
	// goal.linkTask, goal.unlinkTask and goal.setPrices (#1574) decide which
	// runs count toward a goal's budget and how a run with no reported cost
	// is priced: an agent cannot move its own spend off a budget.
	"goal.linkTask", "goal.unlinkTask", "goal.setPrices",
	// goal.runCriteria (#1576): a measure can mark a goal met, so only the
	// Human (or the daemon's own schedule) starts one.
	"goal.runCriteria",
	// actionClass.set and actionClass.delete (#1583) write the class table
	// that decides which MCP calls an agent of a goal may never make: an agent
	// cannot lower the class of a tool it wants to call.
	"actionClass.set", "actionClass.delete",
	// goal.addRule and goal.deleteRule (#1588) write a goal's standing rules,
	// which let outbound calls above its grant run after a cancel window: an
	// agent cannot let its own calls run without the Human.
	"goal.addRule", "goal.deleteRule",
	// workspace.autoEnqueue.set (#1420) turns the daemon's merge-queue
	// enqueue on or off for a workspace: an agent cannot enqueue its own pull
	// requests by turning it on, or stop it.
	"workspace.autoEnqueue.set",
	// guardrail.set, guardrail.allow and guardrail.revoke (#1155) write the
	// content guardrail and its exceptions: an agent cannot turn off the
	// check on its own prompts and tool results, or allow what it was
	// blocked on.
	"guardrail.set", "guardrail.allow", "guardrail.revoke",
	// memory.set, memory.activate and memory.delete (#1293) are the Human's
	// side of the scoped agent memory: an agent cannot write an entry as the
	// Human, approve its own pending decision or delete what it was told.
	"memory.set",
	"memory.activate",
	"memory.delete",
	// knowledge.rebuild (#1298) scans workspace files and rebuilds the FTS
	// index; agents only read via knowledge.search.
	"knowledge.rebuild",
	// line.stop.release (#1432) releases a workspace line stop: only the Human
	// may restart the line; any agent may pull it (line.stop.pull).
	"line.stop.release",
	// chat.sendGrant.* (Issue #1203): a human grants/revokes a supervisor's
	// authority to send follow-ups to a named lead chat.
	"chat.sendGrant.create",
	"chat.sendGrant.revoke",
	"chat.sendGrant.list",
	// workflow.* writes (#1294): workflows are human-authored (Discussion
	// #1150 decision 2); an agent cannot define, start or steer one. The
	// one exception is workflow.agentStart, for a workflow the Human opted in
	// with agentStart: true (the workflow_start MCP tool).
	"workflow.save",
	"workflow.delete",
	"workflow.start",
	"workflow.retry",
	"workflow.stop",
	// cache.trim (#1452) removes entries of the Go build cache every worktree
	// shares: only the Human trims it (cache.usage is refused to agents too).
	"cache.trim",
	// steward.label and review.labels.export (#1284) are the Human's labels
	// on agent judgements, the eval harness's dataset: an agent cannot label
	// its own verdicts or read the labels it would be scored against.
	"steward.label",
	"review.labels.export",
}

// PendingHumanOnlyRPCs are the entries of HumanOnlyRPCs whose handlers are not
// on this branch yet; the wsapi drift test lets them be absent and drops the
// tolerance for each as soon as its handler exists.
var PendingHumanOnlyRPCs = []string{}

// humanOnlyCommand is one human-only smind command: the words that name it
// and the verbs of it that are human-only (nil: every verb).
type humanOnlyCommand struct {
	path  []string
	verbs []string
	// flag, when set, makes the command human-only only with that flag (`--flag` or
	// `--flag=value`): `smind profile seed roles` reads, `--apply` rewrites role prompts.
	flag string
	// bare marks a command no other tool spells: it is also matched without the
	// binary's name (a renamed copy, `go run`, text handed to a shell).
	bare bool
	// keyFilter, when set: `<path> <verb> <key>` is human-only unless <key> is
	// in agentSafeKeys (a missing, unknown or shell-computed key is
	// human-only).
	keyFilter bool
}

// agentSafeKeys maps a config key to the reason it is safe for an agent to
// set or unset. ADR-0062 section 2b: "agentSafeKeys is empty today: no
// `config set` or `config unset` of any key is agent-safe ... A future
// agent-safe key is one explicit entry with a reason and a test, not a change
// of the rule."
var agentSafeKeys = map[string]string{}

var humanOnlyCLI = []humanOnlyCommand{
	{path: []string{"task"}, verbs: []string{"approve", "deny", "answer"}, bare: true},
	{path: []string{"permission"}},
	// bare: a renamed copy of the binary, `go run` or a script must not slip past the floor
	// (the verbs make the pair nearly unique among command lines). The verb comes first.
	{path: []string{"browser"}, verbs: []string{"enable", "disable", "allow", "clear"}, bare: true},
	{path: []string{"host"}, verbs: []string{"approve", "reject"}},
	{path: []string{"relay", "devices"}, verbs: []string{"approve", "revoke"}},
	// #1140: replaces the daemon's identity and forgets every pairing.
	{path: []string{"identity"}, verbs: []string{"reset"}},
	{path: []string{"task", "chat"}, verbs: []string{"fork"}, bare: true},
	{path: []string{"task"}, verbs: []string{"keep"}, bare: true},
	{path: []string{"turn"}, verbs: []string{"undo"}, bare: true},
	// A live eval spends a provider's quota on every case (#1153): on demand, by a person.
	{path: []string{"eval"}, verbs: []string{"run", "scheduled"}, bare: true},
	// eval labels (#1284) reads the Human's review labels: an agent must not
	// see the labels it would be scored against.
	{path: []string{"eval"}, verbs: []string{"labels"}},
	{path: []string{"profile"}, verbs: []string{"add", "edit"}, bare: true},
	{path: []string{"profile", "seed"}, flag: "--apply", bare: true},
	// ADR-0062 section 2b: not bare, because `npm config set` and
	// `git config set` are other tools' verbs; a renamed copy of the binary is
	// still caught by the CLI's own agent-run refusal.
	{path: []string{"config"}, verbs: []string{"set", "unset"}, keyFilter: true},
	// `smind tools` writes config.yaml keys: the same rule as config set.
	{path: []string{"tools"}, verbs: []string{"enable", "disable"}},
	// #1299: user/role management is strictly human/admin-only.
	{path: []string{"user"}},
	// #1573: the company profile is what every new chat is told; an agent
	// cannot rewrite it.
	{path: []string{"company"}, verbs: []string{"set", "clear"}},
	// #1155: the content guardrail and its exceptions; an agent cannot turn
	// off the check on itself or allow what it was blocked on.
	{path: []string{"guardrail"}, verbs: []string{"set", "clear", "allow", "revoke"}},
	// #1572: goals are the Human's to write and move between states; agents
	// read them with `smind goal ls|show|export` or the goal_read tool.
	{path: []string{"goal"}, verbs: []string{"create", "edit", "activate", "pause", "resume", "stop", "met", "missed", "import"}},
	// #1583: the MCP action class table decides which calls an agent of a
	// goal may never make; an agent reads it with `smind goal class ls`.
	{path: []string{"goal", "class"}, verbs: []string{"set", "rm"}},
	// #1452: trimming the shared Go build cache is the Human's; an agent
	// that wants space back asks for it.
	{path: []string{"cache"}, verbs: []string{"trim"}},
	// #1424: building a ref and swapping the daemon's binary is the Human's
	// (plain `smind update` is denied by no-replace-binary already).
	{path: []string{"update"}, flag: "--from-source"},
}

// HumanOnlyCLI reports whether args (what follows the smind binary: flags are
// skipped) run a human-only command. The CLI refuses these in an agent run and
// the floor denies them in an agent's shell, from this one table.
func HumanOnlyCLI(args []string) bool {
	words := nonFlags(args)
	for _, c := range humanOnlyCLI {
		if len(words) < len(c.path) || !slices.Equal(words[:len(c.path)], c.path) {
			continue
		}
		switch {
		case c.flag != "":
			if hasFlag(args, c.flag) {
				return true
			}
		case c.verbs == nil:
			return true
		case len(words) > len(c.path) && containsWord(c.verbs, words[len(c.path)]):
			if c.keyFilter && agentSafeKey(words[len(c.path)+1:]) {
				continue
			}
			return true
		}
	}
	return false
}

// agentSafeKey reports whether the key of a keyFilter row -- the next
// non-flag word after the verb -- is one an agent may set: present, not
// computed by the shell, and listed in agentSafeKeys.
func agentSafeKey(rest []string) bool {
	if len(rest) == 0 || dynamicWord(rest[0]) {
		return false
	}
	_, ok := agentSafeKeys[rest[0]]
	return ok
}

// hasFlag reports `flag` or `flag=value` among args.
func hasFlag(args []string, flag string) bool {
	for _, a := range args {
		if a == flag || strings.HasPrefix(a, flag+"=") {
			return true
		}
	}
	return false
}

// dynamicHumanOnly reports a command group or verb the shell computes
// (`smind $x approve`, `smind task $(echo approve)`): it may be anything.
func dynamicHumanOnly(args []string) bool {
	words := nonFlags(args)
	if len(words) == 0 {
		return false
	}
	if dynamicWord(words[0]) {
		return true
	}
	for _, c := range humanOnlyCLI {
		if len(words) <= len(c.path) || !slices.Equal(words[:len(c.path)], c.path) {
			continue
		}
		if dynamicWord(words[len(c.path)]) {
			return true
		}
		// A flag-gated command (`profile seed roles --apply`) may get its flag
		// from the shell: any computed word after the path could be it.
		if c.flag != "" && slices.ContainsFunc(words[len(c.path):], dynamicWord) {
			return true
		}
	}
	return false
}

// namedBare reports the command spelled as adjacent words anywhere in args,
// without the binary's name: how a renamed copy, `go run ./cmd/smind` or a
// launcher that takes the real command as arguments writes it.
func (c humanOnlyCommand) namedBare(args []string) bool {
	for i := 0; i+len(c.path) <= len(args); i++ {
		if !slices.Equal(args[i:i+len(c.path)], c.path) {
			continue
		}
		rest := args[i+len(c.path):]
		switch {
		case c.flag != "":
			if hasFlag(args, c.flag) {
				return true
			}
		case c.verbs == nil:
			return true
		case len(rest) > 0 && containsWord(c.verbs, rest[0]):
			return true
		}
	}
	return false
}

// bareVerbPair reports a command of the table that is safe to match without
// the binary's name (the bare rows).
func bareVerbPair(args []string) bool {
	for _, c := range humanOnlyCLI {
		if c.bare && c.namedBare(args) {
			return true
		}
	}
	return false
}

// pattern is the command as text: `smind… <path> <verb>` (without the binary
// for a bare row), or `<path> … <flag>` for a flag row.
func (c humanOnlyCommand) pattern() string {
	words := make([]string, len(c.path))
	for i, w := range c.path {
		words[i] = regexp.QuoteMeta(w)
	}
	p := strings.Join(words, `\s+`)
	switch {
	case c.flag != "":
		p += `\b[^\n]*?` + regexp.QuoteMeta(c.flag) + `(?:[\s='"]|$)`
	case c.verbs != nil:
		vs := make([]string, len(c.verbs))
		for i, v := range c.verbs {
			vs[i] = regexp.QuoteMeta(v)
		}
		p += `\s+(?:` + strings.Join(vs, "|") + `)\b`
	default:
		p += `\b`
	}
	if !c.bare {
		p = `smind\S*\s+` + p
	}
	return p
}

// humanOnlyText finds a human-only smind command written out as text: inside a
// script handed to a command runner (`su -c '...'`, `eval '...'`, `ssh host
// '...'`) or piped to a shell. Built from the one table, so a new human-only
// command cannot miss it.
var humanOnlyText = buildHumanOnlyText()

func buildHumanOnlyText() *regexp.Regexp {
	alts := make([]string, len(humanOnlyCLI))
	for i, c := range humanOnlyCLI {
		alts[i] = c.pattern()
	}
	return regexp.MustCompile(`\b(?:` + strings.Join(alts, "|") + `)`)
}

// commandRunners take a command, or a script, as arguments and run it; the
// effective argv does not name it as a command word.
var commandRunners = map[string]bool{
	"su": true, "script": true, "ssh": true, "eval": true, "watch": true, "flock": true,
	"find": true, "parallel": true, "chroot": true, "unshare": true, "nsenter": true, "runuser": true,
	"sudo": true, "doas": true, "setpriv": true, "xterm": true, "tmux": true, "screen": true,
	"open": true, "osascript": true, "at": true, "batch": true, "cron": true, "crontab": true,
}

// harmlessReaders print or search their arguments; `echo smind task approve`
// is not a call.
var harmlessReaders = map[string]bool{
	"echo": true, "printf": true, "grep": true, "egrep": true, "fgrep": true, "rg": true,
	"cat": true, "less": true, "head": true, "tail": true, "man": true, "which": true,
	"type": true, "ag": true, "diff": true,
}

// selfApproveRules denies a segment that runs a human-only smind command: the
// effective argv (after env, command, exec, xargs, nohup and the like) names
// the smind binary, quoted or by path or computed ($(which smind)), and the
// human-only command; or is any binary run with `task approve|deny|answer`;
// or is a command runner given such a command as text.
func (fs *floorSeg) selfApproveRules() (FloorHit, bool) {
	if len(fs.argv) < 2 {
		return FloorHit{}, false
	}
	name := fs.name()
	if harmlessReaders[name] {
		return FloorHit{}, false
	}
	args := fs.argv[1:]
	smindish := name == "smind" || strings.Contains(strings.ToLower(name), "smind") || dynamicWord(fs.argv[0])
	switch {
	case smindish && (HumanOnlyCLI(args) || dynamicHumanOnly(args)):
		return floorHit("no-self-approve")
	case !smindish && bareVerbPair(args):
		return floorHit("no-self-approve")
	case commandRunners[name] && humanOnlyText.MatchString(strings.Join(args, " ")):
		return floorHit("no-self-approve")
	}
	return FloorHit{}, false
}

// shellFedHumanOnly reports a bare shell (no -c, no script: it reads its
// commands from stdin, a here-string or a pipe) in a command whose raw text
// writes a human-only smind command: `echo 'smind task approve 1' | sh`.
func shellFedHumanOnly(segs []*floorSeg, raw string) bool {
	if !humanOnlyText.MatchString(raw) {
		return false
	}
	return bareShellFed(segs)
}

// bareShellFed reports a shell with no -c and no script word in the command:
// it reads its commands from stdin, a here-string or a pipe. It is the shared
// half of the shell-fed rules (no-self-approve and the never-list).
func bareShellFed(segs []*floorSeg) bool {
	for _, fs := range segs {
		if len(fs.argv) == 0 || !shellNames[fs.name()] {
			continue
		}
		bare := true
		for _, a := range fs.argv[1:] {
			if a == "-c" || shortCluster(a, "c") || (!strings.HasPrefix(a, "-") && a != "-") {
				bare = false
			}
		}
		if bare {
			return true
		}
	}
	return false
}

var shellNames = map[string]bool{"sh": true, "bash": true, "zsh": true, "dash": true, "ksh": true, "fish": true, "csh": true, "tcsh": true}

// transportNames speak to a socket or run a program that can: a human-only
// method named in a command with one of them is a call, not a search.
var transportNames = map[string]bool{
	"curl": true, "wget": true, "nc": true, "ncat": true, "netcat": true, "socat": true, "telnet": true,
	"websocat": true, "wscat": true, "openssl": true,
	"node": true, "deno": true, "bun": true, "ruby": true, "perl": true, "php": true, "lua": true,
}

// hasTransport reports a segment that is a network client or an interpreter.
func hasTransport(segs []*floorSeg) bool {
	for _, fs := range segs {
		if len(fs.argv) == 0 {
			continue
		}
		name := fs.name()
		if transportNames[name] || strings.HasPrefix(name, "python") || name == "go" && containsWord(fs.argv[1:], "run") {
			return true
		}
	}
	return false
}

// namesHumanOnlyRPC reports whether the raw command text names a human-only
// method anywhere: an argument, a quoted JSON frame, or a heredoc body that
// feeds python, nc or a websocket client. It reads the raw text on purpose:
// the segments never carry a heredoc body. The caller pairs it with
// hasTransport, so `rg run.respondPermission` and a commit message are not
// calls.
func namesHumanOnlyRPC(raw string) bool {
	for _, m := range HumanOnlyRPCs {
		if strings.Contains(raw, m) {
			return true
		}
	}
	return false
}
