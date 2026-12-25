package store

import (
	"testing"
	"time"
)

// The daemon stores started_at in its local zone while a client asks in UTC,
// so a window must compare instants: as text, "00:51 -0800" sorts before the
// "08:00Z" its own day starts at (#1761).
func TestRunWindowsCompareInstantsAcrossZones(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name   string
		offset int
	}{{"west of UTC", -8 * 3600}, {"UTC", 0}, {"east of UTC", 7 * 3600}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s := openFleetStore(t)
			ws, err := s.CreateWorkspace(Workspace{Path: "/repo", Title: "repo", RoutingPolicy: "hard"})
			if err != nil {
				t.Fatal(err)
			}
			task := fleetOriginTask(t, s, ws.ID, "hostA", "tr-1")

			midnight := time.Date(2026, 12, 25, 0, 0, 0, 0, time.FixedZone("here", tc.offset))
			tomorrow := midnight.AddDate(0, 0, 1)
			for id, at := range map[string]time.Time{
				"yesterday": midnight.Add(-9 * time.Minute),
				"today":     midnight.Add(51 * time.Minute),
				"tomorrow":  tomorrow.Add(9 * time.Minute),
			} {
				fleetOriginRun(t, s, id, task.ID, "done", at, "hostA")
				if err := s.UpsertRunUsage(RunUsage{RunID: id, TaskID: task.ID, Provider: "glm", Source: "test", CostUSD: ptr(1.0)}); err != nil {
					t.Fatal(err)
				}
			}
			since, until := midnight.UTC(), tomorrow.UTC()

			done, _, err := s.ListCompletedRuns(CompletedRunsFilter{Since: &since, Until: &until})
			if err != nil || len(done) != 1 || done[0].ID != "today" {
				t.Errorf("ListCompletedRuns = %+v, %v; want only today", done, err)
			}
			sums, err := s.SummarizeRunUsage(&since, &until, "run")
			if err != nil || len(sums) != 1 || sums[0].Key != "today" {
				t.Errorf("SummarizeRunUsage = %+v, %v; want only today", sums, err)
			}
			cost, err := s.OriginCostSince("hostA", since)
			if err != nil || cost != 2 {
				t.Errorf("OriginCostSince = %v, %v; want 2 (today and tomorrow)", cost, err)
			}

			for purpose, summarize := range map[string]func(since, until *time.Time) (int, int64, int64, float64, error){
				"reflect": s.SummarizeLearningUsageWindow,
				"probe":   s.SummarizeProbeUsageWindow,
			} {
				if _, err := s.db.Exec(`UPDATE runs SET purpose = ?`, purpose); err != nil {
					t.Fatal(err)
				}
				if runs, _, _, _, err := summarize(&since, &until); err != nil || runs != 1 {
					t.Errorf("%s window = %d runs, %v; want 1", purpose, runs, err)
				}
			}
		})
	}
}
