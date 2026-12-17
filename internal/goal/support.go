package goal

import (
	"fmt"
	"path"
	"regexp"
	"strings"
	"unicode/utf8"
)

// The Support seat (#1585) answers incoming items for a goal: it classifies
// a GitHub issue or Discussion, looks for the answer in the docs, and drafts a
// reply. It never sends: every draft waits for the Human as a draft_approval
// decision. A question that keeps coming back gets a drafted docs page
// instead of one more reply. The sources are GitHub issues and Discussions
// only, as the Human decided on the issue.

// SupportPackID is the Support pack's plugin id.
const SupportPackID = "support"

// SupportSeat is the qualified name of the Support pack's seat profile. A run
// of that profile, contributed by the Support pack itself, gets the seat's
// catalogue, and only such a run may submit a support draft.
const SupportSeat = "support:responder"

// IsSupportSeat reports whether a profile with this name and plugin owner is
// the Support seat. A user profile of the same name never is.
func IsSupportSeat(name string, owner *string) bool {
	s, ok := DraftSeatFor(name, owner)
	return ok && s.Pack == SupportPackID
}

// SupportSeatEnv is the EnvSeat value of a Support seat run's built-in smind
// entry.
const SupportSeatEnv = "support"

// DraftChannel is where an approved draft would go.
type DraftChannel string

const (
	// DraftIssueReply is a reply on a GitHub issue.
	DraftIssueReply DraftChannel = "github_issue"
	// DraftDiscussionReply is a reply on a GitHub Discussion.
	DraftDiscussionReply DraftChannel = "github_discussion"
	// DraftDocsPage is a proposed docs page for a question asked again and
	// again.
	DraftDocsPage DraftChannel = "docs_page"
)

// DraftChannels lists every channel. The two reply channels are the Support
// pack's only sources; the Growth pack (#1586) drafts the last three.
var DraftChannels = []DraftChannel{DraftIssueReply, DraftDiscussionReply, DraftDocsPage, DraftReleaseNotes, DraftChangelog, DraftDocsLinks}

// DraftSeat is a pack seat whose one write is a draft that waits for the
// Human. Each seat drafts on its own channels only.
type DraftSeat struct {
	// Pack is the plugin id that must own the seat's profile.
	Pack string
	// Profile is the seat profile's qualified name.
	Profile string
	// Env is the EnvSeat value of the seat run's built-in smind entry.
	Env      string
	Channels []DraftChannel
}

// Allows reports whether the seat may draft on channel c.
func (s DraftSeat) Allows(c DraftChannel) bool {
	for _, x := range s.Channels {
		if x == c {
			return true
		}
	}
	return false
}

// SupportDraftSeat is the Support pack's seat.
var SupportDraftSeat = DraftSeat{Pack: SupportPackID, Profile: SupportSeat, Env: SupportSeatEnv, Channels: []DraftChannel{DraftIssueReply, DraftDiscussionReply, DraftDocsPage}}

// DraftSeats lists every draft seat.
var DraftSeats = []DraftSeat{SupportDraftSeat, GrowthDraftSeat}

// DraftSeatFor returns the draft seat a profile with this name and plugin
// owner is. A user profile of the same name never is one.
func DraftSeatFor(name string, owner *string) (DraftSeat, bool) {
	for _, s := range DraftSeats {
		if name == s.Profile && owner != nil && *owner == s.Pack {
			return s, true
		}
	}
	return DraftSeat{}, false
}

// DraftSeatByEnv returns the draft seat whose run env is env.
func DraftSeatByEnv(env string) (DraftSeat, bool) {
	for _, s := range DraftSeats {
		if env == s.Env {
			return s, true
		}
	}
	return DraftSeat{}, false
}

// Draft states.
const (
	DraftWaiting  = "waiting"
	DraftApproved = "approved"
	DraftRejected = "rejected"
)

// Draft limits.
const (
	DraftTargetMaxBytes  = 256
	DraftBodyMaxBytes    = 16000
	DraftSubjectMaxBytes = 200
)

// githubItem is "owner/repo#number", the target of a reply draft.
var githubItem = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,38}/[A-Za-z0-9._-]{1,100}#[1-9][0-9]{0,9}$`)

