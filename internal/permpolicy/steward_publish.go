package permpolicy

import (
	"context"
	"regexp"
	"strings"
)

// steward_publish.go -- what Steward Mode may judge beyond local work (#1479):
// a Lead's publish step (push of the task's own branch, `gh pr create` for it)
// and read-only chains with loop variables. Everything here only widens what
// the Steward may be asked about, never what it must allow: the floor ran
// before this, and every shape not spelled out below stays the Human's.

// stewardPushOK reports whether fs is `git push [-q|-v|-u ...] origin HEAD` or
// `... origin <task branch>`, run inside the task worktree whose current branch
// is the task branch. Force, delete, a +refspec, another remote or branch,
// --mirror/--all/--tags and every other flag fail: only the benign flags
// (benignPushFlags) may stand between `push` and `origin`.
func stewardPushOK(req Request, fs *floorSeg, inside func(string) bool) bool {
	if req.TaskBranch == "" || len(fs.argv) < 4 || fs.name() != "git" || fs.argv[1] != "push" || len(fs.wrappers) > 0 {
		return false
	}
	var rest []string
	for _, w := range fs.argv[2:] {
		if benignPushFlags[w] {
			continue
		}
		rest = append(rest, w)
	}
	if len(rest) != 2 || rest[0] != "origin" || (rest[1] != "HEAD" && rest[1] != req.TaskBranch) {
		return false
	}
	return onTaskBranch(req, fs.cwd, inside)
}

// onTaskBranch reports whether dir is inside the task worktree and its
// current branch is the request's task branch.
// This snapshot is only valid for publication when StewardScope has also
// ruled out earlier segments that could change HEAD's branch.
func onTaskBranch(req Request, dir string, inside func(string) bool) bool {
	if req.TaskBranch == "" || dir == "" {
		return false
	}
	rc, err := req.pl().resolve(dir, "")
	if err != nil || !inside(rc) {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), pushResolveTimeout)
	defer cancel()
	branch, err := gitRead(ctx, rc, "symbolic-ref", "--short", "HEAD")
	return err == nil && branch == req.TaskBranch
}

var ghRepoSlug = regexp.MustCompile(`^[A-Za-z0-9._-]+/[A-Za-z0-9._-]+$`)

// stewardPRCreateCheck reports whether fs is `gh pr create` for the task branch
// against the workspace's base branch: an explicit --base equal to
// req.BaseBranch, --head (when given) equal to the task branch, --repo (when
// given) equal to origin's own slug, and otherwise only title, body, a body
// file under the task worktree or a temp dir, --draft and --fill. It runs in the
// task worktree on the task branch. Anything else (--web, reviewers,
// templates, another base) stays the Human's. When ok is false and why is
// non-empty, why names the concrete out-of-scope reason (e.g. an out-of-worktree
// --body-file, #1526) instead of falling back to the generic gh message.
func stewardPRCreateCheck(req Request, fs *floorSeg, inside func(string) bool) (ok bool, why string) {
	argv := fs.argv
	if req.TaskBranch == "" || req.BaseBranch == "" || len(argv) < 3 || fs.name() != "gh" || argv[1] != "pr" || argv[2] != "create" || len(fs.wrappers) > 0 {
		return false, ""
	}
	var base, repo string
	args := argv[3:]
	for i := 0; i < len(args); i++ {
		w := args[i]
		name, val, hasVal := strings.Cut(w, "=")
		if !strings.HasPrefix(w, "-") || !hasVal {
			name = w
		}
		switch name {
		case "--draft", "-d", "--fill", "-f":
			if hasVal {
				return false, ""
			}
			continue
		case "--base", "-B", "--head", "-H", "--repo", "-R", "--title", "-t", "--body", "-b", "--body-file", "-F":
		default:
			return false, ""
		}
		if !hasVal {
			if i+1 >= len(args) {
				return false, ""
			}
			i++
			val = args[i]
		}
		switch name {
		case "--base", "-B":
			base = val
		case "--head", "-H":
			if val != req.TaskBranch {
				return false, ""
			}
		case "--repo", "-R":
			repo = val
		case "--body-file", "-F":
			if !stewardBodyFileOK(req, val, fs.cwd, inside) {
				if val == "-" {
					return false, "gh pr create --body-file - reads stdin: the Human decides"
				}
				return false, "path " + val + " (--body-file) is outside the task worktree; put it under the task worktree, scratch dir, or system temp dir"
			}
		}
	}
	if base != req.BaseBranch {
		return false, ""
	}
	if repo != "" && !originIsRepo(req, fs.cwd, repo, inside) {
		return false, ""
	}
	return onTaskBranch(req, fs.cwd, inside), ""
}

// stewardBodyFileOK: a PR body file the agent wrote lives in the task
// worktree, the task's own scratch dir or a system temp dir; nothing else is
// read into a public PR body.
func stewardBodyFileOK(req Request, path, cwd string, inside func(string) bool) bool {
	if path == "" || path == "-" || strings.ContainsAny(path, "$`") {
		return false
	}
	pl := req.pl()
	r, err := pl.resolve(path, cwd)
	if err != nil {
		return false
	}
	if inside(r) || inOwnScratch(req, r) {
		return true
	}
	return pl.within(r, tempRoots(pl))
}

// originIsRepo reports whether the worktree's origin URL names owner/name.
func originIsRepo(req Request, dir, slug string, inside func(string) bool) bool {
	if !ghRepoSlug.MatchString(slug) {
		return false
	}
	rc, err := req.pl().resolve(dir, "")
	if err != nil || !inside(rc) {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), pushResolveTimeout)
	defer cancel()
	url, err := gitRead(ctx, rc, "remote", "get-url", "origin")
	if err != nil {
		return false
	}
	url = strings.TrimSuffix(strings.TrimSuffix(url, "/"), ".git")
	return strings.HasSuffix(strings.ToLower(url), "/"+strings.ToLower(slug)) || strings.HasSuffix(strings.ToLower(url), ":"+strings.ToLower(slug))
}

