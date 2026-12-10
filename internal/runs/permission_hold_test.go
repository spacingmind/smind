package runs

import (
	"strings"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/taskrunner"
)

func waitHeld(t *testing.T, r *run) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		r.mu.Lock()
		for _, p := range r.pendingPermissions {
			if p.heldAt != nil {
				r.mu.Unlock()
				return
			}
		}
		r.mu.Unlock()
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("the request was never held")
}

// A request that reaches the timeout is held, not denied.
func TestAskTimeoutHoldsByDefault(t *testing.T) {
	t.Parallel()
	reg, r, _, _ := policyRun(t, taskrunner.PermissionSettings{}, "-", false)
	reg.SetPermissionTimeout(30 * time.Millisecond)
	out, _ := decideAsync(t, runPermissionDecider{reg: reg, r: r}, bashDetail("git ls-tree origin/develop"))
	waitHeld(t, r)
	time.Sleep(80 * time.Millisecond) // well past the timeout
	select {
	case got := <-out:
		t.Fatalf("a held ask was answered at the timeout: %q", got)
	default:
	}
	if pendingCount(r) != 1 {
		t.Fatal("the held request must stay pending")
	}
	if _, resolved := permEvents(r); len(resolved) != 0 {
		t.Fatalf("a held request has no resolution yet: %+v", resolved)
	}
}

func TestAskTimeoutDenyConfigRestoresOldBehavior(t *testing.T) {
	t.Parallel()
	reg, r, _, _ := policyRun(t, taskrunner.PermissionSettings{}, "-", false)
	reg.SetPermissionTimeout(30 * time.Millisecond)
	reg.SetHoldOnAskTimeout(false)
	out, _ := decideAsync(t, runPermissionDecider{reg: reg, r: r}, bashDetail("make build"))
	select {
	case got := <-out:
		if got != "deny-1" {
			t.Fatalf("got %q, want deny-1", got)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("deny mode must answer at the timeout")
	}
	if _, resolved := permEvents(r); len(resolved) != 1 || resolved[0].PermissionResolution != taskrunner.PermissionResolvedByTimeout {
		t.Fatalf("resolved = %+v", resolved)
	}
}

// A late approve resolves the held request as a human answer and the run goes on.
func TestHeldAskApprovedLateRunContinues(t *testing.T) {
	t.Parallel()
	reg, r, runID, _ := policyRun(t, taskrunner.PermissionSettings{}, "-", false)
	reg.SetPermissionTimeout(30 * time.Millisecond)
	out, reqID := decideAsync(t, runPermissionDecider{reg: reg, r: r}, bashDetail("git push origin x"))
	waitHeld(t, r)
	if err := reg.RespondPermission(runID, reqID, "allow-1"); err != nil {
		t.Fatalf("late approve: %v", err)
	}
	select {
	case got := <-out:
		if got != "allow-1" {
			t.Fatalf("got %q, want allow-1", got)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("the run stayed blocked after the late approve")
	}
	_, resolved := permEvents(r)
	if len(resolved) != 1 || resolved[0].PermissionResolution != taskrunner.PermissionResolvedByHuman {
		t.Fatalf("resolved = %+v; want one human resolution", resolved)
	}
}

func TestHeldAskDeniedLateRunContinues(t *testing.T) {
	t.Parallel()
	reg, r, runID, _ := policyRun(t, taskrunner.PermissionSettings{}, "-", false)
	reg.SetPermissionTimeout(30 * time.Millisecond)
	out, reqID := decideAsync(t, runPermissionDecider{reg: reg, r: r}, bashDetail("git push origin x"))
	waitHeld(t, r)
	if err := reg.RespondPermission(runID, reqID, "deny-1"); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-out:
		if got != "deny-1" {
			t.Fatalf("late deny = %q", got)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("late deny left the decider blocked")
	}
	_, resolved := permEvents(r)
	if len(resolved) != 1 || resolved[0].PermissionResolution != taskrunner.PermissionResolvedByHuman {
		t.Fatalf("late deny resolutions = %+v", resolved)
	}
}

// A held run is visible: the run status says so and `task runs` words it.
func TestHeldRunVisibleInRunsAndChildEvent(t *testing.T) {
	t.Parallel()
	reg, r, runID, _ := policyRun(t, taskrunner.PermissionSettings{}, "-", false)
	reg.SetPermissionTimeout(30 * time.Millisecond)
	decideAsync(t, runPermissionDecider{reg: reg, r: r}, bashDetail("ls"))
	waitHeld(t, r)
	st, err := reg.State(runID)
	if err != nil {
		t.Fatal(err)
	}
	if !st.PermissionHeld || !st.PendingPermission || st.ExpiredPermissions != 1 {
		t.Fatalf("status = held %v pending %v expired %d", st.PermissionHeld, st.PendingPermission, st.ExpiredPermissions)
	}
	r.mu.Lock()
	var note string
	for _, e := range r.history {
		if e.Type == taskrunner.EventTypeSessionNote {
			note = e.Text
		}
	}
	r.mu.Unlock()
	if !strings.Contains(note, "held") || !strings.Contains(note, "Human") {
		t.Fatalf("the timeline note does not say the ask is held: %q", note)
	}
}

func TestHeldAskNotifiesParent(t *testing.T) {
	e := newNotifyEnv(t)
	e.reg.SetNotifyDebounce(time.Hour)
	r := &run{id: "held-child", taskID: e.child.ID, status: StatusRunning,
		pendingPermissions: map[string]*pendingPermission{"p": {}}}
	d := runPermissionDecider{reg: e.reg, r: r}
	d.hold("p", "git ls-tree origin/develop")
	items := e.events(t, e.parentChat.ID)
	if len(items) != 1 || !strings.Contains(items[0].Prompt, "waiting on the Human: permission held") {
		t.Fatalf("parent hold notification = %+v", items)
	}
	// The same hold notice cannot wake the parent twice.
	d.hold("p", "git ls-tree origin/develop")
	if items := e.events(t, e.parentChat.ID); len(items) != 1 {
		t.Fatalf("duplicate hold notices: %+v", items)
	}
	if len(r.pendingPermissions) != 1 {
		t.Fatal("notifying the parent must not resolve the permission")
	}
}
