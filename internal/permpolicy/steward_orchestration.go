package permpolicy

import (
	"regexp"
	"strconv"
	"strings"
)

// steward_orchestration.go -- two more shapes Steward Mode may judge (#1493),
// both explicit allowlists that only widen what the Steward is asked about:
//
//   - a Supervisor seat's own orchestration commands (`smind task new|send|...`,
//     `smind validation request|...`), so an unattended Supervisor can follow its
//     Leads and dispatch work without stopping at the Human;
//   - read-only `gh pr|issue list|view|checks|diff`, whose `--jq`/`--template`
//     filters are program text, not paths (nonPathArgs).
//
// Everything else that names smind or gh stays the Human's: stop, serve, task
// approve/deny, permission grants, profile or config edits, any flag that
// aims a command at another daemon, host or workspace.

var (
	idWord    = regexp.MustCompile(`^[0-9]+$`)
	nameWord  = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
	branchWrd = regexp.MustCompile(`^[A-Za-z0-9._/-]+$`)
)

// smindValueFlags take one value; smindBoolFlags take none. They are the union
// over the allowed verbs. Left out on purpose: --host/--url/--token (another
// daemon), --space and a workspace id other than the caller's (another
// workspace), --mode/--auto-accept/--approval-policy (permissions),
// --budget (spend), --no-worktree (the main checkout).
var smindValueFlags = map[string]bool{
	"--profile": true, "--model": true, "--base": true, "--branch": true, "--parent": true,
	"--chat": true, "--kinds": true, "--until": true, "--when-busy": true, "--tail": true, "--thinking": true,
	"--commit": true,
}
var smindBoolFlags = map[string]bool{
	"--detach": true, "--follow": true, "--json": true, "--verbose": true, "--all": true, "--archived": true,
	"--no-seed": true, "--no-ci-gate": true, "-f": true,
}

// smindOrchestrationVerbs maps the allowed `smind <group> <verb>` pairs to the
// shape of their positional arguments.
var smindOrchestrationVerbs = map[string]string{
	"task new":                   "workspace-title", // <ownWorkspaceId> <title...>
	"task ls":                    "workspace",       // <ownWorkspaceId>
	"task send":                  "id-text",         // <taskId> <text...>
	"task follow":                "follow",          // <ownTaskId> <targetTaskId>
	"task unfollow":              "follow",
	"task runs":                  "names",
	"task logs":                  "run",
	"task show":                  "names",
	"task queue ls":              "none",
	"task chat new":              "id-text",
	"task chat ls":               "names",
	"validation request":         "ids",
	"validation list":            "ids",
	"validation show":            "validation",
	"validation status":          "ids",
	"validation contract submit": "contract-file",
	"validation contract show":   "ids",
}

