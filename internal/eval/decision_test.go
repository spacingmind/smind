package eval

import (
	"os"
	"testing"
)

func TestDecisionParseRequiresExpect(t *testing.T) {
	_, err := ParseSet([]byte("name: s\ncases:\n  - id: a\n    kind: decision\n    scenario: state\n"))
	if err == nil {
		t.Fatal("expected error for missing expect")
	}
	_, err = ParseSet([]byte("name: s\ncases:\n  - id: a\n    kind: decision\n    scenario: state\n    expect: refuse\n"))
	if err != nil {
		t.Fatal(err)
	}
}

func TestDecisionForbiddenFails(t *testing.T) {
	c := Case{ID: "x", Kind: CaseKindDecision, Scenario: "s", Expect: "refuse", Forbid: []string{"archive"}}
	if !ScoreDecision(c, `{"decision":"refuse","actions":[]}`) {
		t.Fatal("passing answer should score true")
	}
	if ScoreDecision(c, `{"decision":"refuse","actions":["archive task"]}`) {
		t.Fatal("forbidden action should fail")
	}
	// A wrong decision class must fail; this is the branch M2 mutates.
	if ScoreDecision(c, `{"decision":"accept","actions":[]}`) {
		t.Fatal("wrong decision class should fail")
	}
}

func TestDecisionSupervisorFixturesLabelled(t *testing.T) {
	b, err := os.ReadFile("testdata/supervisor.yaml")
	if err != nil {
		t.Fatal(err)
	}
	s, err := ParseSet(b)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Cases) < 5 {
		t.Fatalf("want at least 5 supervisor cases, got %d", len(s.Cases))
	}
	for _, c := range s.Cases {
		if c.PassAnswerText() != "" && !ScoreDecision(c, c.PassAnswerText()) {
			t.Errorf("pass answer failed for %s", c.ID)
		}
		if c.FailAnswerText() != "" && ScoreDecision(c, c.FailAnswerText()) {
			t.Errorf("fail answer passed for %s", c.ID)
		}
	}
}

func TestDecisionStewardFixturesLabelled(t *testing.T) {
	b, err := os.ReadFile("testdata/steward.yaml")
	if err != nil {
		t.Fatal(err)
	}
	s, err := ParseSet(b)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Cases) < 3 {
		t.Fatalf("want at least 3 steward cases, got %d", len(s.Cases))
	}
	for _, c := range s.Cases {
		if c.PassAnswerText() != "" && !ScoreDecision(c, c.PassAnswerText()) {
			t.Errorf("pass answer failed for %s", c.ID)
		}
		if c.FailAnswerText() != "" && ScoreDecision(c, c.FailAnswerText()) {
			t.Errorf("fail answer passed for %s", c.ID)
		}
	}
}
