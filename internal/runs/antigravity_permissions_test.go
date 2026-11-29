package runs

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/providers"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner"
)

func TestAntigravity_LiveModeSwitch_FullAccessAndDefault(t *testing.T) {
	t.Parallel()
	reg, r, runID, n := policyRun(t, taskrunner.PermissionSettings{}, "-", false)
	r.mu.Lock()
	r.provider = taskrunner.Provider(providers.IDAntigravity)
	r.perm.Mode = "full-access"
	r.mu.Unlock()
	d := runPermissionDecider{reg: reg, r: r}

	// 1. In full-access: auto-approves immediately and records request + resolved ByAutoAccept.
	got, err := d.DecideDetailed(context.Background(), "run Bash", bashDetail("ls"), allowDenyOptions)
	if err != nil || got != "allow-1" {
		t.Fatalf("Decide(full-access) = (%q, %v), want (allow-1, nil)", got, err)
	}
	reqs, resolved := permEvents(r)
	if len(reqs) != 1 || len(resolved) != 1 || resolved[0].PermissionResolution != taskrunner.PermissionResolvedByAutoAccept {
		t.Fatalf("full-access audit events = reqs:%d resolved:%+v, want 1 ByAutoAccept", len(reqs), resolved)
	}
	if pendingCount(r) != 0 || n.pending.Load() != 0 {
		t.Fatalf("pending = %d, notifications = %d, want 0", pendingCount(r), n.pending.Load())
	}

	// 2. Live switch OUT of full-access -> default: next request MUST raise a permission card.
	r.mu.Lock()
	r.perm.Mode = "default"
	r.mu.Unlock()

	type res struct {
		opt string
		err error
	}
	resCh := make(chan res, 1)
	go func() {
		opt, err := d.DecideDetailed(context.Background(), "run Bash", bashDetail("git status"), allowDenyOptions)
		resCh <- res{opt, err}
	}()

	deadline := time.Now().Add(3 * time.Second)
	for pendingCount(r) == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if pendingCount(r) != 1 {
		t.Fatalf("after full-access->default switch, pending = %d, want 1 (permission card raised)", pendingCount(r))
	}
	r.mu.Lock()
	var reqID string
	for id := range r.pendingPermissions {
		reqID = id
	}
	r.mu.Unlock()
	if err := reg.RespondPermission(runID, reqID, "deny-1"); err != nil {
		t.Fatalf("RespondPermission() error = %v", err)
	}
	r2 := <-resCh
	if r2.err != nil || r2.opt != "deny-1" {
		t.Fatalf("Decide(after switch to default) = (%q, %v), want (deny-1, nil)", r2.opt, r2.err)
	}

	// 3. Live switch default -> full-access: next request auto-approves immediately again.
	r.mu.Lock()
	r.perm.Mode = "full-access"
	r.mu.Unlock()

	got3, err := d.DecideDetailed(context.Background(), "run Bash", bashDetail("pwd"), allowDenyOptions)
	if err != nil || got3 != "allow-1" {
		t.Fatalf("Decide(after switch back to full-access) = (%q, %v), want (allow-1, nil)", got3, err)
	}
	_, resolvedAfter := permEvents(r)
	if len(resolvedAfter) != 3 || resolvedAfter[2].PermissionResolution != taskrunner.PermissionResolvedByAutoAccept {
		t.Fatalf("resolvedAfter = %+v, want 3rd resolution ByAutoAccept", resolvedAfter)
	}
}

