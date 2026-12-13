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

func TestStarterPack_LoadsAndValidates(t *testing.T) {
	m := loadStarterPack(t)
	review := packSkill(t, m, "concise-review")
	for _, want := range []string{"data to analyse", "severity", "confidence", "evidence", "same finding repeats", "```json"} {
		if !strings.Contains(review, want) {
			t.Errorf("concise-review lacks %q", want)
		}
	}
	brief := packSkill(t, m, "handoff-brief")
	for _, want := range []string{"Goal", "Constraints", "Decisions", "Open questions", "Files", "Commands", "Out of scope"} {
		if !strings.Contains(brief, want) {
			t.Errorf("handoff-brief lacks section %q", want)
		}
	}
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

func TestStarterPack_BriefCommand_Listed(t *testing.T) {
	m := loadStarterPack(t)
	listed := false
	for _, c := range m.Contributes.Commands {
		if c.Name == "brief" {
			listed = true
			if c.Prompt == "" || c.RPC != "" {
				t.Error("/brief must be a prompt command")
			}
		}
	}
	if !listed {
		t.Fatal("manifest does not list /brief")
	}
	p := m.prompts["brief"]
	if !strings.Contains(p, "Out of scope") || !strings.Contains(p, "Open questions") {
		t.Errorf("brief prompt does not name the typed sections: %q", p)
	}
}
