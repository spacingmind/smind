package main

import (
	"context"
	"time"

	"github.com/spacingmind/smind/internal/config"
	"github.com/spacingmind/smind/internal/crash"
	"github.com/spacingmind/smind/internal/hostwatch"
	"github.com/spacingmind/smind/internal/wsapi"
)

// hostwatchThresholds maps orchestration.hostWatch onto the advisory
// evaluator's thresholds (#1460).
func hostwatchThresholds(hw config.HostWatchConfig) hostwatch.AdvisoryThresholds {
	return hostwatch.AdvisoryThresholds{
		Load1Multiplier:  hw.Load1Multiplier,
		SustainedSamples: hw.SustainedSamples,
		FreeSpaceMinGB:   hw.FreeSpaceMinGB,
		FreeSpaceMinPct:  hw.FreeSpaceMinPct,
		DiskTpsMax:       hw.DiskTPSMax,
	}
}

// hostwatchInterval is the sampling cadence. Config validation already
// rejects seconds < 5; a non-positive value still falls back to the
// documented default instead of panicking the ticker.
func hostwatchInterval(hw config.HostWatchConfig) time.Duration {
	if hw.Seconds < 1 {
		return time.Duration(config.DefaultHostWatch().Seconds) * time.Second
	}
	return time.Duration(hw.Seconds) * time.Second
}

// wireHostWatch starts the host-pressure advisory loop (#1460): it samples
// the host through src, evaluates the orchestration.hostWatch thresholds and
// raises advisory inbox items for the live chats of running tasks. Advisory
// only: it never blocks a tool call, stops a run or starts one. Returns the
// advisor so other loops (such as the capacity nudger, #1422) can read its
// latest host-pressure level without starting a second sampler.
func wireHostWatch(ctx context.Context, hw config.HostWatchConfig, api *wsapi.API, src hostwatch.Source) *hostwatch.Advisor {
	adv := hostwatch.NewAdvisor(hostwatchThresholds(hw), api.HostAdvisorChats, nil)
	api.SetHostAdvisor(adv)
	crash.Go("smind.hostwatch", func() {
		adv.Run(ctx, hostwatchInterval(hw), hostwatch.SampleSource(src))
	})
	return adv
}
