package runs

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/spacingmind/smind/internal/gate"
	"github.com/spacingmind/smind/internal/goal"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner"
)

type ModelSuggestParams struct {
	Kind        string `json:"kind"`
	WorkspaceID int64  `json:"workspaceId,omitempty"`
	AllowFree   bool   `json:"allowFree,omitempty"`
	Limit       int    `json:"limit,omitempty"`
}

type ModelSuggestion struct {
	Provider     string     `json:"provider"`
	Model        string     `json:"model"`
	ProfileID    int64      `json:"profileId,omitempty"`
	Profile      string     `json:"profile,omitempty"`
	Score        int        `json:"score"`
	Free         bool       `json:"free"`
	RemainingPct *float64   `json:"remainingPct,omitempty"`
	ResetsAt     *time.Time `json:"resetsAt,omitempty"`
	Reason       string     `json:"reason"`
}

type SkippedModel struct {
	Provider string     `json:"provider"`
	Model    string     `json:"model"`
	Reason   string     `json:"reason"`
	ResetsAt *time.Time `json:"resetsAt,omitempty"`
}

type ModelSuggestions struct {
	Suggestions []ModelSuggestion `json:"suggestions"`
	Skipped     []SkippedModel    `json:"skipped"`
}

type modelCandidate struct {
	HeadroomEntry
	free    bool
	blocked string
}

// SuggestModels reads only the supplied catalogue, local store and cache.
// Gate inputs cover provider cooldowns and recent provider/model failures.
func (reg *Registry) SuggestModels(p ModelSuggestParams, catalog []taskrunner.ProviderInfo, gates gate.Inputs) (ModelSuggestions, error) {
	if p.Kind != "quick" && p.Kind != "default" && p.Kind != "deep" {
		return ModelSuggestions{}, fmt.Errorf("model.suggest: kind must be quick, default or deep")
	}
	if p.Limit < 0 || p.WorkspaceID < 0 {
		return ModelSuggestions{}, fmt.Errorf("model.suggest: limit and workspaceId must be nonnegative")
	}
	var policy store.WorkspacePolicy
	if p.WorkspaceID != 0 {
		ws, err := reg.st.GetWorkspace(p.WorkspaceID)
		if err != nil {
			return ModelSuggestions{}, err
		}
		policy = ws.Policy
	}
	profiles, err := reg.st.ListAgentProfiles()
	if err != nil {
		return ModelSuggestions{}, err
	}
	prices, err := reg.st.GoalPrices()
	if err != nil {
		return ModelSuggestions{}, err
	}

	now := reg.wakeMeterClock()
	src, staleAfter, _, threshold, _ := reg.headroomConfig()
	var candidates []modelCandidate
	for _, info := range catalog {
		provider := string(info.ID)
		// Configured defaults and profiles can name models before discovery.
		models := map[string]store.AgentProfile{}
		for _, m := range info.Models {
			models[m.ID] = store.AgentProfile{}
		}
		if taskrunner.ValidateModel(info, info.DefaultModel) == nil && info.DefaultModel != "" {
			models[info.DefaultModel] = store.AgentProfile{}
		}
		for _, prof := range profiles {
			if prof.Provider != provider {
				continue
			}
			if prof.Model == "" {
				prof.Model = info.DefaultModel
			}
			if prof.Model == "" || models[prof.Model].ID != 0 || taskrunner.ValidateModel(info, prof.Model) != nil {
				continue
			}
			if p.WorkspaceID != 0 {
				if ok, _ := ProfilePolicyAvailability(policy, prof, info.TrainsOnData); !ok {
					continue
				}
			}
			models[prof.Model] = prof
		}
		for model, prof := range models {
			if model == "" {
				continue
			}
			free := freeModel(provider, model, prices)
			if free && !p.AllowFree {
				continue
			}
			c := modelCandidate{HeadroomEntry: HeadroomEntry{Provider: provider, Model: model, ProfileID: prof.ID, Seat: prof.Name}, free: free}
			if p.WorkspaceID != 0 {
				// A bare pair has no profile restriction at run start.
				pairPolicy := policy
				pairPolicy.AllowProfiles = nil
				_, c.blocked = ProfilePolicyAvailability(pairPolicy, store.AgentProfile{Provider: provider, Model: model}, info.TrainsOnData)
			}
			if g := gate.Derive(gates, provider, model, now); g != nil {
				c.blocked = gateReason(g.Reason)
				c.ResetsAt = g.Until
			} else if c.blocked == "" && src != nil {
				snap := src.CachedQuota(provider, model, now)
				if snap.SignedOut {
					c.blocked = "Not signed in."
				} else {
					c.applyCachedQuota(snap, now, staleAfter, threshold)
				}
			}
			candidates = append(candidates, c)
		}
	}
	return rankModels(p, candidates), nil
}

