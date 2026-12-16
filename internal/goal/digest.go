package goal

import (
	"fmt"
	"strings"
	"time"
)

// Daily digest (#1582). Once a day, at a time the Human sets, the daemon
// writes one digest per workspace: for each goal, what moved since the last
// digest, what it spent, what waits on the Human and which drafts wait for
// approval. The digest is one Inbox item, so the Human reads the day in one
// place instead of one ping per event. A day on which nothing moved gets no
// digest. Every line is written by the daemon from stored facts: no agent
// text goes into a digest except goal titles and decision questions, which
// the Inbox already shows.

// DigestDecision is one open decision a digest points to.
type DigestDecision struct {
	ID       int64        `json:"id"`
	Kind     DecisionKind `json:"kind"`
	Question string       `json:"question"`
}

// DigestGoal is one goal's part of a digest.
type DigestGoal struct {
	GoalID int64  `json:"goalId"`
	Title  string `json:"title"`
	State  State  `json:"state"`
	// Moved lists what happened since the last digest, oldest first.
	Moved []string `json:"moved,omitempty"`
	// SpentUSD is the counted spend since the last digest; TotalUSD is the
	// counted spend so far, the base of the next digest's SpentUSD.
	SpentUSD float64 `json:"spentUsd"`
	TotalUSD float64 `json:"totalUsd"`
	// Waiting are the open decisions other than drafts; Drafts are the open
	// draft approvals.
	Waiting []DigestDecision `json:"waiting,omitempty"`
	Drafts  []DigestDecision `json:"drafts,omitempty"`
}

// Changed reports whether anything happened to the goal since the last
// digest. Decisions that were already open then do not count.
func (g DigestGoal) Changed() bool { return len(g.Moved) > 0 || g.SpentUSD >= 0.005 }

// Digest is one workspace's daily digest.
type Digest struct {
	// Since is when the previous digest was written (nil for the first).
	Since *time.Time   `json:"since,omitempty"`
	Goals []DigestGoal `json:"goals"`
}

// Changed reports whether any goal moved, so the digest is worth sending.
func (d Digest) Changed() bool {
	for _, g := range d.Goals {
		if g.Changed() {
			return true
		}
	}
	return false
}

// Summary is the digest in one line per goal, for the Inbox row.
func (d Digest) Summary() string {
	lines := make([]string, 0, len(d.Goals))
	for _, g := range d.Goals {
		parts := []string{fmt.Sprintf("%d moved", len(g.Moved)), fmt.Sprintf("$%.2f spent", g.SpentUSD)}
		if n := len(g.Waiting); n > 0 {
			parts = append(parts, fmt.Sprintf("%d waiting on you", n))
		}
		if n := len(g.Drafts); n > 0 {
			parts = append(parts, fmt.Sprintf("%d drafts to approve", n))
		}
		lines = append(lines, fmt.Sprintf("%s: %s", g.Title, strings.Join(parts, ", ")))
	}
	return strings.Join(lines, "\n")
}
