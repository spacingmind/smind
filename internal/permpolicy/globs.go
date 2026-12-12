package permpolicy

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// nonPathArgs identifies only known text/pattern values. File-bearing flags
// (notably -f/-F) remain paths. -- ends option interpretation.
// Map membership means text; its value is true only for attached flag values.
func nonPathArgs(argv []string) map[int]bool {
	skip := map[int]bool{}
	if len(argv) == 0 {
		return skip
	}
	name := argv[0]
	commit := name == "git" && len(argv) > 1 && argv[1] == "commit"
	for i := 1; i < len(argv); i++ {
		w := argv[i]
		if w == "--" {
			break
		}
		separate := false
		switch name {
		case "grep", "rg":
			for _, f := range []string{"--include", "--exclude", "--exclude-dir", "--glob", "--iglob", "--regexp"} {
				if strings.HasPrefix(w, f+"=") {
					skip[i] = true
				}
				if w == f {
					separate = true
				}
			}
			if w == "-e" || (name == "rg" && w == "-g") {
				separate = true
			}
			if strings.HasPrefix(w, "-e") && len(w) > 2 || name == "rg" && strings.HasPrefix(w, "-g") && len(w) > 2 {
				skip[i] = true
			}
		case "gh":
			// The argument of --jq/-q/--template/-t is a jq filter or a Go
			// template, program text and not a path (#1493).
			for _, f := range []string{"--jq", "--template", "-q", "-t"} {
				if strings.HasPrefix(w, f+"=") {
					skip[i] = true
				}
				if w == f {
					separate = true
				}
			}
			if w == "-q" || w == "-t" {
				separate = true
			}
		case "git":
			if commit {
				if w == "-m" || w == "--message" {
					separate = true
				}
				if strings.HasPrefix(w, "--message=") || strings.HasPrefix(w, "-m") && len(w) > 2 {
					skip[i] = true
				}
			}
		}
		if separate && i+1 < len(argv) {
			i++
			skip[i] = false // separate value: an unquoted shell glob still expands
		}
	}
	return skip
}

func globReader(s Segment) bool {
	if len(s.Argv) == 0 {
		return false
	}
	switch s.Argv[0] {
	case "grep", "rg", "ls", "cat", "head", "tail", "wc":
		return true
	case "find":
		for _, w := range s.Argv[1:] {
			switch w {
			case "-exec", "-execdir", "-ok", "-okdir", "-delete", "-fprint", "-fprint0", "-fprintf", "-fls":
				return false
			}
		}
		return true
	}
	return false
}

// scopedSegmentPaths is shared by policy and Steward Mode. It preserves argv
// for rule matching and adds resolved glob matches to the paths being judged.
// Opaque expansions, redirects and non-readers never gain a glob exception.
func scopedSegmentPaths(req Request, s Segment, cwd string) (Segment, []string, error) {
	paths, err := segmentPaths(req.pl(), s, cwd)
	if err != nil {
		return s, nil, err
	}
	if !globReader(s) || s.otherDynamic || len(s.Env) > 0 || len(s.Redirects) > 0 {
		return s, paths, nil
	}
	skip := nonPathArgs(s.Argv)
	for i := range s.Argv {
		if !s.globArgs[i] {
			continue
		}
		if skip[i] {
			continue
		}
		if i == 0 {
			return s, paths, nil
		}
		matches, err := confinedGlob(req, s.Argv[i], cwd)
		if err != nil {
			return s, nil, err
		}
		paths = append(paths, matches...)
	}
	// Clear only expansion bits the splitter specifically attributed to globs.
	if len(s.globArgs) > 0 {
		s.Dynamic = false
	}
	// A fake/Windows flavour must not accidentally use the host filesystem.
	for _, w := range s.Argv {
		if strings.ContainsAny(w, "$`") || req.pl().windows && hasPercentVar(w) {
			s.Dynamic = true
		}
	}
	return s, paths, nil
}

