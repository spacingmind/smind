package wsapi

import (
	"context"
	"encoding/json"
	"log"
	"time"

	"github.com/spacingmind/smind/internal/crash"
	"github.com/spacingmind/smind/internal/hostwatch"
	"github.com/spacingmind/smind/internal/runhealth"
	"github.com/spacingmind/smind/internal/store"
)

// This file is the one adapter between internal/hostwatch (#1458, read-only
// here) and the host_samples store (#1459): it turns a Sample into a stored
// row and runs the cadence loop that persists and prunes.

// hostRowFromSample converts a sample to a store row. A sample with no known
// telemetry (the platform cannot report) is not persisted, so run.health keeps
// answering "unknown" instead of a row of zeros.
func hostRowFromSample(s hostwatch.Sample) (store.HostSampleRow, bool) {
	if s.Status != hostwatch.StatusOK {
		return store.HostSampleRow{}, false
	}
	row := store.HostSampleRow{TakenAt: s.SampledAt, LogicalCPU: s.LogicalCPU}
	if s.Load1 != nil {
		row.Load1 = *s.Load1
	}
	if s.Load15 != nil {
		row.Load15 = *s.Load15
	}
	for _, d := range s.Disks {
		if d.Status == hostwatch.StatusOK && d.TPS != nil {
			row.DiskTPS += *d.TPS
		}
	}
	free := []runhealth.FreeSpace{}
	for _, v := range s.Volumes {
		if v.Status != hostwatch.StatusOK || v.FreeBytes == nil || v.TotalBytes == nil {
			continue
		}
		free = append(free, runhealth.FreeSpace{Path: v.Path, FreeBytes: *v.FreeBytes, TotalBytes: *v.TotalBytes})
	}
	b, err := json.Marshal(free)
	if err != nil {
		b = []byte("[]")
	}
	row.FreeJSON = string(b)
	return row, true
}

// persistHostSample takes one sample, stores it and applies the retention
// policy. A source error or an unknown sample stores nothing.
func persistHostSample(ctx context.Context, db *store.Store, src hostwatch.Source) error {
	s, err := src.Sample(ctx)
	if err != nil {
		return err
	}
	row, ok := hostRowFromSample(s)
	if !ok {
		return nil
	}
	if err := db.InsertHostSample(row); err != nil {
		return err
	}
	_, err = db.PruneHostSamples(row.TakenAt, store.HostSampleWindow, store.HostSampleBucket, store.HostSampleMaxRows)
	return err
}

// StartHostWatch samples src every interval and persists each sample, so
// run.health can report the host and an incident window survives a restart.
// It samples once immediately. Safe to call once; API.Close stops the loop.
func (a *API) StartHostWatch(db *store.Store, src hostwatch.Source, interval time.Duration) {
	if db == nil || src == nil || interval <= 0 {
		return
	}
	a.hostMu.Lock()
	defer a.hostMu.Unlock()
	if a.hostStop != nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	a.hostStop = func() { cancel(); <-done }
	crash.GoFatal("wsapi.hostWatch", func() {
		defer close(done)
		tick := time.NewTicker(interval)
		defer tick.Stop()
		for {
			if err := persistHostSample(ctx, db, src); err != nil && ctx.Err() == nil {
				log.Printf("hostwatch: persist sample: %v", err)
			}
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
		}
	})
}

// StopHostWatch stops the sampling loop (API.Close calls it).
func (a *API) StopHostWatch() {
	a.hostMu.Lock()
	stop := a.hostStop
	a.hostStop = nil
	a.hostMu.Unlock()
	if stop != nil {
		stop()
	}
}
