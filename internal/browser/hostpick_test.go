package browser

import (
	"errors"
	"testing"
)

// The desktop host is used only for a local, registered, idle daemon that is
// not on Windows; everything else, a remote daemon above all, routes to the
// headless host on the daemon's machine (ADR-0061 section 3, AC17).
func Test_remote_daemon_never_uses_desktop_host(t *testing.T) {
	for _, goos := range []string{"darwin", "linux", "windows"} {
		// A remote daemon never takes the desktop branch, whatever it
		// registered: a "localhost" the agent names is the daemon's machine.
		if got := SelectHost(false, true, true, goos); got != HostHeadless {
			t.Errorf("remote daemon on %s: host %q, want %q", goos, got, HostHeadless)
		}
		// No host registered, or one busy with another call: headless.
		if got := SelectHost(true, false, true, "darwin"); got != HostHeadless {
			t.Errorf("no registered host: host %q, want %q", got, HostHeadless)
		}
		if got := SelectHost(true, true, false, "darwin"); got != HostHeadless {
			t.Errorf("busy host: host %q, want %q", got, HostHeadless)
		}
	}
	// Windows never gets the desktop host, even when everything else holds
	// (the browser is not offered there: ADR-0061 amendment 9).
	if got := SelectHost(true, true, true, "windows"); got != HostHeadless {
		t.Errorf("windows: host %q, want %q", got, HostHeadless)
	}
	// The one positive case: a local daemon, a registered and idle host.
	for _, goos := range []string{"darwin", "linux"} {
		if got := SelectHost(true, true, true, goos); got != HostDesktop {
			t.Errorf("local registered idle daemon on %s: host %q, want %q", goos, got, HostDesktop)
		}
	}
}

// A call assigned to the desktop host fails when that host disconnects: the
// error is the whole result, the headless launcher is never called for it, and
// routing is then evaluated afresh (no registration: headless). A remote
// daemon never fails this way: none of its calls was ever assigned the
// desktop host (AC17, ADR-0061 section 3).
func Test_desktop_host_disconnect_fails_the_call(t *testing.T) {
	d := &DesktopRegistration{}
	if err := d.Register(47123); err != nil {
		t.Fatal(err)
	}
	// A call while the host is connected is assigned to it.
	if host, err := d.Assigned(true, true, "darwin"); err != nil || host != HostDesktop {
		t.Fatalf("assigned %q, %v; want %q", host, err, HostDesktop)
	}
	// The host goes away mid-call: the call fails closed.
	d.Drop()
	if host, err := d.Assigned(true, true, "darwin"); !errors.Is(err, ErrDesktopHostGone) || host != "" {
		t.Fatalf("the call assigned to the desktop host must fail closed: host %q, err %v", host, err)
	}
	// Exactly that one call: afterwards routing is evaluated afresh, and with
	// no registration left the headless host takes every call.
	if host, err := d.Assigned(true, true, "darwin"); err != nil || host != HostHeadless {
		t.Fatalf("after the failure: host %q, %v; want %q", host, err, HostHeadless)
	}
	// A drop only fails a call that was assigned the desktop host: a remote
	// daemon (or Windows) never takes that branch, so a drop costs nothing.
	if err := d.Register(47123); err != nil {
		t.Fatal(err)
	}
	d.Drop()
	if host, err := d.Assigned(false, true, "darwin"); err != nil || host != HostHeadless {
		t.Fatalf("remote daemon after a drop: host %q, %v; want %q, no error", host, err, HostHeadless)
	}
	// An invalid port is refused: the proxy origin is either known or absent,
	// never half-reserved.
	if err := (&DesktopRegistration{}).Register(0); err == nil {
		t.Error("port 0 (unknown origin) must not register")
	}
}
