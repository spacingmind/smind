package main

import (
	"path/filepath"
	"testing"

	"github.com/spacingmind/smind/internal/config"
	"github.com/spacingmind/smind/internal/store"
)

func TestRestartResume_EngineScope(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "smind.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	ws, err := db.CreateWorkspace(store.Workspace{Title: "repo", Path: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.Default()
	if supervisorRestartEnabled(db, cfg, ws.ID) {
		t.Fatal("default workspace enabled")
	}
	cfg.Steward.Enabled = true
	if supervisorRestartEnabled(db, cfg, ws.ID) {
		t.Fatal("review switch enabled recovery")
	}
	cfg.Automations.Enabled = true
	if !supervisorRestartEnabled(db, cfg, ws.ID) {
		t.Fatal("automation engine did not enable recovery")
	}
	cfg.Automations.Paused = true
	if supervisorRestartEnabled(db, cfg, ws.ID) {
		t.Fatal("paused automation enabled recovery")
	}
	if err := db.SaveWorkspaceMode(store.WorkspaceMode{WorkspaceID: ws.ID, Mode: store.ModeSteward}); err != nil {
		t.Fatal(err)
	}
	if !supervisorRestartEnabled(db, cfg, ws.ID) {
		t.Fatal("Steward workspace did not enable recovery")
	}
}