// --- read-only chains ---------------------------------------------------

// stewardDynamicReadOnly are the commands whose dynamic words the Steward may
// judge: they only print or read what their literal-expanded arguments name.
var stewardDynamicReadOnly = map[string]bool{
	"echo": true, "printf": true, "head": true, "tail": true, "wc": true, "ls": true, "cmp": true, "cat": true,
}

// stewardLoopKeywords are the shell keywords that may precede a command word
// without turning the segment into something else.
var stewardLoopKeywords = map[string]bool{"do": true, "then": true, "else": true}

var shellVarRef = regexp.MustCompile(`\$(\?|\{[A-Za-z_][A-Za-z0-9_]*\}|[A-Za-z_][A-Za-z0-9_]*)`)

// loopVars tracks `for NAME in literal words; do ... done` bindings while the
// segments of one command are walked.
type loopVars struct {
	stack []loopBinding
}

type loopBinding struct {
	name   string
	values []string // nil = unusable (a value was not a plain literal)
}

// shellLoopDone is a shell keyword, unrelated to a run's lifecycle status.
const shellLoopDone = "done"

// observe updates the stack for a `for` or `done` segment.
func (lv *loopVars) observe(s Segment) {
	if len(s.Argv) == 0 {
		return
	}
	switch {
	case s.Argv[0] == "for" && len(s.Argv) >= 4 && s.Argv[2] == "in":
		b := loopBinding{name: s.Argv[1]}
		ok := !s.Dynamic
		for _, v := range s.Argv[3:] {
			if v == "" || v == "." || v == ".." || strings.HasPrefix(v, "-") || strings.HasPrefix(v, "~") || strings.ContainsAny(v, "/\\$`{}*?[") {
				ok = false
			}
		}
		if ok {
			b.values = append([]string(nil), s.Argv[3:]...)
		}
		lv.stack = append(lv.stack, b)
	case s.Argv[0] == shellLoopDone && len(lv.stack) > 0:
		lv.stack = lv.stack[:len(lv.stack)-1]
	}
}

func (lv *loopVars) lookup(name string) ([]string, bool) {
	for i := len(lv.stack) - 1; i >= 0; i-- {
		if lv.stack[i].name == name {
			return lv.stack[i].values, lv.stack[i].values != nil
		}
	}
	return nil, false
}

const maxLoopExpansion = 64

// concretize turns one segment into the segments the Steward judges. A
// segment with no dynamic word is itself. A dynamic one is judged only as a
// read-only command (stewardDynamicReadOnly, in command position and literal)
// whose every dynamic word is `$?` or a reference to a literal `for` variable;
// each value of those variables is substituted and each result judged as a
// static segment. why is the refusal otherwise (a dynamic command word or
// redirect target, a write command, an unknown variable, command or arithmetic
// substitution).
func (lv *loopVars) concretize(req Request, s Segment, cwd string) (out []Segment, why string) {
	if !s.Dynamic || !s.otherDynamic {
		return []Segment{s}, ""
	}
	fs := newFloorSeg(req, s, cwd)
	if len(fs.argv) == 0 || strings.ContainsAny(fs.argv[0], "$`{") {
		return nil, "a dynamic word in command position"
	}
	for _, w := range fs.wrappers {
		if !stewardLoopKeywords[w] {
			return nil, "a dynamic word in a wrapped command"
		}
	}
	if len(s.Env) > 0 || len(fs.assigns) > 0 {
		return nil, "a dynamic word with an environment assignment"
	}
	if !stewardDynamicReadOnly[fs.name()] {
		return nil, "a dynamic word outside a read-only command's arguments (" + fs.name() + " is not one)"
	}
	for _, r := range s.Redirects {
		if r.Target != "" {
			return nil, "a dynamic word in a command that redirects its output"
		}
	}
	// Distinct variables used by this segment, each with its value list.
	names := map[string][]string{}
	var order []string
	for _, w := range s.Argv {
		for _, m := range shellVarRef.FindAllStringSubmatch(w, -1) {
			ref := strings.Trim(m[1], "{}")
			if ref == "?" {
				continue
			}
			if _, seen := names[ref]; seen {
				continue
			}
			vals, ok := lv.lookup(ref)
			if !ok {
				return nil, "$" + ref + " is not a literal loop variable"
			}
			names[ref] = vals
			order = append(order, ref)
		}
	}
	combos := [][]string{{}}
	for _, n := range order {
		var next [][]string
		for _, c := range combos {
			for _, v := range names[n] {
				next = append(next, append(append([]string(nil), c...), v))
			}
		}
		if len(next) > maxLoopExpansion {
			return nil, "the loop expands to too many commands"
		}
		combos = next
	}
	for _, combo := range combos {
		cs := s
		cs.Argv = make([]string, len(s.Argv))
		for i, w := range s.Argv {
			cs.Argv[i] = shellVarRef.ReplaceAllStringFunc(w, func(m string) string {
				ref := strings.Trim(m[1:], "{}")
				if ref == "?" {
					return "0"
				}
				for k, n := range order {
					if n == ref {
						return combo[k]
					}
				}
				return m
			})
			if strings.ContainsAny(cs.Argv[i], "$`") || strings.Contains(cs.Argv[i], "{") {
				return nil, "a dynamic word that is not a plain variable"
			}
		}
		cs.Dynamic, cs.otherDynamic = false, false
		if len(s.globArgs) > 0 {
			cs.Dynamic = true
		}
		out = append(out, cs)
	}
	return out, ""
}
