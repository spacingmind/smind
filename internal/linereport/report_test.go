package linereport

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/store"
)

func openTestDB(t testing.TB) *store.Store {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "smind.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func findStation(t *testing.T, rep Report, name string) StationReport {
	t.Helper()
	for _, s := range rep.Stations {
		if s.Station == name {
			return s
		}
	}
	t.Fatalf("station %q not found in %+v", name, rep.Stations)
	return StationReport{}
}

func TestLineReport_FixtureExactNumbers(t *testing.T) {
	db := openTestDB(t)
	t0 := time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC)

	ws, err := db.CreateWorkspace(store.Workspace{Path: t.TempDir(), Title: "smind"})
	if err != nil {
		t.Fatalf("CreateWorkspace: %v", err)
	}
	leadProf, err := db.CreateAgentProfile(store.AgentProfile{
		Name:               "Lead",
		Provider:           "claude-native",
		OrchestrationTools: boolPtr(true),
	})
	if err != nil {
		t.Fatalf("CreateAgentProfile: %v", err)
	}
	task1, err := db.CreateTask(store.Task{WorkspaceID: ws.ID, Title: "Task 1", Status: "active"})
	if err != nil {
		t.Fatalf("CreateTask 1: %v", err)
	}
	task2, err := db.CreateTask(store.Task{WorkspaceID: ws.ID, Title: "Task 2", Status: "active"})
	if err != nil {
		t.Fatalf("CreateTask 2: %v", err)
	}

	// Stamp deterministic task creation timestamps.
	rawDB := db.DB()
	_, _ = rawDB.Exec(`UPDATE tasks SET created_at = ? WHERE id IN (?, ?)`, t0, task1.ID, task2.ID)

	// Contracts (spec): Task 1 has v1 only (first-pass); Task 2 has v1 and v2 (1 rework loop).
	_, err = rawDB.Exec(`INSERT INTO validation_contracts (task_id, version, sha256, body_json, created_at) VALUES
		(?, 1, 'sha1', '{}', ?),
		(?, 1, 'sha2', '{}', ?),
		(?, 2, 'sha3', '{}', ?)`,
		task1.ID, t0.Add(10*time.Second),
		task2.ID, t0.Add(20*time.Second),
		task2.ID, t0.Add(30*time.Second))
	if err != nil {
		t.Fatalf("insert contracts: %v", err)
	}
	var c1ID, c2ID int64
	_ = rawDB.QueryRow(`SELECT id FROM validation_contracts WHERE task_id = ? AND version = 1`, task1.ID).Scan(&c1ID)
	_ = rawDB.QueryRow(`SELECT id FROM validation_contracts WHERE task_id = ? AND version = 2`, task2.ID).Scan(&c2ID)

	// Runs + handoffs (build):
	// Task 1: 1 run (30s work, 10s wait), 1 accepted handoff. Human origin on Lead = 1 manual lead send.
	// Task 2: 2 runs; run2 starts at different base_sha than run1's head_sha = 1 hand commit!
	//         handoff1 rejected, handoff2 accepted -> 1 rework loop.
	r1Start, r1End := t0.Add(10*time.Second), t0.Add(40*time.Second)
	r2aStart, r2aEnd := t0.Add(20*time.Second), t0.Add(80*time.Second)
	r2bStart, r2bEnd := t0.Add(100*time.Second), t0.Add(160*time.Second)
	shaA, shaB, shaC := "aaa111", "bbb222", "ccc333"
	for _, r := range []store.Run{
		{ID: "r1", TaskID: task1.ID, Provider: "claude-native", ProfileID: leadProf.ID, Prompt: "do 1", Status: "done", Origin: "human", StartedAt: r1Start, FinishedAt: &r1End},
		{ID: "r2a", TaskID: task2.ID, Provider: "claude-native", ProfileID: leadProf.ID, Prompt: "do 2", Status: "done", Origin: "orchestrator", StartedAt: r2aStart, FinishedAt: &r2aEnd},
		{ID: "r2b", TaskID: task2.ID, Provider: "claude-native", ProfileID: leadProf.ID, Prompt: "fix 2", Status: "done", Origin: "orchestrator", StartedAt: r2bStart, FinishedAt: &r2bEnd},
	} {
		if _, err := db.CreateRun(r); err != nil {
			t.Fatalf("CreateRun %s: %v", r.ID, err)
		}
	}
	_ = db.UpdateRunProvenance("r2a", store.RunProvenance{BaseSHA: &shaA, HeadSHA: &shaA})
	_ = db.UpdateRunProvenance("r2b", store.RunProvenance{BaseSHA: &shaB, HeadSHA: &shaC})

	_, err = rawDB.Exec(`INSERT INTO run_handoffs (run_id, task_id, outcome, summary, candidate, verification, submitted_at, review_outcome, reviewed_at) VALUES
		('r1', ?, 'delivered', 'ok', '{}', '{}', ?, 'accepted', ?),
		('r2a', ?, 'delivered', 'try1', '{}', '{}', ?, 'rejected', ?),
		('r2b', ?, 'delivered', 'try2', '{}', '{}', ?, 'accepted', ?)`,
		task1.ID, r1End, r1End.Add(5*time.Second),
		task2.ID, r2aEnd, r2aEnd.Add(5*time.Second),
		task2.ID, r2bEnd, r2bEnd.Add(5*time.Second))
	if err != nil {
		t.Fatalf("insert handoffs: %v", err)
	}

	// Gates: Task 1 PASS (duration 2000ms), Task 2 FAIL then PASS (durations 4000ms, 3000ms).
	_, err = rawDB.Exec(`INSERT INTO handoff_gates (task_id, sha, command, state, duration_ms, created_at) VALUES
		(?, 's1', 'task test', 'PASS', 2000, ?),
		(?, 's2a', 'task test', 'FAIL', 4000, ?),
		(?, 's2b', 'task test', 'PASS', 3000, ?)`,
		task1.ID, r1End.Add(1*time.Second),
		task2.ID, r2aEnd.Add(1*time.Second),
		task2.ID, r2bEnd.Add(1*time.Second))
	if err != nil {
		t.Fatalf("insert gates: %v", err)
	}

	// Validations: Task 1 pass (15s work), Task 2 fail then pass (20s work, 10s work).
	_, err = rawDB.Exec(`INSERT INTO validations (task_id, contract_id, validator_profile, commit_sha, ci_state, token_hash, verdict_status, scope_violation, created_at, finished_at) VALUES
		(?, ?, 'Validator', 's1', 'success', 'h1', 'pass', 0, ?, ?),
		(?, ?, 'Validator', 's2a', 'failure', 'h2', 'fail', 0, ?, ?),
		(?, ?, 'Validator', 's2b', 'success', 'h3', 'pass', 0, ?, ?)`,
		task1.ID, c1ID, r1End.Add(5*time.Second), r1End.Add(20*time.Second),
		task2.ID, c2ID, r2aEnd.Add(5*time.Second), r2aEnd.Add(25*time.Second),
		task2.ID, c2ID, r2bEnd.Add(5*time.Second), r2bEnd.Add(15*time.Second))
	if err != nil {
		t.Fatalf("insert validations: %v", err)
	}

	// PR watch + events (CI & merge_queue):
	// Task 1: check_passed -> merged (first pass on both CI and merge_queue).
	// Task 2: check_failed -> check_passed -> conflict -> merged (0 first pass on CI & merge_queue).
	_, err = rawDB.Exec(`INSERT INTO pr_watches (task_id, workspace_id, repo, pr_number, created_at, updated_at) VALUES
		(?, ?, 'o/r', 1, ?, ?),
		(?, ?, 'o/r', 2, ?, ?)`,
		task1.ID, ws.ID, t0, t0,
		task2.ID, ws.ID, t0, t0)
	if err != nil {
		t.Fatalf("insert pr_watches: %v", err)
	}
	var w1, w2 int64
	_ = rawDB.QueryRow(`SELECT id FROM pr_watches WHERE task_id = ?`, task1.ID).Scan(&w1)
	_ = rawDB.QueryRow(`SELECT id FROM pr_watches WHERE task_id = ?`, task2.ID).Scan(&w2)
	_, err = rawDB.Exec(`INSERT INTO pr_watch_events (watch_id, fingerprint, event, head_sha, created_at) VALUES
		(?, 'f1', 'check_passed', 's1', ?),
		(?, 'f2', 'merged', 's1', ?),
		(?, 'f3', 'check_failed', 's2a', ?),
		(?, 'f4', 'check_passed', 's2b', ?),
		(?, 'f5', 'conflict', 's2b', ?),
		(?, 'f6', 'merged', 's2b', ?)`,
		w1, r1End.Add(30*time.Second),
		w1, r1End.Add(60*time.Second),
		w2, r2aEnd.Add(30*time.Second),
		w2, r2bEnd.Add(30*time.Second),
		w2, r2bEnd.Add(40*time.Second),
		w2, r2bEnd.Add(90*time.Second))
	if err != nil {
		t.Fatalf("insert pr_watch_events: %v", err)
	}

	// Human touches: 1 permission answer + 1 manual lead send (r1) + 1 hand commit (r2b) + 1 manual enqueue = 4 total (2.0/item).
	_, err = rawDB.Exec(`INSERT INTO permission_policy_audit (created_at, run_id, task_id, request_id, workspace_id, tool, target, decision) VALUES
		(?, 'r1', ?, 'req-1', ?, 'Bash', 'go test', 'ask_human_allow')`,
		r1Start.Add(5*time.Second), task1.ID, ws.ID)
	if err != nil {
		t.Fatalf("insert permission audit: %v", err)
	}
	_, err = rawDB.Exec(`INSERT INTO events (id, kind, workspace_id, task_id, wake, payload, created_at) VALUES ('ev-enq-1', 'pr.enqueue', ?, ?, 'none', '{}', ?)`,
		ws.ID, task1.ID, r1End.Add(45*time.Second))
	if err != nil {
		t.Fatalf("insert manual enqueue event: %v", err)
	}

	since := t0.Add(-time.Minute)
	rep, err := Compute(db, store.LineReportFilter{WorkspaceID: &ws.ID, Since: &since}, t0.Add(time.Hour))
	if err != nil {
		t.Fatalf("Compute: %v", err)
	}

	if rep.Summary.Items != 2 || rep.Summary.Runs != 3 {
		t.Fatalf("summary items/runs = %d/%d, want 2/3", rep.Summary.Items, rep.Summary.Runs)
	}
	ht := rep.Summary.HumanTouches
	if ht.PermissionAnswers != 1 || ht.ManualLeadSends != 1 || ht.ManualEnqueues != 1 || ht.HandCommits != 1 || ht.Total != 4 {
		t.Fatalf("humanTouches = %+v, want 1/1/1/1 total 4", ht)
	}
	if rep.Summary.HumanTouchesPerItem == nil || math.Abs(*rep.Summary.HumanTouchesPerItem-2.0) > 1e-6 {
		t.Fatalf("humanTouchesPerItem = %v, want 2.0", rep.Summary.HumanTouchesPerItem)
	}

	for _, name := range []string{StationSpec, StationBuild, StationGate, StationValidator, StationCI, StationMergeQueue} {
		st := findStation(t, rep, name)
		if st.Throughput != 2 {
			t.Errorf("%s throughput = %d, want 2", name, st.Throughput)
		}
		if st.FirstPassRate == nil || math.Abs(*st.FirstPassRate-0.5) > 1e-6 {
			t.Errorf("%s firstPassRate = %v, want 0.5", name, st.FirstPassRate)
		}
		if st.ReworkLoopsPerItem == nil || math.Abs(*st.ReworkLoopsPerItem-0.5) > 1e-6 {
			t.Errorf("%s reworkLoopsPerItem = %v, want 0.5", name, st.ReworkLoopsPerItem)
		}
	}

	// Verify exact gate work durations: [2000, 3000, 4000] -> median=3000, p90=4000.
	gate := findStation(t, rep, StationGate)
	if gate.MedianWorkMs == nil || *gate.MedianWorkMs != 3000 || gate.P90WorkMs == nil || *gate.P90WorkMs != 4000 {
		t.Errorf("gate work ms = %v/%v, want 3000/4000", gate.MedianWorkMs, gate.P90WorkMs)
	}
	// Verify validator work durations: [10000, 15000, 20000] -> median=15000, p90=20000.
	val := findStation(t, rep, StationValidator)
	if val.MedianWorkMs == nil || *val.MedianWorkMs != 15000 || val.P90WorkMs == nil || *val.P90WorkMs != 20000 {
		t.Errorf("validator work ms = %v/%v, want 15000/20000", val.MedianWorkMs, val.P90WorkMs)
	}
	// Verify seats include both Lead and Validator.
	if len(rep.Seats) != 2 {
		t.Fatalf("len(seats) = %d, want 2: %+v", len(rep.Seats), rep.Seats)
	}
}