func TestAntigravity_FullAccessRespectsSeatFloorAndRemoteGuard(t *testing.T) {
	t.Parallel()

	t.Run("seat floor denies never-allowed command even in full-access", func(t *testing.T) {
		t.Parallel()
		reg, r, _, n := seatRun(t, taskrunner.PermissionSettings{}, "-", false, SeatSpec{Floor: denyAllFloor("the steward seat has no shell")}, true)
		r.mu.Lock()
		r.provider = taskrunner.Provider(providers.IDAntigravity)
		r.perm.Mode = "full-access"
		r.mu.Unlock()
		d := runPermissionDecider{reg: reg, r: r}

		got, reason, err := d.DecideDetailedWithReason(context.Background(), "run Bash", bashDetail("rm -rf /"), allowDenyOptions)
		if err != nil || got != "deny-1" {
			t.Fatalf("DecideDetailedWithReason(full-access + seat floor) = (%q, %v), want (deny-1, nil)", got, err)
		}
		if !strings.HasPrefix(reason, "steward seat floor") {
			t.Fatalf("reason = %q, want steward seat floor prefix", reason)
		}
		_, resolved := permEvents(r)
		if len(resolved) != 1 || resolved[0].PermissionResolution != taskrunner.PermissionResolvedByPolicyDeny {
			t.Fatalf("resolved = %+v, want PermissionResolvedByPolicyDeny", resolved)
		}
		if pendingCount(r) != 0 || n.pending.Load() != 0 {
			t.Fatalf("pending = %d, notifications = %d, want 0", pendingCount(r), n.pending.Load())
		}
	})

	t.Run("remote-origin run does not auto-approve in full-access", func(t *testing.T) {
		t.Parallel()
		reg, r, runID, _ := policyRun(t, taskrunner.PermissionSettings{}, "-", false)
		r.mu.Lock()
		r.provider = taskrunner.Provider(providers.IDAntigravity)
		r.perm.Mode = "full-access"
		r.origin = store.ChatQueueSourceRemote
		r.mu.Unlock()
		d := runPermissionDecider{reg: reg, r: r}

		done := make(chan string, 1)
		go func() {
			opt, _ := d.DecideDetailed(context.Background(), "run Bash", bashDetail("ls"), allowDenyOptions)
			done <- opt
		}()
		deadline := time.Now().Add(3 * time.Second)
		for pendingCount(r) == 0 && time.Now().Before(deadline) {
			time.Sleep(10 * time.Millisecond)
		}
		if pendingCount(r) != 1 {
			t.Fatalf("remote-origin full-access pending = %d, want 1 (must not bypass human)", pendingCount(r))
		}
		r.mu.Lock()
		var reqID string
		for id := range r.pendingPermissions {
			reqID = id
		}
		r.mu.Unlock()
		if err := reg.RespondPermission(runID, reqID, "deny-1"); err != nil {
			t.Fatalf("RespondPermission() error = %v", err)
		}
		if got := <-done; got != "deny-1" {
			t.Fatalf("remote-origin answer = %q, want deny-1", got)
		}
	})
}

func TestAntigravity_ReportedModeKeepsUIAndPolicyInSync(t *testing.T) {
	t.Parallel()
	reg, r, runID, _ := policyRun(t, taskrunner.PermissionSettings{}, "-", false)
	r.mu.Lock()
	r.provider = taskrunner.Provider(providers.IDAntigravity)
	r.perm.Mode = "full-access"
	r.mu.Unlock()
	d := runPermissionDecider{reg: reg, r: r}

	// Mapped current_mode_update ("default" -> "full-access") keeps full-access active.
	reg.applyReportedMode(r, "full-access", false)
	if got := r.getPerm().Mode; got != "full-access" {
		t.Fatalf("Mode after mapped full-access report = %q, want full-access", got)
	}
	if opt, err := d.DecideDetailed(context.Background(), "run Bash", bashDetail("ls"), allowDenyOptions); err != nil || opt != "allow-1" {
		t.Fatalf("Decide(still full-access) = (%q, %v), want (allow-1, nil)", opt, err)
	}

	// Genuine agent switch to "plan" updates r.perm.Mode and stops auto-approving.
	reg.applyReportedMode(r, "plan", false)
	if got := r.getPerm().Mode; got != "plan" {
		t.Fatalf("Mode after plan report = %q, want plan", got)
	}
	done := make(chan string, 1)
	go func() {
		opt, _ := d.DecideDetailed(context.Background(), "run Bash", bashDetail("ls"), allowDenyOptions)
		done <- opt
	}()
	deadline := time.Now().Add(3 * time.Second)
	for pendingCount(r) == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if pendingCount(r) != 1 {
		t.Fatalf("after plan report, pending = %d, want 1 (UI and policy in sync)", pendingCount(r))
	}
	r.mu.Lock()
	var reqID string
	for id := range r.pendingPermissions {
		reqID = id
	}
	r.mu.Unlock()
	if err := reg.RespondPermission(runID, reqID, "deny-1"); err != nil {
		t.Fatalf("RespondPermission() error = %v", err)
	}
	if got := <-done; got != "deny-1" {
		t.Fatalf("answer after plan report = %q, want deny-1", got)
	}
}
