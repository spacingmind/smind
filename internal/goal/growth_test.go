package goal

import (
	"errors"
	"strings"
	"testing"
)

// TestGrowthPack_ReleaseNotesFromPRs: the notes of a release are drafted from
// its merged pull requests, grouped by the title's type, each once.
func TestGrowthPack_ReleaseNotesFromPRs(t *testing.T) {
	t.Parallel()
	got := ReleaseNotes("v0.29.0", []MergedPR{
		{Number: 12, Title: "fix(store): keep drafts on restart (#12)"},
		{Number: 10, Title: "feat: Growth pack"},
		{Number: 11, Title: "chore: bump deps"},
		{Number: 10, Title: "feat: Growth pack"},
		{Number: 13, Title: "feat(web)!: show\ndrafts"},
		{Number: 14, Title: "écrire la doc"},
	})
	want := "## v0.29.0\n\n### Features\n\n- Growth pack (#10)\n- Show drafts (#13)\n\n### Fixes\n\n- Keep drafts on restart (#12)\n\n### Other changes\n\n- Bump deps (#11)\n- Écrire la doc (#14)\n"
	if got != want {
		t.Fatalf("ReleaseNotes =\n%s\nwant\n%s", got, want)
	}
	if got := ReleaseNotes("v1", nil); !strings.Contains(got, "No merged pull requests.") {
		t.Fatalf("empty release = %q", got)
	}
}

// The Growth seat drafts only its own channels, and each target is checked.
func TestGrowthDraft_ChannelsAndTargets(t *testing.T) {
	t.Parallel()
	owner := GrowthPackID
	seat, ok := DraftSeatFor(GrowthSeat, &owner)
	if !ok || seat.Env != GrowthSeatEnv || IsSupportSeat(GrowthSeat, &owner) {
		t.Fatalf("DraftSeatFor(growth) = %+v, %v", seat, ok)
	}
	if _, ok := DraftSeatFor(GrowthSeat, nil); ok {
		t.Fatal("a user profile named like the seat must not be the seat")
	}
	for _, c := range []DraftChannel{DraftIssueReply, DraftDiscussionReply, DraftDocsPage} {
		if seat.Allows(c) || !SupportDraftSeat.Allows(c) {
			t.Errorf("%s: growth allows %v, support allows %v", c, seat.Allows(c), SupportDraftSeat.Allows(c))
		}
	}
	for _, c := range []DraftChannel{DraftReleaseNotes, DraftChangelog, DraftDocsLinks} {
		if !seat.Allows(c) || SupportDraftSeat.Allows(c) {
			t.Errorf("%s: growth allows %v, support allows %v", c, seat.Allows(c), SupportDraftSeat.Allows(c))
		}
	}
	for _, tc := range []struct {
		d  NewDraft
		ok bool
	}{
		{NewDraft{Channel: DraftReleaseNotes, Target: "acme/site@v1.2.0", Subject: "v1.2.0", Body: "notes"}, true},
		{NewDraft{Channel: DraftReleaseNotes, Target: "acme/site#3", Subject: "s", Body: "b"}, false},
		{NewDraft{Channel: DraftReleaseNotes, Target: "acme/site@../x", Subject: "s", Body: "b"}, false},
		{NewDraft{Channel: DraftChangelog, Target: "docs/changelog/2026-12-14.md", Subject: "Week of Dec 14", Body: "b"}, true},
		{NewDraft{Channel: DraftChangelog, Target: "CHANGELOG.md", Subject: "s", Body: "b"}, false},
		{NewDraft{Channel: DraftDocsLinks, Target: "docs/setup.md", Subject: "2 broken links", Body: "- ./old.md"}, true},
		{NewDraft{Channel: DraftDocsLinks, Target: "docs/../x.md", Subject: "s", Body: "b"}, false},
	} {
		err := tc.d.Normalize().Validate()
		if (err == nil) != tc.ok || (err != nil && !errors.Is(err, ErrInvalid)) {
			t.Errorf("%+v: Validate = %v, want ok=%v", tc.d, err, tc.ok)
		}
		if q := tc.d.Question(); len(q) > QuestionMaxBytes || !strings.Contains(q, tc.d.Target) {
			t.Errorf("%+v: question %q", tc.d, q)
		}
	}
}
