// Package prwatch watches pull requests on behalf of tasks (#1385, ADR-0066 as
// decided there): a persisted declared interest, polled through the forge
// client under its own budget lane, mapped to six change events that feed the
// inbox, the task's followers and the opt-in github.pr follow-up automation.
// Review bodies, comment bodies and check logs never enter an event.
package prwatch

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
	"unicode"

	"github.com/spacingmind/smind/internal/forge"
)

// The six events.
const (
	EvCheckFailed = "check_failed"
	EvCheckPassed = "check_passed"
	EvReview      = "review"
	EvComment     = "comment"
	EvConflict    = "conflict"
	EvMerged      = "merged"
	EvClosed      = "closed"
)

const (
	maxString   = 512
	maxSeen     = 400
	maxEventsOf = 5 // reviews or comments one poll may report
)

// Snapshot is what a poll remembers of a PR: coarse state for change
// detection, plus the keys of the reviews and comments already seen.
type Snapshot struct {
	State         string   `json:"state"`
	Checks        string   `json:"checks"`
	Failed        int      `json:"failed"`
	Review        string   `json:"review"`
	Mergeable     string   `json:"mergeable"`
	HeadSha       string   `json:"headSha"`
	Draft         bool     `json:"draft"`
	UpdatedAt     string   `json:"updatedAt"`
	HadFailure    bool     `json:"hadFailure"`
	RerunAwaiting bool     `json:"rerunAwaiting,omitempty"`
	Primed        bool     `json:"primed"`
	Reviews       []string `json:"reviews,omitempty"`
	Comments      []string `json:"comments,omitempty"`
}

// Event is one mapped change. Payload holds scalars only.
type Event struct {
	Name        string
	Fingerprint string
	HeadSha     string
	Payload     map[string]any
}

func checksState(c *forge.Checks) (string, int) {
	if c == nil {
		return forge.ChecksNone, 0
	}
	return c.State, c.Failed
}

// coarseChanged reports whether the list row differs from the last snapshot
// enough to spend the details call. A PR never seen (or never primed with its
// reviews and comments) always counts.
func coarseChanged(prev *Snapshot, cur forge.PR) bool {
	if prev == nil || !prev.Primed {
		return true
	}
	// A pending automatic re-run changes the checks without touching the list
	// row (same state, same count, same updatedAt): read the details again on
	// every poll until the re-run settles (#1421).
	if prev.RerunAwaiting {
		return true
	}
	cs, failed := checksState(cur.Checks)
	return prev.State != cur.State || prev.Checks != cs || prev.Failed != failed || prev.Review != cur.ReviewDecision ||
		prev.Mergeable != cur.Mergeable || prev.HeadSha != cur.HeadSha || prev.Draft != cur.Draft || prev.UpdatedAt != cur.UpdatedAt
}

func clean(s string) string {
	var b strings.Builder
	for _, r := range s {
		if unicode.IsControl(r) {
			continue
		}
		b.WriteRune(r)
	}
	out := b.String()
	if len(out) > maxString {
		out = strings.ToValidUTF8(out[:maxString], "")
	}
	return out
}

func shortHash(parts ...string) string {
	h := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(h[:])[:12]
}

func capSeen(s []string) []string {
	if len(s) > maxSeen {
		return s[len(s)-maxSeen:]
	}
	return s
}

