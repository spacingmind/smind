package memscope

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/testutil"
)

func TestMain(m *testing.M) {
	// The launcher half of TestMaybeExec_ExecsScopedArgv: this test binary,
	// started with ExecEnv, becomes the scoped command.
	if handled, err := MaybeExec(); handled {
		fmt.Fprintln(os.Stderr, "exec failed:", err)
		os.Exit(3)
	}
	os.Exit(m.Run())
}

// fakeHost is a Linux host with cgroup v2, a lingering user manager and the
// memory controller delegated, unless a test takes one away.
type fakeHost struct {
	mu    sync.Mutex
	goos  string
	files map[string]string
	bins  map[string]bool
	env   map[string]string
	// units are the scope units systemd still knows, each with its
	// `systemctl --user show` answers in order (the last one repeats).
	units     map[string][]string
	managerCG string
	managerUp bool
	calls     [][]string
	logs      []string
}

func newFakeHost() *fakeHost {
	cg := "/user.slice/user-1000.slice/user@1000.service"
	return &fakeHost{
		goos: "linux",
		files: map[string]string{
			"/sys/fs/cgroup/cgroup.controllers":           cpuMemIO,
			"/sys/fs/cgroup" + cg + "/cgroup.controllers": cpuMemIO,
		},
		bins:      map[string]bool{"systemd-run": true, "systemctl": true, "env": true},
		env:       map[string]string{"XDG_RUNTIME_DIR": "/run/user/1000"},
		units:     map[string][]string{},
		managerCG: cg,
		managerUp: true,
	}
}

const cpuMemIO = "cpuset cpu io memory pids\n"

func (h *fakeHost) manager(l Limits) *Manager {
	m := NewOn(l, h.host(), func(format string, args ...any) {
		h.mu.Lock()
		defer h.mu.Unlock()
		h.logs = append(h.logs, fmt.Sprintf(format, args...))
	})
	m.settle = 200 * time.Millisecond
	return m
}

func (h *fakeHost) host() Host {
	return Host{
		GOOS: h.goos,
		LookPath: func(name string) (string, error) {
			if h.bins[name] {
				return "/usr/bin/" + name, nil
			}
			return "", exec.ErrNotFound
		},
		ReadFile: func(p string) ([]byte, error) {
			if s, ok := h.files[p]; ok {
				return []byte(s), nil
			}
			return nil, fs.ErrNotExist
		},
		Getenv: func(k string) string { return h.env[k] },
		Run: func(_ context.Context, name string, args ...string) (string, error) {
			h.mu.Lock()
			defer h.mu.Unlock()
			h.calls = append(h.calls, append([]string{name}, args...))
			switch {
			case len(args) >= 3 && args[1] == "show" && args[2] == "--property=ControlGroup":
				if !h.managerUp {
					return "", errors.New("Failed to connect to bus: No medium found")
				}
				return h.managerCG + "\n", nil
			case len(args) >= 2 && args[1] == "list-units":
				pattern := strings.TrimSuffix(args[len(args)-1], "*.scope")
				var b strings.Builder
				for u := range h.units {
					if strings.HasPrefix(u, pattern) {
						b.WriteString(u + " loaded failed failed Scope\n")
					}
				}
				return b.String(), nil
			case len(args) >= 2 && args[1] == "show":
				answers := h.units[args[len(args)-1]]
				if len(answers) == 0 {
					return "ActiveState=inactive\nResult=success\n", nil
				}
				out := answers[0]
				if len(answers) > 1 {
					h.units[args[len(args)-1]] = answers[1:]
				}
				return out, nil
			}
			return "", nil
		},
	}
}

// unitOf is the --unit of a wrapped argv.
func unitOf(t *testing.T, argv []string) string {
	t.Helper()
	for _, a := range argv {
		if u, ok := strings.CutPrefix(a, "--unit="); ok {
			return u
		}
	}
	t.Fatalf("no --unit in %q", argv)
	return ""
}

// ended records that unit ended with the given show answers.
func (h *fakeHost) ended(unit string, answers ...string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.units[unit] = answers
}

func (h *fakeHost) called(verb string) [][]string {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out [][]string
	for _, c := range h.calls {
		if len(c) > 2 && c[2] == verb {
			out = append(out, c)
		}
	}
	return out
}

