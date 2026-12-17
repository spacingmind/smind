package goal

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

// Standing rules (#1588). A goal's standing rule lets one kind of outbound
// call run without the Human's answer: a call on Connection of exactly Class,
// above the goal's grant for that connection, waits a cancel window and then
// runs, up to DailyCap calls a day (UTC). While it waits, a cancel_window
// decision sits in the Inbox, and the Human cancels it there or on mobile.
// Past the cap, a call becomes a draft as before. Money and legal calls never
// get a rule: the Human makes them.

// DefaultCancelWindow is a rule's cancel window when none is given.
const DefaultCancelWindow = 10 * time.Minute

// MaxCancelWindow caps a rule's cancel window.
const MaxCancelWindow = 24 * time.Hour

// MaxDailyCap caps a rule's daily cap.
const MaxDailyCap = 1000

// Rule hold states.
const (
	HoldWaiting   = "waiting"
	HoldRan       = "ran"
	HoldCancelled = "cancelled"
)

// NewStandingRule is what the Human asks for.
type NewStandingRule struct {
	Connection string      `json:"connection"`
	Class      ActionClass `json:"class"`
	DailyCap   int         `json:"dailyCap"`
	// CancelWindowSeconds is the wait before a call runs; 0 means
	// DefaultCancelWindow.
	CancelWindowSeconds int `json:"cancelWindowSeconds,omitempty"`
}

// Validate checks a new rule and fills its default window.
func (r *NewStandingRule) Validate() error {
	r.Connection = strings.TrimSpace(r.Connection)
	if r.Connection == "" || strings.ContainsAny(r.Connection, "*= \t\r\n") || len(r.Connection) > MaxActionToolBytes {
		return invalid("standing rule connection %q: want one connection name", r.Connection)
	}
	if !r.Class.Valid() {
		return invalid("standing rule class %q: want draft, send_private or publish", r.Class)
	}
	if r.Class.RefusedForAgents() {
		return invalid("standing rule: %s calls never run by a rule; the Human makes them", r.Class)
	}
	if r.Class == ClassRead {
		return invalid("standing rule: read calls need no rule")
	}
	if r.DailyCap < 1 || r.DailyCap > MaxDailyCap {
		return invalid("standing rule daily cap %d: want 1 to %d", r.DailyCap, MaxDailyCap)
	}
	if r.CancelWindowSeconds == 0 {
		r.CancelWindowSeconds = int(DefaultCancelWindow / time.Second)
	}
	if r.CancelWindowSeconds < 1 || r.CancelWindowSeconds > int(MaxCancelWindow/time.Second) {
		return invalid("standing rule cancel window %ds: want 1 to %d seconds", r.CancelWindowSeconds, int(MaxCancelWindow/time.Second))
	}
	return nil
}

// CancelWindow is the rule's window as a duration.
func (r NewStandingRule) CancelWindow() time.Duration {
	return time.Duration(r.CancelWindowSeconds) * time.Second
}

// CancelWindowQuestion is the question of a cancel_window decision. It names
// the tool and classes only, never the agent's own text.
func CancelWindowQuestion(goalTitle, tool string, class ActionClass, runAfter time.Time) string {
	q := fmt.Sprintf("A standing rule of %q lets an agent run %s, a %s call, at %s UTC. Cancel it before then, or let it run now?",
		goalTitle, tool, class, runAfter.UTC().Format("15:04"))
	return TruncateQuestion(q)
}

// TruncateQuestion cuts q to QuestionMaxBytes on a rune boundary.
func TruncateQuestion(q string) string {
	for len(q) > QuestionMaxBytes {
		_, size := utf8.DecodeLastRuneInString(q)
		q = q[:len(q)-size]
	}
	return q
}
