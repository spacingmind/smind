// Package goal holds the goal model (#1572): the unit of work an autopilot
// pursues for the Human. A goal names what success looks like, by when, for
// how much, and how much the agents may do on their own. Only the Human
// creates, edits and moves goals between states; agents read them.
//
// This package has the rules (fields, limits, state transitions) and the
// YAML form. internal/store keeps the rows.
package goal

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// State is where a goal stands.
type State string

const (
	StateDraft   State = "draft"   // written, not pursued yet
	StateActive  State = "active"  // being pursued
	StatePaused  State = "paused"  // held by the Human; resume makes it active again
	StateMet     State = "met"     // success criteria met (terminal)
	StateMissed  State = "missed"  // deadline passed or criteria failed (terminal)
	StateStopped State = "stopped" // stopped by the Human (terminal)
)

// States lists every state in lifecycle order.
var States = []State{StateDraft, StateActive, StatePaused, StateMet, StateMissed, StateStopped}

// Terminal reports whether no transition leaves s.
func (s State) Terminal() bool {
	return s == StateMet || s == StateMissed || s == StateStopped
}

func (s State) valid() bool { return slices.Contains(States, s) }

// transitions is the one table of allowed moves.
var transitions = map[State][]State{
	StateDraft:  {StateActive, StateStopped},
	StateActive: {StatePaused, StateMet, StateMissed, StateStopped},
	StatePaused: {StateActive, StateStopped},
}

// ErrInvalid marks a goal or a move the rules refuse; callers map it to an
// invalid-params error.
var ErrInvalid = errors.New("invalid goal")

func invalid(format string, a ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, a...))
}

// CheckTransition returns nil when a goal may move from one state to another.
func CheckTransition(from, to State) error {
	if !to.valid() {
		return invalid("unknown state %q (want one of %s)", to, joinStates(States))
	}
	if from == to {
		return invalid("goal is already %s", to)
	}
	if !slices.Contains(transitions[from], to) {
		if from.Terminal() {
			return invalid("goal is %s, which is final", from)
		}
		return invalid("a %s goal cannot become %s (allowed: %s)", from, to, joinStates(transitions[from]))
	}
	return nil
}

func joinStates(ss []State) string {
	out := make([]string, len(ss))
	for i, s := range ss {
		out[i] = string(s)
	}
	return strings.Join(out, ", ")
}

// Autonomy is how much agents may do toward a goal without asking.
// L0 (the default) means every step waits for the Human.
type Autonomy string

const (
	AutonomyL0 Autonomy = "L0"
	AutonomyL1 Autonomy = "L1"
	AutonomyL2 Autonomy = "L2"
	AutonomyL3 Autonomy = "L3"
)

var autonomies = []Autonomy{AutonomyL0, AutonomyL1, AutonomyL2, AutonomyL3}

// Limits on what a goal may hold.
const (
	TitleMaxBytes      = 200
	PackMaxBytes       = 100
	CriteriaMaxBytes   = 2000
	ConnectionMaxBytes = 100
	MaxConnections     = 20
	MaxDepth           = 8 // a goal may sit at most this many levels below a root
	MinWeight          = 1 // a goal's share weight (#1590); unset means MinWeight
	MaxWeight          = 10
)

// Fields are the parts of a goal the Human writes.
type Fields struct {
	Title       string     `json:"title" yaml:"title"`
	Pack        string     `json:"pack,omitempty" yaml:"pack,omitempty"`         // owning function (pack)
	Criteria    string     `json:"criteria,omitempty" yaml:"criteria,omitempty"` // a criteria script or metric reference
	Deadline    *time.Time `json:"deadline,omitempty" yaml:"-"`
	BudgetUSD   *float64   `json:"budgetUsd,omitempty" yaml:"budgetUsd,omitempty"`
	Autonomy    Autonomy   `json:"autonomy,omitempty" yaml:"autonomy,omitempty"`
	Connections []string   `json:"connections,omitempty" yaml:"connections,omitempty"` // granted connections, "<name>" (read) or "<name>=<class>" (#1584)
	// Weight (#1590) is the Human's priority for this goal when active goals
	// share run slots and daily spend: 1 to 10, unset counts as 1.
	Weight *int `json:"weight,omitempty" yaml:"weight,omitempty"`
}

// Normalize trims text, fills the default autonomy and drops empty or
// repeated connections.
func (f Fields) Normalize() Fields {
	f.Title = strings.TrimSpace(f.Title)
	f.Pack = strings.TrimSpace(f.Pack)
	f.Criteria = strings.TrimSpace(strings.ReplaceAll(f.Criteria, "\r\n", "\n"))
	f.Autonomy = Autonomy(strings.ToUpper(strings.TrimSpace(string(f.Autonomy))))
	if f.Autonomy == "" {
		f.Autonomy = AutonomyL0
	}
	if f.Deadline != nil {
		d := f.Deadline.UTC()
		f.Deadline = &d
	}
	var conns []string
	for _, c := range f.Connections {
		c = strings.TrimSpace(c)
		if c != "" && !slices.Contains(conns, c) {
			conns = append(conns, c)
		}
	}
	f.Connections = conns
	return f
}