func gateReason(reason string) string {
	switch reason {
	case gate.ReasonNotSignedIn:
		return "Not signed in."
	case gate.ReasonModelNotInPlan:
		return "Model is not in the plan."
	case gate.ReasonOutOfPlan:
		return "Plan quota is exhausted."
	case gate.ReasonCoolingDown:
		return "Provider is cooling down."
	case gate.ReasonUnsupportedByHarness:
		return "The harness does not support this provider."
	default:
		return "Provider is unavailable."
	}
}

func freeModel(provider, model string, prices []goal.Price) bool {
	id := strings.ToLower(model)
	if (provider == "opencode" || strings.HasPrefix(id, "opencode/")) && strings.HasSuffix(id, "-free") {
		return true
	}
	price, ok := goal.PriceFor(prices, id)
	return ok && price.InputPerMTok == 0 && price.OutputPerMTok == 0 && price.CachedInputPerMTok == 0 && price.CacheWritePerMTok == 0
}

var modelTiers = []struct {
	pattern, kind string
}{
	{"haiku", "quick"}, {"luna", "quick"}, {"flash", "quick"}, {"carbon", "quick"},
	{"sonnet", "default"}, {"neon", "default"}, {"astra", "default"},
	{"opus", "deep"}, {"fable", "deep"}, {"astra", "deep"},
}

func modelFits(model, kind string) bool {
	id := strings.ToLower(model)
	known := false
	for _, tier := range modelTiers {
		if strings.Contains(id, tier.pattern) {
			if tier.kind == kind {
				return true
			}
			known = true
		}
	}
	return !known && kind == "default"
}

func rankModels(p ModelSuggestParams, candidates []modelCandidate) ModelSuggestions {
	out := ModelSuggestions{Suggestions: []ModelSuggestion{}, Skipped: []SkippedModel{}}
	type ranked struct {
		ModelSuggestion
		priority  int
		remaining float64
	}
	var eligible []ranked
	for _, c := range candidates {
		if c.free && !p.AllowFree {
			continue
		}
		switch {
		case c.blocked != "":
		case c.Exhausted:
			c.blocked = "Plan quota is exhausted."
		case c.CooldownUntil != nil:
			c.blocked = "Model is cooling down."
			c.ResetsAt = c.CooldownUntil
		}
		if c.blocked != "" {
			out.Skipped = append(out.Skipped, SkippedModel{Provider: c.Provider, Model: c.Model, Reason: c.blocked, ResetsAt: c.ResetsAt})
			continue
		}
		r := ranked{ModelSuggestion: ModelSuggestion{Provider: c.Provider, Model: c.Model, ProfileID: c.ProfileID, Profile: c.Seat,
			Free: c.free, RemainingPct: c.RemainingPct, ResetsAt: c.ResetsAt}}
		// Each priority tier outweighs all lower ones.
		if c.free == (p.Kind == "quick") {
			r.priority += 6
		}
		fit := "Fallback"
		if modelFits(c.Model, p.Kind) {
			r.priority += 3
			fit = "Good fit"
		}
		quota := "unknown quota"
		if c.RemainingPct != nil {
			r.remaining = *c.RemainingPct
			quota = fmt.Sprintf("%.0f%% remaining", r.remaining)
			if c.Stale {
				r.priority++
				quota += " (stale)"
			} else {
				r.priority += 2
			}
		} else if c.RateLimitOnly {
			quota = "rate limits only"
		}
		r.Reason = fmt.Sprintf("%s for %s work with %s.", fit, p.Kind, quota)
		if c.free {
			r.Reason = "free endpoint: do not send private code."
		}
		eligible = append(eligible, r)
	}
	slices.SortFunc(out.Skipped, func(a, b SkippedModel) int {
		return cmp.Or(cmp.Compare(a.Provider, b.Provider), cmp.Compare(a.Model, b.Model))
	})
	slices.SortFunc(eligible, func(a, b ranked) int {
		return cmp.Or(cmp.Compare(b.priority, a.priority), cmp.Compare(b.remaining, a.remaining), cmp.Compare(a.Provider, b.Provider), cmp.Compare(a.Model, b.Model))
	})
	// Anchor each close group at its highest remaining percentage. Pairwise
	// comparisons within five points would make the ordering non-transitive.
	for len(eligible) > 0 {
		n := 1
		for n < len(eligible) && eligible[n].priority == eligible[0].priority && eligible[0].remaining-eligible[n].remaining <= 5 {
			n++
		}
		slices.SortStableFunc(eligible[:n], func(a, b ranked) int {
			if a.ResetsAt == nil || b.ResetsAt == nil {
				if a.ResetsAt == b.ResetsAt {
					return 0
				}
				if a.ResetsAt == nil {
					return 1
				}
				return -1
			}
			return a.ResetsAt.Compare(*b.ResetsAt)
		})
		for i, r := range eligible[:n] {
			r.Score = len(eligible) - i
			out.Suggestions = append(out.Suggestions, r.ModelSuggestion)
			if len(out.Suggestions) == p.Limit {
				return out
			}
		}
		eligible = eligible[n:]
	}
	return out
}
