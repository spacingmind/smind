package wsapi

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/workspace"
)

// The company profile RPCs (#1573): the Human's description of the company
// every new chat's first prompt carries.
//
//	company.profile.get  the stored profile plus a preview of the exact text
//	                     an agent receives
//	company.profile.set  replace the profile; an empty one clears it
//	                     (HUMAN-ONLY: an agent cannot write what agents are told)
//
// Neither is on RunScopedMethods; set is on permpolicy.HumanOnlyRPCs.

// companyProfileView is the result of both RPCs.
type companyProfileView struct {
	Profile       store.CompanyProfile `json:"profile"`
	Preview       string               `json:"preview"`
	UpdatedAt     *time.Time           `json:"updatedAt,omitempty"`
	MaxFieldBytes int                  `json:"maxFieldBytes"`
	MaxBytes      int                  `json:"maxBytes"`
	PromptCap     int                  `json:"promptCapBytes"`
}

func newCompanyProfileView(p store.CompanyProfile, at time.Time) companyProfileView {
	v := companyProfileView{
		Profile:       p,
		Preview:       workspace.CompanyProfileSeed(p, store.CompanyProfilePromptCap),
		MaxFieldBytes: store.CompanyProfileFieldMaxBytes,
		MaxBytes:      store.CompanyProfileMaxBytes,
		PromptCap:     store.CompanyProfilePromptCap,
	}
	if !at.IsZero() {
		v.UpdatedAt = &at
	}
	return v
}

func companyProfileHandlers(db *store.Store) map[string]handlerFunc {
	return map[string]handlerFunc{
		"company.profile.get": func(_ context.Context, rc *requestContext, _ json.RawMessage) (any, error) {
			const m = "company.profile.get"
			if err := refuseAgent(m, rc); err != nil {
				return nil, err
			}
			p, at, err := db.GetCompanyProfile()
			if err != nil {
				return nil, fmt.Errorf("%s: %w", m, err)
			}
			return newCompanyProfileView(p, at), nil
		},
		"company.profile.set": func(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
			const m = "company.profile.set"
			if err := refuseAgent(m, rc); err != nil {
				return nil, err
			}
			var params struct {
				Profile store.CompanyProfile `json:"profile"`
			}
			if err := json.Unmarshal(raw, &params); err != nil {
				return nil, fmt.Errorf("%s: invalid params: %w", m, err)
			}
			p, at, err := db.SetCompanyProfile(params.Profile)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", m, err)
			}
			return newCompanyProfileView(p, at), nil
		},
	}
}
