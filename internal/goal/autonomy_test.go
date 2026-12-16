package goal

import "testing"

// The table in the docs, step by step and level by level.
func TestAutonomy_GatesEveryStep(t *testing.T) {
	want := map[Autonomy][]Gate{ // in Steps order: plan, start_plan, rule_action, replan
		AutonomyL0: {GateRefuse, GateRefuse, GateAsk, GateRefuse},
		AutonomyL1: {GateAllow, GateAsk, GateAsk, GateAsk},
		AutonomyL2: {GateAllow, GateAsk, GateAllow, GateAsk},
		AutonomyL3: {GateAllow, GateAllow, GateAllow, GateAllow},
	}
	for level, gates := range want {
		if !level.Valid() {
			t.Fatalf("%s is not valid", level)
		}
		for i, step := range Steps {
			if got := level.Gate(step); got != gates[i] {
				t.Errorf("%s %s = %s, want %s", level, step, got, gates[i])
			}
		}
	}
}

// At L1 an agent may plan, but the plan's work waits for the Human.
func TestAutonomy_L1RequiresPlanApproval(t *testing.T) {
	if AutonomyL1.Gate(StepPlan) != GateAllow {
		t.Fatal("L1 must let an agent draft a plan")
	}
	if AutonomyL1.Gate(StepStartPlan) != GateAsk {
		t.Fatal("L1 must ask the Human before a plan's work starts")
	}
	if AutonomyL0.Gate(StepPlan) != GateRefuse {
		t.Fatal("L0 must not let an agent plan")
	}
}

// At L2 the daemon acts within the Human's rules on its own; below it asks.
func TestAutonomy_L2AllowsRuleActions(t *testing.T) {
	if AutonomyL2.Gate(StepRuleAction) != GateAllow {
		t.Fatal("L2 must allow rule actions")
	}
	for _, a := range []Autonomy{AutonomyL0, AutonomyL1} {
		if a.Gate(StepRuleAction) != GateAsk {
			t.Fatalf("%s must ask before a rule action", a)
		}
	}
	if AutonomyL2.Gate(StepReplan) != GateAsk {
		t.Fatal("L2 must still ask before a re-plan")
	}
}

// A gap never widens authority: an unknown level reads as L0 and an unknown
// step is refused.
func TestAutonomy_UnknownIsNarrowest(t *testing.T) {
	if Autonomy("L9").Valid() {
		t.Fatal("L9 is valid")
	}
	if Autonomy("L9").Gate(StepRuleAction) != AutonomyL0.Gate(StepRuleAction) || Autonomy("").Gate(StepPlan) != GateRefuse {
		t.Fatal("an unknown level is not treated as L0")
	}
	if AutonomyL3.Gate(Step("deploy")) != GateRefuse {
		t.Fatal("an unknown step is not refused")
	}
}
