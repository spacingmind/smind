package plugins

import (
	"slices"
	"strings"
	"testing"

	"github.com/spacingmind/smind/internal/goal"
	"github.com/spacingmind/smind/internal/store"
)

const growthPackID = goal.GrowthPackID

// TestGrowthPack_InstallsLikeEngineering: `builtin:growth` installs with no
// network, and enabling it adds the Growth seat (owned by the pack, so it is
// the seat smind gives the draft catalogue) and its three skills.
func TestGrowthPack_InstallsLikeEngineering(t *testing.T) {
	e := newEnv(t)
	in := mustInstall(t, e, BuiltinSourcePrefix+growthPackID)
	if in.ID != growthPackID || in.SourceKind != string(SourceBuiltin) {
		t.Fatalf("installed = %q (%s), want the builtin growth pack", in.ID, in.SourceKind)
	}
	if _, err := e.m.Enable(in.ID, in.Consent.Fingerprint); err != nil {
		t.Fatalf("enable: %v", err)
	}
	var seat *store.AgentProfile
	for _, p := range e.m.OwnedProfiles() {
		if p.Name == goal.GrowthSeat {
			seat = &p
		}
	}
	if seat == nil {
		t.Fatalf("no %s profile among %+v", goal.GrowthSeat, e.m.OwnedProfiles())
	}
	if s, ok := goal.DraftSeatFor(seat.Name, seat.Owner); !ok || s.Env != goal.GrowthSeatEnv {
		t.Fatalf("the pack's writer is not the Growth seat: owner %v", seat.Owner)
	}
	if seat.OrchestrationTools == nil || *seat.OrchestrationTools || seat.ChildPolicy != "none" || seat.MaxTurns == nil || seat.BudgetUSD == nil {
		t.Fatalf("the seat must launch nothing and be bounded: %+v", seat)
	}
	for _, s := range []string{"growth:growth-release-notes", "growth:growth-changelog", "growth:growth-docs-links"} {
		if !slices.Contains(seat.Skills, s) {
			t.Errorf("seat lacks skill %s", s)
		}
	}
	var prompt string
	for _, c := range e.m.Commands() {
		if c.Qualified == "growth:growth-pass" {
			prompt = c.Prompt
		}
	}
	if !strings.Contains(prompt, "goal_draft_list") || !strings.Contains(prompt, "Publish nothing yourself") {
		t.Fatalf("/growth-pass prompt = %q", prompt)
	}
	m := e.m.loadedManifest(in)
	for skill, wants := range map[string][]string{
		"growth-release-notes": {"release_notes_format", "github_release", "owner/repo@tag", "Never invent a change", "Do not create, edit or publish the\nrelease yourself"},
		"growth-changelog":     {"`changelog`", "docs/changelog/", "There is no social media post"},
		"growth-docs-links":    {"`docs_links`", "Do not edit the docs yourself"},
	} {
		body := packSkill(t, m, skill)
		for _, w := range wants {
			if !strings.Contains(body, w) {
				t.Errorf("%s skill lacks %q", skill, w)
			}
		}
	}
}
