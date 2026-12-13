package runs

import (
	"fmt"
	"strings"

	"github.com/spacingmind/smind/internal/providers"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner"
)

// WorkspacePolicyError is a run-start refusal by the workspace's policy
// (issue #1137). It names the workspace, the rule, and the field so an agent
// can pick an allowed alternative instead of retrying.
type WorkspacePolicyError struct {
	WorkspaceID int64
	DataClass   string
	Rule        string // trains_on_data | deny_profile | deny_provider | deny_model | allow_profiles | allow_providers | allow_models | default_profile
	Field       string // profile | provider | model
	Value       string
	Message     string
}

func (e *WorkspacePolicyError) Error() string {
	if e.Message != "" {
		return e.Message
	}
	return fmt.Sprintf("runs: start: workspace %d policy refused %s %q: %s", e.WorkspaceID, e.Field, e.Value, e.Rule)
}

// RPCCode is the wire code (wsapi maps it to a typed refusal).
func (e *WorkspacePolicyError) RPCCode() string { return "workspace_policy" }

func (reg *Registry) enforceWorkspacePolicy(task store.Task, provider taskrunner.Provider, model string, profileID int64) error {
	ws, err := reg.st.GetWorkspace(task.WorkspaceID)
	if err != nil {
		return fmt.Errorf("runs: start: %w", err)
	}
	pol := ws.Policy.Normalize()
	prov := string(provider)
	model = strings.TrimSpace(model)

	var prof store.AgentProfile
	hasProf := false
	if profileID != 0 {
		prof, err = reg.st.GetAgentProfile(profileID)
		if err == nil {
			hasProf = true
		}
	}

	provTrains := false
	if spec, ok := providers.Default().Get(string(provider)); ok {
		provTrains = spec.TrainsOnData
	}
	profileTrains := hasProf && prof.TrainsOnData
	if provTrains || profileTrains {
		if pol.DataClass != store.WorkspaceDataClassOpenSource {
			who := prov
			field := "provider"
			if profileTrains {
				who = prof.Name
				field = "profile"
			}
			if who == "" {
				who = prov
				field = "provider"
			}
			return &WorkspacePolicyError{
				WorkspaceID: task.WorkspaceID,
				DataClass:   pol.DataClass,
				Rule:        "trains_on_data",
				Field:       field,
				Value:       who,
				Message: fmt.Sprintf(
					"runs: start: workspace %d is %s: %s %q trains on request data and may run only in open-source workspaces (workspace policy floor); pick a profile/provider that does not train on data, or ask a human to change the workspace data class",
					task.WorkspaceID, pol.DataClass, field, who,
				),
			}
		}
	}

	if profileID != 0 && len(pol.DenyProfiles) > 0 && containsInt64(pol.DenyProfiles, profileID) {
		name := fmt.Sprintf("%d", profileID)
		if hasProf {
			name = prof.Name
		}
		return &WorkspacePolicyError{WorkspaceID: task.WorkspaceID, DataClass: pol.DataClass, Rule: "deny_profile", Field: "profile", Value: name,
			Message: fmt.Sprintf("runs: start: workspace %d policy denies profile %q; pick an allowed profile (see profile_list)", task.WorkspaceID, name)}
	}
	if prov != "" && len(pol.DenyProviders) > 0 && containsString(pol.DenyProviders, prov) {
		return &WorkspacePolicyError{WorkspaceID: task.WorkspaceID, DataClass: pol.DataClass, Rule: "deny_provider", Field: "provider", Value: prov,
			Message: fmt.Sprintf("runs: start: workspace %d policy denies provider %q; pick an allowed provider", task.WorkspaceID, prov)}
	}
	if model != "" && len(pol.DenyModels) > 0 && containsString(pol.DenyModels, model) {
		return &WorkspacePolicyError{WorkspaceID: task.WorkspaceID, DataClass: pol.DataClass, Rule: "deny_model", Field: "model", Value: model,
			Message: fmt.Sprintf("runs: start: workspace %d policy denies model %q; pick an allowed model", task.WorkspaceID, model)}
	}
	if profileID != 0 && len(pol.AllowProfiles) > 0 && !containsInt64(pol.AllowProfiles, profileID) {
		name := fmt.Sprintf("%d", profileID)
		if hasProf {
			name = prof.Name
		}
		return &WorkspacePolicyError{WorkspaceID: task.WorkspaceID, DataClass: pol.DataClass, Rule: "allow_profiles", Field: "profile", Value: name,
			Message: fmt.Sprintf("runs: start: workspace %d policy allows only specific profiles; profile %q is not allowed (see profile_list)", task.WorkspaceID, name)}
	}
	if prov != "" && len(pol.AllowProviders) > 0 && !containsString(pol.AllowProviders, prov) {
		return &WorkspacePolicyError{WorkspaceID: task.WorkspaceID, DataClass: pol.DataClass, Rule: "allow_providers", Field: "provider", Value: prov,
			Message: fmt.Sprintf("runs: start: workspace %d policy allows only specific providers; provider %q is not allowed", task.WorkspaceID, prov)}
	}
	if model != "" && len(pol.AllowModels) > 0 && !containsString(pol.AllowModels, model) {
		return &WorkspacePolicyError{WorkspaceID: task.WorkspaceID, DataClass: pol.DataClass, Rule: "allow_models", Field: "model", Value: model,
			Message: fmt.Sprintf("runs: start: workspace %d policy allows only specific models; model %q is not allowed", task.WorkspaceID, model)}
	}
	return nil
}

