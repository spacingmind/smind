package wsapi

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/connectivity"
	"github.com/spacingmind/smind/internal/hostwatch"
	"github.com/spacingmind/smind/internal/runhealth"
	"github.com/spacingmind/smind/internal/store"
)

type healthEvent struct {
	age  time.Duration
	data string
}

const healthRetryEvent = `{"type":7,"raw":{"sessionUpdate":"session_info_update","_meta":{"opencode/retry":{"error":{"type":"provider.rate-limit"},"retryAfterMs":30000}}}}`

// seedHealthRun persists a running run for taskID started ago, with one event
// per given event, in seq order.
func seedHealthRun(t *testing.T, db *store.Store, id string, taskID, profileID int64, ago time.Duration, events []healthEvent) {
	t.Helper()
	now := time.Now().UTC()
	if _, err := db.CreateRun(store.Run{ID: id, TaskID: taskID, Provider: "glm", Prompt: "p", Status: "running", StartedAt: now.Add(-ago), ProfileID: profileID}); err != nil {
		t.Fatal(err)
	}
	seq := int64(0)
	for _, ev := range events {
		seq++
		if _, err := db.AppendRunEvent(id, seq, ev.data); err != nil {
			t.Fatal(err)
		}
		if _, err := db.DB().Exec(`UPDATE run_events SET created_at = ? WHERE run_id = ? AND seq = ?`, now.Add(-ev.age), id, seq); err != nil {
			t.Fatal(err)
		}
	}
}

func callHealth(t *testing.T, e *admEnv, rc *requestContext, params any) runhealth.Report {
	t.Helper()
	raw, _ := json.Marshal(params)
	out, err := e.api.hs["run.health"](context.Background(), rc, raw)
	if err != nil {
		t.Fatalf("run.health error = %v", err)
	}
	rep, ok := out.(runhealth.Report)
	if !ok {
		t.Fatalf("run.health result = %T, want runhealth.Report", out)
	}
	return rep
}

func rowByID(rep runhealth.Report, id string) (runhealth.Row, bool) {
	for _, r := range rep.Runs {
		if r.RunID == id {
			return r, true
		}
	}
	return runhealth.Row{}, false
}

func TestRunHealth_MCP_ScopedToOwnTree(t *testing.T) {
	t.Parallel()
	e := newAdmEnv(t, func(e *admEnv) store.AgentProfile {
		return e.mkProfile(t, seatProfile("lead", "none"))
	})
	child := e.taskUnder(t, e.seatTask.ID, false)
	grand := e.taskUnder(t, child.ID, false)
	other := e.sibling(t)
	seedHealthRun(t, e.db, "rh-own", e.seatTask.ID, 0, time.Minute, nil)
	seedHealthRun(t, e.db, "rh-child", child.ID, 0, time.Minute, nil)
	seedHealthRun(t, e.db, "rh-grand", grand.ID, 0, time.Minute, nil)
	seedHealthRun(t, e.db, "rh-other", other.ID, 0, time.Minute, nil)

	scoped := &requestContext{runScoped: true, ident: runIdentity{runID: e.runID, taskID: e.seatTask.ID, chatID: e.chatID}}
	rep := callHealth(t, e, scoped, map[string]any{})
	for _, id := range []string{"rh-own", "rh-child", "rh-grand"} {
		if _, ok := rowByID(rep, id); !ok {
			t.Errorf("seat does not see %s in its own tree: %+v", id, rep.Runs)
		}
	}
	if r, ok := rowByID(rep, "rh-other"); ok {
		t.Errorf("seat sees a run of another tree: %+v", r)
	}

	// A child seat sees only its own subtree, not its parent's run.
	childScoped := &requestContext{runScoped: true, ident: runIdentity{taskID: child.ID}}
	rep = callHealth(t, e, childScoped, map[string]any{})
	if _, ok := rowByID(rep, "rh-grand"); !ok {
		t.Errorf("child seat does not see its own child's run: %+v", rep.Runs)
	}
	for _, id := range []string{"rh-own", "rh-other"} {
		if _, ok := rowByID(rep, id); ok {
			t.Errorf("child seat sees %s outside its subtree", id)
		}
	}

	// The Human (not run-scoped) sees every tree.
	rep = callHealth(t, e, &requestContext{}, map[string]any{})
	for _, id := range []string{"rh-own", "rh-child", "rh-grand", "rh-other"} {
		if _, ok := rowByID(rep, id); !ok {
			t.Errorf("human does not see %s: %+v", id, rep.Runs)
		}
	}

	// An identified connection with no task identity is refused.
	if _, err := e.api.hs["run.health"](context.Background(), &requestContext{runScoped: true}, json.RawMessage(`{}`)); err == nil {
		t.Error("run.health with a run-scoped caller of no task: error = nil, want forbidden")
	}
}

