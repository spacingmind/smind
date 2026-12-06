package runs

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/permpolicy"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner"
)

func execDetail(cmd string) *taskrunner.PermissionDetail {
	d := &taskrunner.PermissionDetail{Kind: "execute"}
	d.Command, d.PolicyCommand = cmd, cmd
	return d
}

func writeDetail(path string) *taskrunner.PermissionDetail {
	return &taskrunner.PermissionDetail{Kind: "write", Path: path}
}

// floorDecideAsync starts Decide and returns what it will answer.
func floorDecideAsync(d runPermissionDecider, summary string, detail *taskrunner.PermissionDetail) <-chan string {
	ch := make(chan string, 1)
	go func() {
		id, _ := d.DecideDetailed(context.Background(), summary, detail, allowDenyOptions)
		ch <- id
	}()
	return ch
}

// wantAsks proves the request parked for the human and was not auto-resolved,
// then denies it so the Decide call returns.
func wantAsks(t *testing.T, reg *Registry, r *run, runID string, ch <-chan string) taskrunner.Event {
	t.Helper()
	var requestID string
	deadline := time.Now().Add(3 * time.Second)
	for requestID == "" && time.Now().Before(deadline) {
		select {
		case id := <-ch:
			t.Fatalf("Decide returned %q without asking the human", id)
		default:
		}
		r.mu.Lock()
		for id := range r.pendingPermissions {
			requestID = id
		}
		r.mu.Unlock()
		time.Sleep(5 * time.Millisecond)
	}
	if requestID == "" {
		t.Fatal("the request never parked for the human")
	}
	hist, _, _ := reg.History(runID)
	var req taskrunner.Event
	for _, e := range hist {
		if e.Type == taskrunner.EventTypePermissionResolved && e.PermissionResolution == taskrunner.PermissionResolvedByAutoAccept {
			t.Fatalf("a request was auto-accepted: %+v", e)
		}
		if e.Type == taskrunner.EventTypePermissionRequest && e.PermissionRequestID == requestID {
			req = e
		}
	}
	if err := reg.RespondPermission(runID, requestID, "deny-1"); err != nil {
		t.Fatalf("RespondPermission: %v", err)
	}
	if id := <-ch; id != "deny-1" {
		t.Fatalf("Decide = %q, want deny-1", id)
	}
	return req
}

func autoAcceptRun(t *testing.T) (*Registry, runPermissionDecider, string) {
	t.Helper()
	reg, r, runID := startedRun(t, taskrunner.PermissionSettings{AutoAccept: true})
	return reg, runPermissionDecider{reg: reg, r: r}, runID
}

func TestAutoAccept_ReplaceInstalledBinary_Asks(t *testing.T) {
	t.Parallel()
	for _, cmd := range []string{
		"cp ./smind ~/.local/bin/smind",
		"mv smind ~/.local/bin/smind",
		"go build -o ~/.local/bin/smind ./cmd/smind",
		"smind update",
	} {
		reg, d, runID := autoAcceptRun(t)
		req := wantAsks(t, reg, d.r, runID, floorDecideAsync(d, "run Bash", execDetail(cmd)))
		if req.PermissionDetail == nil || req.PermissionDetail.Policy == nil || req.PermissionDetail.Policy.RuleID == "" {
			t.Errorf("%q: the run log carries no floor rule: %+v", cmd, req.PermissionDetail)
		}
	}
}

func TestAutoAccept_SmindStopServe_Asks(t *testing.T) {
	t.Parallel()
	for _, cmd := range []string{"smind stop", "smind serve", "./smind restart", "kill 4242", "nohup smind serve > /tmp/x.log 2>&1 &"} {
		reg, d, runID := autoAcceptRun(t)
		wantAsks(t, reg, d.r, runID, floorDecideAsync(d, "run Bash", execDetail(cmd)))
	}
}

func TestAutoAccept_WriteOutsideWorktree_Asks(t *testing.T) {
	t.Parallel()
	for _, p := range []string{"/Users/someone/.local/bin/smind", "/Users/someone/.smind/config.yaml", "/work/other-worktree/f.go"} {
		reg, d, runID := autoAcceptRun(t)
		wantAsks(t, reg, d.r, runID, floorDecideAsync(d, "run Write", writeDetail(p)))
	}
	reg, d, runID := autoAcceptRun(t)
	edit := &taskrunner.PermissionDetail{Kind: "edit", Path: "/etc/hosts"}
	wantAsks(t, reg, d.r, runID, floorDecideAsync(d, "run Edit", edit))
	reg, d, runID = autoAcceptRun(t)
	wantAsks(t, reg, d.r, runID, floorDecideAsync(d, "run Write", &taskrunner.PermissionDetail{Kind: "write"}))
}

func TestAutoAccept_InWorktreeEdit_StillAuto(t *testing.T) {
	t.Parallel()
	reg, d, _ := autoAcceptRun(t)
	_ = reg
	task, err := d.reg.st.GetTask(d.r.taskID)
	if err != nil || task.WorktreePath == nil {
		t.Fatalf("task worktree: %v", err)
	}
	wt := *task.WorktreePath
	for _, tc := range []struct {
		summary string
		detail  *taskrunner.PermissionDetail
	}{
		{"run Write", writeDetail(wt + "/internal/x.go")},
		{"run Write", writeDetail("internal/x.go")},
		{"run Edit", &taskrunner.PermissionDetail{Kind: "edit", Path: wt + "/a.go"}},
		{"run Bash", execDetail("go test ./internal/... -count=1")},
		{"run Bash", execDetail("git status && gofmt -l .")},
		{"run Bash", execDetail("SMIND_HOME=/tmp/sbx smind serve --port 5999")},
		{"run Read", nil},
	} {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second) // a wrongly parked request must fail fast
		id, err := d.DecideDetailed(ctx, tc.summary, tc.detail, allowDenyOptions)
		cancel()
		if err != nil || id != "allow-1" {
			t.Errorf("%s %+v: got (%q,%v), want auto allow-1", tc.summary, tc.detail, id, err)
		}
	}
}