// TestRunScope_LinuxAppliesMemoryMax: with caps set on a host that can
// enforce them, a run's command starts in its own user scope carrying both
// limits, and one log line says the caps are on.
func TestRunScope_LinuxAppliesMemoryMax(t *testing.T) {
	h := newFakeHost()
	m := h.manager(Limits{MemoryMax: "4G", SwapMax: "0"})
	a, b := m.Begin("run-7"), m.Begin("run-8")
	if a == nil || b == nil {
		t.Fatalf("Begin = %v, %v; want scopes on a capable host", a, b)
	}
	if a.Base() == b.Base() {
		t.Fatalf("two runs share base %q", a.Base())
	}
	if !strings.HasPrefix(a.Base(), "smind-run-7-") {
		t.Fatalf("base = %q", a.Base())
	}
	got := a.Wrap([]string{"/usr/bin/codex", "app-server"})
	unit := unitOf(t, got)
	if !strings.HasPrefix(unit, a.Base()+"-") || !strings.HasSuffix(unit, ".scope") {
		t.Fatalf("unit = %q", unit)
	}
	want := []string{"/usr/bin/systemd-run", "--unit=" + unit, "--user", "--scope", "--quiet",
		"--property=MemoryMax=4G", "--property=MemorySwapMax=0", "--", "/usr/bin/codex", "app-server"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Wrap =\n %q\nwant\n %q", got, want)
	}
	if again := unitOf(t, a.Wrap([]string{"x"})); again == unit {
		t.Fatalf("a second start reused unit %q", unit)
	}
	if len(h.logs) != 1 || !strings.Contains(h.logs[0], "memory caps on") || !strings.Contains(h.logs[0], "MemoryMax=4G MemorySwapMax=0") {
		t.Fatalf("logs = %q; want one 'memory caps on' line naming the caps", h.logs)
	}
	if got := a.WrapCollected([]string{"/bin/bash"}); !contains(got, "--collect") || got[len(got)-1] != "/bin/bash" {
		t.Fatalf("WrapCollected = %q", got)
	}
}

// TestRunScope_NoCgroupV2_SkipsAndLogs: a host without cgroup v2 runs every
// command unchanged and says why exactly once, however many runs start.
func TestRunScope_NoCgroupV2_SkipsAndLogs(t *testing.T) {
	h := newFakeHost()
	delete(h.files, "/sys/fs/cgroup/cgroup.controllers")
	m := h.manager(Limits{MemoryMax: "2G"})
	for i := 0; i < 3; i++ {
		s := m.Begin(fmt.Sprintf("run-%d", i))
		if s != nil {
			t.Fatalf("Begin = %v; want nil without cgroup v2", s)
		}
		argv := []string{"agent", "--acp"}
		if got := s.Wrap(argv); !reflect.DeepEqual(got, argv) {
			t.Fatalf("nil scope Wrap = %q", got)
		}
		cause := errors.New("boom")
		if got := s.Finish(cause); got != cause {
			t.Fatalf("nil scope Finish = %v", got)
		}
		s.Cleanup()
	}
	if len(h.logs) != 1 || !strings.Contains(h.logs[0], "not enforced") || !strings.Contains(h.logs[0], "no cgroup v2") {
		t.Fatalf("logs = %q; want one line naming the missing cgroup v2", h.logs)
	}
}

func TestRunScope_UnsupportedHostsSkip(t *testing.T) {
	cases := []struct {
		name   string
		break_ func(h *fakeHost)
		reason string
	}{
		{"darwin", func(h *fakeHost) { h.goos = "darwin" }, "only on Linux"},
		{"windows", func(h *fakeHost) { h.goos = "windows" }, "only on Linux"},
		{"no systemd-run", func(h *fakeHost) { delete(h.bins, "systemd-run") }, "systemd-run is not on PATH"},
		{"no user manager", func(h *fakeHost) { h.managerUp = false }, "no reachable systemd user manager"},
		{"memory not delegated", func(h *fakeHost) {
			h.files["/sys/fs/cgroup"+h.managerCG+"/cgroup.controllers"] = "cpu pids\n"
		}, "memory controller is not delegated"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newFakeHost()
			tc.break_(h)
			m := h.manager(Limits{MemoryMax: "1G"})
			if s := m.Begin("run-1"); s != nil {
				t.Fatalf("Begin = %v; want nil", s)
			}
			ok, reason := m.Check()
			if ok || !strings.Contains(reason, tc.reason) {
				t.Fatalf("Check = %v, %q; want reason containing %q", ok, reason, tc.reason)
			}
			if len(h.logs) != 1 {
				t.Fatalf("logs = %q; want exactly one", h.logs)
			}
		})
	}
}

func TestRunScope_OffByDefault(t *testing.T) {
	h := newFakeHost()
	m := h.manager(Limits{})
	if s := m.Begin("run-1"); s != nil {
		t.Fatalf("Begin = %v; want nil with no caps", s)
	}
	var nilM *Manager
	if s := nilM.Begin("run-1"); s != nil {
		t.Fatal("nil manager gave a scope")
	}
	if len(h.logs) != 0 || len(h.calls) != 0 {
		t.Fatalf("no caps must probe and log nothing; logs=%q calls=%q", h.logs, h.calls)
	}
}

