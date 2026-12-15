package wsapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/spacingmind/smind/internal/runs"
	"github.com/spacingmind/smind/internal/store"
)

type runsEfficiencyParams struct {
	RunID     string `json:"runId"`
	ProfileID *int64 `json:"profileId"`
	Profile   string `json:"profile"`
	Provider  string `json:"provider"`
	GroupBy   string `json:"groupBy"`
	Since     string `json:"since"`
	Until     string `json:"until"`
	Limit     int    `json:"limit"`
}

type singleRunEfficiencyResult struct {
	Run runs.RunEfficiency `json:"run"`
}

// handleRunsEfficiency serves per-run efficiency summaries (when runId is set)
// or per-profile/provider aggregates across completed runs (issue #1171).
func handleRunsEfficiency(db *store.Store) handlerFunc {
	return func(_ context.Context, _ *requestContext, raw json.RawMessage) (any, error) {
		if db == nil {
			return nil, fmt.Errorf("runs.efficiency: store is unavailable")
		}
		var p runsEfficiencyParams
		if len(raw) > 0 {
			if err := json.Unmarshal(raw, &p); err != nil {
				return nil, fmt.Errorf("runs.efficiency: invalid params: %w", err)
			}
		}

		if strings.TrimSpace(p.RunID) != "" {
			eff, err := runs.EfficiencyForRun(db, strings.TrimSpace(p.RunID))
			if err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					return nil, fmt.Errorf("runs.efficiency: run %q not found", p.RunID)
				}
				return nil, fmt.Errorf("runs.efficiency: %w", err)
			}
			return singleRunEfficiencyResult{Run: eff}, nil
		}

		since, err := parseUsageTime("runs.efficiency", "since", p.Since)
		if err != nil {
			return nil, err
		}
		until, err := parseUsageTime("runs.efficiency", "until", p.Until)
		if err != nil {
			return nil, err
		}

		profileID := p.ProfileID
		if profileID == nil && strings.TrimSpace(p.Profile) != "" {
			id, err := resolveEfficiencyProfile(db, strings.TrimSpace(p.Profile))
			if err != nil {
				return nil, fmt.Errorf("runs.efficiency: %w", err)
			}
			profileID = &id
		}

		groupBy := p.GroupBy
		if groupBy == "" {
			if p.Provider != "" && profileID == nil {
				groupBy = "provider"
			} else {
				groupBy = "profile"
			}
		}

		rep, err := runs.EfficiencySummary(db, store.CompletedRunsFilter{
			Since:     since,
			Until:     until,
			ProfileID: profileID,
			Provider:  strings.TrimSpace(p.Provider),
			Limit:     p.Limit,
		}, groupBy)
		if err != nil {
			return nil, fmt.Errorf("runs.efficiency: %w", err)
		}
		return rep, nil
	}
}

func resolveEfficiencyProfile(db *store.Store, selector string) (int64, error) {
	if strings.EqualFold(selector, "none") {
		return 0, nil
	}
	if id, err := strconv.ParseInt(selector, 10, 64); err == nil && id >= 0 {
		if id == 0 {
			return 0, nil
		}
		if _, err := db.GetAgentProfile(id); err == nil {
			return id, nil
		}
	}
	profiles, err := db.ListAgentProfiles()
	if err != nil {
		return 0, err
	}
	for _, prof := range profiles {
		if prof.Name == selector {
			return prof.ID, nil
		}
	}
	for _, prof := range profiles {
		if strings.EqualFold(prof.Name, selector) {
			return prof.ID, nil
		}
	}
	return 0, fmt.Errorf("profile %q not found", selector)
}
