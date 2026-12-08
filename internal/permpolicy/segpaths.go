package permpolicy

import (
	"errors"
	"strings"
)

// SegmentPaths returns every path one simple command names, resolved the way
// the engine judges them (ResolvePath: absolute, links followed), so a rule
// can ask "did everything this command touches stay inside paths.within?".
//
// Dynamic words ($VAR, `cmd`, globs) are skipped rather than guessed at —
// the segment itself stays Dynamic, which no allow ever covers — and a word
// that fails to resolve aborts the whole call with that error, so the caller
// escalates instead of judging a subset of the paths.
func SegmentPaths(seg Segment, cwd string) ([]string, error) {
	return segmentPaths(hostPlatform(), seg, cwd)
}

func segmentPaths(pl *platform, seg Segment, cwd string) ([]string, error) {
	var out []string
	seen := map[string]bool{}
	add := func(resolved string) {
		if !seen[resolved] {
			seen[resolved] = true
			out = append(out, resolved)
		}
	}
	skip, attached := scriptArgs(seg.Argv)
	for i := range nonPathArgs(seg.Argv) {
		if skip == nil {
			skip = map[int]bool{}
		}
		skip[i] = true
	}
	for i := 1; i < len(seg.Argv); i++ {
		if skip[i] {
			continue // program text of perl/sed, not a path
		}
		w := seg.Argv[i]
		// A flag word contributes nothing of its own; --flag=value names the
		// value only.
		if strings.HasPrefix(w, "-") {
			eq := strings.IndexByte(w, '=')
			if eq < 0 {
				continue
			}
			w = w[eq+1:]
		}
		if w == "" || pl.dynamicWord(w) && !seg.literalGlobs[i] {
			continue
		}
		resolved, err := pl.resolve(w, cwd)
		if err != nil {
			if pl.nonPathWord(w, err) {
				continue
			}
			return nil, err
		}
		add(resolved)
	}
	for _, w := range attached { // sed -fFILE
		if w == "" || pl.dynamicWord(w) {
			continue
		}
		resolved, err := pl.resolve(w, cwd)
		if err != nil {
			return nil, err
		}
		add(resolved)
	}
	for _, rd := range seg.Redirects {
		// Only a file redirect is a write path: fd duplications, /dev/null and
		// a here-doc's delimiter name no file the shell writes.
		switch rd.Kind(pl) {
		case RedirectFdDup, RedirectDevNull, RedirectHeredoc:
			continue
		}
		if pl.dynamicWord(rd.Target) {
			continue
		}
		resolved, err := pl.resolve(rd.Target, cwd)
		if err != nil {
			return nil, err
		}
		add(resolved)
	}
	return out, nil
}

// dynamicWord matches the characters that made the splitter call a word
// dynamic: $ and ` expand, and * ? [ glob, so the literal the engine sees is
// not the path the shell will act on.
func dynamicWord(w string) bool {
	return strings.ContainsAny(w, "$`*?[")
}

// dynamicWord is the flavour's view: on Windows a %VAR% expansion is dynamic too.
func (pl *platform) dynamicWord(w string) bool {
	return dynamicWord(w) || (pl.windows && hasPercentVar(w))
}

// hasPercentVar reports a '%' followed later by another '%' (%TEMP%).
func hasPercentVar(w string) bool {
	i := strings.IndexByte(w, '%')
	return i >= 0 && strings.IndexByte(w[i+1:], '%') >= 0
}

// nonPathWord reports a Windows word that cannot name a path that escapes
// anything: it failed with errUnrepresentable but is a refspec, key:value
// word or URL (https://x, ssh://git@h/x: no backslash, a ':' at index >= 2
// with no '/' before it; a single letter before ':' is a drive), or it has no separator and no drive prefix (a commit message "feat: x", "a|b",
// a trailing-dot name). It is skipped rather than aborting the call.
func (pl *platform) nonPathWord(w string, err error) bool {
	if !pl.windows || !errors.Is(err, errUnrepresentable) {
		return false
	}
	if !strings.Contains(w, `\`) {
		if i := strings.IndexByte(w, ':'); i >= 2 && !strings.Contains(w[:i], "/") {
			return true
		}
	}
	if strings.ContainsAny(w, `/\`) {
		return false
	}
	return !(len(w) >= 2 && isLetter(w[0]) && w[1] == ':')
}