// TestRunScope_FinishOOMKill: a failed run whose scope ended in oom-kill is
// a LimitError wrapping the run's own error, and the failed scope is reset.
func TestRunScope_FinishOOMKill(t *testing.T) {
	h := newFakeHost()
	m := h.manager(Limits{MemoryMax: "512M"})
	s := m.Begin("run-3")
	first := unitOf(t, s.Wrap([]string{"agent"}))
	h.ended(first, "ActiveState=inactive\nResult=success\n") // a resume that failed cleanly
	second := unitOf(t, s.Wrap([]string{"agent"}))
	h.ended(second, "ActiveState=deactivating\nResult=success\n", "ActiveState=failed\nResult=oom-kill\n")
	h.ended("smind-other-run-1234.scope", "ActiveState=failed\nResult=oom-kill\n") // not this run's
	cause := errors.New("acp: connection closed")
	err := s.Finish(cause)
	var le *LimitError
	if !errors.As(err, &le) || !errors.Is(err, cause) || !IsLimit(err) {
		t.Fatalf("Finish = %v; want a LimitError wrapping the cause", err)
	}
	if le.Unit != second || le.Limits.MemoryMax != "512M" || !strings.Contains(err.Error(), "memory limit (MemoryMax=512M)") {
		t.Fatalf("LimitError = %+v / %q", le, err)
	}
	if r := h.called("reset-failed"); len(r) != 1 || r[0][3] != second {
		t.Fatalf("reset-failed calls = %q; want only the failed unit", r)
	}
}

func TestRunScope_FinishOtherFailureUnchanged(t *testing.T) {
	h := newFakeHost()
	m := h.manager(Limits{MemoryMax: "512M"})
	s := m.Begin("run-3")
	cause := errors.New("auth expired")
	if err := s.Finish(cause); err != cause {
		t.Fatalf("Finish = %v; want the cause unchanged", err)
	}
	if err := s.Finish(nil); err != nil {
		t.Fatalf("Finish(nil) = %v", err)
	}
	if r := h.called("reset-failed"); len(r) != 0 {
		t.Fatalf("a scope that ended cleanly was reset: %q", r)
	}
	// A run that succeeded although a child hit the cap leaves a failed
	// unit: Cleanup clears it.
	h.ended(unitOf(t, s.Wrap([]string{"agent"})), "ActiveState=failed\nResult=oom-kill\n")
	s.Cleanup()
	if r := h.called("reset-failed"); len(r) != 1 {
		t.Fatalf("Cleanup did not reset the failed unit: %q", r)
	}
}

func TestRunScope_FinishGivesUpOnAScopeThatStaysActive(t *testing.T) {
	h := newFakeHost()
	m := h.manager(Limits{MemoryMax: "512M"})
	s := m.Begin("run-3")
	h.ended(unitOf(t, s.Wrap([]string{"agent"})), "ActiveState=active\nResult=success\n")
	cause := errors.New("boom")
	start := time.Now()
	if err := s.Finish(cause); err != cause {
		t.Fatalf("Finish = %v", err)
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Fatalf("Finish waited %s; want about the settle bound", d)
	}
}

func TestRunScope_WrapCleanEnv(t *testing.T) {
	h := newFakeHost()
	h.env["DBUS_SESSION_BUS_ADDRESS"] = "unix:path=/run/user/1000/bus"
	m := h.manager(Limits{MemoryMax: "1G"})
	s := m.Begin("run-1")
	argv, env := s.WrapCleanEnv([]string{"/opt/plugin/agent", "--acp"})
	tail := argv[len(argv)-7:]
	want := []string{"/usr/bin/env", "-u", "XDG_RUNTIME_DIR", "-u", "DBUS_SESSION_BUS_ADDRESS", "/opt/plugin/agent", "--acp"}
	if !reflect.DeepEqual(tail, want) || argv[0] != "/usr/bin/systemd-run" {
		t.Fatalf("argv = %q", argv)
	}
	wantEnv := []string{"XDG_RUNTIME_DIR=/run/user/1000", "DBUS_SESSION_BUS_ADDRESS=unix:path=/run/user/1000/bus"}
	if !reflect.DeepEqual(env, wantEnv) {
		t.Fatalf("env = %q", env)
	}
	var nilS *Scope
	if a, e := nilS.WrapCleanEnv([]string{"x"}); !reflect.DeepEqual(a, []string{"x"}) || e != nil {
		t.Fatalf("nil scope WrapCleanEnv = %q %q", a, e)
	}
}

