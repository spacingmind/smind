package browser

import "testing"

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