// Walk one component at a time: never list an outside directory, including
// one reached through a symlink. Resolve each match before using it again.
func confinedGlob(req Request, pattern, cwd string) ([]string, error) {
	pl := req.pl()
	refuse := func() ([]string, error) {
		return nil, fmt.Errorf("glob %q cannot be expanded inside the task worktree", pattern)
	}
	if _, ok := pl.fs.(osFS); !ok || pl.windows != hostPlatform().windows || req.Worktree == "" || strings.ContainsAny(pattern, "$`\\") || strings.Contains(pattern, "**") {
		return refuse()
	}
	// Only the plain home form is understood; ~user, ~+ and ~- must not
	// be mistaken for relative directories inside the worktree.
	if strings.HasPrefix(pattern, "~") && !strings.HasPrefix(pattern, "~/") {
		return refuse()
	}
	for _, part := range strings.Split(pattern, string(filepath.Separator)) {
		if part == ".." {
			return refuse()
		}
	}
	pattern, err := pl.expandHome(pattern)
	if err != nil {
		return refuse()
	}
	// Find the literal directory prefix in the word, before adding cwd:
	// metacharacters in the actual cwd are not shell pattern characters.
	first := strings.IndexAny(pattern, "*?[")
	if first < 0 {
		return refuse()
	}
	cut := strings.LastIndex(pattern[:first], string(filepath.Separator))
	prefix, tail := ".", pattern
	if cut >= 0 {
		prefix, tail = pattern[:cut+1], pattern[cut+1:]
	}
	if !filepath.IsAbs(prefix) {
		resolvedCwd, err := pl.resolve(cwd, "")
		if err != nil || !pl.within(resolvedCwd, []string{req.Worktree}) {
			return refuse()
		}
		prefix = filepath.Join(resolvedCwd, prefix)
	}
	wt, err := pl.resolve(req.Worktree, "")
	if err != nil {
		return refuse()
	}
	// Check the literal prefix before any ReadDir.
	root, err := pl.resolve(prefix, "")
	if err != nil || !pl.within(root, []string{wt}) {
		return refuse()
	}
	current := []string{prefix}
	for _, part := range strings.Split(tail, string(filepath.Separator)) {
		var next []string
		for _, dir := range current {
			resolved, err := pl.resolve(dir, "")
			if err != nil || !pl.within(resolved, []string{wt}) {
				return refuse()
			}
			if strings.ContainsAny(part, "*?[") {
				matchPattern, ok := shellGlobPattern(part)
				if !ok {
					return refuse()
				}
				entries, err := os.ReadDir(dir)
				if err != nil {
					return refuse()
				}
				for _, entry := range entries {
					// Shell globs need an explicit leading dot for hidden names.
					if strings.HasPrefix(entry.Name(), ".") && !strings.HasPrefix(part, ".") {
						continue
					}
					match, err := filepath.Match(matchPattern, entry.Name())
					if err != nil {
						return refuse()
					}
					if match {
						candidate := filepath.Join(dir, entry.Name())
						r, err := pl.resolve(candidate, "")
						if err != nil || !pl.within(r, []string{wt}) || strings.HasPrefix(entry.Name(), "-") {
							return refuse()
						}
						next = append(next, candidate)
					}
				}
			} else {
				candidate := filepath.Join(dir, part)
				r, err := pl.resolve(candidate, "")
				if err != nil || !pl.within(r, []string{wt}) {
					return refuse()
				}
				if _, err := os.Stat(candidate); err != nil {
					return refuse()
				}
				next = append(next, candidate)
			}
		}
		current = next
	}
	if len(current) == 0 {
		return refuse()
	}
	for i, p := range current {
		current[i], err = pl.resolve(p, "")
		if err != nil {
			return refuse()
		}
	}
	return current, nil
}

// filepath.Match uses ^ for negation; shells also use !. Locale-dependent
// ranges and POSIX character/collating classes are not safely representable
// by filepath.Match, so they stay ask rather than judging a subset of matches.
func shellGlobPattern(part string) (string, bool) {
	inClass := false
	for _, c := range part {
		switch c {
		case '[':
			if inClass {
				return "", false
			}
			inClass = true
		case ']':
			inClass = false
		case '-':
			if inClass {
				return "", false
			}
		}
	}
	return strings.ReplaceAll(part, "[!", "[^"), true
}
