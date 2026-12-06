package permpolicy

import (
	"path/filepath"
	"strings"
)

// scriptArgs finds the words of a perl or sed command that are program text,
// not filesystem paths, so segmentPaths neither resolves them (a script like
// s/a/b/ would become <cwd>/s/a/b/, or abort with "cannot resolve path" when
// the cwd is unknown) nor lets them count as in-worktree paths.
//
// skip holds the argv indexes to ignore; paths holds attached `-fFILE` values,
// which are script FILES and stay paths. The model is deliberately minimal: perl
// -e/-E and sed -e/--expression/-f/--file plus sed's first bare word when no
// -e/-f is given. Any other flag keeps the old behaviour (its words resolve),
// so a miss can only over-ask, never hide a file operand.
func scriptArgs(argv []string) (skip map[int]bool, paths []string) {
	if len(argv) < 2 {
		return nil, nil
	}
	switch cmdBase(argv[0]) {
	case "perl":
		return perlScriptArgs(argv)
	case "sed":
		return sedScriptArgs(argv)
	}
	return nil, nil
}

// cmdBase is the lowercased program name without directory, .exe or a perl
// version suffix (perl5.38 -> perl, gsed -> sed).
func cmdBase(argv0 string) string {
	b := strings.ToLower(filepath.Base(strings.ReplaceAll(argv0, `\`, "/")))
	b = strings.TrimSuffix(b, ".exe")
	switch {
	case b == "perl" || (strings.HasPrefix(b, "perl5") && !strings.ContainsAny(b[4:], "abcdefghijklmnopqrstuvwxyz")):
		return "perl"
	case b == "sed" || b == "gsed":
		return "sed"
	}
	return b
}

// perlScriptArgs skips the word after a bare -e/-E and an attached -e'code'
// word. Switch clusters are read left to right: -0 takes octal digits, and
// i, F, I, M, m, x, V, C, l, d, D take the rest of the word, so "-0pi" ends in
// -i with an empty suffix and "-pi.bak" never reads the suffix as -e.
func perlScriptArgs(argv []string) (map[int]bool, []string) {
	skip := map[int]bool{}
	for i := 1; i < len(argv); i++ {
		w := argv[i]
		if w == "--" {
			break
		}
		if len(w) < 2 || w[0] != '-' || w[1] == '-' {
			if !strings.HasPrefix(w, "-") {
				break // the program file: a path; what follows are its arguments
			}
			continue
		}
		cl := w[1:]
	cluster:
		for j := 0; j < len(cl); j++ {
			switch cl[j] {
			case '0':
				for j+1 < len(cl) && strings.ContainsRune("01234567", rune(cl[j+1])) {
					j++
				}
			case 'i', 'F', 'I', 'M', 'm', 'x', 'V', 'C', 'l', 'd', 'D':
				break cluster
			case 'e', 'E':
				skip[i] = true // attached code (-e'..') is part of this word
				if j == len(cl)-1 && i+1 < len(argv) {
					i++
					skip[i] = true
				}
				break cluster
			}
		}
	}
	return skip, nil
}

// sedScriptArgs skips -e/--expression scripts and, with no -e/-f at all, the
// first bare word. -f/--file values are returned as paths when attached.
func sedScriptArgs(argv []string) (map[int]bool, []string) {
	skip := map[int]bool{}
	var paths []string
	hasScript := false
	firstBare := -1
	for i := 1; i < len(argv); i++ {
		w := argv[i]
		if w == "--" {
			if firstBare < 0 && i+1 < len(argv) {
				firstBare = i + 1
			}
			break
		}
		if len(w) < 2 || w[0] != '-' {
			if w != "" && !strings.HasPrefix(w, "-") && firstBare < 0 { // "" is macOS -i ''""
				firstBare = i
			}
			continue
		}
		if w[1] == '-' {
			name, _, attached := strings.Cut(w[2:], "=")
			switch {
			case len(name) >= 3 && strings.HasPrefix("expression", name):
				hasScript = true
				skip[i] = true
				if !attached && i+1 < len(argv) {
					i++
					skip[i] = true
				}
			case len(name) >= 2 && strings.HasPrefix("file", name):
				hasScript = true
			}
			continue
		}
		cl := w[1:]
	cluster:
		for j := 0; j < len(cl); j++ {
			switch cl[j] {
			case 'i':
				break cluster // the rest is the backup suffix
			case 'e':
				hasScript = true
				skip[i] = true
				if j == len(cl)-1 && i+1 < len(argv) {
					i++
					skip[i] = true
				}
				break cluster
			case 'f':
				hasScript = true
				skip[i] = true // the flag word itself names nothing...
				if rest := cl[j+1:]; rest != "" {
					paths = append(paths, rest) // ...except an attached file
				}
				break cluster
			}
		}
	}
	if !hasScript && firstBare >= 0 {
		skip[firstBare] = true
	}
	return skip, paths
}
