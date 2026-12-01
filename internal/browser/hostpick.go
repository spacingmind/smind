package browser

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
