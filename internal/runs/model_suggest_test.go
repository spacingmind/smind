package runs

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/gate"
	"github.com/spacingmind/smind/internal/goal"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner"
)

func TestRankModels(t *testing.T) {
	soon, later := time.Unix(100, 0), time.Unix(200, 0)
	model := func(id string, left float64, reset *time.Time) modelCandidate {
		return modelCandidate{HeadroomEntry: HeadroomEntry{Provider: "opencode", Model: id, RemainingPct: &left, ResetsAt: reset}}
	}
	quick := model("Haiku", 12, nil)
	unknown := model("new", 89, nil)
	deep := model("opus", 93, nil)
	both := model("astra", 80, nil)
	stale := model("neon", 99, nil)
	stale.Stale = true
	free := model("flash-free", 28, nil)
	free.free = true
	for _, tc := range []struct {
		name, kind string
		allowFree  bool
		limit      int
		in         []modelCandidate
		want       []string
	}{
		{"fit first", "quick", false, 0, []modelCandidate{deep, quick, unknown, free}, []string{"Haiku", "opus", "new"}},
		{"unknown defaults", "default", false, 0, []modelCandidate{both, deep, unknown}, []string{"new", "astra", "opus"}},
		{"astra fits deep", "deep", false, 0, []modelCandidate{unknown, both, deep}, []string{"opus", "astra", "new"}},
		{"stale", "default", false, 0, []modelCandidate{stale, unknown}, []string{"new", "neon"}},
		{"close group", "quick", false, 0, []modelCandidate{model("luna", 95, &later), model("flash", 90, &soon), model("carbon", 89, &soon)}, []string{"flash", "luna", "carbon"}},
		{"private by default", "quick", false, 0, []modelCandidate{free}, []string{}},
		{"quick free", "quick", true, 1, []modelCandidate{quick, free}, []string{"flash-free"}},
		{"paid default", "default", true, 0, []modelCandidate{free, unknown}, []string{"new", "flash-free"}},
		{"paid deep", "deep", true, 0, []modelCandidate{free, deep}, []string{"opus", "flash-free"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := rankModels(ModelSuggestParams{Kind: tc.kind, AllowFree: tc.allowFree, Limit: tc.limit}, tc.in)
			var ids []string
			for i, s := range got.Suggestions {
				ids = append(ids, s.Model)
				if s.Reason == "" || s.Free && !strings.Contains(s.Reason, "free endpoint: do not send private code") {
					t.Errorf("reason %q", s.Reason)
				}
				if i > 0 && s.Score >= got.Suggestions[i-1].Score {
					t.Error("scores must descend")
				}
			}
			if !slices.Equal(ids, tc.want) || len(got.Skipped) != 0 {
				t.Fatalf("got %+v, want %v", got, tc.want)
			}
		})
	}
}

func TestSuggestModelsCachedWindowsAndProfiles(t *testing.T) {
	e := newQueuedTestEnv(t, "")
	profile, err := e.st.CreateAgentProfile(store.AgentProfile{Name: "review", Provider: "claude-native", Model: "opus"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.st.SetGoalPrices([]goal.Price{{Model: "zero"}}); err != nil {
		t.Fatal(err)
	}
	until := time.Now().Add(time.Hour)
	full, used := 100.0, 26.0
	e.reg.SetHeadroomSource(&stubHeadroomSource{snaps: map[string]CachedQuotaSnapshot{
		"claude-native": {HasReport: true, Windows: []CachedQuotaWindow{
			{UsedPct: &used, ResetsAt: &until},
			{Scope: "model", ScopeName: "haiku", UsedPct: &full, ResetsAt: &until},
		}},
		"claude-native/luna":   {CooldownUntil: until},
		"claude-native/carbon": {SignedOut: true},
	}})
	catalog := []taskrunner.ProviderInfo{{ID: "claude-native", Models: []taskrunner.ModelInfo{
		{ID: "haiku"}, {ID: "opus"}, {ID: "luna"}, {ID: "sonnet"}, {ID: "carbon"}, {ID: "zero-cost"},
	}}}
	got, err := e.reg.SuggestModels(ModelSuggestParams{Kind: "deep"}, catalog, gate.Inputs{})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Suggestions) != 2 || len(got.Skipped) != 3 {
		t.Fatalf("got %+v", got)
	}
	s := got.Suggestions[0]
	if s.ProfileID != profile.ID || s.Profile != "review" || s.Model != "opus" || s.RemainingPct == nil || *s.RemainingPct != 74 || got.Suggestions[1].ProfileID != 0 {
		t.Fatalf("suggestions %+v", got.Suggestions)
	}
	for i, reason := range []string{"signed in", "exhausted", "cooling down"} {
		skip := got.Skipped[i]
		if !strings.Contains(skip.Reason, reason) || i > 0 && (skip.ResetsAt == nil || !skip.ResetsAt.Equal(until)) {
			t.Errorf("skip %+v", skip)
		}
	}

	policy := store.WorkspacePolicy{DenyModels: []string{"sonnet"}, DenyProfiles: []int64{profile.ID}}
	if _, err := e.st.SetWorkspacePolicy(e.task.WorkspaceID, policy); err != nil {
		t.Fatal(err)
	}
	got, err = e.reg.SuggestModels(ModelSuggestParams{Kind: "quick", WorkspaceID: e.task.WorkspaceID, AllowFree: true}, catalog, gate.Inputs{})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Suggestions) != 2 || !got.Suggestions[0].Free || got.Suggestions[1].Model != "opus" || got.Suggestions[1].ProfileID != 0 {
		t.Fatalf("workspace suggestions %+v", got)
	}
}

func TestFreeModel(t *testing.T) {
	prices := []goal.Price{{Model: "zero"}, {Model: "zero-paid", OutputPerMTok: 1}}
	for _, tc := range []struct {
		provider, model string
		free            bool
	}{
		{"opencode", "x-free", true}, {"opencode", "opencode/x-free", true}, {"opencode", "x", false},
		{"custom", "zero", true}, {"custom", "zero-paid", false}, {"custom", "other", false},
	} {
		if freeModel(tc.provider, tc.model, prices) != tc.free {
			t.Errorf("%+v", tc)
		}
	}
}
