// Package main is the affected-only test selector shared by CI and
// scripts/verify.sh (#1240). Given the files a change touches and the Go
// import graph, it decides which Go packages, which web vitest suites and
// which script checks must run. When it cannot tell (shared inputs, unknown
// paths, no base commit) it falls back to the full set: a selector that
// guesses wrong silently is worse than no selector, and the weekly full run
// is the backstop.
package main

import (
	"path"
	"sort"
	"strings"
)

// Pkg is one Go package of the module: its import path relative to the
// module root ("./internal/store"), and what it imports.
type Pkg struct {
	Dir         string   // "internal/store"; "." for the root package
	Imports     []string // non-test imports, as Dir values (module-local only)
	TestImports []string // _test imports (internal and external test packages)
}

// Selection is what to run.
type Selection struct {
	GoMode     string   // none | packages | full
	GoPackages []string // "./internal/runs", sorted; only when GoMode == packages
	WebMode    string   // none | changed | full
	Misc       bool     // vet, gofmt, shellcheck, script and node tests
	DocsOnly   bool
	Reasons    []string // why full / what matched, for the job summary
}

// repoWideGuardPackages are Go packages whose tests scan the whole source
// tree (git-call audits, tier drift, sleeps hygiene, docs drift, the crash.Go
// policy table, ...). They must ALWAYS run whenever any Go package is
// selected, because a change anywhere can trip a guard that lives in one of
// these packages. Affected-only selection would otherwise skip them and let
// develop go red (#1519). TestSelect_EveryRepoScanningTestIsAGuard keeps the
// list complete.
var repoWideGuardPackages = []string{
	"./internal/gitsafe",
	"./internal/testutil",
	"./internal/hygiene",
	"./internal/fsutil",
	"./internal/crash",
	"./internal/gate",
	"./internal/learning/probe/sandbox",
	"./scripts/ciselect",
	"./cmd/smind",
}

// fullGo and fullWeb are the shared inputs that can change any test's result.
var fullGoPrefixes = []string{
	".github/workflows/", "internal/testutil/", "scripts/ciselect/", "scripts/testdata/",
	"testdata/",
}

var fullGoFiles = map[string]bool{
	"go.mod": true, "go.sum": true, "Taskfile.yml": true, "scripts/test-isolation-proof.py": true,
	"scripts/read-worktree-root.go": true,
}

var fullWebPrefixes = []string{
	".github/workflows/", "web/packages/ui/src/test/", "scripts/ciselect/",
}

func isWebConfig(f string) bool {
	base := path.Base(f)
	if base == "package.json" || base == "bun.lock" || base == "bunfig.toml" {
		return strings.HasPrefix(f, "web/")
	}
	if !strings.HasPrefix(f, "web/packages/") {
		return false
	}
	return strings.HasPrefix(base, "vite") || strings.HasPrefix(base, "vitest") ||
		strings.HasPrefix(base, "tsconfig") || strings.HasPrefix(base, "eslint")
}

func isDocsOnly(f string) bool {
	switch {
	case strings.HasPrefix(f, "docs/"),
		strings.HasPrefix(f, ".github/ISSUE_TEMPLATE/"),
		strings.HasPrefix(f, ".github/DISCUSSION_TEMPLATE/"),
		f == ".github/PULL_REQUEST_TEMPLATE.md":
		return true
	}
	return !strings.Contains(f, "/") && (strings.HasSuffix(f, ".md") || f == "LICENSE" || f == "NOTICE")
}

// goPackageOf returns the Go package that owns file f: the nearest ancestor
// directory that is a package (so testdata and embedded files map to it).
func goPackageOf(f string, dirs map[string]bool) (string, bool) {
	for d := path.Dir(f); ; d = path.Dir(d) {
		if dirs[d] {
			return d, true
		}
		if d == "." || d == "/" {
			return "", false
		}
	}
}