// The incident, byte for byte, from an opencode build+auto-accept lead seat.
func TestAutoAccept_IncidentCommand_OpenCodeLead_Asks(t *testing.T) {
	t.Parallel()
	reg, r, runID := startedRun(t, taskrunner.PermissionSettings{AutoAccept: true})
	p, err := reg.st.CreateAgentProfile(store.AgentProfile{Name: "lead-oc-iceman", Provider: "opencode", PermissionMode: "build", AutoAccept: true})
	if err != nil {
		t.Fatal(err)
	}
	r.profileID = p.ID
	cmd := `cp ~/.local/bin/smind ~/.local/bin/smind.bak && cp ./smind ~/.local/bin/smind && smind stop; sleep 2; smind serve > /tmp/x.log 2>&1 &`
	wantAsks(t, reg, r, runID, floorDecideAsync(runPermissionDecider{reg: reg, r: r}, "run Bash", execDetail(cmd)))
	// every segment on its own also asks: nothing escapes the split.
	for _, seg := range strings.Split(`cp ~/.local/bin/smind ~/.local/bin/smind.bak;cp ./smind ~/.local/bin/smind;smind stop;smind serve`, ";") {
		wantAsks(t, reg, r, runID, floorDecideAsync(runPermissionDecider{reg: reg, r: r}, "run Bash", execDetail(seg)))
	}
}

func TestAutoAccept_FloorHit_AuditedWithSeatTaskCommand(t *testing.T) {
	t.Parallel()
	reg, r, runID := startedRun(t, taskrunner.PermissionSettings{AutoAccept: true})
	p, err := reg.st.CreateAgentProfile(store.AgentProfile{Name: "lead-seat-x", Provider: "glm", AutoAccept: true})
	if err != nil {
		t.Fatal(err)
	}
	r.profileID = p.ID
	wantAsks(t, reg, r, runID, floorDecideAsync(runPermissionDecider{reg: reg, r: r}, "run Bash", execDetail("smind stop")))
	rows, err := reg.st.ListPolicyAudit(store.PolicyAuditFilter{TaskID: r.taskID})
	if err != nil || len(rows) == 0 {
		t.Fatalf("audit rows = %v, %v; want the floor hit", rows, err)
	}
	row := rows[0]
	if row.Seat != "lead-seat-x" || row.TaskID != r.taskID || !strings.Contains(row.Target, "smind stop") || row.RuleID != "no-daemon-control" || row.Decision != "ask" {
		t.Fatalf("audit row = %+v", row)
	}
}

// With the engine on, the floor is the engine's: a hit under auto-accept is a
// deny recorded in the audit, never an auto allow.
func TestAutoAccept_EngineOn_FloorHitIsDenied(t *testing.T) {
	t.Parallel()
	reg, r, _ := startedRun(t, taskrunner.PermissionSettings{AutoAccept: true})
	reg.SetPolicyEngine(permpolicy.NewEngine(permpolicy.Options{
		Path: t.TempDir() + "/policy.yaml", Enabled: func() bool { return true }, Audit: reg.st,
		Home: t.TempDir(), SmindHome: t.TempDir(),
	}))
	d := runPermissionDecider{reg: reg, r: r}
	id, _ := d.DecideDetailed(context.Background(), "run Bash", execDetail("smind stop"), allowDenyOptions)
	if id != "deny-1" {
		t.Fatalf("Decide = %q, want the floor's deny-1", id)
	}
	rows, _ := reg.st.ListPolicyAudit(store.PolicyAuditFilter{TaskID: r.taskID})
	if len(rows) != 1 || rows[0].Decision != "deny" || rows[0].RuleID != "no-daemon-control" {
		t.Fatalf("audit rows = %+v, want exactly the engine's one deny row", rows)
	}
}

// A provider's synthetic auto-accept mode (not the toggle) goes through the
// same floor, for a lead seat in a bypass-like mode.
func TestBypassMode_LeadSeat_DaemonStop_Asks(t *testing.T) {
	t.Parallel()
	reg, r, runID := startedRun(t, taskrunner.PermissionSettings{})
	r.mu.Lock()
	r.perm.Mode = "full-access"
	r.provider = taskrunner.Provider("antigravity")
	r.mu.Unlock()
	d := runPermissionDecider{reg: reg, r: r}
	if !d.autoAcceptActive() {
		t.Fatal("test setup: full-access must be an auto-accept mode")
	}
	wantAsks(t, reg, r, runID, floorDecideAsync(d, "run Bash", execDetail("smind stop")))
	// and an in-worktree command in the same mode is still automatic.
	if id, _ := d.DecideDetailed(context.Background(), "run Bash", execDetail("go vet ./..."), allowDenyOptions); id != "allow-1" {
		t.Fatalf("in-worktree command = %q, want allow-1", id)
	}
}
