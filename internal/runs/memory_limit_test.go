package runs

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/memscope"
	"github.com/spacingmind/smind/internal/runs/failure"
	"github.com/spacingmind/smind/internal/taskrunner"
)

// fakeScopeHost is a Linux host whose systemd is a stand-in: "systemd-run"
// is a script that records the unit it was asked for and then runs the
// command after "--" (as `systemd-run --scope` does), and "systemctl"
// reports every recorded unit as killed at its cap. Nothing touches the real
// machine's cgroups or user manager.
type fakeScopeHost struct {
	dir string

	mu    sync.Mutex
	reset []string
}

func newFakeScopeHost(t *testing.T) *fakeScopeHost {
	t.Helper()
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh")
	}
	h := &fakeScopeHost{dir: t.TempDir()}
	script := "#!" + sh + "\n" +
		"for a in \"$@\"; do case \"$a\" in --unit=*) echo \"${a#--unit=}\" >> \"$0.units\";; esac; done\n" +
		"echo \"$*\" >> \"$0.argv\"\n" +
		"while [ \"$1\" != -- ]; do shift; done\nshift\nexec \"$@\"\n"
	if err := os.WriteFile(h.systemdRun(), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return h
}

func (h *fakeScopeHost) systemdRun() string { return filepath.Join(h.dir, "systemd-run") }

func (h *fakeScopeHost) recorded(t *testing.T, suffix string) []string {
	t.Helper()
	b, err := os.ReadFile(h.systemdRun() + suffix)
	if err != nil {
		return nil
	}
	return strings.Fields(strings.TrimSpace(string(b)))
}

func (h *fakeScopeHost) host() memscope.Host {
	const cg = "/user.slice/user-1000.slice/user@1000.service"
	return memscope.Host{
		GOOS: "linux",
		LookPath: func(name string) (string, error) {
			switch name {
			case "systemd-run":
				return h.systemdRun(), nil
			case "systemctl", "env":
				return "/usr/bin/" + name, nil // only ever passed to Run below
			}
			return "", exec.ErrNotFound
		},
		ReadFile: func(p string) ([]byte, error) {
			if p == "/sys/fs/cgroup/cgroup.controllers" || p == "/sys/fs/cgroup"+cg+"/cgroup.controllers" {
				return []byte("cpu io memory pids\n"), nil
			}
			return nil, fs.ErrNotExist
		},
		Getenv: func(string) string { return "" },
		Run: func(_ context.Context, _ string, args ...string) (string, error) {
			switch {
			case len(args) > 2 && args[1] == "show" && args[2] == "--property=ControlGroup":
				return cg + "\n", nil
			case len(args) > 1 && args[1] == "list-units":
				b, _ := os.ReadFile(h.systemdRun() + ".units")
				var out strings.Builder
				for _, u := range strings.Fields(string(b)) {
					out.WriteString(u + " loaded failed failed Scope\n")
				}
				return out.String(), nil
			case len(args) > 1 && args[1] == "show":
				return "ActiveState=failed\nResult=oom-kill\n", nil
			case len(args) > 1 && args[1] == "reset-failed":
				h.mu.Lock()
				h.reset = append(h.reset, args[2])
				h.mu.Unlock()
				return "", nil
			}
			return "", errors.New("unexpected systemctl call")
		},
	}
}

