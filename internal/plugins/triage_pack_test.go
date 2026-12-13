package plugins

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/spacingmind/smind/internal/store"
)

func enableTriagePack(t *testing.T) (*Manager, Info) {
	t.Helper()
	dir, err := filepath.Abs(filepath.Join("..", "..", "plugin-examples", "triage"))
	if err != nil {
		t.Fatal(err)
	}
	e := newEnv(t)
	e.m.version = "0.28.0"
	in := mustInstall(t, e, dir)
	if in.ID != "triage" {
		t.Fatalf("installed id = %q, want triage", in.ID)
	}
	if _, err := e.m.Enable(in.ID, in.Consent.Fingerprint); err != nil {
		t.Fatalf("enable: %v", err)
	}
	return e.m, in
}

func TestTriagePack_LoadsAndValidates(t *testing.T) {
	m, in := enableTriagePack(t)
	by := map[string]store.AgentProfile{}
	for _, p := range m.OwnedProfiles() {
		by[p.Name] = p
	}
	tr, ok := by["triage:triager"]
	if !ok {
		t.Fatal("triager profile missing")
	}
	if tr.PermissionMode != "plan" || tr.ChildPolicy != "none" || tr.Model != "haiku" ||
		tr.OrchestrationTools == nil || *tr.OrchestrationTools || !slices.Contains(tr.Skills, "triage:triage-routing") {
		t.Fatalf("triager must use the routing skill and Haiku, with plan mode and no child launches: %+v", tr)
	}
	fx, ok := by["triage:fixer"]
	if !ok {
		t.Fatal("fixer profile missing")
	}
	if fx.ChildPolicy != "leaf" || fx.OrchestrationTools == nil || !*fx.OrchestrationTools ||
		!slices.Contains(fx.Skills, "triage:fixer-loop") {
		t.Fatalf("fixer must be a leaf-launching lead that uses the fixer loop: %+v", fx)
	}
	for _, p := range []store.AgentProfile{tr, fx} {
		if p.MaxTurns == nil || p.BudgetUSD == nil {
			t.Fatalf("profile %s needs maxTurns and budgetUsd", p.Name)
		}
	}
	var prompt string
	for _, command := range m.Commands() {
		if command.Alias == "triage" && command.Qualified == "triage:triage" {
			prompt = command.Prompt
		}
	}
	if prompt == "" {
		t.Fatal("/triage prompt command missing")
	}
	fallback := "Below 0.7, ask one short clarifying question before returning a route."
	routing := packSkill(t, m.loadedManifest(in), "triage-routing")
	for name, content := range map[string]string{"triage-routing skill": routing, "/triage prompt": prompt} {
		for _, want := range []string{
			"bug", "feature", "question", `"route":`, `"reason":`, `"confidence":`,
			fallback, "At 0.7 or above, return only JSON",
		} {
			if !strings.Contains(content, want) {
				t.Errorf("%s lacks %q", name, want)
			}
		}
	}
}

func TestTriagePack_FixerSkill_RequiresFailingCommand(t *testing.T) {
	m, in := enableTriagePack(t)
	s := packSkill(t, m.loadedManifest(in), "fixer-loop")
	for _, w := range []string{
		"Run it and keep the failing output.",
		"Without a failing command, do not change any code",
		"Run the same command again",
		"Count every fix attempt that leaves the command failing. After two failed tries, stop.",
	} {
		if !strings.Contains(s, w) {
			t.Errorf("fixer-loop skill lacks %q", w)
		}
	}
}
