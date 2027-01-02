package runs

import (
	"context"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/providers"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner"
)

func TestAntigravity_FullAccessRespectsRemoteGuard(t *testing.T) {
	t.Parallel()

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
