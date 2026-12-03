package store

import "fmt"

// ProfileAvailability reports whether prof may run in workspace policy p.
// providerTrains is true when the profile's provider trains on request data.
func (p WorkspacePolicy) ProfileAvailability(prof AgentProfile, providerTrains bool) (bool, string) {
	p = p.Normalize()
	if (prof.TrainsOnData || providerTrains) && p.DataClass != WorkspaceDataClassOpenSource {
		who := prof.Name
		if who == "" {
			who = prof.Provider
		}
		return false, fmt.Sprintf("profile %q trains on request data; workspace is %s", who, p.DataClass)
	}
	if len(p.DenyProfiles) > 0 && containsInt64(p.DenyProfiles, prof.ID) {
		return false, "denied by workspace policy"
	}
	if prof.Provider != "" && len(p.DenyProviders) > 0 && containsString(p.DenyProviders, prof.Provider) {
		return false, fmt.Sprintf("provider %q denied by workspace policy", prof.Provider)
	}
	if prof.Model != "" && len(p.DenyModels) > 0 && containsString(p.DenyModels, prof.Model) {
		return false, fmt.Sprintf("model %q denied by workspace policy", prof.Model)
	}
	if len(p.AllowProfiles) > 0 && !containsInt64(p.AllowProfiles, prof.ID) {
		return false, "not in workspace allowProfiles"
	}
	if prof.Provider != "" && len(p.AllowProviders) > 0 && !containsString(p.AllowProviders, prof.Provider) {
		return false, fmt.Sprintf("provider %q not in workspace allowProfiles", prof.Provider)
	}
	if prof.Model != "" && len(p.AllowModels) > 0 && !containsString(p.AllowModels, prof.Model) {
		return false, fmt.Sprintf("model %q not in workspace allowModels", prof.Model)
	}
	return true, ""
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