func TestLineReport_UnknownNotZero(t *testing.T) {
	db := openTestDB(t)
	t0 := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)

	ws, _ := db.CreateWorkspace(store.Workspace{Path: t.TempDir(), Title: "ws"})
	task, _ := db.CreateTask(store.Task{WorkspaceID: ws.ID, Title: "Pending Task", Status: "active"})
	rawDB := db.DB()

	// Running run (no finished_at), unreviewed handoff, INCONCLUSIVE gate, pending validation (empty verdict), pending PR checks.
	if _, err := db.CreateRun(store.Run{
		ID: "r-pending", TaskID: task.ID, Provider: "claude-native", Prompt: "wip", Status: "running", StartedAt: t0,
	}); err != nil {
		t.Fatalf("CreateRun: %v", err)
	}
	_, _ = rawDB.Exec(`INSERT INTO validation_contracts (task_id, version, sha256, body_json, created_at) VALUES (?, 1, 's', '{}', ?)`, task.ID, t0)
	var cid int64
	_ = rawDB.QueryRow(`SELECT id FROM validation_contracts WHERE task_id = ?`, task.ID).Scan(&cid)
	_, _ = rawDB.Exec(`INSERT INTO run_handoffs (run_id, task_id, outcome, summary, candidate, verification, submitted_at, review_outcome) VALUES ('r-pending', ?, 'delivered', 'unreviewed', '{}', '{}', ?, '')`, task.ID, t0)
	_, _ = rawDB.Exec(`INSERT INTO handoff_gates (task_id, sha, command, state, duration_ms, created_at) VALUES (?, 'sha', 'task test', 'INCONCLUSIVE', 0, ?)`, task.ID, t0)
	_, _ = rawDB.Exec(`INSERT INTO validations (task_id, contract_id, validator_profile, commit_sha, ci_state, token_hash, verdict_status, created_at) VALUES (?, ?, 'Val', 'sha', 'pending', 'tok', '', ?)`, task.ID, cid, t0)
	_, _ = rawDB.Exec(`INSERT INTO task_pr_state (task_id, snapshot, fetched_at) VALUES (?, '{"state":"OPEN","checks":"pending"}', ?)`, task.ID, t0)

	rep, err := Compute(db, store.LineReportFilter{WorkspaceID: &ws.ID}, t0.Add(time.Minute))
	if err != nil {
		t.Fatalf("Compute: %v", err)
	}

	for _, name := range []string{StationBuild, StationGate, StationValidator, StationCI, StationMergeQueue} {
		st := findStation(t, rep, name)
		if st.Unknown != 1 {
			t.Errorf("%s unknown = %d, want 1", name, st.Unknown)
		}
		if st.KnownOutcomes != 0 {
			t.Errorf("%s knownOutcomes = %d, want 0", name, st.KnownOutcomes)
		}
		if st.FirstPassRate != nil {
			t.Errorf("%s firstPassRate = %v, want nil (unknown, never 0 or pass)", name, *st.FirstPassRate)
		}
	}
}

