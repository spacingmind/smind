package eval

import "sort"

// Change classifies one case between a baseline and a current run.
const (
	ChangeSame      = "same"
	ChangeRegressed = "regressed" // passed in the baseline, fails now
	ChangeFixed     = "fixed"     // failed in the baseline, passes now
	ChangeNew       = "new"       // not in the baseline
	ChangeRemoved   = "removed"   // in the baseline only
)

// Delta is Compare's result: per-case changes plus totals.
type Delta struct {
	Set        string      `json:"set"`
	BaselineID string      `json:"baselineId"`
	CurrentID  string      `json:"currentId"`
	Cases      []CaseDelta `json:"cases"`
	Regressed  int         `json:"regressed"`
	Fixed      int         `json:"fixed"`
	CostUSD    float64     `json:"costDeltaUsd"`
	DurationMs int64       `json:"durationDeltaMs"`
}

// CaseDelta is one case's change. Base/Current statuses are "" when absent.
type CaseDelta struct {
	ID         string  `json:"id"`
	Change     string  `json:"change"`
	Base       string  `json:"base,omitempty"`
	Current    string  `json:"current,omitempty"`
	FailKind   string  `json:"failureKind,omitempty"` // the current run's kind
	RunID      string  `json:"runId,omitempty"`       // the current run, for diagnosis
	CostUSD    float64 `json:"costDeltaUsd"`
	DurationMs int64   `json:"durationDeltaMs"`
}

// Compare diffs cur against baseline, case by case, in case-id order.
func Compare(baseline, cur Result) Delta {
	d := Delta{
		Set: cur.Set, BaselineID: baseline.ID, CurrentID: cur.ID,
		CostUSD: cur.CostUSD - baseline.CostUSD, DurationMs: cur.DurationMs - baseline.DurationMs,
	}
	base := map[string]CaseResult{}
	for _, c := range baseline.Cases {
		base[c.ID] = c
	}
	seen := map[string]bool{}
	for _, c := range cur.Cases {
		seen[c.ID] = true
		cd := CaseDelta{ID: c.ID, Current: c.Status, FailKind: c.FailureKind, RunID: c.RunID}
		b, ok := base[c.ID]
		switch {
		case !ok:
			cd.Change = ChangeNew
		default:
			cd.Base = b.Status
			cd.CostUSD, cd.DurationMs = c.CostUSD-b.CostUSD, c.DurationMs-b.DurationMs
			switch {
			case b.Status == StatusPass && c.Status != StatusPass:
				cd.Change = ChangeRegressed
				d.Regressed++
			case b.Status != StatusPass && c.Status == StatusPass:
				cd.Change = ChangeFixed
				d.Fixed++
			default:
				cd.Change = ChangeSame
			}
		}
		d.Cases = append(d.Cases, cd)
	}
	for _, b := range baseline.Cases {
		if !seen[b.ID] {
			d.Cases = append(d.Cases, CaseDelta{ID: b.ID, Change: ChangeRemoved, Base: b.Status})
		}
	}
	sort.SliceStable(d.Cases, func(i, j int) bool { return d.Cases[i].ID < d.Cases[j].ID })
	return d
}
