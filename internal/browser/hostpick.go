package browser

import (
	"context"
	"errors"
	"fmt"
	"sync"
)

// Host selection (ADR-0061 section 3). Two hosts execute the same tool
// contract: the desktop child webview (the person watches what the agent
// does) and the headless browser on the daemon, which stays the fallback and
// the only host for a remote daemon or a daemon with no desktop attached.

// The two hosts a browser call may be assigned to.
const (
	HostDesktop  = "desktop"
	HostHeadless = "headless"
)

// SelectHost routes one browser call. The desktop host is chosen only when
// ALL hold:
//
//   - the daemon is LOCAL to the desktop app. A "localhost" the agent names
//     means the DAEMON's machine (that is where its dev server runs), so a
//     desktop host on another machine would browse the wrong localhost;
//   - a desktop host is registered with the daemon (its webview exists);
//   - that host is idle (it executes one call at a time);
//   - the daemon is not on Windows, where the browser is not offered at all
//     (ADR-0061 amendment 9: the hub keeps refusing there).
//
// Every other case is the headless host on the daemon's own machine.
func SelectHost(daemonLocal, registered, idle bool, goos string) string {
	if daemonLocal && registered && idle && goos != "windows" {
		return HostDesktop
	}
	return HostHeadless
}

// DesktopRegistration owns one local host. Registration and the busy slot
// share a lock so a disconnect always targets exactly the assigned action.
type DesktopRegistration struct {
	mu     sync.Mutex
	port   int
	active *desktopAction
}

type desktopAction struct {
	cancel context.CancelCauseFunc
	ctx    context.Context
}

var ErrDesktopHostGone = errors.New("browser: the desktop browser host disconnected during the call; start the desktop app again and retry")

// Register requires locality established by the connection owner, never by
// an agent or by an address in the page. Do not replace a live connection.
func (d *DesktopRegistration) Register(proxyPort int, local bool, goos string) error {
	if proxyPort < 1 || proxyPort > 65535 {
		return fmt.Errorf("browser: invalid desktop proxy port %d", proxyPort)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if SelectHost(local, true, d.port == 0, goos) != HostDesktop {
		return errors.New("browser: desktop host is not local, supported and idle")
	}
	d.port = proxyPort
	return nil
}

func (d *DesktopRegistration) ProxyPort() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.port
}

func (d *DesktopRegistration) Drop() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.port = 0
	if d.active != nil {
		d.active.cancel(ErrDesktopHostGone)
		d.active = nil
	}
}

// acquire returns nil for headless. Only the caller that acquired this
// action can release it, even across a rapid disconnect and reconnect.
func (d *DesktopRegistration) acquire(ctx context.Context) *desktopAction {
	if d == nil {
		return nil
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.port == 0 || d.active != nil {
		return nil
	}
	ctx, cancel := context.WithCancelCause(ctx)
	d.active = &desktopAction{ctx: ctx, cancel: cancel}
	return d.active
}

func (d *DesktopRegistration) finish(a *desktopAction) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.active == a {
		d.active = nil
	}
	defer a.cancel(nil)
	return context.Cause(a.ctx)
}
