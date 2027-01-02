package plugins

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func loadStarterPack(t *testing.T) *Manifest {
	t.Helper()
	dir, err := filepath.Abs(filepath.Join("..", "..", "plugin-examples", "starter-pack"))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, ManifestFile))
	if err != nil {
		t.Fatal(err)
	}
	m, err := ParseManifest(raw, "0.15.0")
	if err != nil {
		t.Fatalf("parse manifest: %v", err)
	}
	if err := m.loadContributions(dir); err != nil {
		t.Fatalf("load contributions: %v", err)
	}
	return m
}

func TestStarterPack_ReviewerProfile_NoOrchestrationTools(t *testing.T) {
	m := loadStarterPack(t)
	var found bool
	for _, p := range m.profiles {
		if p.Name != "reviewer" {
			continue
		}
		found = true
		if p.OrchestrationTools == nil || *p.OrchestrationTools {
			t.Error("reviewer orchestrationTools must be explicitly false")
		}
		if p.ChildPolicy != "none" {
			t.Errorf("reviewer childPolicy = %q, want none", p.ChildPolicy)
		}
		if p.Model == "" {
			t.Error("reviewer must pin a model")
		}
		if !strings.Contains(p.Instructions, "json block") || !strings.Contains(p.Instructions, "confidence") {
			t.Error("reviewer instructions must state the finding schema and the json handoff")
		}
	}
	if !found {
		t.Fatal("no reviewer profile")
	}
}