type failTransport struct{}

func (failTransport) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, errors.New("network access forbidden in line report")
}

func TestLineReport_NoNetwork(t *testing.T) {
	orig := http.DefaultTransport
	http.DefaultTransport = failTransport{}
	t.Cleanup(func() { http.DefaultTransport = orig })

	db := openTestDB(t)
	ws, _ := db.CreateWorkspace(store.Workspace{Path: t.TempDir(), Title: "ws"})
	task, _ := db.CreateTask(store.Task{WorkspaceID: ws.ID, Title: "t", Status: "active"})
	t0 := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	t1 := t0.Add(time.Second)
	_, _ = db.CreateRun(store.Run{ID: "r-net", TaskID: task.ID, Provider: "claude-native", Prompt: "p", Status: "done", StartedAt: t0, FinishedAt: &t1})

	rep, err := Compute(db, store.LineReportFilter{}, t1)
	if err != nil {
		t.Fatalf("Compute should never touch the network, got error: %v", err)
	}
	if rep.Summary.Runs != 1 {
		t.Fatalf("runs = %d, want 1", rep.Summary.Runs)
	}
}

func TestLineReport_JSONVersioned(t *testing.T) {
	db := openTestDB(t)
	now := time.Date(2026, 12, 10, 15, 0, 0, 0, time.UTC)
	rep, err := Compute(db, store.LineReportFilter{}, now)
	if err != nil {
		t.Fatalf("Compute: %v", err)
	}
	raw, err := json.Marshal(rep)
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("json.Unmarshal: %v", err)
	}
	if v, ok := m["schemaVersion"].(float64); !ok || int(v) != SchemaVersion {
		t.Fatalf("schemaVersion = %v, want %d", m["schemaVersion"], SchemaVersion)
	}
	if m["kaizenLabel"] != KaizenLabel {
		t.Fatalf("kaizenLabel = %v, want %q", m["kaizenLabel"], KaizenLabel)
	}
	stations, ok := m["stations"].([]any)
	if !ok || len(stations) != 6 {
		t.Fatalf("stations = %v, want 6 stations", m["stations"])
	}
	// Empty stations must encode firstPassRate as JSON null (unknown), never 0.
	firstStation := stations[0].(map[string]any)
	if _, exists := firstStation["firstPassRate"]; !exists || firstStation["firstPassRate"] != nil {
		t.Fatalf("empty station firstPassRate = %v, want explicit null", firstStation["firstPassRate"])
	}
}