// Select decides what to run for the changed files. base == "" means no
// merge base could be computed: run everything.
func Select(changed []string, pkgs []Pkg, hasBase bool) Selection {
	s := Selection{GoMode: "none", WebMode: "none"}
	full := func(why string) {
		s.GoMode, s.WebMode, s.Misc, s.DocsOnly = "full", "full", true, false
		s.GoPackages = nil
		s.Reasons = append(s.Reasons, why)
	}
	if !hasBase {
		full("no base commit to diff against")
		return s
	}
	if len(changed) == 0 {
		s.DocsOnly = true
		s.Reasons = append(s.Reasons, "empty diff")
		return s
	}

	dirs := map[string]bool{}
	for _, p := range pkgs {
		dirs[p.Dir] = true
	}

	goFull, webFull := false, false
	var goChanged, readers []string
	webTouched := false
	nonDocs := 0
	for _, f := range changed {
		if f == "CHANGELOG.md" || f == ".release-please-manifest.json" || f == "release-please-config.json" {
			nonDocs++
			continue
		}
		if isDocsOnly(f) {
			continue
		}
		nonDocs++
		handled := false
		if fullGoFiles[f] || hasAnyPrefix(f, fullGoPrefixes) {
			goFull, handled = true, true
			s.Reasons = append(s.Reasons, "shared Go input: "+f)
		}
		if hasAnyPrefix(f, fullWebPrefixes) || isWebConfig(f) || f == "Taskfile.yml" {
			webFull, handled = true, true
			s.Reasons = append(s.Reasons, "shared web input: "+f)
		}
		switch {
		case strings.HasPrefix(f, "public-docs/"):
			// Test inputs only. cmd/smind and hygiene are already guards.
			handled = true
			readers = append(readers, "./cmd/smind", "./internal/hygiene")
			switch f {
			case "public-docs/browser.md", "public-docs/providers.md":
				readers = append(readers, "./internal/providers")
			case "public-docs/permission-policy.md":
				readers = append(readers, "./internal/permpolicy")
			}
		case strings.HasPrefix(f, "web/"):
			webTouched, handled = true, true
		case strings.HasPrefix(f, "mobile/"):
			// Checked by the mobile-check workflow, not here.
			handled = true
		case strings.HasPrefix(f, "desktop/"), strings.HasPrefix(f, "docs-site/"):
			handled = true // node script tests live in misc
		case strings.HasPrefix(f, "scripts/") && !strings.HasSuffix(f, ".go"):
			handled = true // script tests live in misc
		}
		if p, ok := goPackageOf(f, dirs); ok && !strings.HasPrefix(f, "web/") {
			// A file inside a package dir (source, testdata, embed).
			goChanged = append(goChanged, p)
			handled = true
		}
		if !handled {
			full("unclassified path: " + f)
			return s
		}
	}
	if nonDocs == 0 {
		s.DocsOnly = true
		s.Reasons = append(s.Reasons, "docs-only change: no tests")
		return s
	}
	s.Misc = true

	if goFull {
		s.GoMode = "full"
	} else if len(goChanged)+len(readers) > 0 {
		s.GoMode = "packages"
		s.GoPackages = affected(goChanged, pkgs)
		// Repo-wide guard tests always run on any Go change.
		seen := map[string]bool{}
		for _, p := range s.GoPackages {
			seen[p] = true
		}
		for _, g := range append(readers, repoWideGuardPackages...) {
			if !seen[g] {
				s.GoPackages = append(s.GoPackages, g)
				seen[g] = true
			}
		}
		sort.Strings(s.GoPackages)
	}
	switch {
	case webFull:
		s.WebMode = "full"
	case webTouched:
		s.WebMode = "changed"
	}
	return s
}

func hasAnyPrefix(f string, prefixes []string) bool {
	for _, p := range prefixes {
		if strings.HasPrefix(f, p) {
			return true
		}
	}
	return false
}

// affected returns the changed packages plus every package that
// transitively imports one, plus every package whose tests import one.
func affected(changed []string, pkgs []Pkg) []string {
	in := map[string]bool{}
	for _, c := range changed {
		in[c] = true
	}
	for grew := true; grew; {
		grew = false
		for _, p := range pkgs {
			if in[p.Dir] {
				continue
			}
			for _, imp := range p.Imports {
				if in[imp] {
					in[p.Dir], grew = true, true
					break
				}
			}
		}
	}
	for _, p := range pkgs {
		if in[p.Dir] {
			continue
		}
		for _, imp := range p.TestImports {
			if in[imp] {
				in[p.Dir] = true
				break
			}
		}
	}
	var out []string
	for d := range in {
		out = append(out, toPattern(d))
	}
	sort.Strings(out)
	return out
}

func toPattern(dir string) string {
	if dir == "." {
		return "."
	}
	return "./" + dir
}
