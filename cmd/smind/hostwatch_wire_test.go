package main

import (
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/config"
	"github.com/spacingmind/smind/internal/hostwatch"
)

// TestHostAdvisory_WiringUsesConfigThresholds: the daemon hands the evaluator
// exactly orchestration.hostWatch's thresholds and cadence, so a configured
// value is what decides a breach (0 still disables a check).
func TestHostAdvisory_WiringUsesConfigThresholds(t *testing.T) {
	hw := config.HostWatchConfig{Seconds: 15, Load1Multiplier: 3, SustainedSamples: 4, FreeSpaceMinGB: 25, FreeSpaceMinPct: 9, DiskTPSMax: 700}
	want := hostwatch.AdvisoryThresholds{Load1Multiplier: 3, SustainedSamples: 4, FreeSpaceMinGB: 25, FreeSpaceMinPct: 9, DiskTpsMax: 700}
	if got := hostwatchThresholds(hw); got != want {
		t.Fatalf("thresholds = %+v, want %+v", got, want)
	}
	if got := hostwatchInterval(hw); got != 15*time.Second {
		t.Fatalf("interval = %v, want 15s", got)
	}
	if got := hostwatchInterval(config.HostWatchConfig{}); got != 30*time.Second {
		t.Fatalf("interval for an unset config = %v, want the 30s default", got)
	}

	// The mapped values are what Evaluate applies: 20 on 8 CPUs is 2.5x, under
	// the configured 3x but over the 2x default.
	boundary := hw
	boundary.SustainedSamples = 1
	load := hostwatch.Reading{Load1: 20, LogicalCPU: 8, LoadKnown: true}
	if lvl, _ := hostwatch.NewAdvisor(hostwatchThresholds(boundary), nil, nil).Evaluate(load); lvl != hostwatch.LevelOK {
		t.Fatalf("configured 3x: level = %v, want ok", lvl)
	}
	def := config.DefaultHostWatch()
	def.SustainedSamples = 1
	if lvl, _ := hostwatch.NewAdvisor(hostwatchThresholds(def), nil, nil).Evaluate(load); lvl != hostwatch.LevelWarn {
		t.Fatalf("default 2x: level = %v, want warn", lvl)
	}
}
