package main

import (
	"time"

	"github.com/spacingmind/smind/internal/config"
	"github.com/spacingmind/smind/internal/hostwatch"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/wsapi"
)

// startHostWatch persists host samples on orchestration.hostWatch.seconds
// (#1459). The roots are the worktrees root and the smind home (GOCACHE comes
// from the environment); the cadence is read once at startup.
func startHostWatch(api *wsapi.API, db *store.Store, cfg config.Config) {
	wt, _ := cfg.Worktrees.ResolveRoot()
	src := hostwatch.NewPlatformSource(hostwatch.DefaultRoots(wt, config.Dir(), ""))
	secs := cfg.Orchestration.HostWatch.Seconds
	if secs < 5 {
		secs = config.DefaultHostWatch().Seconds
	}
	api.StartHostWatch(db, src, time.Duration(secs)*time.Second)
}