// NewDraft is one outbound draft a seat submits.
type NewDraft struct {
	Channel DraftChannel `json:"channel"`
	// Target is "owner/repo#number" for a reply, "owner/repo@tag" for
	// release notes, or a .md path under docs/ for a docs page, a weekly
	// changelog or a broken-links report.
	Target string `json:"target"`
	// Subject is the item's title, or the page's title: what the Human reads
	// first in the Inbox.
	Subject string `json:"subject"`
	Body    string `json:"body"`
}

// Normalize trims the draft's fields.
func (d NewDraft) Normalize() NewDraft {
	d.Channel = DraftChannel(strings.TrimSpace(string(d.Channel)))
	d.Target = strings.TrimSpace(d.Target)
	d.Subject = strings.TrimSpace(d.Subject)
	d.Body = strings.TrimSpace(d.Body)
	return d
}

// Validate checks a normalized draft.
func (d NewDraft) Validate() error {
	switch d.Channel {
	case DraftIssueReply, DraftDiscussionReply:
		if !githubItem.MatchString(d.Target) {
			return fmt.Errorf("%w: a reply's target is owner/repo#number, got %q", ErrInvalid, d.Target)
		}
	case DraftReleaseNotes:
		if !githubRelease.MatchString(d.Target) || strings.Contains(d.Target, "..") {
			return fmt.Errorf("%w: release notes' target is owner/repo@tag, got %q", ErrInvalid, d.Target)
		}
	case DraftDocsPage, DraftChangelog, DraftDocsLinks:
		clean := path.Clean(d.Target)
		if clean != d.Target || !strings.HasPrefix(clean, "docs/") || !strings.HasSuffix(clean, ".md") || strings.Contains(clean, "..") {
			return fmt.Errorf("%w: a %s draft's target is a .md path under docs/, got %q", ErrInvalid, d.Channel, d.Target)
		}
	default:
		return fmt.Errorf("%w: channel must be one of %v, got %q", ErrInvalid, DraftChannels, d.Channel)
	}
	for _, f := range []struct {
		name, v string
		max     int
	}{{"target", d.Target, DraftTargetMaxBytes}, {"subject", d.Subject, DraftSubjectMaxBytes}, {"body", d.Body, DraftBodyMaxBytes}} {
		if f.v == "" {
			return fmt.Errorf("%w: a draft needs a %s", ErrInvalid, f.name)
		}
		if len(f.v) > f.max {
			return fmt.Errorf("%w: draft %s is %d bytes, at most %d", ErrInvalid, f.name, len(f.v), f.max)
		}
		if !utf8.ValidString(f.v) {
			return fmt.Errorf("%w: draft %s is not valid UTF-8", ErrInvalid, f.name)
		}
	}
	return nil
}

// Question is the draft_approval question shown in the Inbox, within
// QuestionMaxBytes. The body is on the draft; the question names it.
func (d NewDraft) Question() string {
	var lead string
	switch d.Channel {
	case DraftDocsPage:
		lead = fmt.Sprintf("Approve a drafted docs page %s (%d bytes)? Title: ", d.Target, len(d.Body))
	case DraftReleaseNotes:
		lead = fmt.Sprintf("Approve drafted release notes for %s (%d bytes)? Title: ", d.Target, len(d.Body))
	case DraftChangelog:
		lead = fmt.Sprintf("Approve a drafted weekly changelog %s (%d bytes)? Title: ", d.Target, len(d.Body))
	case DraftDocsLinks:
		lead = fmt.Sprintf("Review broken links found in %s (%d bytes)? Title: ", d.Target, len(d.Body))
	default:
		lead = fmt.Sprintf("Approve a drafted reply on %s (%d bytes)? Item: ", d.Target, len(d.Body))
	}
	q := lead + d.Subject
	if len(q) <= QuestionMaxBytes {
		return q
	}
	cut := QuestionMaxBytes - len("...")
	for cut > 0 && !utf8.RuneStart(q[cut]) {
		cut--
	}
	return q[:cut] + "..."
}
