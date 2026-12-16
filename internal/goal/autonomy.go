package goal

// Autonomy levels (#1587). A goal's level says which steps toward it run on
// their own, which wait for the Human, and which agents may not take at all.
// Authority widens one goal at a time, on evidence, and only the Human changes
// the level (goal.edit is Human-only; every change is recorded).
//
//	L0  the Human assigns the work; agents do not plan.
//	L1  an agent plans; the Human approves each plan before work starts.
//	L2  as L1, and the daemon acts within the Human's rules on its own
//	    (for example enqueue a validated merge, send under a standing rule).
//	L3  as L2, and an agent re-plans within the budget and only reports.
//
// Producers (the planner, the goal runner, rule actions) ask Gate before a
// step; the table below is the one place the levels are defined.

// Step is a step toward a goal that a level gates.
type Step string

const (
	// StepPlan is an agent drafting a plan for the goal.
	StepPlan Step = "plan"
	// StepStartPlan is starting the work of a drafted plan.
	StepStartPlan Step = "start_plan"
	// StepRuleAction is the daemon acting under a rule the Human set.
	StepRuleAction Step = "rule_action"
	// StepReplan is an agent changing a plan that is already running.
	StepReplan Step = "replan"
)

// Steps lists every gated step, in the order the docs show them.
var Steps = []Step{StepPlan, StepStartPlan, StepRuleAction, StepReplan}

// Gate is what a level says about a step.
type Gate string

const (
	// GateAllow lets the step run on its own.
	GateAllow Gate = "allow"
	// GateAsk makes the step wait for the Human's answer (an Inbox decision).
	GateAsk Gate = "ask"
	// GateRefuse means agents do not take the step at this level.
	GateRefuse Gate = "refuse"
)

var autonomyGates = map[Autonomy]map[Step]Gate{
	AutonomyL0: {StepPlan: GateRefuse, StepStartPlan: GateRefuse, StepRuleAction: GateAsk, StepReplan: GateRefuse},
	AutonomyL1: {StepPlan: GateAllow, StepStartPlan: GateAsk, StepRuleAction: GateAsk, StepReplan: GateAsk},
	AutonomyL2: {StepPlan: GateAllow, StepStartPlan: GateAsk, StepRuleAction: GateAllow, StepReplan: GateAsk},
	AutonomyL3: {StepPlan: GateAllow, StepStartPlan: GateAllow, StepRuleAction: GateAllow, StepReplan: GateAllow},
}

// Gate says what level a allows for step. An unknown level is treated as L0
// and an unknown step is refused, so a gap never widens authority.
func (a Autonomy) Gate(step Step) Gate {
	gates, ok := autonomyGates[a]
	if !ok {
		gates = autonomyGates[AutonomyL0]
	}
	if g, ok := gates[step]; ok {
		return g
	}
	return GateRefuse
}

// Valid reports whether a is one of L0 to L3.
func (a Autonomy) Valid() bool {
	_, ok := autonomyGates[a]
	return ok
}
