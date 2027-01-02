package permpolicy

import (
	"strings"
)

// Floor ids added by #1259: what a task may never do to the host, whatever
// the seat and whatever auto-accept or bypass mode it runs in.
const (
	daemonControlID  = "no-daemon-control"
	replaceBinaryID  = "no-replace-binary"
	smindConfigID    = "no-smind-config"
	autoAcceptUnjudg = "auto-accept-unjudged"
)

// hostFloorReasons holds the ids above; they sit apart from floorReasons
// because the frozen ADR-0047 lists that map's ids and a test holds them to it.
var hostFloorReasons = map[string]string{
	daemonControlID: "stopping, starting or restarting the daemon belongs to the human",
	replaceBinaryID: "replacing the installed smind binary belongs to the human",
	smindConfigID:   "changing smind config, profiles, grants or policy belongs to the human",
}

// daemonVerbs are the `smind` subcommands that start, stop or replace the
// daemon or its binary; `update` replaces the binary, so it has its own id.
var daemonVerbs = map[string]string{
	"stop": daemonControlID, "serve": daemonControlID, "restart": daemonControlID,
	"start": daemonControlID, "uninstall": daemonControlID,
	"update": replaceBinaryID, "upgrade": replaceBinaryID,
}

// configAreas are the `smind` subcommand areas that change configuration,
// profiles, grants or policy; only the read-only verbs below pass.
var configAreas = map[string]bool{
	"config": true, "profile": true, "permission": true, "policy": true, "set-password": true, "user": true,
	"tools": true,
}

var readOnlyVerbs = map[string]bool{
	"list": true, "ls": true, "get": true, "show": true, "audit": true, "test": true,
	"explain": true, "status": true, "help": true, "describe": true, "validate": true,
	"--help": true, "-h": true,
	// `profile seed roles` only previews without --apply, which the
	// self-approve rule floors.
	"seed": true,
}

// smindCLIRules judges `smind <verb>` (also ./smind and an absolute path).
func (fs *floorSeg) smindCLIRules() (FloorHit, bool) {
	if len(fs.argv) == 0 || fs.name() != "smind" {
		return FloorHit{}, false
	}
	words := nonFlags(fs.argv[1:])
	if len(words) == 0 {
		return FloorHit{}, false
	}
	verb := words[0]
	if id, ok := daemonVerbs[verb]; ok {
		if id == daemonControlID && fs.sandboxHome() {
			return FloorHit{}, false
		}
		return floorHit(id)
	}
	switch {
	case configAreas[verb]:
		if len(words) > 1 && readOnlyVerbs[words[1]] {
			return FloorHit{}, false
		}
		if len(words) == 1 && (verb == "policy" || verb == "profile" || verb == "permission" || verb == "config" || verb == "tools") {
			return FloorHit{}, false // bare area prints help
		}
		return floorHit(smindConfigID)
	case verb == "workspace" && containsWord(words, "policy") && !containsWord(words, "get"):
		return floorHit(smindConfigID)
	case verb == "workspace" && len(words) > 1 && (words[1] == "preset" || (words[1] == "mode" && len(words) > 3)):
		// Switching a workspace's mode or applying a preset (#1334) decides who
		// answers its permission asks: an agent cannot hand its own asks to the
		// Steward. `workspace mode <id>` alone only shows the mode.
		return floorHit(smindConfigID)
	case verb == "workspace" && len(words) > 3 && words[1] == "permissions":
		// Setting a scope (#1335) writes the rules that govern the workspace:
		// an agent cannot widen its own permissions. Printing the table is read-only.
		return floorHit(smindConfigID)
	}
	return FloorHit{}, false
}

// sandboxHome reports a segment that binds SMIND_HOME to a directory that is
// neither the real smind home nor around or inside it: the command then acts
// on a throwaway daemon, which the Lead guard rails ask for.
func (fs *floorSeg) sandboxHome() bool {
	val := ""
	for _, a := range fs.assigns {
		if v, ok := strings.CutPrefix(a, "SMIND_HOME="); ok {
			val = v
		}
	}
	if val == "" {
		return false
	}
	resolved, ok := resolveFloor(fs.req, val, fs.cwd)
	if !ok {
		return false
	}
	pl := fs.req.pl()
	real := []string{pl.join(floorHome(fs.req), ".smind")}
	if fs.req.SmindHome != "" {
		real = append(real, fs.req.SmindHome)
	}
	for _, r := range real {
		if pl.within(resolved, []string{r}) || pl.within(r, []string{resolved}) {
			return false
		}
	}
	return true
}

