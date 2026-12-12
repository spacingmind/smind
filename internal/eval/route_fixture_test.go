package eval

import (
	"os"
	"strings"
	"testing"
)

// TestRoute_FixtureExport_ForEval: the routing fixture set (briefs with the
// expected profile, #1280) parses as an eval set, every case is a decision
// case whose recorded passing answer scores and whose failing answer does
// not, and the expected profiles are not all the same (a set that always
// expects one profile cannot catch a wrong route).
func TestRoute_FixtureExport_ForEval(t *testing.T) {
	b, err := os.ReadFile("../../docs/validation/eval-sets/routing.yaml")
	if err != nil {
		t.Fatal(err)
	}
	s, err := ParseSet(b)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Cases) < 6 {
		t.Fatalf("want at least 6 routing cases, got %d", len(s.Cases))
	}
	expected := map[string]bool{}
	for _, c := range s.Cases {
		if c.CaseKind() != CaseKindDecision {
			t.Errorf("%s: kind = %q, want decision", c.ID, c.CaseKind())
		}
		if !strings.Contains(c.ScenarioText(), "Brief:") {
			t.Errorf("%s: scenario carries no brief", c.ID)
		}
		expected[c.ExpectValue()] = true
		if !ScoreDecision(c, c.PassAnswerText()) {
			t.Errorf("%s: pass answer failed", c.ID)
		}
		if ScoreDecision(c, c.FailAnswerText()) {
			t.Errorf("%s: fail answer passed", c.ID)
		}
	}
	if len(expected) < 3 {
		t.Fatalf("expected profiles = %v, want at least 3 distinct", expected)
	}
}
