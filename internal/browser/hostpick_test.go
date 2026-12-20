package browser

import (
	"context"
	"strings"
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

func Test_preview_disconnect_fails_current_action(t *testing.T) {
	d := &DesktopRegistration{}
	for _, bad := range []struct {
		port  int
		local bool
		os    string
	}{{0, true, "darwin"}, {47123, false, "linux"}, {47123, true, "windows"}} {
		if d.Register(bad.port, bad.local, bad.os) == nil {
			t.Fatal("unsupported registration accepted")
		}
	}
	if err := d.Register(47123, true, "darwin"); err != nil {
		t.Fatal(err)
	}
	entered := make(chan struct{})
	headless := make(chan struct{}, 2)
	b := NewBroker(BrokerConfig{Desktop: d, Session: func(ctx context.Context, run Run) (*Session, error) {
		if run.Host == HostHeadless {
			headless <- struct{}{}
			return nil, context.Canceled
		}
		close(entered)
		<-ctx.Done()
		return nil, ctx.Err()
	}})
	call := func(id string, ws int64) Result {
		return b.Call(context.Background(), Run{ID: id, WorkspaceID: ws}, "browser_tabs", nil)
	}
	done := make(chan Result, 1)
	go func() { done <- call("one", 1) }()
	<-entered
	call("busy", 2)
	if len(headless) != 1 {
		t.Fatal("busy host must route another workspace to headless")
	}
	d.Drop()
	if err := d.Register(47124, true, "darwin"); err != nil {
		t.Fatal(err)
	}
	res := <-done
	if !res.IsError || !strings.Contains(text(res), "desktop browser host disconnected") || len(headless) != 1 {
		t.Fatalf("in-flight call replayed or wrong result: %+v", res)
	}
	d.Drop()
	call("after", 1)
	if len(headless) != 2 {
		t.Fatal("idle disconnect poisoned next call")
	}
}
