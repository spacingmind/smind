package goal

import (
	"fmt"
	"math"
	"strings"
)

// Goal spend (#1574). Every run started for a goal is attributed to it, and
// the goal's ledger keeps three figures apart: the cost the provider
// reported, an estimate for runs that reported none (tokens x the Human's
// price table), and the share of the plan window (not measured yet).
//
// The Human decided (#1574) that the estimate counts toward the hard stop,
// so a provider that reports no cost never lets a goal overspend. A run with
// no reported cost and no price for its model cannot be counted either way;
// the ledger counts it as unpriced so the Human sees the gap.

// Budget thresholds, in percent of the goal's budget.
const (
	// BudgetWarnPct raises a budget decision in the Inbox.
	BudgetWarnPct = 80
	// BudgetStopPct refuses new runs for the goal that agents,
	// automations, the orchestrator or plugins start.
	BudgetStopPct = 100
)

// MaxPrices caps the price table.
const MaxPrices = 200

// Price is the cost of one model's tokens, in USD per million tokens. Model
// is a prefix of the model id a run reports: the longest matching prefix
// wins, so "acme-large" can be priced apart from "acme".
type Price struct {
	Model              string  `json:"model"`
	InputPerMTok       float64 `json:"inputPerMTok"`
	CachedInputPerMTok float64 `json:"cachedInputPerMTok"`
	CacheWritePerMTok  float64 `json:"cacheWritePerMTok"`
	OutputPerMTok      float64 `json:"outputPerMTok"`
}

// ValidatePrices checks and normalizes a price table (trimmed, lower-case
// model prefixes, no duplicates, no negative or non-finite prices).
func ValidatePrices(ps []Price) ([]Price, error) {
	if len(ps) > MaxPrices {
		return nil, invalid("at most %d prices", MaxPrices)
	}
	seen := map[string]bool{}
	out := make([]Price, 0, len(ps))
	for _, p := range ps {
		p.Model = strings.ToLower(strings.TrimSpace(p.Model))
		if p.Model == "" {
			return nil, invalid("a price needs a model")
		}
		if len(p.Model) > TitleMaxBytes {
			return nil, invalid("model %q is longer than %d bytes", p.Model, TitleMaxBytes)
		}
		if seen[p.Model] {
			return nil, invalid("model %q is priced twice", p.Model)
		}
		seen[p.Model] = true
		for _, v := range []float64{p.InputPerMTok, p.CachedInputPerMTok, p.CacheWritePerMTok, p.OutputPerMTok} {
			if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
				return nil, invalid("model %q has a price that is not 0 or more", p.Model)
			}
		}
		out = append(out, p)
	}
	return out, nil
}

// Tokens is one run's token counts; nil means the provider did not report
// that count.
type Tokens struct {
	Input       *int64
	CachedInput *int64
	CacheWrite  *int64
	Output      *int64
}

func (t Tokens) none() bool {
	return t.Input == nil && t.CachedInput == nil && t.CacheWrite == nil && t.Output == nil
}

// PriceFor returns the price of model: the entry with the longest model
// prefix that matches, case-insensitively.
func PriceFor(ps []Price, model string) (Price, bool) {
	m := strings.ToLower(strings.TrimSpace(model))
	if m == "" {
		return Price{}, false
	}
	var best Price
	found := false
	for _, p := range ps {
		if strings.HasPrefix(m, p.Model) && (!found || len(p.Model) > len(best.Model)) {
			best, found = p, true
		}
	}
	return best, found
}

// Estimate is a run's estimated cost from its tokens. ok is false when the
// model has no price or the run reported no tokens.
func Estimate(ps []Price, model string, t Tokens) (usd float64, ok bool) {
	if t.none() {
		return 0, false
	}
	p, found := PriceFor(ps, model)
	if !found {
		return 0, false
	}
	n := func(v *int64) float64 {
		if v == nil || *v < 0 {
			return 0
		}
		return float64(*v)
	}
	usd = (n(t.Input)*p.InputPerMTok + n(t.CachedInput)*p.CachedInputPerMTok +
		n(t.CacheWrite)*p.CacheWritePerMTok + n(t.Output)*p.OutputPerMTok) / 1e6
	return usd, true
}

// Spend is a goal's spend, its own or rolled up with its children.
type Spend struct {
	// Runs counts the runs attributed.
	Runs int `json:"runs"`
	// ReportedUSD sums the cost the providers reported.
	ReportedUSD float64 `json:"reportedUsd"`
	// EstimatedUSD sums the estimates of runs that reported no cost.
	EstimatedUSD float64 `json:"estimatedUsd"`
	// EstimatedRuns counts the runs in EstimatedUSD.
	EstimatedRuns int `json:"estimatedRuns"`
	// UnpricedRuns counts finished runs with no reported cost and no
	// estimate (no tokens, or no price for the model).
	UnpricedRuns int `json:"unpricedRuns"`
	// PlanWindowPct is the share of the plan window the runs used. Nil:
	// not measured yet (runs do not record their plan window).
	PlanWindowPct *float64 `json:"planWindowPct"`
}

// Add folds o into s.
func (s *Spend) Add(o Spend) {
	s.Runs += o.Runs
	s.ReportedUSD += o.ReportedUSD
	s.EstimatedUSD += o.EstimatedUSD
	s.EstimatedRuns += o.EstimatedRuns
	s.UnpricedRuns += o.UnpricedRuns
	if o.PlanWindowPct != nil {
		v := *o.PlanWindowPct
		if s.PlanWindowPct != nil {
			v += *s.PlanWindowPct
		}
		s.PlanWindowPct = &v
	}
}

// CountedUSD is what the budget counts: reported plus estimated.
func (s Spend) CountedUSD() float64 { return s.ReportedUSD + s.EstimatedUSD }

// BudgetLevel is how far a spend is into a budget.
type BudgetLevel int

const (
	BudgetUnder BudgetLevel = iota // under the warning line, or no budget
	BudgetWarn                     // at or over BudgetWarnPct
	BudgetStop                     // at or over BudgetStopPct
)

// LevelOf places counted spend against budget. A nil budget is never
// reached. A zero budget is reached at once.
func LevelOf(counted float64, budget *float64) BudgetLevel {
	if budget == nil {
		return BudgetUnder
	}
	b := *budget
	switch {
	case counted >= b*BudgetStopPct/100:
		return BudgetStop
	case counted >= b*BudgetWarnPct/100:
		return BudgetWarn
	}
	return BudgetUnder
}

// BudgetQuestion is the question of the budget decision raised when a goal
// reaches level, and the proposed budget (half as much again, rounded up to
// a whole dollar).
func BudgetQuestion(title string, counted, budget float64, level BudgetLevel) (string, float64) {
	proposed := math.Ceil(budget * 1.5)
	if proposed <= budget {
		proposed = budget + 1
	}
	what := fmt.Sprintf("has used $%.2f of its $%.2f budget", counted, budget)
	q := fmt.Sprintf("Goal %q %s. Raise the budget to $%.0f?", title, what, proposed)
	if level == BudgetStop {
		q = fmt.Sprintf("Goal %q %s, so agents cannot start new runs for it. Raise the budget to $%.0f?", title, what, proposed)
	}
	if len(q) > QuestionMaxBytes {
		q = fmt.Sprintf("A goal %s. Raise the budget to $%.0f?", what, proposed)
	}
	return q, proposed
}