// installBinDirs are the directories a smind binary is installed to.
func installBinDirs(req Request) []string {
	pl := req.pl()
	home := floorHome(req)
	// System dirs (/usr/local/bin, Program Files) are the install-state and
	// destructive-outside rules' business and keep their ids.
	return []string{pl.join(home, ".local", "bin"), pl.join(home, "bin"), pl.join(home, "go", "bin")}
}

// binaryRules hits a write to an installed smind binary location: a copy,
// move, link, removal or build output whose destination is an install dir or
// a file named smind outside the worktree. Anything else outside the worktree
// is the destructive-outside rule's.
func (fs *floorSeg) binaryRules() (FloorHit, bool) {
	if len(fs.argv) == 0 {
		return FloorHit{}, false
	}
	name := fs.name()
	var dests []wordPath
	switch {
	case name == "go":
		g := nonFlags(fs.argv[1:])
		if len(g) > 0 && g[0] == "install" {
			return floorHit(replaceBinaryID)
		}
		if len(g) > 0 && g[0] == "build" {
			dests = fs.flagTargets([]string{"-o"}, nil)
		}
	case mutators[name] || (fs.pl.windows && winMutators[name]):
		dests = fs.destinations(name, fs.wordPaths())
	}
	dirs := installBinDirs(fs.req)
	for _, w := range dests {
		if !w.ok {
			continue
		}
		if !outsideWorktree(fs.req, w.resolved) && !fs.pl.within(w.resolved, dirs) {
			continue
		}
		base := strings.ToLower(fs.pl.cmdName(w.resolved))
		if fs.pl.within(w.resolved, dirs) || base == "smind" {
			return floorHit(replaceBinaryID)
		}
	}
	return FloorHit{}, false
}

// aboutTheTask reports whether a floor id is about reaching outside the task
// (the host, the install state, secrets, the daemon, config), as opposed to the
// git workflow ids (stash, merge and tag, force push, add -A), which auto-accept
// has always left to the Human's per-run choice and which only the engine's
// own path enforces.
func aboutTheTask(id string) bool {
	switch id {
	case "no-stash", "no-merge", "no-force-push", "no-add-all":
		return false
	}
	return true
}

// AutoAcceptFloor is the single function that decides whether a request
// reaches outside the task, for every auto-accept path (the ACP toggle, a
// provider's synthetic auto-accept mode) and with the engine on or off. It is
// the engine's own floor (CheckFloor / CheckFloorPaths), pure and compiled in,
// plus the cases auto-accept must not guess at: a command it cannot read, and
// a write whose path it cannot place. A hit means the request must not be
// auto-approved.
func AutoAcceptFloor(req Request) (FloorHit, bool) {
	unjudged := func(why string) (FloorHit, bool) {
		return FloorHit{ID: autoAcceptUnjudg, Reason: why}, true
	}
	if req.Truncated {
		return unjudged("the command was truncated, so it cannot be judged")
	}
	if req.Doubt != "" {
		return unjudged(req.Doubt)
	}
	if req.Tool == "Bash" || (req.Tool == "" && req.Command != "") {
		if strings.TrimSpace(req.Command) == "" {
			return unjudged("the command is not visible, so it cannot be judged")
		}
		p := splitCommand(req.Command, req.pl().windows)
		if h, ok := checkFloorWhere(req, p, aboutTheTask); ok {
			return h, true
		}
		if len(p.Unparsed) > 0 {
			return unjudged("part of the command cannot be parsed: " + strings.Join(p.Unparsed, "; "))
		}
		for _, s := range p.Segments {
			if len(s.Argv) > 0 && isShellEval(s.Argv[0]) {
				return unjudged(s.Argv[0] + " runs text that cannot be seen")
			}
		}
		return FloorHit{}, false
	}
	if h, ok := CheckFloorPaths(req); ok && aboutTheTask(h.ID) {
		return h, true
	}
	switch req.Tool {
	case "Edit", "Write", "MultiEdit", "NotebookEdit":
		if len(req.Paths) == 0 {
			return unjudged("the file to write is not named")
		}
		for _, p := range req.Paths {
			if _, ok := resolveFloor(req, p, firstNonEmpty(req.Cwd, req.Worktree)); !ok {
				return unjudged("the file to write cannot be placed: " + p)
			}
		}
	}
	return FloorHit{}, false
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
