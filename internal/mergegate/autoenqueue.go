package mergegate

import (
	"fmt"
	"strings"
)

// Auto-enqueue readiness (#1420). The daemon enqueues a pull request into the
// forge's merge queue only when its task's newest validation passed on the
// PR's exact head and nothing else stands in the way. Assess is the one place
// that decides; the Inbox's merge_ready row and the daemon's enqueuer both
// use it, so the row and the enqueue never disagree. The PR body's OPEN
// DECISION check (Enqueue) needs a forge read and runs just before enqueue.

// Candidate is what Assess reads about one open pull request and the newest
// validation of the task that owns it (task to PR link, not branch name).
type Candidate struct {
	// ValidationReady is the validation's own merge-ready label: a current
	// pass at the branch head, under the latest contract, with no scope
	// violation. NotReadyReason says why not when it is false.
	ValidationReady bool
	NotReadyReason  string
	// ValidatedSHA is the commit the validation ran on.
	ValidatedSHA string

	PRState string // "open", "closed" or "merged"
	Draft   bool
	HeadSHA string
	HeadRef string
	BaseRef string
	Title   string
	// Checks is the CI rollup on the head: "success", "failure", "pending",
	// "none" or "" (unknown).
	Checks string

	// IntegrationBranch is the workspace's default base, the only branch the
	// daemon enqueues into.
	IntegrationBranch string
}

// Skip reasons. Each skip names one, so the audit row and the CLI say why.
const (
	SkipNotOpen         = "the pull request is not open"
	SkipDraft           = "the pull request is a draft"
	SkipRelease         = "release pull requests are never enqueued by the daemon"
	SkipNoIntegration   = "the workspace's integration branch is unknown"
	SkipHeadMoved       = "the head moved after validation"
	SkipChecksFailing   = "a check is failing or was cancelled"
	SkipChecksPending   = "checks are still pending"
	SkipChecksUnknown   = "no check result on the head"
	SkipNotValidated    = "the newest validation is not a current pass"
	SkipAutoEnqueueOff  = "auto-enqueue is off for this workspace"
	SkipOpenDecisionTag = "the pull request body has an OPEN DECISION"
)

// Assess reports whether c may be enqueued, and when not, the reason.
func Assess(c Candidate) (ready bool, reason string) {
	switch {
	case c.PRState != "open":
		return false, SkipNotOpen
	case c.Draft:
		return false, SkipDraft
	case IsReleasePR(c.HeadRef, c.Title):
		return false, SkipRelease
	case c.IntegrationBranch == "":
		return false, SkipNoIntegration
	case c.BaseRef != c.IntegrationBranch:
		return false, fmt.Sprintf("the base is %s, not the integration branch %s", c.BaseRef, c.IntegrationBranch)
	case c.ValidatedSHA == "" || c.HeadSHA != c.ValidatedSHA:
		return false, SkipHeadMoved
	case !c.ValidationReady:
		if c.NotReadyReason != "" {
			return false, SkipNotValidated + ": " + c.NotReadyReason
		}
		return false, SkipNotValidated
	}
	switch c.Checks {
	case "success":
		return true, ""
	case "failure":
		return false, SkipChecksFailing
	case "pending":
		return false, SkipChecksPending
	default:
		return false, SkipChecksUnknown
	}
}

// IsReleasePR reports whether a pull request is a release PR: a
// release-please branch, a release/ branch, or a title that names a release.
func IsReleasePR(headRef, title string) bool {
	ref := strings.ToLower(headRef)
	if strings.HasPrefix(ref, "release-please--") || strings.HasPrefix(ref, "release/") {
		return true
	}
	t := strings.ToLower(strings.TrimSpace(title))
	return strings.HasPrefix(t, "chore(release)") || strings.HasPrefix(t, "chore: release")
}
