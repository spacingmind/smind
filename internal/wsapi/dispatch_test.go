package wsapi

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/runs"
	"github.com/spacingmind/smind/internal/store"
)

type stubWSHeadroom struct {
	snaps map[string]runs.CachedQuotaSnapshot
}

func (s *stubWSHeadroom) CachedQuota(provider, model string, _ time.Time) runs.CachedQuotaSnapshot {
	if snap, ok := s.snaps[provider+"/"+model]; ok {
		return snap
	}
	if snap, ok := s.snaps[provider]; ok {
		return snap
	}
	return runs.CachedQuotaSnapshot{}
}

func floatp(v float64) *float64    { return &v }
func timep(t time.Time) *time.Time { return &t }

// TestAutoPick_AuditRecordsReason verifies AC3 over the real task.create RPC:
//   - task.create with profile: "auto" and seatClass: "lead" selects the
//     eligible child profile with the most headroom;
//   - the chosen profile and reason are written to task_audit;
//   - the response returns profileId, profileName, autoPickReason, and headroom.
func TestAutoPick_AuditRecordsReason(t *testing.T) {
	var leadLow, leadHigh store.AgentProfile
	e := newAdmEnv(t, func(e *admEnv) store.AgentProfile {
		leadLow = e.mkProfile(t, store.AgentProfile{
			Name:               "lead-low",
			Provider:           "glm",
			Model:              "glm-low",
			OrchestrationTools: boolp(true),
			ChildPolicy:        "leaf",
		})
		leadHigh = e.mkProfile(t, store.AgentProfile{
			Name:               "lead-high",
			Provider:           "claude-native",
			Model:              "claude-sonnet-5-5",
			OrchestrationTools: boolp(true),
			ChildPolicy:        "leaf",
		})
		return e.mkProfile(t, seatProfile("supervisor", "profiles", leadLow.ID, leadHigh.ID))
	})

	now := time.Now().UTC()
	e.api.Runs.SetHeadroomSource(&stubWSHeadroom{
		snaps: map[string]runs.CachedQuotaSnapshot{
			"glm": {
				AccountLabel: "GLM",
				HasReport:    true,
				FetchedAt:    now.Add(-2 * time.Minute),
				Windows:      []runs.CachedQuotaWindow{{ID: "5h", Label: "5h", UsedPct: floatp(80), ResetsAt: timep(now.Add(time.Hour))}},
			},
			"claude-native": {
				AccountLabel: "Claude",
				HasReport:    true,
				FetchedAt:    now.Add(-2 * time.Minute),
				Windows:      []runs.CachedQuotaWindow{{ID: "5h", Label: "5h", UsedPct: floatp(15), ResetsAt: timep(now.Add(time.Hour))}},
			},
		},
	})

	ws := e.identified(t)
	resp := callWS(t, ws, "task.create", map[string]any{
		"workspaceId": e.seatTask.WorkspaceID,
		"title":       "auto-picked child",
		"profile":     "auto",
		"seatClass":   "lead",
	})
	wantOK(t, resp, "task.create profile: auto")

	var created struct {
		ID             int64  `json:"ID"`
		ProfileID      int64  `json:"profileId"`
		ProfileName    string `json:"profileName"`
		AutoPickReason string `json:"autoPickReason"`
		Headroom       string `json:"headroom"`
	}
	if err := json.Unmarshal(resp.Result, &created); err != nil {
		t.Fatalf("decode task.create result: %v", err)
	}
	if created.ProfileID != leadHigh.ID || created.ProfileName != "lead-high" {
		t.Fatalf("chosen profile = (%d, %q), want (%d, %q)", created.ProfileID, created.ProfileName, leadHigh.ID, "lead-high")
	}
	if !strings.Contains(created.AutoPickReason, "lead-high") || !strings.Contains(created.AutoPickReason, "85% remaining") {
		t.Fatalf("autoPickReason = %q, want lead-high and 85%% remaining", created.AutoPickReason)
	}
	if !strings.Contains(created.Headroom, "[quota headroom]") {
		t.Fatalf("task.create result missing headroom block:\n%s", created.Headroom)
	}

	audit, err := e.db.ListTaskAudit(created.ID)
	if err != nil {
		t.Fatalf("ListTaskAudit: %v", err)
	}
	if len(audit) != 1 {
		t.Fatalf("task_audit rows = %d, want 1", len(audit))
	}
	row := audit[0]
	if row.Kind != "profile_auto_pick" {
		t.Fatalf("audit kind = %q, want profile_auto_pick", row.Kind)
	}
	if row.ProfileID == nil || *row.ProfileID != leadHigh.ID || row.ProfileName != "lead-high" {
		t.Fatalf("audit profile = (%v, %q), want (%d, lead-high)", row.ProfileID, row.ProfileName, leadHigh.ID)
	}
	if row.Reason != created.AutoPickReason {
		t.Fatalf("audit reason = %q, want %q", row.Reason, created.AutoPickReason)
	}
}
