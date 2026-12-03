package wsapi

import (
	"strings"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/config"
	"github.com/spacingmind/smind/internal/store"
)

func addValidator(t *testing.T, e *seatEnv, name, provider, model string) store.AgentProfile {
	t.Helper()
	p, err := e.db.CreateAgentProfile(store.AgentProfile{Name: name, Provider: provider, Model: model})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func configureValidators(e *seatEnv, names ...string) {
	e.seat.profileConfig = func() (config.ValidationConfig, error) {
		c := config.Default().Validation
		c.Profiles = names
		return c, nil
	}
}

func TestValidationRequest_ExplicitValidatorProfile_Used(t *testing.T) {
	e := newSeatEnv(t)
	p := addValidator(t, e, "validator-custom", "glm", "")
	r, err := e.request(t, e.lead, map[string]any{"validatorProfile": p.Name})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { e.stopValidator(t, r); e.waitDone(t, r.ValidationID) }()
	run, err := e.db.GetRun(r.RunID)
	if err != nil || run.ProfileID != p.ID {
		t.Fatalf("run=%+v err=%v", run, err)
	}
	v, err := e.svc.View(r.ValidationID)
	if err != nil || v.ValidatorProfile != p.Name || r.ValidatorProfile != p.Name {
		t.Fatalf("view=%+v request=%+v err=%v", v, r, err)
	}
}

func TestValidationRequest_NonSeatProfile_Refused(t *testing.T) {
	e := newSeatEnv(t)
	for _, name := range []string{"peer-codex", "validator-", "validatorish", "missing"} {
		if name != "missing" {
			addValidator(t, e, name, "glm", "")
		}
		_, err := e.request(t, e.lead, map[string]any{"validatorProfile": name})
		wantErrCode(t, err, codeInvalid)
	}
	rows, err := e.db.ListValidations(e.seatTask.ID)
	if err != nil || len(rows) != 0 {
		t.Fatalf("refusal created records: %+v %v", rows, err)
	}
}

func TestValidatorPick_CrossFamilyFromLeadRun(t *testing.T) {
	e := newSeatEnv(t)
	// Last run is glm (other); model wins over a generic harness provider.
	addValidator(t, e, "validator-other", "glm", "")
	addValidator(t, e, "validator-codex", "codex-native", "gpt-6.1-sol")
	configureValidators(e, "validator-other", "validator-codex")
	p, err := e.seat.validatorProfile(e.seatTask, "")
	if err != nil || p.Name != "validator-codex" {
		t.Fatalf("pick=%+v err=%v", p, err)
	}
	for _, tc := range []struct{ provider, model, want string }{
		{"antigravity", "claude-sonnet-5-5", "anthropic"},
		{"codex-native", "", "openai"}, {"claude-native", "", "anthropic"},
		{"antigravity", "gemini-4-neon", "google"}, {"grok", "grok-4.7", "xai"},
		{"opencode", "opencode-go/iceman-contributor-free", "opencode-go/free"},
		{"opencode", "openai/gpt-6", "openai"}, {"glm", "glm-5.3", "other"},
	} {
		if got := validatorFamily(tc.provider, tc.model); got != tc.want {
			t.Errorf("%s/%s = %s want %s", tc.provider, tc.model, got, tc.want)
		}
	}
}

func TestValidatorPick_SkipsRateLimited(t *testing.T) {
	e := newSeatEnv(t)
	addValidator(t, e, "validator-codex", "codex-native", "gpt-6")
	configureValidators(e, "validator-codex", "validator")
	if err := e.db.SetProviderCooldown("codex-native", time.Now().Add(time.Hour), "limit", time.Now()); err != nil {
		t.Fatal(err)
	}
	p, err := e.seat.validatorProfile(e.seatTask, "")
	if err != nil || p.Name != "validator" {
		t.Fatalf("pick=%+v err=%v", p, err)
	}
	if _, err = e.seat.validatorProfile(e.seatTask, "validator-codex"); err == nil {
		t.Fatal("explicit cooldown bypass")
	}
	if err := e.db.SetProviderCooldown("glm", time.Now().Add(time.Hour), "limit", time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err = e.seat.validatorProfile(e.seatTask, ""); err == nil {
		t.Fatal("all cooling down must fail")
	}
}

func TestValidatorPick_FallbackFirstListed(t *testing.T) {
	e := newSeatEnv(t)
	addValidator(t, e, "validator-second", "glm", "")
	configureValidators(e, "validator-second", "validator")
	p, err := e.seat.validatorProfile(e.seatTask, "")
	if err != nil || p.Name != "validator-second" {
		t.Fatalf("pick=%+v err=%v", p, err)
	}
}

func TestValidatorPick_FreeOnlyInAllowedWorkspace(t *testing.T) {
	e := newSeatEnv(t)
	for _, tc := range []struct{ name, model, notes string }{
		{"validator-iceman", "opencode-go/iceman-contributor-free", ""},
		{"validator-beam", "opencode-go/beam-contributor", ""},
		{"validator-notes", "custom", "This provider trains on request data"},
	} {
		p := addValidator(t, e, tc.name, "opencode", tc.model)
		p.Notes = tc.notes
		if _, err := e.db.UpdateAgentProfile(p); err != nil {
			t.Fatal(err)
		}
		configureValidators(e, p.Name, "validator")
		picked, err := e.seat.validatorProfile(e.seatTask, "")
		if err != nil || picked.Name != "validator" {
			t.Fatalf("free default outside allowlist: %+v %v", picked, err)
		}
		if _, err := e.seat.validatorProfile(e.seatTask, p.Name); err == nil {
			t.Fatal("explicit free bypass")
		}
		e.seat.profileConfig = func() (config.ValidationConfig, error) {
			c := config.Default().Validation
			c.Profiles = []string{p.Name}
			c.FreeValidatorWorkspaces = []int64{e.seatTask.WorkspaceID}
			return c, nil
		}
		for _, explicit := range []string{"", p.Name} {
			picked, err = e.seat.validatorProfile(e.seatTask, explicit)
			if err != nil || picked.Name != p.Name {
				t.Fatalf("allowed free: %+v %v", picked, err)
			}
		}
	}
}

func TestValidatorPick_InvalidConfigFailsClosed(t *testing.T) {
	e := newSeatEnv(t)
	configureValidators(e, "missing")
	_, err := e.seat.validatorProfile(e.seatTask, "")
	if err == nil || !strings.Contains(err.Error(), "missing") {
		t.Fatalf("err=%v", err)
	}
}

func TestValidatorPick_LatestModelFamilyWins(t *testing.T) {
	e := newSeatEnv(t)
	addValidator(t, e, "validator-codex", "codex-native", "gpt-6")
	addValidator(t, e, "validator-claude", "antigravity", "claude-sonnet-5-5")
	configureValidators(e, "validator-codex", "validator-claude")
	// Use persisted run model, not the old profile or the generic harness name.
	_, err := e.db.CreateRun(store.Run{ID: "newest-lead", TaskID: e.seatTask.ID, Provider: "opencode", Model: "openai/gpt-6", StartedAt: time.Now().Add(time.Minute), Status: "done"})
	if err != nil {
		t.Fatal(err)
	}
	p, err := e.seat.validatorProfile(e.seatTask, "")
	if err != nil || p.Name != "validator-claude" {
		t.Fatalf("pick=%+v err=%v", p, err)
	}
}

type validatorQuota map[string]time.Time

func (q validatorQuota) ExhaustedUntil(p string, now time.Time) (time.Time, bool) {
	u := q[p]
	return u, u.After(now)
}
func (q validatorQuota) ExhaustedProviders(now time.Time) map[string]time.Time { return q }

func TestValidatorPick_SkipsCachedPlanLimit(t *testing.T) {
	e := newSeatEnv(t)
	addValidator(t, e, "validator-codex", "codex-native", "gpt-6")
	configureValidators(e, "validator-codex", "validator")
	e.api.Runs.SetProviderQuota(validatorQuota{"codex-native": time.Now().Add(time.Hour)})
	p, err := e.seat.validatorProfile(e.seatTask, "")
	if err != nil || p.Name != "validator" {
		t.Fatalf("pick=%+v err=%v", p, err)
	}
}