// Validate checks normalized fields against the limits.
func (f Fields) Validate() error {
	if f.Title == "" {
		return invalid("title is required")
	}
	for _, c := range []struct {
		name, v string
		max     int
	}{{"title", f.Title, TitleMaxBytes}, {"pack", f.Pack, PackMaxBytes}, {"criteria", f.Criteria, CriteriaMaxBytes}} {
		if !utf8.ValidString(c.v) {
			return invalid("%s is not valid UTF-8", c.name)
		}
		if len(c.v) > c.max {
			return invalid("%s is %d bytes, over the %d-byte limit", c.name, len(c.v), c.max)
		}
	}
	if strings.ContainsAny(f.Title, "\n\r") {
		return invalid("title must be one line")
	}
	if _, err := ParseCriteria(f.Criteria); err != nil {
		return err
	}
	if f.BudgetUSD != nil && (*f.BudgetUSD < 0 || math.IsNaN(*f.BudgetUSD) || math.IsInf(*f.BudgetUSD, 0)) {
		return invalid("budgetUsd must be zero or more")
	}
	if !slices.Contains(autonomies, f.Autonomy) {
		return invalid("autonomy %q is not one of L0, L1, L2, L3", f.Autonomy)
	}
	if f.Weight != nil && (*f.Weight < MinWeight || *f.Weight > MaxWeight) {
		return invalid("weight must be %d to %d", MinWeight, MaxWeight)
	}
	if len(f.Connections) > MaxConnections {
		return invalid("%d connections, over the limit of %d", len(f.Connections), MaxConnections)
	}
	granted := map[string]bool{}
	for _, c := range f.Connections {
		if !utf8.ValidString(c) || len(c) > ConnectionMaxBytes || strings.ContainsAny(c, "\n\r") {
			return invalid("connection %q must be one line of at most %d bytes", c, ConnectionMaxBytes)
		}
		g, err := ParseGrant(c)
		if err != nil {
			return err
		}
		if granted[g.Connection] {
			return invalid("connection %q is granted twice", g.Connection)
		}
		granted[g.Connection] = true
	}
	return nil
}

// Goal is a stored goal.
type Goal struct {
	ID       int64  `json:"id"`
	ParentID *int64 `json:"parentId,omitempty"`
	Fields
	State     State     `json:"state"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// Edit is a partial change to a goal's fields: nil leaves a field as it is.
// ClearDeadline, ClearBudget and ClearWeight remove those fields.
type Edit struct {
	Title         *string    `json:"title,omitempty"`
	Pack          *string    `json:"pack,omitempty"`
	Criteria      *string    `json:"criteria,omitempty"`
	Deadline      *time.Time `json:"deadline,omitempty"`
	ClearDeadline bool       `json:"clearDeadline,omitempty"`
	BudgetUSD     *float64   `json:"budgetUsd,omitempty"`
	ClearBudget   bool       `json:"clearBudget,omitempty"`
	Autonomy      *Autonomy  `json:"autonomy,omitempty"`
	Connections   *[]string  `json:"connections,omitempty"`
	Weight        *int       `json:"weight,omitempty"`
	ClearWeight   bool       `json:"clearWeight,omitempty"`
}

// Empty reports whether the edit changes nothing.
func (e Edit) Empty() bool {
	return e.Title == nil && e.Pack == nil && e.Criteria == nil && e.Deadline == nil && !e.ClearDeadline &&
		e.BudgetUSD == nil && !e.ClearBudget && e.Autonomy == nil && e.Connections == nil &&
		e.Weight == nil && !e.ClearWeight
}

// Apply returns f with the edit applied, normalized and validated.
func (e Edit) Apply(f Fields) (Fields, error) {
	if e.Deadline != nil && e.ClearDeadline {
		return Fields{}, invalid("set the deadline or clear it, not both")
	}
	if e.BudgetUSD != nil && e.ClearBudget {
		return Fields{}, invalid("set the budget or clear it, not both")
	}
	if e.Weight != nil && e.ClearWeight {
		return Fields{}, invalid("set the weight or clear it, not both")
	}
	if e.Title != nil {
		f.Title = *e.Title
	}
	if e.Pack != nil {
		f.Pack = *e.Pack
	}
	if e.Criteria != nil {
		f.Criteria = *e.Criteria
	}
	if e.Deadline != nil {
		d := *e.Deadline
		f.Deadline = &d
	}
	if e.ClearDeadline {
		f.Deadline = nil
	}
	if e.BudgetUSD != nil {
		b := *e.BudgetUSD
		f.BudgetUSD = &b
	}
	if e.ClearBudget {
		f.BudgetUSD = nil
	}
	if e.Autonomy != nil {
		f.Autonomy = *e.Autonomy
	}
	if e.Connections != nil {
		f.Connections = slices.Clone(*e.Connections)
	}
	if e.Weight != nil {
		w := *e.Weight
		f.Weight = &w
	}
	if e.ClearWeight {
		f.Weight = nil
	}
	f = f.Normalize()
	return f, f.Validate()
}
