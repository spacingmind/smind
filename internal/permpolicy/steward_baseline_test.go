// Frozen pre-#1479 scope from 798a788e0^; used only for differential tests.
package permpolicy

import (
	"fmt"
	"strings"
)

// baseline1479StewardScope reports whether a request is one Steward Mode (#1334) may judge
// instead of the Human: every effect stays inside the task worktree. It is
// pure and compiled in, like AutoAcceptFloor, and it only ever narrows: ok=false
// means the request goes to the Human, with why as the reason. The floor
// (CheckFloor) has already denied what it denies before a request gets here;
// this adds the Human-only scopes the floor does not name: other paths, the
// network, package installs, host/system tools, money and infra, and tools the
// engine cannot place (MCP, web).
func baseline1479StewardScope(req Request) (ok bool, why string) {
	if req.Worktree == "" {
		return false, "no task worktree known for this request"
	}
	pl := req.pl()
	wt, err := pl.resolve(req.Worktree, "")
	if err != nil {
		return false, "the task worktree cannot be placed"
	}
	isBash := req.Tool == "Bash" || (req.Tool == "" && req.Command != "")
	var p Parsed
	if isBash {
		p = splitCommand(req.Command, pl.windows)
		if len(p.Unparsed) > 0 || len(p.Segments) == 0 {
			// Parseability is named before the floor: the floor's own
			// "cannot be parsed" hit would not say which segment it meant.
			return false, baseline1479unparsedScopeWhy(p)
		}
	}
	if hit, hitOK := AutoAcceptFloor(req); hitOK {
		return false, "floor " + hit.ID + ": " + hit.Reason
	}
	inside := func(p string) bool { return pl.within(p, []string{wt}) }
	cwd := req.Cwd
	if cwd == "" {
		cwd = req.Worktree
	}
	switch {
	case isBash:
		for i, s := range p.Segments {
			var paths []string
			s, paths, err = scopedSegmentPaths(req, s, cwd)
			if err != nil {
				return false, baseline1479segmentRef(i, s) + ": " + err.Error()
			}
			fs := newFloorSeg(req, s, cwd)
			if len(fs.argv) == 0 {
				return false, baseline1479segmentRef(i, s) + ": an empty command segment"
			}
			if s.Dynamic || len(s.Env) > 0 || len(fs.assigns) > 0 {
				return false, baseline1479segmentRef(i, s) + ": the command uses a dynamic word or an environment assignment"
			}
			if why := baseline1479stewardHumanOnlyCommand(fs); why != "" {
				return false, baseline1479segmentRef(i, s) + ": " + why
			}
			floorReq := req
			floorReq.Tool = "Read"
			floorReq.Paths = paths
			if hit, ok := CheckFloorPaths(floorReq); ok {
				return false, baseline1479segmentRef(i, s) + ": floor " + hit.ID + ": " + hit.Reason
			}
			for _, path := range paths {
				if !inside(path) {
					return false, baseline1479segmentRef(i, s) + ": the command reaches outside the task worktree: " + path
				}
			}
			cwd = fs.cwdAfter()
		}
		return true, ""
	case req.Tool == "Edit" || req.Tool == "Write" || req.Tool == "MultiEdit" || req.Tool == "NotebookEdit":
		if len(req.Paths) == 0 {
			return false, "the file to write is not named"
		}
		for _, w := range req.Paths {
			r, rok := resolveFloor(req, w, cwd)
			if !rok || !inside(r) {
				return false, "the file is outside the task worktree: " + w
			}
		}
		return true, ""
	default:
		return false, "the tool " + req.Tool + " is not one Steward Mode judges"
	}
}

// baseline1479stewardHumanCommands are commands whose effects leave the worktree or touch
// the network, the host, money or infra, whatever their arguments.
var baseline1479stewardHumanCommands = map[string]bool{
	"curl": true, "wget": true, "ssh": true, "scp": true, "sftp": true, "rsync": true, "nc": true, "ncat": true,
	"telnet": true, "ftp": true, "npx": true, "bunx": true, "brew": true, "apt": true, "apt-get": true, "dnf": true, "yum": true,
	"apk": true, "gem": true, "pipx": true, "conda": true, "docker": true, "podman": true, "kubectl": true,
	"helm": true, "terraform": true, "tofu": true, "gcloud": true, "aws": true, "az": true, "cf": true,
	"wrangler": true, "sudo": true, "su": true, "doas": true, "launchctl": true, "systemctl": true, "kill": true,
	"pkill": true, "killall": true, "open": true, "smind": true, "gh": true, "chmod": true, "chown": true,
	"crontab": true, "defaults": true, "scutil": true, "networksetup": true, "osascript": true,
}