func TestRunHealthRPC_ShowsConnectivity(t *testing.T) {
	t.Parallel()
	e := newAdmEnv(t, func(e *admEnv) store.AgentProfile {
		return e.mkProfile(t, seatProfile("lead", "none"))
	})
	since := time.Date(2026, 12, 8, 14, 50, 0, 0, time.UTC)
	e.api.connectivity.SetNow(func() time.Time { return since })
	e.api.connectivity.MarkDown("opencode.ai", "opencode-go", "getaddrinfo ENOTFOUND opencode.ai")

	rep := callHealth(t, e, &requestContext{}, map[string]any{})
	if len(rep.Connectivity) != 1 {
		t.Fatalf("connectivity = %+v, want 1 host", rep.Connectivity)
	}
	c := rep.Connectivity[0]
	if c.Host != "opencode.ai" || c.Provider != "opencode-go" || c.State != connectivity.StateDown || !c.Since.Equal(since) {
		t.Fatalf("connectivity = %+v, want opencode.ai/opencode-go down since %s", c, since)
	}
	// The report round-trips through JSON with the stable lowercase key.
	raw, _ := json.Marshal(rep)
	if !strings.Contains(string(raw), `"connectivity":[{"host":"opencode.ai"`) {
		t.Fatalf("json = %s, want a connectivity array keyed by host", raw)
	}
}

func TestRunHealth_RPCVerdictsFromStore(t *testing.T) {
	t.Parallel()
	e := newAdmEnv(t, func(e *admEnv) store.AgentProfile {
		return e.mkProfile(t, seatProfile("lead", "none"))
	})
	peer := e.peer(t, "peer-named")
	task := e.taskUnder(t, e.seatTask.ID, false)
	seedHealthRun(t, e.db, "rh-bad", task.ID, peer.ID, 5*time.Hour, []healthEvent{
		{50 * time.Minute, `{"type":1,"text":"hi"}`},
		{40 * time.Minute, healthRetryEvent},
		{39 * time.Minute, healthRetryEvent},
		{38 * time.Minute, `{"type":7,"raw":{"retryAfterMs":5}}`}, // no rate-limit marker: not a retry
	})
	seedHealthRun(t, e.db, "rh-ok", task.ID, 0, time.Minute, []healthEvent{{10 * time.Second, `{"type":1,"text":"x"}`}})

	rep := callHealth(t, e, &requestContext{}, map[string]any{})
	bad, ok := rowByID(rep, "rh-bad")
	if !ok {
		t.Fatalf("rh-bad missing: %+v", rep.Runs)
	}
	if bad.RateLimitRetries != 2 || bad.IdleMinutes != 38 || bad.ProfileName != "peer-named" || bad.TaskID != task.ID {
		t.Errorf("rh-bad = %+v, want 2 retries, idle 38m, profile peer-named", bad)
	}
	want := map[string]bool{"RATE-LIMIT": true, "STALE": true, "OVERDUE": true}
	if len(bad.Verdicts) != 3 {
		t.Errorf("rh-bad verdicts = %v, want RATE-LIMIT, STALE, OVERDUE", bad.Verdicts)
	}
	for _, v := range bad.Verdicts {
		if !want[v] {
			t.Errorf("unexpected verdict %q", v)
		}
	}
	if ok, _ := rowByID(rep, "rh-ok"); len(ok.Verdicts) != 0 {
		t.Errorf("rh-ok verdicts = %v, want none", ok.Verdicts)
	}

	// Per-call overrides.
	rep = callHealth(t, e, &requestContext{}, map[string]any{"staleMinutes": 45, "overdueMinutes": 600})
	bad, _ = rowByID(rep, "rh-bad")
	if len(bad.Verdicts) != 1 || bad.Verdicts[0] != "RATE-LIMIT" {
		t.Errorf("rh-bad with stale 45m / overdue 600m = %v, want only RATE-LIMIT", bad.Verdicts)
	}
	if _, err := e.api.hs["run.health"](context.Background(), &requestContext{}, json.RawMessage(`{"staleMinutes":0}`)); err == nil {
		t.Error("staleMinutes 0: error = nil, want invalid")
	}

	// Read-only: a call leaves the run rows and the seeded runs' event rows as
	// they were. The seat run of newAdmEnv is a live "hang" run that keeps
	// appending its own events while the test runs (#1447), so events are
	// counted for the seeded runs only; the runs table has no async writer.
	const countRows = `SELECT (SELECT COUNT(*) FROM run_events WHERE run_id IN ('rh-bad','rh-ok')) + (SELECT COUNT(*) FROM runs)`
	var before, after int
	if err := e.db.DB().QueryRow(countRows).Scan(&before); err != nil {
		t.Fatal(err)
	}
	callHealth(t, e, &requestContext{}, map[string]any{})
	if err := e.db.DB().QueryRow(countRows).Scan(&after); err != nil {
		t.Fatal(err)
	}
	if before != after {
		t.Errorf("row count %d -> %d across run.health, want read-only", before, after)
	}
}

