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

// TestHeadroom_DispatchResults verifies AC1 on task.create and run.start:
//   - a Supervisor caller receives the cached-only headroom block in both
//     task.create and run.start results;
//   - a non-Supervisor seat (lead) does not receive the block by default.
func TestHeadroom_DispatchResults(t *testing.T) {
	var childLead store.AgentProfile
	supEnv := newAdmEnv(t, func(e *admEnv) store.AgentProfile {
		childLead = e.mkProfile(t, store.AgentProfile{
			Name:               "lead-worker",
			Provider:           "glm",
			OrchestrationTools: boolp(true),
			ChildPolicy:        "leaf",
		})
		return e.mkProfile(t, seatProfile("supervisor", "profiles", childLead.ID))
	})

	now := time.Now().UTC()
	supEnv.api.Runs.SetHeadroomSource(&stubWSHeadroom{
		snaps: map[string]runs.CachedQuotaSnapshot{
			"glm": {
				AccountLabel: "GLM",
				HasReport:    true,
				FetchedAt:    now.Add(-1 * time.Minute),
				Windows:      []runs.CachedQuotaWindow{{ID: "5h", Label: "5h", UsedPct: floatp(25), ResetsAt: timep(now.Add(2 * time.Hour))}},
			},
		},
	})

	supWS := supEnv.identified(t)
	createResp := callWS(t, supWS, "task.create", map[string]any{
		"workspaceId": supEnv.seatTask.WorkspaceID,
		"title":       "sup child",
	})
	wantOK(t, createResp, "supervisor task.create")
	var created struct {
		ID       int64  `json:"ID"`
		Headroom string `json:"headroom"`
	}
	if err := json.Unmarshal(createResp.Result, &created); err != nil {
		t.Fatalf("decode task.create: %v", err)
	}
	if !strings.Contains(created.Headroom, "lead-worker (glm): 25% used (5h)") {
		t.Fatalf("supervisor task.create headroom = %q, want lead-worker 25%% used", created.Headroom)
	}

	startResp := callWS(t, supWS, "run.start", launch(created.ID, childLead, nil))
	wantOK(t, startResp, "supervisor run.start")
	var started struct {
		RunID    string `json:"runId"`
		Headroom string `json:"headroom"`
	}
	if err := json.Unmarshal(startResp.Result, &started); err != nil {
		t.Fatalf("decode run.start: %v", err)
	}
	if !strings.Contains(started.Headroom, "lead-worker (glm): 25% used (5h)") {
		t.Fatalf("supervisor run.start headroom = %q, want lead-worker 25%% used", started.Headroom)
	}

	// Non-Supervisor seat (lead): headroom must be omitted by default.
	var peer store.AgentProfile
	leadEnv := newAdmEnv(t, func(e *admEnv) store.AgentProfile {
		peer = e.peer(t, "peer-worker")
		return e.mkProfile(t, seatProfile("lead", "leaf"))
	})
	leadEnv.api.Runs.SetHeadroomSource(&stubWSHeadroom{
		snaps: map[string]runs.CachedQuotaSnapshot{
			"glm": {
				AccountLabel: "GLM",
				HasReport:    true,
				FetchedAt:    now.Add(-1 * time.Minute),
				Windows:      []runs.CachedQuotaWindow{{ID: "5h", Label: "5h", UsedPct: floatp(25)}},
			},
		},
	})
	leadWS := leadEnv.identified(t)
	leadCreate := callWS(t, leadWS, "task.create", map[string]any{
		"workspaceId": leadEnv.seatTask.WorkspaceID,
		"title":       "lead child",
	})
	wantOK(t, leadCreate, "lead task.create")
	var leadCreated struct {
		ID       int64  `json:"ID"`
		Headroom string `json:"headroom"`
	}
	if err := json.Unmarshal(leadCreate.Result, &leadCreated); err != nil {
		t.Fatalf("decode lead task.create: %v", err)
	}
	if leadCreated.Headroom != "" {
		t.Fatalf("lead task.create unexpectedly included headroom:\n%s", leadCreated.Headroom)
	}
	leadStart := callWS(t, leadWS, "run.start", launch(leadCreated.ID, peer, nil))
	wantOK(t, leadStart, "lead run.start")
	var leadStarted struct {
		Headroom string `json:"headroom"`
	}
	if err := json.Unmarshal(leadStart.Result, &leadStarted); err != nil {
		t.Fatalf("decode lead run.start: %v", err)
	}
	if leadStarted.Headroom != "" {
		t.Fatalf("lead run.start unexpectedly included headroom:\n%s", leadStarted.Headroom)
	}
}
