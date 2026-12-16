package goal

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// Goal plans (#1577). A planner agent seated on a goal breaks it into work
// items and submits them as one plan. The daemon checks the plan's structure
// and limits, then the goal's autonomy level decides what happens: the plan
// is refused (L0, agents do not plan), waits for the Human as a plan_approval
// decision, or is approved on its own (L3). The first plan of every goal
// always waits for the Human, whatever the level.

// Plan limits. MaxPlanItems is the Human's default (10 items per plan); the
// size budget keeps a plan of large items from passing on count alone.
const (
	MaxPlanItems           = 10
	MaxPlanPoints          = 30
	PlanSummaryMaxBytes    = 2000
	PlanItemScopeMaxBytes  = 2000
	PlanItemEffectMaxBytes = 500
)

// Size is a work item's rough size.
type Size string

const (
	SizeS Size = "S"
	SizeM Size = "M"
	SizeL Size = "L"
)

// sizePoints is what each size counts toward MaxPlanPoints.
var sizePoints = map[Size]int{SizeS: 1, SizeM: 3, SizeL: 5}

// Points is what s counts toward a plan's size budget; 0 for an unknown size.
func (s Size) Points() int { return sizePoints[s] }

// PlanItem is one piece of work in a plan.
type PlanItem struct {
	Title string `json:"title"`
	// Function is the pack that owns the work (for example "engineering").
	Function string `json:"function,omitempty"`
	// Scope says what the work covers and what it leaves out.
	Scope string `json:"scope"`
	// Effect is the expected effect on the goal's criteria.
	Effect string `json:"effect"`
	Size   Size   `json:"size"`
}

// Plan is a planner's breakdown of a goal.
type Plan struct {
	Summary string     `json:"summary,omitempty"`
	Items   []PlanItem `json:"items"`
}

// Plan states.
const (
	PlanWaiting  = "waiting"  // waits for the Human's plan_approval answer
	PlanApproved = "approved" // the Human approved it, or the level did (L3)
	PlanRejected = "rejected" // the Human rejected it
)

// Normalize trims text and upper-cases sizes.
func (p Plan) Normalize() Plan {
	p.Summary = strings.TrimSpace(strings.ReplaceAll(p.Summary, "\r\n", "\n"))
	items := make([]PlanItem, len(p.Items))
	for i, it := range p.Items {
		it.Title = strings.TrimSpace(it.Title)
		it.Function = strings.TrimSpace(it.Function)
		it.Scope = strings.TrimSpace(strings.ReplaceAll(it.Scope, "\r\n", "\n"))
		it.Effect = strings.TrimSpace(strings.ReplaceAll(it.Effect, "\r\n", "\n"))
		it.Size = Size(strings.ToUpper(strings.TrimSpace(string(it.Size))))
		items[i] = it
	}
	p.Items = items
	return p
}

// Points is the plan's total size.
func (p Plan) Points() int {
	n := 0
	for _, it := range p.Items {
		n += it.Size.Points()
	}
	return n
}

// Validate checks a normalized plan's structure and limits.
func (p Plan) Validate() error {
	if len(p.Items) == 0 {
		return invalid("a plan needs at least one item")
	}
	if len(p.Items) > MaxPlanItems {
		return invalid("a plan has %d items, over the limit of %d", len(p.Items), MaxPlanItems)
	}
	if err := planText("summary", p.Summary, PlanSummaryMaxBytes); err != nil {
		return err
	}
	for i, it := range p.Items {
		n := i + 1
		if it.Title == "" {
			return invalid("item %d needs a title", n)
		}
		if strings.ContainsAny(it.Title, "\n\r") {
			return invalid("item %d's title must be one line", n)
		}
		if it.Scope == "" {
			return invalid("item %d needs a scope", n)
		}
		if it.Effect == "" {
			return invalid("item %d needs its expected effect on the goal's criteria", n)
		}
		if it.Size.Points() == 0 {
			return invalid("item %d's size %q is not one of S, M, L", n, it.Size)
		}
		for _, c := range []struct {
			name, v string
			max     int
		}{{"title", it.Title, TitleMaxBytes}, {"function", it.Function, PackMaxBytes}, {"scope", it.Scope, PlanItemScopeMaxBytes}, {"effect", it.Effect, PlanItemEffectMaxBytes}} {
			if err := planText(fmt.Sprintf("item %d's %s", n, c.name), c.v, c.max); err != nil {
				return err
			}
		}
	}
	if pts := p.Points(); pts > MaxPlanPoints {
		return invalid("a plan's size is %d points (S=1, M=3, L=5), over the limit of %d", pts, MaxPlanPoints)
	}
	return nil
}

func planText(name, v string, max int) error {
	if !utf8.ValidString(v) {
		return invalid("%s is not valid UTF-8", name)
	}
	if len(v) > max {
		return invalid("%s is %d bytes, over the %d-byte limit", name, len(v), max)
	}
	return nil
}

// PlanGate says what happens to a plan submitted for a goal at level a:
// GateRefuse (agents do not plan at this level), GateAsk (it waits for the
// Human) or GateAllow (it is approved on its own). first is true when the
// goal has no earlier plan; a first plan always waits for the Human.
func PlanGate(a Autonomy, first bool) Gate {
	if a.Gate(StepPlan) == GateRefuse {
		return GateRefuse
	}
	if first {
		return GateAsk
	}
	if g := a.Gate(StepStartPlan); g == GateAllow {
		return GateAllow
	}
	return GateAsk
}