func TestRunHealth_ValidatorAndLiveThresholds(t *testing.T) {
	t.Parallel()
	e := newAdmEnv(t, func(e *admEnv) store.AgentProfile {
		return e.mkProfile(t, seatProfile("lead", "none"))
	})
	task := e.taskUnder(t, e.seatTask.ID, false)
	seedHealthRun(t, e.db, "rh-val", task.ID, 0, 50*time.Minute, []healthEvent{{time.Second, `{"type":1}`}})
	contract, err := e.db.InsertValidationContract(task.ID, "abc", `{}`, "", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.db.InsertValidation(store.Validation{TaskID: task.ID, ContractID: contract.ID, ValidatorProfile: "v", CommitSHA: "abc", RunID: "rh-val"}, time.Now()); err != nil {
		t.Fatal(err)
	}
	r, ok := rowByID(callHealth(t, e, &requestContext{}, map[string]any{}), "rh-val")
	if !ok || r.Kind != "validator" || len(r.Verdicts) != 1 || r.Verdicts[0] != "OVERDUE" {
		t.Fatalf("validator run at 50m = %+v, want kind validator and OVERDUE (45m limit)", r)
	}
	// Live reload: raising the validator limit takes effect with no restart.
	th := e.api.healthLimits.Get()
	th.OverdueValid = 2 * time.Hour
	e.api.healthLimits.Set(th)
	r, _ = rowByID(callHealth(t, e, &requestContext{}, map[string]any{}), "rh-val")
	if len(r.Verdicts) != 0 {
		t.Errorf("after raising the validator limit verdicts = %v, want none", r.Verdicts)
	}
}

func TestRunHealthRPC_IncludesUnknownHostBlock(t *testing.T) {
	t.Parallel()
	e := newAdmEnv(t, func(e *admEnv) store.AgentProfile {
		return e.mkProfile(t, seatProfile("lead", "none"))
	})
	// No sample stored (the platform cannot report): unknown, not an error.
	rep := callHealth(t, e, &requestContext{}, map[string]any{})
	if rep.Host.State != runhealth.HostUnknown || rep.Host.Sample != nil {
		t.Fatalf("host = %+v, want unknown with no sample", rep.Host)
	}
	raw, _ := json.Marshal(rep)
	if !strings.Contains(string(raw), `"host":{"state":"unknown"}`) {
		t.Fatalf("wire shape = %s, want host:{state:unknown}", raw)
	}

	// A stored sample renders ok with its free space; the call stays read-only.
	at := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	if err := e.db.InsertHostSample(store.HostSampleRow{TakenAt: at, Load1: 3.5, Load15: 2, LogicalCPU: 8,
		FreeJSON: `[{"path":"/w","freeBytes":5000000000,"totalBytes":10000000000}]`}); err != nil {
		t.Fatal(err)
	}
	rep = callHealth(t, e, &requestContext{}, map[string]any{})
	h := rep.Host
	if h.State != runhealth.HostOK || h.Sample == nil || h.Sample.Load1 != 3.5 || h.Sample.LogicalCPU != 8 ||
		len(h.Sample.FreeSpace) != 1 || h.Sample.FreeSpace[0].Path != "/w" || !h.Sample.TakenAt.Equal(at) {
		t.Fatalf("host = %+v", h)
	}
}

type fakeHostSource struct{ s hostwatch.Sample }

func (f fakeHostSource) Sample(context.Context) (hostwatch.Sample, error) { return f.s, nil }

func TestHostWatch_SourceFlowsToRunHealth(t *testing.T) {
	t.Parallel()
	e := newAdmEnv(t, func(e *admEnv) store.AgentProfile {
		return e.mkProfile(t, seatProfile("lead", "none"))
	})
	at := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	l1, l15, tps := 4.0, 2.5, 120.0
	free, total := uint64(8e9), uint64(100e9)

	// An unknown sample persists nothing: run.health stays unknown.
	unknown := fakeHostSource{hostwatch.Sample{SampledAt: at, Status: hostwatch.StatusUnknown}}
	if err := persistHostSample(context.Background(), e.db, unknown); err != nil {
		t.Fatal(err)
	}
	if n, _ := e.db.CountHostSamples(); n != 0 {
		t.Fatalf("unknown sample stored %d rows, want 0", n)
	}

	src := fakeHostSource{hostwatch.Sample{SampledAt: at, Status: hostwatch.StatusOK, LogicalCPU: 8, Load1: &l1, Load15: &l15,
		Disks:   []hostwatch.DiskSample{{Device: "disk0", TPS: &tps, Status: hostwatch.StatusOK}},
		Volumes: []hostwatch.VolumeSample{{Role: hostwatch.RoleWorktrees, Path: "/w", FreeBytes: &free, TotalBytes: &total, Status: hostwatch.StatusOK}, {Role: hostwatch.RoleGoCache, Path: "/g", Status: hostwatch.StatusUnknown}}}}
	if err := persistHostSample(context.Background(), e.db, src); err != nil {
		t.Fatal(err)
	}
	h := callHealth(t, e, &requestContext{}, map[string]any{}).Host
	if h.State != runhealth.HostOK || h.Sample == nil || h.Sample.Load1 != 4 || h.Sample.Load15 != 2.5 || h.Sample.LogicalCPU != 8 || h.Sample.DiskTPS != 120 ||
		len(h.Sample.FreeSpace) != 1 || h.Sample.FreeSpace[0].Path != "/w" || h.Sample.FreeSpace[0].FreeBytes != 8e9 || !h.Sample.TakenAt.Equal(at) {
		t.Fatalf("host = %+v", h)
	}
}

func TestHostWatch_PersistPrunesToCap(t *testing.T) {
	t.Parallel()
	e := newAdmEnv(t, func(e *admEnv) store.AgentProfile {
		return e.mkProfile(t, seatProfile("lead", "none"))
	})
	now := time.Now().UTC().Truncate(time.Second)
	l := 1.0
	// Old rows well past the window collapse to one per bucket.
	base := now.Add(-48 * time.Hour).Truncate(store.HostSampleBucket)
	for i := 0; i < 9; i++ { // all inside one bucket
		_ = e.db.InsertHostSample(store.HostSampleRow{TakenAt: base.Add(time.Duration(i) * 30 * time.Second)})
	}
	src := fakeHostSource{hostwatch.Sample{SampledAt: now, Status: hostwatch.StatusOK, LogicalCPU: 4, Load1: &l}}
	if err := persistHostSample(context.Background(), e.db, src); err != nil {
		t.Fatal(err)
	}
	if n, _ := e.db.CountHostSamples(); n != 2 {
		t.Fatalf("rows = %d, want 2 (one downsampled old bucket + the new sample)", n)
	}
}
