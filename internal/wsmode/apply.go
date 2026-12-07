package wsmode

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/spacingmind/smind/internal/automation"
	"github.com/spacingmind/smind/internal/permpolicy"
	"github.com/spacingmind/smind/internal/store"
)

// SentinelPrompt is what each Sentinel tick tells its seat: watch health,
// report, recover the supervisor. It carries no secrets and no signal text.
const SentinelPrompt = "You are the Sentinel for this workspace. Check run health (stalled, failed and interrupted runs, " +
	"queued work, resource use), recover the standing Supervisor if it stopped (send it a continue), and report what needs " +
	"the Human in one short message. Do not merge, release, change settings or answer permission requests."

// SentinelCron is the Sentinel's schedule: hourly.
const SentinelCron = "0 * * * *"

// ApplyResult says what applying a preset changed and what it could not.
type ApplyResult struct {
	Mode      string `json:"mode"`
	Preset    string `json:"preset"`
	MergeRule string `json:"mergeRule"`
	// SupervisorProfileID is the supervisor profile whose child allowlist was
	// set (0 when none); ChildProfileIDs is that allowlist.
	SupervisorProfileID int64   `json:"supervisorProfileId,omitempty"`
	ChildProfileIDs     []int64 `json:"childProfileIds,omitempty"`
	// StewardProfileID is the steward seat profile found (0 when none).
	StewardProfileID int64 `json:"stewardProfileId,omitempty"`
	// SentinelAutomationID is the Sentinel automation created or refreshed (0
	// when none). It is created DISABLED: switching it on spends money, which
	// stays the Human's call (automation.enable).
	SentinelAutomationID int64 `json:"sentinelAutomationId,omitempty"`
	// Missing lists what the preset needs and the workspace does not have.
	Missing []string `json:"missing,omitempty"`
}

// Apply sets a workspace's preset: the mode and merge rule, and for Managed the
// Supervisor's child allowlist and the Sentinel automation. It fills knobs that
// already exist; it never touches floors, Human-only scopes or the policy file.
// A knob it cannot fill (no supervisor profile, no model) is reported in
// Missing, and the rest still applies.
func Apply(st *store.Store, workspaceID int64, presetName, actor string, lim automation.Limits) (ApplyResult, error) {
	p, ok := PresetByName(presetName)
	if !ok {
		return ApplyResult{}, fmt.Errorf("unknown preset %q (solo, team or managed)", presetName)
	}
	if _, err := st.GetWorkspace(workspaceID); err != nil {
		return ApplyResult{}, fmt.Errorf("unknown workspace %d", workspaceID)
	}
	res := ApplyResult{Mode: p.Mode, Preset: p.Name, MergeRule: p.MergeRule}
	if p.Supervisor {
		if err := applySupervisor(st, workspaceID, p, lim, &res); err != nil {
			return res, err
		}
	}
	if err := st.SaveWorkspaceMode(store.WorkspaceMode{WorkspaceID: workspaceID, Mode: p.Mode, Preset: p.Name, MergeRule: p.MergeRule, UpdatedBy: actor}); err != nil {
		return res, err
	}
	return res, nil
}

func applySupervisor(st *store.Store, workspaceID int64, p Preset, lim automation.Limits, res *ApplyResult) error {
	profs, err := st.ListAgentProfiles()
	if err != nil {
		return err
	}
	var sup *store.AgentProfile
	var children []int64
	for i := range profs {
		pr := profs[i]
		switch permpolicy.SeatRole(pr.Name) {
		case "supervisor":
			if sup == nil || pr.Name == "supervisor" {
				sup = &profs[i]
			}
		case "lead", "peer", "validator":
			children = append(children, pr.ID)
		case "steward":
			res.StewardProfileID = pr.ID
		}
	}
	if res.StewardProfileID == 0 {
		res.Missing = append(res.Missing, "a steward profile (named steward) for the Steward seat")
	}
	if sup == nil {
		res.Missing = append(res.Missing, "a supervisor profile (named supervisor or supervisor-...) for the Supervisor and the Sentinel")
		return nil
	}
	sort.Slice(children, func(i, j int) bool { return children[i] < children[j] })
	updated := *sup
	updated.ChildPolicy = "profiles"
	updated.ChildProfileIDs = children
	tools := true
	updated.OrchestrationTools = &tools
	if sup.ChildPolicy != "profiles" || !slices.Equal(sup.ChildProfileIDs, children) || sup.OrchestrationTools == nil || !*sup.OrchestrationTools {
		if _, err := st.UpdateAgentProfile(updated); err != nil {
			return fmt.Errorf("set the supervisor's child allowlist: %w", err)
		}
	}
	res.SupervisorProfileID, res.ChildProfileIDs = sup.ID, children
	if strings.TrimSpace(sup.Model) == "" {
		res.Missing = append(res.Missing, "a model on the supervisor profile (the Sentinel needs an explicit model)")
		return nil
	}
	def := automation.Def{
		Name: fmt.Sprintf("Sentinel w%d", workspaceID), WorkspaceID: workspaceID,
		Signal: automation.SignalSpec{Kind: automation.KindCron, Cron: SentinelCron},
		Template: automation.Template{
			ProfileID: sup.ID, Model: sup.Model, TitleTemplate: "Sentinel check", PromptTemplate: SentinelPrompt,
		},
	}
	existing, err := st.ListAutomations()
	if err != nil {
		return err
	}
	for _, a := range existing {
		if a.Name == def.Name && a.WorkspaceID == workspaceID {
			row, err := automation.Update(st, a.ID, def, lim)
			if err != nil {
				return fmt.Errorf("refresh the Sentinel automation: %w", err)
			}
			res.SentinelAutomationID = row.ID
			return nil
		}
	}
	row, err := automation.Create(st, def, lim)
	if err != nil {
		return fmt.Errorf("create the Sentinel automation: %w", err)
	}
	res.SentinelAutomationID = row.ID
	return nil
}