// baseline1479stewardInstallVerbs are the subcommands of a package manager that fetch or
// change what is installed; running its own scripts (test, build, run) is fine.
var baseline1479stewardInstallVerbs = map[string]map[string]bool{
	"npm":        {"install": true, "i": true, "add": true, "ci": true, "update": true, "upgrade": true, "remove": true, "rm": true, "uninstall": true, "publish": true, "link": true, "exec": true, "x": true, "create": true},
	"yarn":       {"install": true, "add": true, "up": true, "upgrade": true, "remove": true, "publish": true, "dlx": true, "create": true},
	"pnpm":       {"install": true, "i": true, "add": true, "update": true, "up": true, "remove": true, "rm": true, "publish": true, "dlx": true, "exec": true, "create": true},
	"bun":        {"install": true, "i": true, "add": true, "update": true, "remove": true, "rm": true, "publish": true, "x": true, "create": true, "link": true},
	"pip":        {"install": true, "uninstall": true, "download": true},
	"pip3":       {"install": true, "uninstall": true, "download": true},
	"uv":         {"add": true, "remove": true, "sync": true, "pip": true, "tool": true, "python": true},
	"go":         {"get": true, "install": true},
	"playwright": {"install": true},
	"cargo":      {"install": true, "add": true, "remove": true, "publish": true, "update": true},
}

// baseline1479stewardGitVerbs are the git subcommands Steward Mode may judge: local work on
// the task's own branch. Anything that reaches a remote, moves other refs or
// rewrites history is the Human's (push, fetch, pull, clone, remote, worktree,
// reset, rebase, merge, clean, config, submodule, ...).
var baseline1479stewardGitVerbs = map[string]bool{
	"status": true, "diff": true, "log": true, "show": true, "add": true, "commit": true, "rm": true, "mv": true,
	"restore": true, "switch": true, "checkout": true, "rev-parse": true, "ls-files": true, "blame": true,
	"grep": true, "describe": true, "show-ref": true, "branch": true, "apply": true, "cherry-pick": true,
}

func baseline1479stewardHumanOnlyCommand(fs *floorSeg) string {
	name := strings.ToLower(fs.name())
	name = strings.TrimSuffix(name, ".exe")
	if baseline1479stewardHumanCommands[name] {
		return name + " is network, host or infra: the Human decides"
	}
	rest := nonFlags(fs.argv[1:])
	verb := ""
	if len(rest) > 0 {
		verb = rest[0]
	}
	if verbs, ok := baseline1479stewardInstallVerbs[name]; ok && verbs[verb] {
		return name + " " + verb + " installs packages: the Human decides"
	}
	if name == "git" {
		g, gok := fs.parseGit()
		if !gok {
			return "the git command cannot be read"
		}
		if !baseline1479stewardGitVerbs[g.sub] {
			return "git " + g.sub + " is not local work on the task branch"
		}
		for _, w := range fs.argv[1:] {
			if w == g.sub {
				break
			}
			if w == "-c" || w == "--git-dir" || w == "--work-tree" || strings.HasPrefix(w, "--git-dir=") || strings.HasPrefix(w, "--work-tree=") {
				return "git global options that redirect the repository or its config are the Human's"
			}
		}
		if g.sub == "branch" {
			for _, a := range g.args {
				if a == "-d" || a == "-D" || a == "-m" || a == "-M" || a == "-c" || a == "-C" || strings.HasPrefix(a, "--delete") || strings.HasPrefix(a, "--move") || strings.HasPrefix(a, "--copy") || strings.HasPrefix(a, "--force") || a == "-f" {
					return "git branch " + a + " changes other branches: the Human decides"
				}
			}
		}
	}
	return ""
}

// baseline1479segmentRefMaxRunes caps the segment text a refusal reason quotes.
const baseline1479segmentRefMaxRunes = 60

// baseline1479segmentRef names one segment of a compound command in a refusal reason: its
// index and its elided text (clipped), so a person can see which part was
// refused without the reason ever carrying a heredoc body.
func baseline1479segmentRef(i int, seg Segment) string {
	text := strings.TrimSpace(seg.Raw)
	if text == "" {
		text = strings.Join(seg.Argv, " ")
	}
	if r := []rune(text); len(r) > baseline1479segmentRefMaxRunes {
		text = string(r[:baseline1479segmentRefMaxRunes]) + "…"
	}
	return fmt.Sprintf("segment %d (%s)", i, text)
}

// baseline1479unparsedScopeWhy is the refusal for a command the splitter could not fully
// analyse. It points at the last segment the splitter produced: scanning stops
// somewhere in or after it, so that is the closest honest location.
func baseline1479unparsedScopeWhy(p Parsed) string {
	if n := len(p.Segments); n > 0 {
		return baseline1479segmentRef(n-1, p.Segments[n-1]) + ": the command cannot be fully parsed"
	}
	return "the command cannot be fully parsed"
}

// baseline1479Normalize is the redacted-free, heredoc-elided text of a request that Steward
// Mode records and compares (the same form the audit's target takes): the
// normalized command for Bash, else the tool and its paths.
func baseline1479Normalize(req Request) string {
	if req.Tool == "Bash" || (req.Tool == "" && req.Command != "") {
		return splitCommand(req.Command, req.pl().windows).Normalized
	}
	return req.Tool + " " + strings.Join(req.Paths, " ")
}
