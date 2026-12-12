package main

import (
	"github.com/spacingmind/smind/internal/config"
	"github.com/spacingmind/smind/internal/store"
)

func supervisorRestartEnabled(db *store.Store, cfg config.Config, workspaceID int64) bool {
	if cfg.Automations.Enabled && !cfg.Automations.Paused {
		return true
	}
	mode, err := db.GetWorkspaceMode(workspaceID)
	return err == nil && mode.Mode == store.ModeSteward
}