func TestUnitSafe(t *testing.T) {
	if got := unitSafe("chat 4/ü"); got != "chat_4__" {
		t.Fatalf("unitSafe = %q", got)
	}
	if got := unitSafe(""); got != "run" {
		t.Fatalf("unitSafe(\"\") = %q", got)
	}
}

func TestValidSize(t *testing.T) {
	for _, s := range []string{"0", "1024", "512M", "4G", "4g", "1T", "80%", "100%", "1%", "infinity"} {
		if !ValidSize(s) {
			t.Errorf("ValidSize(%q) = false", s)
		}
	}
	for _, s := range []string{"", "4GB", "-1", "0%", "101%", "1.5G", "lots", "4 G"} {
		if ValidSize(s) {
			t.Errorf("ValidSize(%q) = true", s)
		}
	}
	if NormalizeSize("4g") != "4G" || NormalizeSize("infinity") != "infinity" || NormalizeSize("50%") != "50%" {
		t.Error("NormalizeSize")
	}
}

func TestLauncher(t *testing.T) {
	var nilS *Scope
	if p, env, err := nilS.Launcher("/usr/bin/claude"); p != "" || env != nil || err != nil {
		t.Fatalf("nil scope Launcher = %q %q %v", p, env, err)
	}
	h := newFakeHost()
	s := h.manager(Limits{MemoryMax: "1G"}).Begin("run-1")
	p, env, err := s.Launcher("/usr/bin/claude")
	if err != nil || p == "" || len(env) != 1 || !strings.HasPrefix(env[0], ExecEnv+"=") {
		t.Fatalf("Launcher = %q %q %v", p, env, err)
	}
	raw := strings.TrimPrefix(env[0], ExecEnv+"=")
	argv, err := launchArgv(raw, []string{"--output-format", "stream-json"})
	if err != nil {
		t.Fatal(err)
	}
	unit := unitOf(t, argv)
	if !strings.HasPrefix(unit, s.Base()+"-") {
		t.Fatalf("launcher unit %q is not in scope %q", unit, s.Base())
	}
	want := []string{"/usr/bin/systemd-run", "--unit=" + unit, "--user", "--scope", "--quiet", "--property=MemoryMax=1G", "--",
		"/usr/bin/claude", "--output-format", "stream-json"}
	if !reflect.DeepEqual(argv, want) {
		t.Fatalf("launch argv = %q\nwant %q", argv, want)
	}
	// Every exec (the SDK's version probe, a retried start) gets its own unit.
	again, _ := launchArgv(raw, nil)
	if unitOf(t, again) == unit {
		t.Fatal("two launcher execs share a unit")
	}
	for _, bad := range []string{"", "[]", "{}", `{"base":"b","prefix":["sr"],"target":"c"}`, "{"} {
		if _, err := launchArgv(bad, nil); err == nil {
			t.Errorf("launchArgv(%q) accepted", bad)
		}
	}
}

// TestMaybeExec_ExecsScopedArgv starts this test binary as a launcher: it
// must exec the argv from ExecEnv with its own arguments appended, and the
// variable must not reach the exec'd command.
func TestMaybeExec_ExecsScopedArgv(t *testing.T) {
	testutil.Integration(t)
	if runtime.GOOS == "windows" {
		t.Skip("the launcher is Unix-only")
	}
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh")
	}
	// A stand-in for systemd-run: drop its own options up to "--", then run
	// the rest, as `systemd-run --scope` does.
	dir := t.TempDir()
	fake := filepath.Join(dir, "systemd-run")
	if err := os.WriteFile(fake, []byte("#!"+sh+"\nwhile [ \"$1\" != -- ]; do echo \"$1\" >> \"$0.args\"; shift; done\nshift\nexec \"$@\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "out")
	target := filepath.Join(dir, "target")
	if err := os.WriteFile(target, []byte("#!"+sh+"\nprintf '%s|%s|%s' \"$1\" \"$2\" \"${"+ExecEnv+"-unset}\" > "+out+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	spec := `{"base":"smind-task-1-abcd","prefix":[` + jsonString(fake) + `,"--user","--scope","--"],"target":` + jsonString(target) + `}`
	cmd := exec.Command(os.Args[0], "first", "second")
	cmd.Env = append(os.Environ(), ExecEnv+"="+spec)
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("launcher: %v\n%s", err, b)
	}
	got, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "first|second|unset" {
		t.Fatalf("exec'd command saw %q; want its args and no %s", got, ExecEnv)
	}
	args, _ := os.ReadFile(fake + ".args")
	if !strings.HasPrefix(string(args), "--unit=smind-task-1-abcd-") || !strings.Contains(string(args), "--scope") {
		t.Fatalf("systemd-run got %q", args)
	}
}

func jsonString(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `"`, `\"`)
	return `"` + r.Replace(s) + `"`
}

func contains(xs []string, x string) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}
