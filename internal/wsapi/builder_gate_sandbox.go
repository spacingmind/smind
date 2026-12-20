package wsapi

// builder_gate_sandbox.go -- the OS confinement of a builder gate run
// (#1431 AC6). The gate command already runs with a scrubbed environment
// (no tokens, no ssh agent, a throwaway HOME, no credential helper); on top
// of that, where the host has an OS sandbox, the command runs inside one
// that hides the daemon home (~/.smind, except the task's own worktree) and
// the user's ssh keys and gh credentials, so it can neither read nor change
// daemon state and has nothing to push with:
//
//   - macOS: /usr/bin/sandbox-exec with a seatbelt profile;
//   - Linux: bubblewrap (bwrap), when it is installed and can create a
//     namespace on this host, with tmpfs over the hidden paths;
//   - anything else: no OS sandbox; the gate result says so.
//
// After the run the gate checks the worktree is still exactly the candidate,
// so a command that commits, merges or checks out something else fails.

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

// Sandbox kinds a gate run can report.
const (
	gateSandboxSeatbelt = "macos-seatbelt"
	gateSandboxBwrap    = "linux-bwrap"
	gateSandboxNone     = "none"
)

// Test seams.
var (
	gateGOOS           = runtime.GOOS
	gateSandboxExec    = "/usr/bin/sandbox-exec"
	gateBwrapLookPath  = func() (string, error) { return exec.LookPath("bwrap") }
	gateBwrapUsable    = bwrapUsable
	gateBwrapProbeOnce sync.Once
	gateBwrapProbeOK   bool
)

// gateHidden is the set of paths a gate command must not see: the daemon
// home and the user's push credentials. realHome is the user's real home
// (the gate's own HOME is a temp dir). Paths are resolved through symlinks
// (seatbelt matches real paths); a path that does not exist is dropped,
// except smindHome, which is always hidden.
func gateHidden(smindHome, realHome string) []string {
	out := []string{canonGatePath(smindHome)}
	if realHome != "" {
		for _, p := range []string{".ssh", filepath.Join(".config", "gh"), ".git-credentials", ".netrc"} {
			full := filepath.Join(realHome, p)
			if _, err := os.Lstat(full); err == nil {
				out = append(out, canonGatePath(full))
			}
		}
	}
	return out
}

// canonGatePath resolves symlinks where it can (macOS /var is /private/var).
func canonGatePath(p string) string {
	p = filepath.Clean(p)
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return p
}

// seatbeltQuote quotes a path for a seatbelt profile string literal.
func seatbeltQuote(p string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(p) + `"`
}

// seatbeltProfile allows everything except reading the contents of, or
// writing, the hidden paths; the worktree is allowed back (it may live under
// the daemon home). Metadata reads stay allowed so path lookups and getcwd
// through ~/.smind to the worktree still work. Match the denied operation
// exactly. On macOS 27 a later file-read* rule does not override a specific
// file-read-data denial for a nested worktree.
func seatbeltProfile(hidden []string, worktree string) string {
	var b strings.Builder
	b.WriteString("(version 1)(allow default)")
	for _, h := range hidden {
		b.WriteString("(deny file-read-data file-write* (subpath " + seatbeltQuote(h) + "))")
	}
	b.WriteString("(allow file-read-data file-write* (subpath " + seatbeltQuote(canonGatePath(worktree)) + "))")
	return b.String()
}

// bwrapArgs bind-mounts the whole filesystem, puts an empty tmpfs over each
// hidden directory (a hidden file gets /dev/null), and binds the worktree
// back when it sits under a hidden directory.
func bwrapArgs(bwrap string, hidden []string, worktree string) []string {
	args := []string{bwrap, "--dev-bind", "/", "/", "--die-with-parent"}
	wt := canonGatePath(worktree)
	under := false
	for _, h := range hidden {
		if info, err := os.Stat(h); err == nil && !info.IsDir() {
			args = append(args, "--ro-bind", "/dev/null", h)
			continue
		}
		args = append(args, "--tmpfs", h)
		if wt == h || strings.HasPrefix(wt, h+string(filepath.Separator)) {
			under = true
		}
	}
	if under {
		args = append(args, "--bind", wt, wt)
	}
	return append(args, "--")
}

// bwrapUsable reports whether bwrap can create its namespaces here (it
// cannot where unprivileged user namespaces are off). Probed once.
func bwrapUsable(bwrap string) bool {
	gateBwrapProbeOnce.Do(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		gateBwrapProbeOK = exec.CommandContext(ctx, bwrap, "--dev-bind", "/", "/", "--", "/bin/true").Run() == nil
	})
	return gateBwrapProbeOK
}

// gateConfine returns the argv that runs `sh -c command` confined, and the
// sandbox kind used.
func gateConfine(command, worktree, smindHome, realHome string) ([]string, string) {
	shell := []string{"sh", "-c", command}
	hidden := gateHidden(smindHome, realHome)
	switch gateGOOS {
	case "darwin":
		if info, err := os.Stat(gateSandboxExec); err == nil && info.Mode().IsRegular() {
			return append([]string{gateSandboxExec, "-p", seatbeltProfile(hidden, worktree)}, shell...), gateSandboxSeatbelt
		}
	case "linux":
		if bwrap, err := gateBwrapLookPath(); err == nil && gateBwrapUsable(bwrap) {
			return append(bwrapArgs(bwrap, hidden, worktree), shell...), gateSandboxBwrap
		}
	}
	return shell, gateSandboxNone
}

// gateSandboxNote is the line a gate result ends with, so the handoff and
// the validator see how the command was confined.
func gateSandboxNote(kind string) string {
	if kind == gateSandboxNone {
		return "[builder gate: no OS sandbox on this host; the command ran with a scrubbed environment only]"
	}
	return "[builder gate: ran inside the " + kind + " sandbox; the daemon home and push credentials were hidden]"
}
