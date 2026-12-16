package goal

import (
	"errors"
	"math"
	"strings"
	"testing"
)

func i64(v int64) *int64 { return &v }

func TestGoalPrice_LongestPrefixWins(t *testing.T) {
	t.Parallel()
	ps, err := ValidatePrices([]Price{
		{Model: " Acme ", InputPerMTok: 1, OutputPerMTok: 2},
		{Model: "acme-large", InputPerMTok: 10, OutputPerMTok: 20},
	})
	if err != nil {
		t.Fatal(err)
	}
	if ps[0].Model != "acme" {
		t.Fatalf("model = %q, want trimmed lower-case acme", ps[0].Model)
	}
	if p, ok := PriceFor(ps, "ACME-large-2"); !ok || p.Model != "acme-large" {
		t.Fatalf("PriceFor(acme-large-2) = %+v, %v; want acme-large", p, ok)
	}
	if p, ok := PriceFor(ps, "acme-small"); !ok || p.Model != "acme" {
		t.Fatalf("PriceFor(acme-small) = %+v, %v; want acme", p, ok)
	}
	if _, ok := PriceFor(ps, "other"); ok {
		t.Fatal("PriceFor(other) found a price")
	}
	if _, ok := PriceFor(ps, ""); ok {
		t.Fatal("PriceFor(\"\") found a price")
	}
}

func TestGoalPrice_Refused(t *testing.T) {
	t.Parallel()
	for name, ps := range map[string][]Price{
		"no model":  {{Model: " "}},
		"duplicate": {{Model: "a"}, {Model: "A"}},
		"negative":  {{Model: "a", OutputPerMTok: -1}},
		"nan":       {{Model: "a", InputPerMTok: math.NaN()}},
		"inf":       {{Model: "a", CacheWritePerMTok: math.Inf(1)}},
		"long":      {{Model: strings.Repeat("m", TitleMaxBytes+1)}},
	} {
		if _, err := ValidatePrices(ps); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: err = %v, want ErrInvalid", name, err)
		}
	}
	if _, err := ValidatePrices(make([]Price, MaxPrices+1)); !errors.Is(err, ErrInvalid) {
		t.Errorf("too many prices: err = %v, want ErrInvalid", err)
	}
}

func TestGoalEstimate_FromTokens(t *testing.T) {
	t.Parallel()
	ps := []Price{{Model: "acme", InputPerMTok: 3, CachedInputPerMTok: 0.3, CacheWritePerMTok: 3.75, OutputPerMTok: 15}}
	usd, ok := Estimate(ps, "acme-1", Tokens{Input: i64(1_000_000), CachedInput: i64(2_000_000), CacheWrite: i64(400_000), Output: i64(100_000)})
	want := 3 + 0.6 + 1.5 + 1.5
	if !ok || math.Abs(usd-want) > 1e-9 {
		t.Fatalf("Estimate = %v, %v; want %v, true", usd, ok, want)
	}
	if _, ok := Estimate(ps, "acme-1", Tokens{}); ok {
		t.Fatal("a run with no tokens has an estimate")
	}
	if _, ok := Estimate(ps, "other", Tokens{Output: i64(10)}); ok {
		t.Fatal("a model with no price has an estimate")
	}
}

func TestGoalBudget_Levels(t *testing.T) {
	t.Parallel()
	b := 10.0
	zero := 0.0
	for _, c := range []struct {
		counted float64
		budget  *float64
		want    BudgetLevel
	}{
		{100, nil, BudgetUnder},
		{7.99, &b, BudgetUnder},
		{8, &b, BudgetWarn},
		{9.99, &b, BudgetWarn},
		{10, &b, BudgetStop},
		{12, &b, BudgetStop},
		{0, &zero, BudgetStop},
	} {
		if got := LevelOf(c.counted, c.budget); got != c.want {
			t.Errorf("LevelOf(%v, %v) = %v, want %v", c.counted, c.budget, got, c.want)
		}
	}
}

func TestGoalBudget_Question(t *testing.T) {
	t.Parallel()
	q, proposed := BudgetQuestion("Ship v2", 8.5, 10, BudgetWarn)
	if proposed != 15 || !strings.Contains(q, "$8.50 of its $10.00") || !strings.Contains(q, "$15") {
		t.Fatalf("question = %q, proposed = %v", q, proposed)
	}
	q, _ = BudgetQuestion("Ship v2", 10, 10, BudgetStop)
	if !strings.Contains(q, "cannot start new runs") {
		t.Fatalf("stop question = %q", q)
	}
	if _, p := BudgetQuestion("x", 0, 0, BudgetStop); p != 1 {
		t.Fatalf("proposed for a zero budget = %v, want 1", p)
	}
	nd := NewDecision{Kind: DecisionBudget, Question: q, BudgetUSD: &proposed}
	if err := nd.Validate(); err != nil {
		t.Fatalf("the budget question is not a valid decision: %v", err)
	}
	long, _ := BudgetQuestion(strings.Repeat("t", TitleMaxBytes), 1, 2, BudgetStop)
	if len(long) > QuestionMaxBytes {
		t.Fatalf("question is %d bytes, over %d", len(long), QuestionMaxBytes)
	}
}
