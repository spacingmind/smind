package goal

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The Growth seat (#1586) drafts what a project tells the outside world:
// release notes for a GitHub Release from the merged pull requests, a weekly
// markdown changelog, and a report of broken links in the docs. It never
// publishes: every draft waits for the Human as a draft_approval decision.
// There is no social media channel, as the Human decided on the issue.

// GrowthPackID is the Growth pack's plugin id.
const GrowthPackID = "growth"

// GrowthSeat is the qualified name of the Growth pack's seat profile.
const GrowthSeat = "growth:writer"

// GrowthSeatEnv is the EnvSeat value of a Growth seat run's built-in smind
// entry.
const GrowthSeatEnv = "growth"

const (
	// DraftReleaseNotes is the notes of a GitHub Release.
	DraftReleaseNotes DraftChannel = "github_release"
	// DraftChangelog is a weekly markdown changelog page under docs/.
	DraftChangelog DraftChannel = "changelog"
	// DraftDocsLinks is a report of broken links in one docs page.
	DraftDocsLinks DraftChannel = "docs_links"
)

// GrowthDraftSeat is the Growth pack's seat.
var GrowthDraftSeat = DraftSeat{Pack: GrowthPackID, Profile: GrowthSeat, Env: GrowthSeatEnv, Channels: []DraftChannel{DraftReleaseNotes, DraftChangelog, DraftDocsLinks}}

// githubRelease is "owner/repo@tag", the target of release notes.
var githubRelease = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,38}/[A-Za-z0-9._-]{1,100}@[A-Za-z0-9][A-Za-z0-9._/+-]{0,99}$`)

// MergedPR is one merged pull request the notes are drafted from.
type MergedPR struct {
	Number int    `json:"number"`
	Title  string `json:"title"`
}

// releaseSections is the order of the notes' sections, by the title's
// conventional-commit type.
var releaseSections = []struct{ kind, heading string }{
	{"feat", "Features"},
	{"fix", "Fixes"},
	{"perf", "Performance"},
	{"docs", "Docs"},
	{"", "Other changes"},
}

var releaseKinds = map[string]bool{"feat": true, "fix": true, "perf": true, "docs": true}

// conventional is "type(scope)!: rest" at the start of a title.
var conventional = regexp.MustCompile(`^([a-z]+)(\([^)]*\))?!?:\s*`)

// trailingRef is a "(#123)" the squash merge added to the title.
var trailingRef = regexp.MustCompile(`\s*\(#[0-9]+\)$`)

// ReleaseNotes drafts the markdown notes of a release from its merged pull
// requests: one line per pull request, grouped by the title's type, oldest
// first in each group. A title's text is copied as it is, on one line; the
// Human reads the notes before anything is published.
func ReleaseNotes(tag string, prs []MergedPR) string {
	groups := map[string][]string{}
	sorted := append([]MergedPR(nil), prs...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].Number < sorted[j].Number })
	seen := map[int]bool{}
	for _, pr := range sorted {
		if pr.Number <= 0 || seen[pr.Number] {
			continue
		}
		seen[pr.Number] = true
		title := strings.Join(strings.Fields(pr.Title), " ")
		kind := ""
		if m := conventional.FindStringSubmatch(title); m != nil {
			title = title[len(m[0]):]
			kind = m[1]
		}
		title = trailingRef.ReplaceAllString(title, "")
		if title == "" {
			title = "(untitled)"
		}
		if !releaseKinds[kind] {
			kind = ""
		}
		r, size := utf8.DecodeRuneInString(title)
		groups[kind] = append(groups[kind], fmt.Sprintf("- %c%s (#%d)", unicode.ToUpper(r), title[size:], pr.Number))
	}
	var b strings.Builder
	fmt.Fprintf(&b, "## %s\n", strings.TrimSpace(tag))
	if len(seen) == 0 {
		b.WriteString("\nNo merged pull requests.\n")
		return b.String()
	}
	for _, s := range releaseSections {
		if lines := groups[s.kind]; len(lines) > 0 {
			fmt.Fprintf(&b, "\n### %s\n\n%s\n", s.heading, strings.Join(lines, "\n"))
		}
	}
	return b.String()
}
