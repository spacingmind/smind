package wake

import (
	"context"
	"time"
)

// Detector notices a wall-clock jump larger than Threshold between ticks
// (a sleep/wake or a lost-connection gap) and calls Reconcile once.
type Detector struct {
	Threshold time.Duration
	Now       func() time.Time
	Reconcile func(reason string)
	// Last is the last observed wall-clock time.
	Last time.Time
	has  bool
}

// New builds a Detector. now defaults to time.Now; threshold defaults to
// 2 minutes.
func New(threshold time.Duration, now func() time.Time, reconcile func(string)) *Detector {
	if threshold <= 0 {
		threshold = 2 * time.Minute
	}
	if now == nil {
		now = time.Now
	}
	return &Detector{Threshold: threshold, Now: now, Reconcile: reconcile}
}

// Tick observes the current time and, on a jump larger than Threshold,
// calls Reconcile("host_sleep") once. Returns true when it triggered.
func (d *Detector) Tick() bool {
	now := d.Now().Round(0)
	if !d.has {
		d.Last = now
		d.has = true
		return false
	}
	gap := now.Sub(d.Last)
	d.Last = now
	if gap > d.Threshold {
		if d.Reconcile != nil {
			d.Reconcile("host_sleep")
		}
		return true
	}
	return false
}

// Run ticks every period until ctx is done.
func (d *Detector) Run(ctx context.Context, period time.Duration) {
	if period <= 0 {
		period = 30 * time.Second
	}
	t := time.NewTicker(period)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			d.Tick()
		}
	}
}
