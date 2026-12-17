package goal

import "testing"

func TestMark_Advanced(t *testing.T) {
	one, two := 1.0, 2.0
	base := Mark{PlanItems: 1, LinkedTasks: 1, RunsDone: 2, CriteriaID: 5, CriteriaState: CriteriaFail, CriteriaValue: &one}
	for _, c := range []struct {
		name string
		m    Mark
		want bool
	}{
		{"same", base, false},
		{"plan item", Mark{PlanItems: 2, LinkedTasks: 1, RunsDone: 2, CriteriaID: 5, CriteriaState: CriteriaFail, CriteriaValue: &one}, true},
		{"task linked", Mark{PlanItems: 1, LinkedTasks: 2, RunsDone: 2, CriteriaID: 5, CriteriaState: CriteriaFail, CriteriaValue: &one}, true},
		{"run done", Mark{PlanItems: 1, LinkedTasks: 1, RunsDone: 3, CriteriaID: 5, CriteriaState: CriteriaFail, CriteriaValue: &one}, true},
		{"new result, same value", Mark{PlanItems: 1, LinkedTasks: 1, RunsDone: 2, CriteriaID: 6, CriteriaState: CriteriaFail, CriteriaValue: &one}, false},
		{"new result, new value", Mark{PlanItems: 1, LinkedTasks: 1, RunsDone: 2, CriteriaID: 6, CriteriaState: CriteriaFail, CriteriaValue: &two}, true},
		{"new result passes", Mark{PlanItems: 1, LinkedTasks: 1, RunsDone: 2, CriteriaID: 6, CriteriaState: CriteriaPass, CriteriaValue: &one}, true},
		{"task unlinked", Mark{PlanItems: 1, LinkedTasks: 0, RunsDone: 2, CriteriaID: 5, CriteriaState: CriteriaFail, CriteriaValue: &one}, false},
	} {
		if got := c.m.Advanced(base); got != c.want {
			t.Errorf("%s: Advanced = %v, want %v", c.name, got, c.want)
		}
	}
	if !(Mark{}).Idle() || (Mark{LinkedTasks: 1}).Idle() {
		t.Fatal("Idle: want true only with no plan items and no tasks")
	}
}

func TestStallStreak(t *testing.T) {
	tick := func(o PassOutcome) PassRecord { return PassRecord{Trigger: PassTick, Outcome: o} }
	event := func(o PassOutcome) PassRecord { return PassRecord{Trigger: PassEvent, Outcome: o} }
	for _, c := range []struct {
		name   string
		recent []PassRecord
		want   int
	}{
		{"none", nil, 0},
		{"two quiet ticks", []PassRecord{tick(PassNoProgress), tick(PassNoProgress), tick(PassProgress)}, 2},
		{"event progress ends it", []PassRecord{tick(PassNoProgress), event(PassProgress), tick(PassNoProgress)}, 1},
		{"waiting ends it", []PassRecord{tick(PassNoProgress), tick(PassWaiting), tick(PassNoProgress)}, 1},
		{"a stall ends it", []PassRecord{tick(PassStalled), tick(PassNoProgress)}, 0},
	} {
		if got := StallStreak(c.recent); got != c.want {
			t.Errorf("%s: StallStreak = %d, want %d", c.name, got, c.want)
		}
	}
	if Stalled(1, 3) || !Stalled(2, 3) || Stalled(10, 0) {
		t.Fatal("Stalled: want the Nth quiet pass to stall, and 0 to turn it off")
	}
}
