package wsapi

import (
	"context"
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/spacingmind/smind/internal/permpolicy"
	"github.com/spacingmind/smind/internal/store"
)

func callCompanyProfile(t *testing.T, hs map[string]handlerFunc, method string, rc *requestContext, params map[string]any) (companyProfileView, error) {
	t.Helper()
	raw, _ := json.Marshal(params)
	out, err := hs[method](context.Background(), rc, raw)
	if err != nil {
		return companyProfileView{}, err
	}
	b, _ := json.Marshal(out)
	var v companyProfileView
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	return v, nil
}

// #1573: only the Human reads or writes the company profile over the API;
// agents only get the text in their first prompt.
func TestCompanyProfile_AgentWriteRejected(t *testing.T) {
	t.Parallel()
	db, err := store.Open(filepath.Join(t.TempDir(), "smind.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	hs := companyProfileHandlers(db)
	human := &requestContext{local: true}
	agent := &requestContext{local: true, runScoped: true}

	if !slices.Contains(permpolicy.HumanOnlyRPCs, "company.profile.set") {
		t.Error("company.profile.set is not on permpolicy.HumanOnlyRPCs")
	}
	profile := map[string]any{"profile": map[string]any{"product": "Invoicing for bakeries", "neverDo": "Promise refunds."}}
	for _, m := range []string{"company.profile.get", "company.profile.set"} {
		if slices.Contains(RunScopedMethods, m) {
			t.Errorf("%s is run-scoped", m)
		}
		if _, err := callCompanyProfile(t, hs, m, agent, profile); err == nil {
			t.Errorf("%s: an agent connection was served", m)
		}
	}
	if p, _, err := db.GetCompanyProfile(); err != nil || !p.Empty() {
		t.Fatalf("after the agent's refused write: %+v (%v), want empty", p, err)
	}

	v, err := callCompanyProfile(t, hs, "company.profile.set", human, profile)
	if err != nil {
		t.Fatal(err)
	}
	if v.Profile.Product != "Invoicing for bakeries" || v.UpdatedAt == nil || !strings.HasPrefix(v.Preview, "[Company profile from the Human]\nProduct:\n") {
		t.Fatalf("set view = %+v", v)
	}
	got, err := callCompanyProfile(t, hs, "company.profile.get", human, nil)
	if err != nil || got.Profile != v.Profile || got.PromptCap != store.CompanyProfilePromptCap {
		t.Fatalf("get = %+v (%v), want the saved profile", got, err)
	}

	tooBig := map[string]any{"profile": map[string]any{"voice": strings.Repeat("v", store.CompanyProfileFieldMaxBytes+1)}}
	if _, err := callCompanyProfile(t, hs, "company.profile.set", human, tooBig); err == nil {
		t.Fatal("a field over the cap was stored")
	}
	cleared, err := callCompanyProfile(t, hs, "company.profile.set", human, map[string]any{"profile": map[string]any{}})
	if err != nil || !cleared.Profile.Empty() || cleared.Preview != "" || cleared.UpdatedAt != nil {
		t.Fatalf("clear = %+v (%v), want an empty profile and no preview", cleared, err)
	}
}