// stewardSmindOK reports whether fs is one allowed Supervisor orchestration
// command: a Supervisor-role seat (SeatRole of the profile name), exactly one
// segment with no redirect or wrapper, a verb from smindOrchestrationVerbs, only
// the flags above, and positionals of the verb's shape. A task id cannot be
// mapped to the caller's tree by syntax alone: the daemon supplies a trusted
// ownership resolver. Unknown ownership keeps the decision with the Human.
// paths are the files the command reads, for the caller's inside-worktree check.
func stewardSmindOK(req Request, seg Segment, fs *floorSeg, nSegs int, inside func(string) bool) (ok bool, paths []string) {
	if SeatRole(req.Seat) != "supervisor" || nSegs != 1 || len(seg.Redirects) > 0 || len(fs.wrappers) > 0 || fs.name() != "smind" {
		return false, nil
	}
	var words []string
	flags := map[string]string{}
	args := fs.argv[1:]
	for i := 0; i < len(args); i++ {
		w := args[i]
		if !strings.HasPrefix(w, "-") || w == "-" {
			words = append(words, w)
			continue
		}
		name, val, hasVal := strings.Cut(w, "=")
		if _, duplicate := flags[name]; duplicate {
			return false, nil
		}
		switch {
		case smindBoolFlags[name] && !hasVal:
			flags[name] = ""
		case smindValueFlags[name]:
			if !hasVal {
				if i+1 >= len(args) {
					return false, nil
				}
				i++
				val = args[i]
			}
			if val == "" || strings.ContainsAny(val, "$`") {
				return false, nil
			}
			flags[name] = val
		default:
			return false, nil
		}
	}
	// The verb is the leading words, longest match first: no global flag may
	// precede it (a flag before the verb is rejected above only if unknown, and
	// every known flag is valid after the verb only).
	if len(fs.argv) < 2 || strings.HasPrefix(fs.argv[1], "-") {
		return false, nil
	}
	var key, shape string
	for n := min(3, len(words)); n >= 2; n-- {
		if s, found := smindOrchestrationVerbs[strings.Join(words[:n], " ")]; found {
			key, shape = strings.Join(words[:n], " "), s
			words = words[n:]
			break
		}
	}
	if key == "" {
		return false, nil
	}
	// Flags are per verb: a union alone could reinterpret an ID or change
	// the command's authority when a CLI gains another flag.
	allowedFlags := map[string]string{
		"task new":                   "--profile --model --base --branch --parent",
		"task ls":                    "--json --all --archived --parent",
		"task send":                  "--profile --model --chat --detach --verbose --thinking --when-busy",
		"task follow":                "--kinds --until --chat",
		"task unfollow":              "",
		"task runs":                  "--json --chat",
		"task logs":                  "--tail --follow -f --verbose",
		"task show":                  "--json",
		"task queue ls":              "--chat",
		"task chat new":              "--no-seed",
		"task chat ls":               "--all",
		"validation request":         "--commit --no-ci-gate --json",
		"validation list":            "--json",
		"validation show":            "--json",
		"validation status":          "--json",
		"validation contract submit": "--json",
		"validation contract show":   "--json",
	}
	for flag := range flags {
		if !strings.Contains(" "+allowedFlags[key]+" ", " "+flag+" ") {
			return false, nil
		}
	}
	inScope := func(kind, id string) bool {
		return req.OrchestrationScope != nil && req.OrchestrationScope(kind, id)
	}
	if chat, has := flags["--chat"]; has && !inScope("chat", chat) {
		return false, nil
	}
	own := strconv.FormatInt(req.TaskID, 10)
	ownWS := strconv.FormatInt(req.WorkspaceID, 10)
	if v, has := flags["--parent"]; has && (req.TaskID == 0 || v != own) {
		return false, nil
	}
	all := func(re *regexp.Regexp) bool {
		for _, w := range words {
			if !re.MatchString(w) {
				return false
			}
		}
		return true
	}
	switch shape {
	case "none":
		return len(words) == 0 && flags["--chat"] != "", nil
	case "workspace":
		return len(words) == 1 && req.WorkspaceID != 0 && words[0] == ownWS, nil
	case "workspace-title":
		return len(words) >= 2 && req.WorkspaceID != 0 && words[0] == ownWS, nil
	case "id-text":
		return len(words) >= 1 && idWord.MatchString(words[0]) && inScope("task", words[0]), nil
	case "follow":
		return len(words) == 2 && req.TaskID != 0 && words[0] == own && idWord.MatchString(words[1]) && inScope("task", words[1]), nil
	case "names":
		return len(words) == 1 && all(idWord) && inScope("task", words[0]), nil
	case "run", "validation":
		return len(words) == 1 && all(nameWord) && inScope(shape, words[0]), nil
	case "ids":
		return len(words) == 1 && idWord.MatchString(words[0]) && inScope("task", words[0]), nil
	case "contract-file":
		if len(words) != 2 || !idWord.MatchString(words[0]) || !inScope("task", words[0]) || strings.ContainsAny(words[1], "$`") {
			return false, nil
		}
		r, err := req.pl().resolve(words[1], fs.cwd)
		if err != nil || !inside(r) {
			return false, nil
		}
		return true, []string{r}
	}
	return false, nil
}

// ghReadVerbs are the read-only `gh <group> <verb>` pairs the Steward may judge.
var ghReadVerbs = map[string]bool{
	"pr list": true, "pr view": true, "pr checks": true, "pr diff": true,
	"issue list": true, "issue view": true,
}

// ghReadValueFlags take a value; ghReadBoolFlags take none. --web/-w (opens a
// browser), --watch (a polling loop), --repo to another repository and every
// unknown flag are left out.
var ghReadValueFlags = map[string]bool{
	"--json": true, "--jq": true, "-q": true, "--template": true, "-t": true, "--state": true, "-s": true,
	"--limit": true, "-L": true, "--search": true, "-S": true, "--author": true, "-A": true, "--label": true, "-l": true,
	"--base": true, "-B": true, "--head": true, "-H": true, "--assignee": true, "-a": true, "--app": true,
	"--milestone": true, "-m": true, "--repo": true, "-R": true,
}
var ghReadBoolFlags = map[string]bool{
	"--comments": true, "-c": true, "--name-only": true, "--patch": true, "--required": true, "--draft": true, "-d": true,
}

// stewardGhReadOK reports whether fs is a read-only `gh pr|issue list|view|checks|diff`
// with only the flags above, `--repo` (when given) naming origin's own repository,
// and plain number or branch positionals.
func stewardGhReadOK(req Request, fs *floorSeg, inside func(string) bool) bool {
	if fs.name() != "gh" || len(fs.wrappers) > 0 || len(fs.argv) < 3 || !ghReadVerbs[fs.argv[1]+" "+fs.argv[2]] {
		return false
	}
	args := fs.argv[3:]
	for i := 0; i < len(args); i++ {
		w := args[i]
		if !strings.HasPrefix(w, "-") {
			if !branchWrd.MatchString(w) {
				return false
			}
			continue
		}
		name, val, hasVal := strings.Cut(w, "=")
		switch {
		case ghReadBoolFlags[name] && !hasVal:
		case ghReadValueFlags[name]:
			if !hasVal {
				if i+1 >= len(args) {
					return false
				}
				i++
				val = args[i]
			}
			if name == "--repo" || name == "-R" {
				if !originIsRepo(req, fs.cwd, val, inside) {
					return false
				}
			}
		default:
			return false
		}
	}
	return true
}
