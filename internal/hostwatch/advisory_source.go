package hostwatch

import (
	"context"
	"time"
)

// ReadingSource is the ONE narrow boundary between the advisory evaluator and
// the sampler. Phase 1 tests use a fake; the production adapter maps the
// sampler's Source onto it in this file's sibling and nowhere else.
type ReadingSource interface {
	Reading(ctx context.Context) (Reading, error)
}

// Run samples src every interval and feeds the advisor until ctx is done. A
// failed or unavailable read is skipped: an unknown host never raises an
// advisory.
func (a *Advisor) Run(ctx context.Context, interval time.Duration, src ReadingSource) {
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		if r, err := src.Reading(ctx); err == nil {
			a.Observe(r)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