// MapEvents maps one observation of a PR to the six events. prev is the last
// snapshot (nil on the first observation); det is the details payload, nil
// when the details call was not spent. It returns the new snapshot and the
// events, oldest first. A first observation never replays history: reviews and
// comments only prime the seen sets; a PR that is already failing,
// conflicting or merged still reports it.
func MapEvents(repo string, prev *Snapshot, cur forge.PR, det *forge.PRDetails) (Snapshot, []Event) {
	var old Snapshot
	if prev != nil {
		old = *prev
	}
	cs, failed := checksState(cur.Checks)
	next := Snapshot{State: cur.State, Checks: cs, Failed: failed, Review: cur.ReviewDecision, Mergeable: cur.Mergeable,
		HeadSha: cur.HeadSha, Draft: cur.Draft, UpdatedAt: cur.UpdatedAt, HadFailure: old.HadFailure, RerunAwaiting: old.RerunAwaiting, Primed: old.Primed,
		Reviews: old.Reviews, Comments: old.Comments}
	// A push to the PR is a cursor update, not a signal: the rollup of the new
	// head is judged afresh.
	prevChecks, prevMergeable := old.Checks, old.Mergeable
	if prev != nil && old.HeadSha != cur.HeadSha {
		prevChecks, prevMergeable = "", ""
		next.RerunAwaiting = false
	}
	base := func(name string) Event {
		return Event{Name: name, HeadSha: cur.HeadSha, Payload: map[string]any{
			"repo": repo, "prNumber": cur.Number, "prUrl": cur.URL, "event": name, "headSha": cur.HeadSha,
			"baseRef": cur.BaseRef, "mergeable": cur.Mergeable,
		}}
	}
	fp := func(kind, anchor string) string {
		return fmt.Sprintf("ghpr:%s:%d:%s:%s", repo, cur.Number, kind, anchor)
	}
	var evs []Event

	if cur.State == forge.PRStateMerged || cur.State == forge.PRStateClosed {
		name := EvMerged
		if cur.State == forge.PRStateClosed {
			name = EvClosed
		}
		e := base(name)
		e.Fingerprint = fp("state", name)
		return next, []Event{e}
	}

	// A re-run was started at the previous poll and the head's checks are red
	// again: the re-run failed, whatever the PR's updatedAt says (the re-run may
	// have started and finished between two polls). GitHub flips the run to
	// queued as soon as the re-run is accepted, so a red read one poll later is
	// the re-run's own result.
	rerunFailedAgain := old.RerunAwaiting && prev != nil && old.HeadSha == cur.HeadSha
	if cs != forge.ChecksFailure && cs != forge.ChecksPending {
		next.RerunAwaiting = false
	}
	if cur.Checks != nil && cs == forge.ChecksFailure && (prevChecks != forge.ChecksFailure || rerunFailedAgain) {
		e := base(EvCheckFailed)
		e.Fingerprint = fp("checks", cur.HeadSha+":failure")
		e.Payload["failedCount"] = failed
		if det != nil {
			var names []string
			for _, c := range det.Checks.Items {
				if c.State == forge.CheckFailure {
					names = append(names, c.Name)
				}
			}
			e.Payload["checks"] = clean(strings.Join(names, ", "))
		}
		next.HadFailure = true
		evs = append(evs, e)
	}
	if cs == forge.ChecksSuccess {
		next.RerunAwaiting = false
		if old.HadFailure {
			e := base(EvCheckPassed)
			e.Fingerprint = fp("checks", cur.HeadSha+":success")
			next.HadFailure = false
			evs = append(evs, e)
		}
	}
	if cur.Mergeable == forge.MergeableConflicting && prevMergeable != forge.MergeableConflicting {
		e := base(EvConflict)
		e.Fingerprint = fp("conflict", cur.HeadSha)
		evs = append(evs, e)
	}

	if det != nil {
		prime := !old.Primed
		next.Primed = true
		var revN, comN int
		for _, r := range det.Reviews.Items {
			key := shortHash(r.Author, r.SubmittedAt, r.State)
			if slices.Contains(next.Reviews, key) {
				continue
			}
			next.Reviews = append(next.Reviews, key)
			if prime || revN >= maxEventsOf {
				continue
			}
			revN++
			e := base(EvReview)
			e.Fingerprint = fp("review", key)
			e.Payload["reviewAuthor"] = clean(r.Author)
			e.Payload["reviewState"] = clean(r.State)
			evs = append(evs, e)
		}
		for _, th := range det.Threads.Items {
			for _, c := range th.Comments {
				key := shortHash(th.ID, c.Author, c.CreatedAt)
				if slices.Contains(next.Comments, key) {
					continue
				}
				next.Comments = append(next.Comments, key)
				if prime || comN >= maxEventsOf {
					continue
				}
				comN++
				e := base(EvComment)
				e.Fingerprint = fp("comment", key)
				e.Payload["commentAuthor"] = clean(c.Author)
				evs = append(evs, e)
			}
		}
		next.Reviews, next.Comments = capSeen(next.Reviews), capSeen(next.Comments)
	}
	return next, evs
}
