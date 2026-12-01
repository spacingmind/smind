package browser

import (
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

// DesktopRegistration is the daemon's record of the one desktop browser host
// (ADR-0061 section 3): the desktop app registers over its daemon connection,
// naming the port of its loopback proxy (the origin a page must never reach,
// see ProxyOriginDeny), and the registration ends when its connection does.
// The RPC that carries the registration arrives with the desktop driver;
// until then the registry stays empty and every call routes to the headless
// host.
type DesktopRegistration struct {
	mu      sync.Mutex
	port    int  // the desktop proxy port; 0 when no host is registered
	dropped bool // a host was registered and is now gone
}

// Register records the desktop host and the port of its proxy origin. A port
// outside 1..65535 is refused: the origin it would reserve is either unknown
// (0) or nonsense, and an unknown origin must not be half-reserved.
func (d *DesktopRegistration) Register(proxyPort int) error {
	if proxyPort < 1 || proxyPort > 65535 {
		return fmt.Errorf("browser: the desktop host registered an invalid proxy port %d", proxyPort)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.port = proxyPort
	d.dropped = false
	return nil
}

// ProxyPort is the desktop proxy origin's port (0: no host registered, or its
// port unknown: nothing is reserved).
func (d *DesktopRegistration) ProxyPort() int {
	if d == nil {
		return 0
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.port
}

// Drop ends the registration (the desktop app's connection is gone). The next
// call assigned to the desktop host fails closed instead of silently switching
// to the headless one.
func (d *DesktopRegistration) Drop() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.port != 0 {
		d.port = 0
		d.dropped = true
	}
}

// ErrDesktopHostGone is the plain error a call answers when the desktop host
// it was assigned to disconnected: no silent switch to the headless host.
var ErrDesktopHostGone = errors.New("browser: the desktop browser host disconnected during the call; start the desktop app again and retry")

// Assigned routes one call (SelectHost) through the registration. A
// registration that dropped makes the call that had been assigned to the
// desktop host fail closed: the error is the whole result and the headless
// launcher is never called for it (there is no silent switch of hosts, ADR-0061
// section 3). The failure is ONE call: routing is then evaluated afresh, and
// with no registration left every later call goes to the headless host. A
// remote daemon never fails this way: no call of its was ever assigned the
// desktop host, so a drop on its registration costs nothing.
func (d *DesktopRegistration) Assigned(daemonLocal, idle bool, goos string) (string, error) {
	if d == nil {
		return SelectHost(daemonLocal, false, idle, goos), nil
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.dropped {
		d.dropped = false
		if daemonLocal && idle && goos != "windows" {
			return "", ErrDesktopHostGone
		}
	}
	return SelectHost(daemonLocal, d.port != 0, idle, goos), nil
}
