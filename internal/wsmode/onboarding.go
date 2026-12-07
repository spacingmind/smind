package wsmode

import (
	"fmt"
	"time"

	"github.com/spacingmind/smind/internal/automation"
	"github.com/spacingmind/smind/internal/permpolicy"
	"github.com/spacingmind/smind/internal/store"
)

// Answers is what the onboarding wizard (or the CLI) sends: a preset, a mode
// and scope answers. Every field is optional; what is absent is kept as it is,
// so a re-run changes only what the user changed (#1335).
type Answers struct {
	Preset string            `json:"preset"`
	Mode   string            `json:"mode"`
	Scopes map[string]string `json:"scopes"`
}

// ScopeView is one scope with its current answer.
type ScopeView struct {
	Scope
	Value  string `json:"value"`  // the answer in force (stored, else the mode's default)
	Stored bool   `json:"stored"` // true when the Human has answered it
}

// PermissionsView is the whole onboarding state of a workspace.
type PermissionsView struct {
	WorkspaceID int64        `json:"workspaceId"`
	Mode        string       `json:"mode"`
	Preset      string       `json:"preset"`
	Presets     []Preset     `json:"presets"`
	Configured  bool         `json:"configured"` // onboarding ran: generated rules are in force
	Scopes      []ScopeView  `json:"scopes"`
	Floors      []FixedFloor `json:"floors"`
	Rules       string       `json:"rules"` // the generated rules as policy YAML
	RuleCount   int          `json:"ruleCount"`
	// Applied is set on an apply: what the preset step did.
	Applied *ApplyResult `json:"applied,omitempty"`
}

// View builds the state for a workspace. preview, when non-nil, replaces the
// answers (and mode, when previewMode is set) to show the rules a draft would
// generate; nothing is stored.
func View(st *store.Store, workspaceID int64, preview *Answers) (PermissionsView, error) {
	m, err := st.GetWorkspaceMode(workspaceID)
	if err != nil {
		return PermissionsView{}, err
	}
	mode, preset := m.Mode, m.Preset
	if preview != nil {
		if preview.Mode != "" {
			mode = preview.Mode
		}
		if preview.Preset != "" {
			preset = preview.Preset
		}
	}
	vals, stored, err := EffectiveScopes(st, workspaceID, mode)
	if err != nil {
		return PermissionsView{}, err
	}
	if preview != nil {
		if err := ValidateScopes(preview.Scopes); err != nil {
			return PermissionsView{}, err
		}
		for k, v := range preview.Scopes {
			vals[k], stored[k] = v, v
		}
	}
	v := PermissionsView{WorkspaceID: workspaceID, Mode: mode, Preset: preset, Presets: Presets(), Floors: FixedFloors(), Configured: len(stored) > 0}
	for _, sc := range scopeTable {
		_, ok := stored[sc.ID]
		v.Scopes = append(v.Scopes, ScopeView{Scope: sc, Value: vals[sc.ID], Stored: ok})
	}
	// The rules shown are the rules an apply would write: every scope's value.
	rules := Rules(vals)
	v.RuleCount = len(rules)
	if v.Rules, err = RulesYAML(rules); err != nil {
		return v, err
	}
	// A rule list that does not load would be refused by the engine as a whole;
	// say so here instead of storing it.
	if _, err := permpolicy.Load([]byte(v.Rules)); err != nil {
		return v, fmt.Errorf("generated rules are invalid: %w", err)
	}
	return v, nil
}

// ApplyOnboarding stores the answers: the preset (only when it differs from the
// current one, since a preset touches profiles and automations), the mode, and
// the scope answers. A scope the answers do not name keeps its stored value; a
// scope never answered takes the mode's default, so the first run stores all
// eight and a re-run stores only what changed. It never touches a floor.
func ApplyOnboarding(st *store.Store, workspaceID int64, a Answers, actor string, lim automation.Limits) (PermissionsView, error) {
	if _, err := st.GetWorkspace(workspaceID); err != nil {
		return PermissionsView{}, fmt.Errorf("unknown workspace %d", workspaceID)
	}
	if a.Mode != "" && !ValidMode(a.Mode) {
		return PermissionsView{}, fmt.Errorf("mode must be supervised or steward")
	}
	if a.Preset != "" {
		if _, ok := PresetByName(a.Preset); !ok {
			return PermissionsView{}, fmt.Errorf("unknown preset %q (solo, team or managed)", a.Preset)
		}
	}
	if err := ValidateScopes(a.Scopes); err != nil {
		return PermissionsView{}, err
	}
	cur, err := st.GetWorkspaceMode(workspaceID)
	if err != nil {
		return PermissionsView{}, err
	}
	var applied *ApplyResult
	if a.Preset != "" && a.Preset != cur.Preset {
		res, err := Apply(st, workspaceID, a.Preset, actor, lim)
		if err != nil {
			return PermissionsView{}, err
		}
		applied = &res
		if cur, err = st.GetWorkspaceMode(workspaceID); err != nil {
			return PermissionsView{}, err
		}
	}
	if a.Mode != "" && a.Mode != cur.Mode {
		cur.Mode, cur.UpdatedBy, cur.UpdatedAt = a.Mode, actor, time.Now().UTC()
		if err := st.SaveWorkspaceMode(cur); err != nil {
			return PermissionsView{}, err
		}
	}
	vals, stored, err := EffectiveScopes(st, workspaceID, cur.Mode)
	if err != nil {
		return PermissionsView{}, err
	}
	write := map[string]string{}
	for _, sc := range scopeTable {
		want := vals[sc.ID]
		if v, ok := a.Scopes[sc.ID]; ok {
			want = v
		}
		if old, ok := stored[sc.ID]; !ok || old != want {
			write[sc.ID] = want
		}
	}
	if len(write) > 0 {
		if err := st.SaveWorkspaceScopes(workspaceID, write, actor); err != nil {
			return PermissionsView{}, err
		}
	}
	v, err := View(st, workspaceID, nil)
	v.Applied = applied
	return v, err
}
