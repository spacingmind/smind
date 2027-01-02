package wsapi

import (
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/accounts"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/workspace"
)

// newUsageTestServer builds a server whose accounts registry shares the
// test's store.
func newUsageTestServer(t *testing.T) (*httptest.Server, *accounts.Registry, *store.Store) {
	t.Helper()
	s, err := store.Open(filepath.Join(t.TempDir(), "smind.db"))
	if err != nil {
		t.Fatalf("store.Open() error = %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	wm := workspace.New(s)
	registry := accounts.New(s)
	srv := newTestWSServerWithAccounts(t, wm, registry, nil, s, "tok")
	return srv, registry, s
}

func ptr[T any](v T) *T { return &v }

// seedRunUsage creates a workspace, tasks, runs and run_usage rows for the
// runs-scope tests: taskA has two runs (100/20 cost 0.5 and 50/NULL cost
// NULL, model m1), taskB one run (7/3, cost 0.25, model m2).
func seedRunUsage(t *testing.T, db *store.Store, base time.Time) {
	t.Helper()
	ws, err := db.CreateWorkspace(store.Workspace{Path: "/repo", Title: "repo", RoutingPolicy: "hard"})
	if err != nil {
		t.Fatalf("CreateWorkspace() error = %v", err)
	}
	taskA, err := db.CreateTask(store.Task{WorkspaceID: ws.ID, Title: "a", Status: "created"})
	if err != nil {
		t.Fatalf("CreateTask() error = %v", err)
	}
	taskB, err := db.CreateTask(store.Task{WorkspaceID: ws.ID, Title: "b", Status: "created"})
	if err != nil {
		t.Fatalf("CreateTask() error = %v", err)
	}
	for _, r := range []struct {
		id    string
		task  int64
		usage store.RunUsage
	}{
		{"ra1", taskA.ID, store.RunUsage{Model: ptr("m1"), InputTokens: ptr(int64(100)), OutputTokens: ptr(int64(20)), CostUSD: ptr(0.5)}},
		{"ra2", taskA.ID, store.RunUsage{Model: ptr("m1"), InputTokens: ptr(int64(50))}},
		{"rb1", taskB.ID, store.RunUsage{Model: ptr("m2"), InputTokens: ptr(int64(7)), OutputTokens: ptr(int64(3)), CostUSD: ptr(0.25)}},
	} {
		if _, err := db.CreateRun(store.Run{ID: r.id, TaskID: r.task, Provider: "glm", Prompt: "p", Status: "done", StartedAt: base}); err != nil {
			t.Fatalf("CreateRun() error = %v", err)
		}
		r.usage.RunID, r.usage.TaskID, r.usage.Provider, r.usage.Source = r.id, r.task, "glm", "claude_result"
		if err := db.UpsertRunUsage(r.usage); err != nil {
			t.Fatalf("UpsertRunUsage() error = %v", err)
		}
	}
}

func callUsageSummary(t *testing.T, srv *httptest.Server, params map[string]any) ([]usageSummaryEntry, *envelope) {
	t.Helper()
	ws := dialWS(t, srv, "tok")
	t.Cleanup(func() { _ = ws.Close() })
	sendRequest(t, ws, "s", "usage.summary", params)
	resp := readEnvelopeFor(t, ws, "s", 5*time.Second)
	if resp.Error != nil {
		return nil, &resp
	}
	var out []usageSummaryEntry
	if err := json.Unmarshal(resp.Result, &out); err != nil {
		t.Fatalf("decode usage.summary result: %v", err)
	}
	return out, nil
}

// TestRunUsage_UpsertAndSummary (summary side): usage.summary scope=runs
// sums per task, scope=all is the same rows (the proxy scope was removed
// with the model proxy, #1442), and the scope/groupBy values validate.
func TestRunUsage_UpsertAndSummary(t *testing.T) {
	t.Parallel()
	srv, _, db := newUsageTestServer(t)
	base := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	seedRunUsage(t, db, base)

	rows, errEnv := callUsageSummary(t, srv, map[string]any{"scope": "runs", "groupBy": "task"})
	if errEnv != nil {
		t.Fatalf("scope=runs groupBy=task error = %v", errEnv.Error.Message)
	}
	if len(rows) != 2 {
		t.Fatalf("scope=runs groupBy=task = %+v, want 2 rows", rows)
	}
	a := rows[0]
	if a.Scope != "runs" || a.Count != 2 || a.InputTokens != 150 || a.OutputTokens != 20 ||
		a.CostUSD == nil || *a.CostUSD != 0.5 {
		t.Errorf("task A row = %+v, want runs count=2 in=150 out=20 cost=0.5", a)
	}

	for _, params := range []map[string]any{{"scope": "all", "groupBy": "model"}, {"groupBy": "model"}} {
		rows, errEnv = callUsageSummary(t, srv, params)
		if errEnv != nil {
			t.Fatalf("%v error = %v", params, errEnv.Error.Message)
		}
		if len(rows) != 2 || rows[0].Scope != "runs" || rows[1].Scope != "runs" {
			t.Errorf("%v = %+v, want the 2 runs rows", params, rows)
		}
	}

	for name, params := range map[string]map[string]any{
		"unknown scope":          {"scope": "nope", "groupBy": "model"},
		"removed proxy scope":    {"scope": "proxy", "groupBy": "model"},
		"account grouping":       {"groupBy": "account"},
		"all with unknown":       {"scope": "all", "groupBy": "bogus"},
		"runs with day grouping": {"scope": "runs", "groupBy": "day"},
	} {
		if _, errEnv := callUsageSummary(t, srv, params); errEnv == nil {
			t.Errorf("%s: succeeded, want an error", name)
		}
	}
}

func TestUsage_SummaryExposesProvidersOnRunsRows(t *testing.T) {
	t.Parallel()
	srv, _, db := newUsageTestServer(t)
	base := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	seedRunUsage(t, db, base)

	rows, errEnv := callUsageSummary(t, srv, map[string]any{"scope": "all", "groupBy": "model"})
	if errEnv != nil {
		t.Fatalf("usage.summary error = %v", errEnv.Error.Message)
	}
	sawRuns := false
	for _, r := range rows {
		switch r.Scope {
		case "runs":
			sawRuns = true
			if !reflect.DeepEqual(r.Providers, []string{"glm"}) {
				t.Errorf("runs row %q providers = %v, want [glm]", r.Key, r.Providers)
			}
		}
	}
	if !sawRuns {
		t.Fatalf("no runs rows in %+v", rows)
	}
}
