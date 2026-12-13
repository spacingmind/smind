package plugins

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func loadTriagePack(t *testing.T) *Manifest {
	t.Helper()
	dir, err := filepath.Abs(filepath.Join("..", "..", "plugin-examples", "triage"))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, ManifestFile))
	if err != nil {
		t.Fatal(err)
	}
	m, err := ParseManifest(raw, "0.28.0")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if err := m.loadContributions(dir); err != nil {
		t.Fatalf("load: %v", err)
	}
	return m
}

func TestTriagePack_LoadsAndValidates(t *testing.T) {
	m := loadTriagePack(t)
	by := map[string]ProfileSpec{}
	for _, p := range m.profiles {
		by[p.Name] = p
	}
	tr, ok := by["triager"]
	if !ok {
		t.Fatal("triager profile missing")
	}
	if tr.PermissionMode != "plan" || tr.ChildPolicy != "none" || tr.Model == "" {
		t.Fatalf("triager must be read-only, childPolicy none, with a model: %+v", tr)
	}
	fx, ok := by["fixer"]
	if !ok {
		t.Fatal("fixer profile missing")
	}
	if fx.ChildPolicy != "leaf" {
		t.Fatalf("fixer childPolicy = %q, want leaf", fx.ChildPolicy)
	}
	for _, p := range []ProfileSpec{tr, fx} {
		if p.MaxTurns == nil || p.BudgetUSD == nil {
			t.Fatalf("profile %s needs maxTurns and budgetUsd", p.Name)
		}
	}
	if _, ok := m.prompts["triage"]; !ok {
		t.Fatal("/triage command missing")
	}
	routing := packSkill(t, m, "triage-routing")
	for _, w := range []string{"bug", "feature", "question", "confidence", "reason", "Below it"} {
		if !strings.Contains(routing, w) {
			t.Errorf("triage-routing skill lacks %q", w)
		}
	}
}

func TestTriagePack_FixerSkill_RequiresFailingCommand(t *testing.T) {
	m := loadTriagePack(t)
	s := packSkill(t, m, "fixer-loop")
	for _, w := range []string{"failing command", "do not change any code", "After two failed tries, stop"} {
		if !strings.Contains(s, w) {
			t.Errorf("fixer-loop skill lacks %q", w)
		}
	}
}
