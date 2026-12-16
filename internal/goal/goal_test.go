package goal

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestCheckTransition_Table(t *testing.T) {
	t.Parallel()
	ok := [][2]State{
		{StateDraft, StateActive}, {StateDraft, StateStopped},
		{StateActive, StatePaused}, {StateActive, StateMet}, {StateActive, StateMissed}, {StateActive, StateStopped},
		{StatePaused, StateActive}, {StatePaused, StateStopped},
	}
	allowed := map[[2]State]bool{}
	for _, p := range ok {
		allowed[p] = true
	}
	for _, from := range States {
		for _, to := range States {
			err := CheckTransition(from, to)
			if allowed[[2]State{from, to}] != (err == nil) {
				t.Errorf("%s -> %s: err = %v", from, to, err)
			}
			if err != nil && !errors.Is(err, ErrInvalid) {
				t.Errorf("%s -> %s: %v is not ErrInvalid", from, to, err)
			}
		}
	}
}

func TestFields_NormalizeValidate(t *testing.T) {
	t.Parallel()
	f := Fields{Title: " Ship ", Autonomy: "l1", Connections: []string{" a", "a", "", "b"}}.Normalize()
	if f.Title != "Ship" || f.Autonomy != AutonomyL1 || strings.Join(f.Connections, ",") != "a,b" {
		t.Fatalf("normalized = %+v", f)
	}
	if err := f.Validate(); err != nil {
		t.Fatal(err)
	}
	neg := -1.0
	for name, bad := range map[string]Fields{
		"no title":  {Autonomy: AutonomyL0},
		"two lines": {Title: "a\nb", Autonomy: AutonomyL0},
		"long":      {Title: strings.Repeat("x", TitleMaxBytes+1), Autonomy: AutonomyL0},
		"autonomy":  {Title: "x", Autonomy: "L4"},
		"budget":    {Title: "x", Autonomy: AutonomyL0, BudgetUSD: &neg},
	} {
		if err := bad.Validate(); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: err = %v, want ErrInvalid", name, err)
		}
	}
}

func TestYAML_TreeRoundTrip(t *testing.T) {
	t.Parallel()
	d := time.Date(2027, 3, 31, 0, 0, 0, 0, time.UTC)
	b := 200.0
	one, two := int64(1), int64(2)
	all := []Goal{
		{ID: 1, Fields: Fields{Title: "Grow revenue", Autonomy: AutonomyL0, Deadline: &d, BudgetUSD: &b}, State: StateActive},
		{ID: 2, ParentID: &one, Fields: Fields{Title: "Pricing page", Pack: "sales", Autonomy: AutonomyL1, Connections: []string{"stripe"}}, State: StateDraft},
		{ID: 3, ParentID: &two, Fields: Fields{Title: "FAQ", Autonomy: AutonomyL0}, State: StateDraft},
	}
	out, err := Marshal(Tree(all, []int64{1}))
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := Parse(out)
	if err != nil {
		t.Fatalf("parse export: %v\n%s", err, out)
	}
	if len(parsed) != 3 || parsed[0].Parent != -1 || parsed[1].Parent != 0 || parsed[2].Parent != 1 {
		t.Fatalf("parsed = %+v", parsed)
	}
	if p := parsed[0].Fields; p.Deadline == nil || !p.Deadline.Equal(d) || p.BudgetUSD == nil || *p.BudgetUSD != b {
		t.Fatalf("root fields = %+v", p)
	}
	if p := parsed[1].Fields; p.Pack != "sales" || p.Autonomy != AutonomyL1 || len(p.Connections) != 1 {
		t.Fatalf("child fields = %+v", p)
	}

	hand := "goals:\n  - title: Launch\n    deadline: 2027-01-15\n    children:\n      - title: Write the post\n"
	parsed, err = Parse([]byte(hand))
	if err != nil {
		t.Fatal(err)
	}
	if len(parsed) != 2 || parsed[0].Fields.Deadline == nil || parsed[0].Fields.Deadline.Format(DateLayout) != "2027-01-15" {
		t.Fatalf("hand-written file = %+v", parsed)
	}
	for name, bad := range map[string]string{
		"unknown key":  "goals:\n  - title: x\n    owner: me\n",
		"no goals":     "goals: []\n",
		"bad deadline": "goals:\n  - title: x\n    deadline: soon\n",
		"no title":     "goals:\n  - pack: sales\n",
	} {
		if _, err := Parse([]byte(bad)); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: err = %v, want ErrInvalid", name, err)
		}
	}
}
