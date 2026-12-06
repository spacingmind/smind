package runs

import (
	"context"
	"errors"
)

// ErrDraining is returned by Registry.Start once the daemon has entered drain
// mode for an upgrade (#1207). StartWhenBusy queues instead of starting, and
// queue delivery pauses so queued prompts survive the restart.
var ErrDraining = errors.New("daemon is draining")

// BeginDrain stops admitting new runs and pauses queue delivery without
// cancelling runs already in flight (#1207). Safe to call repeatedly.
func (reg *Registry) BeginDrain() {
	reg.draining.Store(true)
	reg.stopQueueWake()
}

// Draining reports whether the registry is draining for a restart/upgrade.
func (reg *Registry) Draining() bool {
	return reg.draining.Load()
}

// Drain enters drain mode and waits until every in-flight run reaches a
// terminal state or ctx expires (#1207). It returns nil when all in-flight
// runs have finished, or ctx.Err() if the deadline passed with runs still
// active (the caller then proceeds to CloseAll).
func (reg *Registry) Drain(ctx context.Context) error {
	reg.BeginDrain()
	for {
		reg.mu.Lock()
		var chs []<-chan struct{}
		for _, r := range reg.runs {
			r.mu.Lock()
			isRunning := r.status == StatusRunning
			ch := r.closedCh
			r.mu.Unlock()
			if isRunning {
				chs = append(chs, ch)
			}
		}
		reg.mu.Unlock()
		if len(chs) == 0 {
			return nil
		}
		for _, ch := range chs {
			select {
			case <-ch:
			case <-ctx.Done():
				return ctx.Err()
			}
		}
	}
}
