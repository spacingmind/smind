package permpolicy

import (
	"fmt"
	"strings"
)

// StewardScope reports whether a request is one Steward Mode (#1334) may judge
// instead of the Human: every effect stays inside the task worktree. It is
// compiled in, like AutoAcceptFloor, and it only ever narrows: ok=false
// means the request goes to the Human, with why as the reason. The floor
// (CheckFloor) has already denied what it denies before a request gets here;
// this adds the Human-only scopes the floor does not name: other paths, the
// network, package installs, host/system tools, money and infra, and tools the
// engine cannot place (MCP, web).
// Publish checks also read the worktree's current branch and origin locally.
func StewardScope(req Request) (ok bool, why string) {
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
			return false, unparsedScopeWhy(p)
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
		lv := &loopVars{}
		headMayMove := false
		for i, s := range p.Segments {
			lv.observe(s)
			concrete, cwhy := lv.concretize(req, s, cwd)
			if cwhy != "" {
				return false, segmentRef(i, s) + ": " + cwhy
			}
			for _, cs := range concrete {
				var paths []string
				cs, paths, err = scopedSegmentPaths(req, cs, cwd)
				if err != nil {
					return false, segmentRef(i, cs) + ": " + err.Error()
				}
				fs := newFloorSeg(req, cs, cwd)
				if len(fs.argv) == 0 {
					return false, segmentRef(i, cs) + ": an empty command segment"
				}
				if cs.Dynamic || len(cs.Env) > 0 || len(fs.assigns) > 0 {
					return false, segmentRef(i, cs) + ": the command uses a dynamic word or an environment assignment"
				}
				// A Lead's publish step (#1479): the push of its own branch and the
				// PR for it. The checks below still run, except that a PR body file
				// may sit in a temp dir (stewardPRCreateOK vetted it).
				publish := false
				if why := stewardHumanOnlyCommand(fs); why != "" {
					// A Supervisor's own orchestration command and a read-only gh
					// query (#1493) do not touch HEAD, so they skip the publish checks.
					if smindOK, smindPaths := stewardSmindOK(req, cs, fs, len(p.Segments), inside); smindOK {
						paths = smindPaths
					} else if !stewardGhReadOK(req, fs, inside) {
						if !stewardPushOK(req, fs, inside) {
							prOK, prWhy := stewardPRCreateCheck(req, fs, inside)
							if !prOK {
								if prWhy != "" {
									return false, segmentRef(i, cs) + ": " + prWhy
								}
								return false, segmentRef(i, cs) + ": " + why
							}
						}
						if headMayMove {
							return false, segmentRef(i, cs) + ": an earlier git segment may change HEAD or its branch: the Human decides"
						}
						publish = true
					}
				}
				floorReq := req
				floorReq.Tool = "Read"
				floorReq.Paths = paths
				if hit, ok := CheckFloorPaths(floorReq); ok {
					return false, segmentRef(i, cs) + ": floor " + hit.ID + ": " + hit.Reason
				}
				if !publish {
					for _, path := range paths {
						if !inside(path) {
							return false, segmentRef(i, cs) + ": the command reaches outside the task worktree: " + path
						}
					}
				}
				if !publish && stewardCommandName(fs) == "git" {
					g, ok := fs.parseGit()
					headMayMove = headMayMove || !ok || !stewardBranchStableGitVerbs[g.sub]
				}
				cwd = fs.cwdAfter()
			}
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

// stewardHumanCommands are commands whose effects leave the worktree or touch
// the network, the host, money or infra, whatever their arguments.
var stewardHumanCommands = map[string]bool{
	"curl": true, "wget": true, "ssh": true, "scp": true, "sftp": true, "rsync": true, "nc": true, "ncat": true,
	"telnet": true, "ftp": true, "npx": true, "bunx": true, "brew": true, "apt": true, "apt-get": true, "dnf": true, "yum": true,
	"apk": true, "gem": true, "pipx": true, "conda": true, "docker": true, "podman": true, "kubectl": true,
	"helm": true, "terraform": true, "tofu": true, "gcloud": true, "aws": true, "az": true, "cf": true,
	"wrangler": true, "sudo": true, "su": true, "doas": true, "launchctl": true, "systemctl": true, "kill": true,
	"pkill": true, "killall": true, "open": true, "smind": true, "gh": true, "chmod": true, "chown": true,
	"crontab": true, "defaults": true, "scutil": true, "networksetup": true, "osascript": true,
}

// stewardInstallVerbs are the subcommands of a package manager that fetch or
// change what is installed; running its own scripts (test, build, run) is fine.
var stewardInstallVerbs = map[string]map[string]bool{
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

// stewardGitVerbs are the git subcommands Steward Mode may judge: local work on
// the task's own branch. Anything that reaches a remote, moves other refs or
// rewrites history is the Human's (push, fetch, pull, clone, remote, worktree,
// reset, rebase, merge, clean, config, submodule, ...).
var stewardGitVerbs = map[string]bool{
	"status": true, "diff": true, "log": true, "show": true, "add": true, "commit": true, "rm": true, "mv": true,
	"restore": true, "switch": true, "checkout": true, "rev-parse": true, "ls-files": true, "blame": true,
	"grep": true, "describe": true, "show-ref": true, "branch": true, "apply": true, "cherry-pick": true,
	// Read-only readers of the object store and of remote-tracking refs
	// (origin/*): reading what is already fetched is local, not remote work (#1479).
	"ls-tree": true, "rev-list": true, "merge-base": true, "cat-file": true,
}

// These commands may advance HEAD's commit but keep it attached to the same
// branch. Other git verbs invalidate the branch lookup used by a later publish
// segment: that lookup runs before the shell executes any segment. A validated
// publish itself is also branch-stable, so push followed by PR creation works.
var stewardBranchStableGitVerbs = map[string]bool{
	"status": true, "diff": true, "log": true, "show": true, "rev-parse": true,
	"ls-files": true, "blame": true, "grep": true, "describe": true, "show-ref": true,
	"ls-tree": true, "rev-list": true, "merge-base": true, "cat-file": true,
	"add": true, "commit": true, "rm": true, "mv": true,
}

func stewardCommandName(fs *floorSeg) string {
	name := strings.ToLower(fs.name())
	return strings.TrimSuffix(name, ".exe")
}

func stewardHumanOnlyCommand(fs *floorSeg) string {
	name := stewardCommandName(fs)
	if stewardHumanCommands[name] {
		return name + " is network, host or infra: the Human decides"
	}
	rest := nonFlags(fs.argv[1:])
	verb := ""
	if len(rest) > 0 {
		verb = rest[0]
	}
	if verbs, ok := stewardInstallVerbs[name]; ok && verbs[verb] {
		return name + " " + verb + " installs packages: the Human decides"
	}
	if name == "git" {
		g, gok := fs.parseGit()
		if !gok {
			return "the git command cannot be read"
		}
		if !stewardGitVerbs[g.sub] {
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
		if g.sub == "cat-file" && !catFileReadOnly(g.args) {
			return "git cat-file " + strings.Join(g.args, " ") + " is not a plain object read: the Human decides"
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

// segmentRefMaxRunes caps the segment text a refusal reason quotes.
const segmentRefMaxRunes = 60

// segmentRef names one segment of a compound command in a refusal reason: its
// index and its elided text (clipped), so a person can see which part was
// refused without the reason ever carrying a heredoc body.
func segmentRef(i int, seg Segment) string {
	text := strings.TrimSpace(seg.Raw)
	if text == "" {
		text = strings.Join(seg.Argv, " ")
	}
	if r := []rune(text); len(r) > segmentRefMaxRunes {
		text = string(r[:segmentRefMaxRunes]) + "…"
	}
	return fmt.Sprintf("segment %d (%s)", i, text)
}

// unparsedScopeWhy is the refusal for a command the splitter could not fully
// analyse. It points at the last segment the splitter produced: scanning stops
// somewhere in or after it, so that is the closest honest location.
func unparsedScopeWhy(p Parsed) string {
	if n := len(p.Segments); n > 0 {
		return segmentRef(n-1, p.Segments[n-1]) + ": the command cannot be fully parsed"
	}
	return "the command cannot be fully parsed"
}

// Normalize is the redacted-free, heredoc-elided text of a request that Steward
// Mode records and compares (the same form the audit's target takes): the
// normalized command for Bash, else the tool and its paths.
func Normalize(req Request) string {
	if req.Tool == "Bash" || (req.Tool == "" && req.Command != "") {
		return splitCommand(req.Command, req.pl().windows).Normalized
	}
	return req.Tool + " " + strings.Join(req.Paths, " ")
}

// catFileReadOnly: `git cat-file -p|-t|-s|-e <object>`; the --batch family and
// --textconv/--filters read paths or stdin and stay the Human's.
func catFileReadOnly(args []string) bool {
	flags := 0
	for _, a := range args {
		if strings.HasPrefix(a, "-") {
			if a != "-p" && a != "-t" && a != "-s" && a != "-e" {
				return false
			}
			flags++
		}
	}
	return flags == 1
}