func containsInt64(list []int64, v int64) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

func containsString(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

func (reg *Registry) applyWorkspaceDefaults(workspaceID int64, profileID int64, profileSet bool, model string) (int64, string) {
	ws, err := reg.st.GetWorkspace(workspaceID)
	if err != nil {
		return profileID, model
	}
	pol := ws.Policy.Normalize()
	if !profileSet && profileID == 0 && pol.DefaultProfileID != nil && *pol.DefaultProfileID > 0 {
		profileID = *pol.DefaultProfileID
	}
	if strings.TrimSpace(model) == "" && strings.TrimSpace(pol.DefaultModel) != "" {
		model = strings.TrimSpace(pol.DefaultModel)
	}
	return profileID, model
}

// ProfilePolicyAvailability reports whether a profile may run in a workspace
// under pol. Reason is empty when available.
func ProfilePolicyAvailability(pol store.WorkspacePolicy, prof store.AgentProfile, providerTrains bool) (bool, string) {
	pol = pol.Normalize()
	if (prof.TrainsOnData || providerTrains) && pol.DataClass != store.WorkspaceDataClassOpenSource {
		who := prof.Name
		if who == "" {
			who = prof.Provider
		}
		return false, fmt.Sprintf("%s %q trains on request data; workspace is %s", "profile", who, pol.DataClass)
	}
	if len(pol.DenyProfiles) > 0 && containsInt64(pol.DenyProfiles, prof.ID) {
		return false, "denied by workspace policy"
	}
	if prof.Provider != "" && len(pol.DenyProviders) > 0 && containsString(pol.DenyProviders, prof.Provider) {
		return false, fmt.Sprintf("provider %q denied by workspace policy", prof.Provider)
	}
	if prof.Model != "" && len(pol.DenyModels) > 0 && containsString(pol.DenyModels, prof.Model) {
		return false, fmt.Sprintf("model %q denied by workspace policy", prof.Model)
	}
	if len(pol.AllowProfiles) > 0 && !containsInt64(pol.AllowProfiles, prof.ID) {
		return false, "not in workspace allowProfiles"
	}
	if prof.Provider != "" && len(pol.AllowProviders) > 0 && !containsString(pol.AllowProviders, prof.Provider) {
		return false, fmt.Sprintf("provider %q not in workspace allowProviders", prof.Provider)
	}
	if prof.Model != "" && len(pol.AllowModels) > 0 && !containsString(pol.AllowModels, prof.Model) {
		return false, fmt.Sprintf("model %q not in workspace allowModels", prof.Model)
	}
	return true, ""
}

// SendProfile is the profile a send to chatID of taskID will run with when the caller
// names profileID (nil = none named, 0 = explicitly none): the named one, else the
// chat's sticky profile, else the workspace's default profile -- the same order
// StartWhenBusy applies. 0 = no profile. The brief check (#1281) judges that seat.
func (reg *Registry) SendProfile(taskID, chatID int64, profileID *int64) int64 {
	if profileID != nil {
		return *profileID
	}
	if chatID > 0 {
		if id := reg.inheritedProfile(chatID); id > 0 {
			return id
		}
	}
	task, err := reg.st.GetTask(taskID)
	if err != nil {
		return 0
	}
	id, _ := reg.applyWorkspaceDefaults(task.WorkspaceID, 0, false, "")
	return id
}
