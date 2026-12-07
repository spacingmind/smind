// Package wsmode is Supervised and Steward Mode (#1334): the per-workspace
// switch that says who answers a permission ask no rule allows, the Steward
// approver behind Steward Mode, and the presets that fill the existing knobs.
package wsmode

import "github.com/spacingmind/smind/internal/store"

// Modes and presets (names are wire values).
const (
	Supervised = store.ModeSupervised
	Steward    = store.ModeSteward

	PresetSolo    = "solo"
	PresetTeam    = "team"
	PresetManaged = "managed"
)

// Preset is one named way to run a workspace. Applying it fills the existing
// knobs (see Apply); it never changes a floor or a Human-only scope.
type Preset struct {
	Name        string `json:"name"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Mode        string `json:"mode"`      // the default mode the preset sets
	MergeRule   string `json:"mergeRule"` // human | rule
	// Supervisor and Sentinel say whether the preset configures a standing
	// Supervisor seat and the Sentinel automation.
	Supervisor bool `json:"supervisor"`
	Sentinel   bool `json:"sentinel"`
}

// Presets lists the three presets in the order the UI shows them.
func Presets() []Preset {
	return []Preset{
		{Name: PresetSolo, Title: "Solo", Mode: Supervised, MergeRule: store.MergeRuleHuman,
			Description: "One lead seat works toward your goal and its acceptance criteria and verifies against the contract."},
		{Name: PresetTeam, Title: "Team", Mode: Supervised, MergeRule: store.MergeRuleHuman,
			Description: "You are the supervisor: you steer leads and peers, each with its own model and branch."},
		{Name: PresetManaged, Title: "Managed", Mode: Steward, MergeRule: store.MergeRuleRule, Supervisor: true, Sentinel: true,
			Description: "A standing Supervisor plans, dispatches, validates and merges by rule; a Sentinel watches health. The Steward answers in-worktree asks."},
	}
}

// PresetByName finds a preset.
func PresetByName(name string) (Preset, bool) {
	for _, p := range Presets() {
		if p.Name == name {
			return p, true
		}
	}
	return Preset{}, false
}

// ValidMode reports whether m is a mode name.
func ValidMode(m string) bool { return m == Supervised || m == Steward }
