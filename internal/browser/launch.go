package browser

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// LaunchOpts describes one headless browser process.
type LaunchOpts struct {
	// ProfileRoot is the directory a fresh user-data-dir is made under; ""
	// uses the system temp dir for ephemeral launches only.
	ProfileRoot string
	// Workspace and Persistent name the workspace whose durable profile this
	// session uses (ADR-0061 section 4): with Persistent set, one directory
	// per workspace under ProfileRoot, KEPT on close (a login the human
	// asked to keep survives the session, and is never shared with another
	// workspace -- the directory is named by Workspace, a plain id). Without
	// it every session gets a fresh temp dir, removed on close.
	Workspace  string
	Persistent bool
	// AllowHosts are the exact hosts the person added (each is validated with
	// NormalizeAllowHost). The proxy is the enforcement point; the browser's
	// host-resolver rules built from this list are a residual defence: under a
	// proxy the browser does not resolve page names itself.
	AllowHosts []string
	// ProxyAddr is the loopback host:port of the enforcing proxy (StartProxy).
	// It is required: a browser is never launched with a direct network path.
	ProxyAddr string
	// HeapMB caps the JS heap of every renderer (0 uses a safe default).
	HeapMB int
}

// Instance is a running browser reachable over the DevTools protocol.
type Instance interface {
	// Conn is the DevTools pipe pair: there is no TCP port for another local
	// process to attach to.
	Conn() io.ReadWriteCloser
	// Close kills the whole browser process tree and removes an ephemeral
	// profile. It is idempotent.
	Close() error
}

// Launcher starts a browser. The real one drives a system Chromium; tests use
// fakes, so no unit test needs a browser.
type Launcher interface {
	Launch(ctx context.Context, o LaunchOpts) (Instance, error)
}

const defaultHeapMB = 512

// buildArgs is the pinned command line. There is deliberately no
// --no-sandbox and no remote-allow-origins, and no way to launch without the
// proxy: every connection (WebSocket included) goes through the policy.
func buildArgs(profileDir string, o LaunchOpts) ([]string, error) {
	host, port, err := net.SplitHostPort(o.ProxyAddr)
	pn, perr := strconv.Atoi(port)
	if err != nil || (host != "127.0.0.1" && host != "::1") || perr != nil || pn < 1 || pn > 65535 {
		return nil, fmt.Errorf("browser: the proxy address %q must be a loopback host:port", o.ProxyAddr)
	}
	heap := o.HeapMB
	if heap <= 0 {
		heap = defaultHeapMB
	}
	rules := []string{"MAP * ~NOTFOUND", "EXCLUDE localhost", "EXCLUDE *.localhost", "EXCLUDE 127.0.0.1", "EXCLUDE [::1]"}
	for _, h := range o.AllowHosts {
		n, err := NormalizeAllowHost(h) // never a comma, space or wildcard in a rule
		if err != nil {
			return nil, err
		}
		rules = append(rules, "EXCLUDE "+n)
	}
	return []string{
		"--headless=new",
		"--remote-debugging-pipe",
		"--user-data-dir=" + profileDir,
		"--host-resolver-rules=" + strings.Join(rules, ", "),
		"--js-flags=--max-old-space-size=" + strconv.Itoa(heap),
		"--proxy-server=http://" + net.JoinHostPort(host, port), // brackets for IPv6
		// Exactly "<-loopback>": it removes the browser's implicit bypass of
		// localhost, 127.0.0.1 and [::1] and adds nothing. An empty list leaves
		// loopback direct (measured), which would skip the policy.
		"--proxy-bypass-list=<-loopback>",
		"--disable-quic", // defence in depth: WebTransport is already refused under a proxy
		"--use-mock-keychain",
		"--password-store=basic",
		"--force-webrtc-ip-handling-policy=disable_non_proxied_udp",
		"--no-first-run",
		"--no-default-browser-check",
		"--disable-extensions",
		"--disable-sync",
		"--disable-background-networking",
		"--disable-component-update",
		"--disable-default-apps",
		"--disable-breakpad",
		"--disable-client-side-phishing-detection",
		"--disable-domain-reliability",
		"--metrics-recording-only",
		"--no-pings",
		// Quiet the browser's own background traffic (time sync, optimization
		// hints, account and update services, the pre-connect to the default search
		// engine: measured on Chrome 158, where it was the www.google.com request at
		// start-up). The proxy refuses whatever remains and Session.refused keeps it
		// from the agent unless a page asked for that target (pageinit.go).
		"--disable-features=NetworkTimeServiceQuerying,OptimizationHints,OptimizationGuideModelDownloading,Translate,MediaRouter,AutofillServerCommunication,GCM,PrivacySandboxSettings4,PreconnectToSearch",
		"--mute-audio",
		"about:blank",
	}, nil
}