func seed10kRuns(tb testing.TB, db *store.Store) time.Time {
	tb.Helper()
	t0 := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	ws, err := db.CreateWorkspace(store.Workspace{Path: tb.TempDir(), Title: "bench"})
	if err != nil {
		tb.Fatalf("CreateWorkspace: %v", err)
	}
	prof, err := db.CreateAgentProfile(store.AgentProfile{Name: "Builder", Provider: "claude-native"})
	if err != nil {
		tb.Fatalf("CreateAgentProfile: %v", err)
	}
	raw := db.DB()
	tx, err := raw.Begin()
	if err != nil {
		tb.Fatalf("Begin: %v", err)
	}
	defer func() { _ = tx.Rollback() }()

	taskStmt, err := tx.Prepare(`INSERT INTO tasks (workspace_id, title, status, created_at, updated_at) VALUES (?, ?, 'active', ?, ?)`)
	if err != nil {
		tb.Fatalf("prepare task: %v", err)
	}
	runStmt, err := tx.Prepare(`INSERT INTO runs (id, task_id, provider, prompt, status, started_at, finished_at, profile_id, purpose, origin) VALUES (?, ?, 'claude-native', 'p', 'done', ?, ?, ?, 'user', 'orchestrator')`)
	if err != nil {
		tb.Fatalf("prepare run: %v", err)
	}

	const numTasks = 1000
	const runsPerTask = 10 // 10,000 runs total
	taskIDs := make([]int64, numTasks)
	for i := 0; i < numTasks; i++ {
		ts := t0.Add(time.Duration(i) * time.Minute)
		res, err := taskStmt.Exec(ws.ID, fmt.Sprintf("task-%d", i), ts, ts)
		if err != nil {
			tb.Fatalf("insert task: %v", err)
		}
		id, _ := res.LastInsertId()
		taskIDs[i] = id
	}
	for i, tid := range taskIDs {
		base := t0.Add(time.Duration(i) * time.Minute)
		for j := 0; j < runsPerTask; j++ {
			st := base.Add(time.Duration(j*10) * time.Second)
			ft := st.Add(5 * time.Second)
			if _, err := runStmt.Exec(fmt.Sprintf("run-%d-%d", i, j), tid, st, ft, prof.ID); err != nil {
				tb.Fatalf("insert run: %v", err)
			}
		}
	}
	_ = taskStmt.Close()
	_ = runStmt.Close()
	if err := tx.Commit(); err != nil {
		tb.Fatalf("Commit: %v", err)
	}
	return t0
}

func BenchmarkLineReport_10kRuns(b *testing.B) {
	db := openTestDB(b)
	t0 := seed10kRuns(b, db)
	now := t0.Add(48 * time.Hour)

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		rep, err := Compute(db, store.LineReportFilter{}, now)
		if err != nil {
			b.Fatalf("Compute: %v", err)
		}
		if rep.Summary.Runs != 10000 {
			b.Fatalf("runs = %d, want 10000", rep.Summary.Runs)
		}
	}
}

func TestLineReport_10kRunsUnder2Seconds(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping 10k-run timing test in -short mode; run BenchmarkLineReport_10kRuns")
	}
	db := openTestDB(t)
	t0 := seed10kRuns(t, db)
	start := time.Now()
	rep, err := Compute(db, store.LineReportFilter{}, t0.Add(48*time.Hour))
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("Compute: %v", err)
	}
	if rep.Summary.Runs != 10000 {
		t.Fatalf("runs = %d, want 10000", rep.Summary.Runs)
	}
	if elapsed >= 2*time.Second {
		t.Fatalf("10k-run line report took %v, want < 2s (AC5)", elapsed)
	}
}

// Keep unused sql import check satisfied if helper changes.
var _ *sql.DB

func boolPtr(v bool) *bool { return &v }