// TestFailureClass_MemoryLimitKilled (#1141): a capped run whose own scope
// the kernel killed at its memory cap ends as an error of class
// memory_limit, with the raise-the-cap action, persisted and shown on the
// run like any other failure class; its failed scope is cleared.
func TestFailureClass_MemoryLimitKilled(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("memory caps are Linux-only; the stand-in systemd-run is a shell script")
	}
	h := newFakeScopeHost(t)
	var logs []string
	var logMu sync.Mutex
	scopes := memscope.NewOn(memscope.Limits{MemoryMax: "512M", SwapMax: "0"}, h.host(), func(format string, args ...any) {
		logMu.Lock()
		defer logMu.Unlock()
		logs = append(logs, format)
	})

	wm, st := newTestWorkspaceManager(t)
	task := newTestTask(t, wm, "plain-error")
	reg := newTestRegistry(t, st)
	runner := taskrunner.New(wm,
		taskrunner.WithSessionStore(taskrunner.NewChatSessionStore(st)),
		taskrunner.WithACPCommand(taskrunner.ProviderGLM, []string{fakeACPAgentPath}),
		taskrunner.WithMemoryScopes(scopes))
	reg.SetStarter(wm, runner)
	id, err := reg.Start(context.Background(), wm, runner, task.ID, 0, taskrunner.ProviderGLM, "go", taskrunner.PermissionSettings{}, "")
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	got := waitForStatus(t, reg, id, StatusError, 10*time.Second)

	argv := strings.Join(h.recorded(t, ".argv"), " ")
	for _, want := range []string{"--user", "--scope", "--property=MemoryMax=512M", "--property=MemorySwapMax=0", "-- " + fakeACPAgentPath} {
		if !strings.Contains(argv, want) {
			t.Fatalf("the agent was not started in a capped scope: systemd-run got %q, missing %q", argv, want)
		}
	}
	units := h.recorded(t, ".units")
	if len(units) != 1 {
		t.Fatalf("units = %q; want the run's one scope", units)
	}

	if got.FailureKind != failure.KindMemoryLimit {
		t.Fatalf("FailureKind = %q, want memory_limit (err %q)", got.FailureKind, got.Err)
	}
	if !strings.Contains(got.Err, "memory limit (MemoryMax=512M MemorySwapMax=0)") || !strings.Contains(got.Err, "rpc error -32603") {
		t.Fatalf("Err = %q; want the cap named and the agent's own error kept", got.Err)
	}
	if a := got.FailureAction; a == nil || a.Kind != failure.ActionRaiseMemoryLimit || a.Summary != failure.Describe(failure.KindMemoryLimit) {
		t.Fatalf("FailureAction = %+v; want raise_memory_limit with the class's sentence", a)
	}
	if got.Disposition != "" {
		t.Fatalf("Disposition = %q; a run killed at its cap is not offered a plain continue", got.Disposition)
	}
	row, err := st.GetRun(id)
	if err != nil || row.FailureKind != failure.KindMemoryLimit {
		t.Fatalf("persisted failure kind = %q (%v)", row.FailureKind, err)
	}
	h.mu.Lock()
	reset := append([]string(nil), h.reset...)
	h.mu.Unlock()
	if len(reset) != 1 || reset[0] != units[0] {
		t.Fatalf("reset-failed = %q; want the run's failed scope %q cleared", reset, units[0])
	}
	logMu.Lock()
	defer logMu.Unlock()
	if len(logs) != 1 || !strings.Contains(logs[0], "memory caps on") {
		t.Fatalf("logs = %q; want one 'memory caps on' line", logs)
	}
}

// TestFailureClass_UncappedRunKeepsItsClass: the same failing run without a
// cap is not a memory_limit.
func TestFailureClass_UncappedRunKeepsItsClass(t *testing.T) {
	t.Parallel()
	wm, st := newTestWorkspaceManager(t)
	task := newTestTask(t, wm, "plain-error")
	reg := newTestRegistry(t, st)
	runner := taskrunner.New(wm,
		taskrunner.WithSessionStore(taskrunner.NewChatSessionStore(st)),
		taskrunner.WithACPCommand(taskrunner.ProviderGLM, []string{fakeACPAgentPath}),
		taskrunner.WithMemoryScopes(memscope.New(memscope.Limits{})))
	reg.SetStarter(wm, runner)
	id, err := reg.Start(context.Background(), wm, runner, task.ID, 0, taskrunner.ProviderGLM, "go", taskrunner.PermissionSettings{}, "")
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	if got := waitForStatus(t, reg, id, StatusError, 10*time.Second); got.FailureKind == failure.KindMemoryLimit {
		t.Fatalf("an uncapped run was classified memory_limit: %+v", got)
	}
}