// ChromeLauncher launches a system Chrome, Chromium or Edge.
type ChromeLauncher struct {
	Path string // from DetectChrome
}

type chromeInstance struct {
	conn       io.ReadWriteCloser
	cmd        *exec.Cmd
	kill       func()
	profileDir string
	// keepProfile: a persistent per-workspace profile is NOT removed on close
	// (ADR-0061 section 4); every ephemeral one is.
	keepProfile bool
	once        sync.Once
	exited      chan struct{}
}

func (i *chromeInstance) Conn() io.ReadWriteCloser { return i.conn }

// Close kills the whole process tree (always, even if the leader already
// exited: its children may not have) and removes an ephemeral profile. A
// persistent per-workspace profile is kept. Idempotent.
func (i *chromeInstance) Close() error {
	i.once.Do(func() {
		i.kill() // kill first: a wedged browser must not be able to hold Close on its pipe
		_ = i.conn.Close()
		select {
		case <-i.exited:
		case <-time.After(5 * time.Second):
		}
		if i.keepProfile {
			return // the workspace's durable profile outlives this session
		}
		for n := 0; n < 20; n++ { // files can stay busy for a moment after the kill
			if err := os.RemoveAll(i.profileDir); err == nil {
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
	})
	return nil
}

const ownerFile = ".smind-owner"

// profilePrefix names a session's fresh ephemeral user-data-dir.
const profilePrefix = "smind-browser-"

// persistentPrefix names the per-workspace durable profile directories. It is
// deliberately NOT the ephemeral prefix, so SweepStaleProfiles never removes
// one: a durable profile has no owner process by design, it is kept.
const persistentPrefix = "profile-ws-"

// profileDir decides and creates the directory one launch uses, and whether
// the session keeps it on close: a fresh temp dir (removed on Close) for an
// ephemeral session, or the workspace's own durable directory for a
// persistent one. Two workspaces never share a directory: it is named by the
// workspace id, which must be one plain name.
func profileDir(o LaunchOpts) (dir string, keep bool, err error) {
	if o.ProfileRoot != "" {
		if err := os.MkdirAll(o.ProfileRoot, 0o700); err != nil {
			return "", false, fmt.Errorf("browser: profile root: %w", err)
		}
	}
	if !o.Persistent {
		d, merr := os.MkdirTemp(o.ProfileRoot, profilePrefix)
		if merr != nil {
			return "", false, fmt.Errorf("browser: profile dir: %w", merr)
		}
		return d, false, nil
	}
	if o.ProfileRoot == "" || o.Workspace == "" || strings.ContainsAny(o.Workspace, "/\\") || strings.Contains(o.Workspace, "..") {
		return "", false, fmt.Errorf("browser: a persistent profile needs one plain workspace id, not %q", o.Workspace)
	}
	d := filepath.Join(o.ProfileRoot, persistentPrefix+o.Workspace)
	if merr := os.MkdirAll(d, 0o700); merr != nil {
		return "", false, fmt.Errorf("browser: profile dir: %w", merr)
	}
	info, err := os.Lstat(d)
	if err != nil || !info.IsDir() {
		return "", false, errors.New("browser: persistent profile must be a private directory")
	}
	return d, true, nil
}

// ClearPersistentProfile removes only the named workspace profile after session shutdown.
func ClearPersistentProfile(root string, workspaceID int64) error {
	if root == "" || workspaceID <= 0 {
		return errors.New("browser: missing profile root or workspace")
	}
	return os.RemoveAll(filepath.Join(root, fmt.Sprintf("%s%d", persistentPrefix, workspaceID)))
}

var sweepOnce sync.Map // profile root -> *sync.Once

// Launch starts the browser. Readiness is the first protocol call: a browser
// that dies early closes its pipe and that call fails.
func (l ChromeLauncher) Launch(ctx context.Context, o LaunchOpts) (Instance, error) {
	if l.Path == "" {
		return nil, &UnavailableError{InstallStep: installStep("")}
	}
	once, _ := sweepOnce.LoadOrStore(o.ProfileRoot, &sync.Once{})
	once.(*sync.Once).Do(func() { SweepStaleProfiles(o.ProfileRoot) })
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	// The profile directory (a fresh one per session, removed on Close; or
	// the workspace's durable one, kept: see profileDir).
	dir, keep, err := profileDir(o)
	if err != nil {
		return nil, err
	}
	if !keep {
		if err := ownerWriter(dir); err != nil {
			_ = os.RemoveAll(dir)
			return nil, fmt.Errorf("browser: profile owner file: %w", err)
		}
	}
	args, err := buildArgs(dir, o)
	if err != nil {
		if !keep {
			_ = os.RemoveAll(dir)
		}
		return nil, err
	}
	cmd := exec.Command(l.Path, args...)
	cmd.Env = browserEnv(os.Environ())
	conn, kill, err := startBrowser(cmd)
	if err != nil {
		if !keep {
			_ = os.RemoveAll(dir)
		}
		return nil, fmt.Errorf("browser: start %s: %w", filepath.Base(l.Path), err)
	}
	inst := &chromeInstance{conn: conn, cmd: cmd, kill: kill, profileDir: dir, keepProfile: keep, exited: make(chan struct{})}
	go func() { _ = cmd.Wait(); close(inst.exited) }()
	return inst, nil
}

// staleAfter is how old a profile dir with no readable owner must be before a
// sweep removes it (a dir being created has no owner for a moment).
const staleAfter = time.Minute

// ownerWriter is writeOwner; a var so a test can make it fail.
var ownerWriter = writeOwner

// writeOwner records who owns a profile dir, atomically (write + rename), so a
// concurrent sweep never reads a half-written file.
func writeOwner(dir string) error {
	tmp := filepath.Join(dir, ownerFile+".tmp")
	body := fmt.Sprintf("%d %d", os.Getpid(), time.Now().UnixNano())
	if err := os.WriteFile(tmp, []byte(body), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(dir, ownerFile))
}

// SweepStaleProfiles removes profile directories left by a daemon that died
// without closing its sessions: those whose owner process is gone, or that
// have no readable owner and are older than a minute.
func SweepStaleProfiles(root string) {
	sweepStale(root, time.Now())
}

func sweepStale(root string, now time.Time) {
	if root == "" {
		root = os.TempDir()
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return
	}
	for _, e := range entries {
		if !e.IsDir() || !strings.HasPrefix(e.Name(), profilePrefix) {
			continue
		}
		dir := filepath.Join(root, e.Name())
		b, err := os.ReadFile(filepath.Join(dir, ownerFile))
		fields := strings.Fields(string(b))
		var pid int
		var perr error = os.ErrInvalid
		if err == nil && len(fields) > 0 {
			pid, perr = strconv.Atoi(fields[0])
		}
		if perr == nil {
			if pid == os.Getpid() || processAlive(pid) {
				continue
			}
			_ = os.RemoveAll(dir)
			continue
		}
		// No readable owner: only old dirs are stale, a new one is being created.
		if st, serr := os.Stat(dir); serr == nil && now.Sub(st.ModTime()) < staleAfter {
			continue
		}
		_ = os.RemoveAll(dir)
	}
}

// browserEnv passes the browser only what it needs, never the daemon's
// secrets and tokens.
func browserEnv(env []string) []string {
	keep := map[string]bool{"PATH": true, "HOME": true, "TMPDIR": true, "TEMP": true, "TMP": true, "LANG": true, "LC_ALL": true,
		"DISPLAY": true, "XDG_RUNTIME_DIR": true, "SYSTEMROOT": true, "USERPROFILE": true, "LOCALAPPDATA": true, "APPDATA": true}
	var out []string
	for _, kv := range env {
		if k, _, ok := strings.Cut(kv, "="); ok && keep[strings.ToUpper(k)] {
			out = append(out, kv)
		}
	}
	return out
}
