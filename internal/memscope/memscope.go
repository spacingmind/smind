// Package memscope puts a run's process tree in its own systemd user scope
// with a memory cap (runs.memoryMax / runs.swapMax, #1141), so one runaway
// agent, test or build hits its own limit instead of pushing the whole host
// into the out-of-memory killer and taking the daemon and every other run
// with it.
//
// It is Linux-only and off by default. The command is prefixed with
// `systemd-run --user --scope`, which registers a transient scope for its
// own pid and then execs the command in place: the pid, process group and
// stdio stay the ones the caller set up, so the existing process-group kill
// keeps working. A host that cannot enforce the cap (another OS, no cgroup
// v2, no reachable systemd user manager, or no memory controller delegated
// to it) runs everything exactly as before and says why in one log line.
package memscope

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"log"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"
)

// Limits are the per-run caps, in systemd's syntax ("4G", "512M", "80%",
// "infinity"); "" leaves that cap unset.
type Limits struct {
	MemoryMax string
	SwapMax   string
}

// Enabled reports whether any cap is set.
func (l Limits) Enabled() bool { return l.MemoryMax != "" || l.SwapMax != "" }

// String is the caps as systemd properties, for log lines and errors.
func (l Limits) String() string {
	var parts []string
	if l.MemoryMax != "" {
		parts = append(parts, "MemoryMax="+l.MemoryMax)
	}
	if l.SwapMax != "" {
		parts = append(parts, "MemorySwapMax="+l.SwapMax)
	}
	return strings.Join(parts, " ")
}

var sizeRe = regexp.MustCompile(`^(?:[0-9]+[KMGTkmgt]?|(?:100|[1-9][0-9]?)%|infinity)$`)

// ValidSize reports whether s is a cap systemd accepts for MemoryMax and
// MemorySwapMax: a byte count with an optional K/M/G/T suffix (powers of
// 1024), a percentage of physical memory from 1% to 100%, or "infinity".
func ValidSize(s string) bool { return sizeRe.MatchString(s) }

// NormalizeSize upper-cases a size's unit suffix ("4g" -> "4G").
func NormalizeSize(s string) string {
	if s == "infinity" || strings.HasSuffix(s, "%") {
		return s
	}
	return strings.ToUpper(s)
}

// busEnvKeys are the variables systemd-run needs to reach the user manager.
var busEnvKeys = []string{"XDG_RUNTIME_DIR", "DBUS_SESSION_BUS_ADDRESS"}

// Host is everything the Manager asks of the machine it runs on. New uses
// this machine; NewOn takes another (tests, which must never touch the real
// host's cgroups or user manager).
type Host struct {
	GOOS     string
	LookPath func(string) (string, error)
	ReadFile func(string) ([]byte, error)
	Getenv   func(string) string
	// Run runs name with args and returns its stdout.
	Run func(ctx context.Context, name string, args ...string) (string, error)
}

func thisHost() Host {
	return Host{
		GOOS:     runtime.GOOS,
		LookPath: exec.LookPath,
		ReadFile: os.ReadFile,
		Getenv:   os.Getenv,
		Run: func(ctx context.Context, name string, args ...string) (string, error) {
			out, err := exec.CommandContext(ctx, name, args...).Output()
			return string(out), err
		},
	}
}

// Manager decides once whether the host can enforce the caps and hands out
// one Scope per run. The zero value and a nil *Manager are off.
type Manager struct {
	limits Limits
	sys    Host
	logf   func(format string, args ...any)
	// settle bounds how long Finish waits for a failed run's scope to stop.
	settle time.Duration

	once       sync.Once
	ok         bool
	reason     string
	systemdRun string
	systemctl  string
	envBin     string
}

// New returns a Manager for limits on this host. Nothing is probed until
// the first Check or Begin.
func New(limits Limits) *Manager { return NewOn(limits, thisHost(), log.Printf) }

// NewOn is New on host, logging through logf (log.Printf when nil).
func NewOn(limits Limits, host Host, logf func(format string, args ...any)) *Manager {
	if logf == nil {
		logf = log.Printf
	}
	return &Manager{limits: limits, sys: host, logf: logf, settle: 2 * time.Second}
}

// Limits returns the configured caps.
func (m *Manager) Limits() Limits {
	if m == nil {
		return Limits{}
	}
	return m.limits
}

// Check probes the host once (later calls return the first answer) and
// logs one line: the caps in force, or why they are not enforced. ok is
// false, with no log line, when no cap is set.
func (m *Manager) Check() (ok bool, reason string) {
	if m == nil || !m.limits.Enabled() {
		return false, "no memory cap is set"
	}
	m.once.Do(func() {
		m.ok, m.reason = m.probe()
		if m.ok {
			m.logf("memory caps on: each run gets its own systemd user scope with %s", m.limits)
		} else {
			m.logf("memory caps (runs.memoryMax/runs.swapMax) are set but not enforced: %s; runs start without a cap", m.reason)
		}
	})
	return m.ok, m.reason
}

func (m *Manager) probe() (bool, string) {
	if m.sys.GOOS != "linux" {
		return false, "memory caps work only on Linux hosts"
	}
	if _, err := m.sys.ReadFile("/sys/fs/cgroup/cgroup.controllers"); err != nil {
		return false, "no cgroup v2 (unified hierarchy) at /sys/fs/cgroup"
	}
	var err error
	if m.systemdRun, err = m.sys.LookPath("systemd-run"); err != nil {
		return false, "systemd-run is not on PATH"
	}
	if m.systemctl, err = m.sys.LookPath("systemctl"); err != nil {
		return false, "systemctl is not on PATH"
	}
	if m.envBin, err = m.sys.LookPath("env"); err != nil {
		return false, "env is not on PATH"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := m.sys.Run(ctx, m.systemctl, "--user", "show", "--property=ControlGroup", "--value")
	cg := strings.TrimSpace(out)
	if err != nil || cg == "" {
		return false, "no reachable systemd user manager (run the daemon as a user service, with `loginctl enable-linger` for a headless server)"
	}
	controllers, err := m.sys.ReadFile("/sys/fs/cgroup" + cg + "/cgroup.controllers")
	if err != nil || !hasWord(string(controllers), "memory") {
		return false, "the memory controller is not delegated to the systemd user manager (" + cg + ")"
	}
	return true, ""
}

func hasWord(s, w string) bool {
	for _, f := range strings.Fields(s) {
		if f == w {
			return true
		}
	}
	return false
}

// Begin returns a new scope for one run's turn, or nil when no cap is set or
// the host cannot enforce it (every Scope method is a no-op on nil). label
// names the run in its unit names ("task-42").
func (m *Manager) Begin(label string) *Scope {
	if ok, _ := m.Check(); !ok {
		return nil
	}
	return &Scope{m: m, base: "smind-" + unitSafe(label) + "-" + randHex()}
}

func randHex() string {
	var b [4]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// unitSafe keeps only the characters a unit name allows.
func unitSafe(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	if b.Len() == 0 {
		return "run"
	}
	return b.String()
}

// Scope is one run turn's set of systemd scopes: every process the turn
// starts (an agent, a retried start, a version probe) gets its own unit,
// named <Base>-<random>.scope, each with the caps. Units never share a name,
// so a start that follows a quick exit cannot collide with a unit systemd
// has not yet forgotten.
type Scope struct {
	m    *Manager
	base string
}

// Base is the prefix of the scope's unit names ("" for a nil scope).
func (s *Scope) Base() string {
	if s == nil {
		return ""
	}
	return s.base
}

func (s *Scope) newUnit() string { return s.base + "-" + randHex() + ".scope" }

// prefix is systemd-run's argv up to and including "--", without --unit.
func (s *Scope) prefix(collect bool) []string {
	p := []string{s.m.systemdRun, "--user", "--scope", "--quiet"}
	if collect {
		p = append(p, "--collect")
	}
	if v := s.m.limits.MemoryMax; v != "" {
		p = append(p, "--property=MemoryMax="+v)
	}
	if v := s.m.limits.SwapMax; v != "" {
		p = append(p, "--property=MemorySwapMax="+v)
	}
	return append(p, "--")
}

// withUnit inserts --unit=unit right after the systemd-run path.
func withUnit(prefix []string, unit string) []string {
	out := make([]string, 0, len(prefix)+1)
	out = append(out, prefix[0], "--unit="+unit)
	return append(out, prefix[1:]...)
}

// Wrap returns argv started inside a new unit of the scope; a nil scope
// returns argv unchanged. The unit is kept after it fails so Finish can
// read why.
func (s *Scope) Wrap(argv []string) []string {
	if s == nil || len(argv) == 0 {
		return argv
	}
	return append(withUnit(s.prefix(false), s.newUnit()), argv...)
}

// WrapCollected is Wrap for a process nobody calls Finish for (a terminal's
// shell): systemd forgets the unit as soon as it ends, failed or not.
func (s *Scope) WrapCollected(argv []string) []string {
	if s == nil || len(argv) == 0 {
		return argv
	}
	return append(withUnit(s.prefix(true), s.newUnit()), argv...)
}

// WrapCleanEnv is Wrap for a process started with only its own env (a
// plugin's agent): systemd-run still needs the user bus, so it returns the
// daemon's bus variables to add to that env, and the command runs under
// `env -u` so they never reach the process itself. A nil scope returns argv
// unchanged and no env.
func (s *Scope) WrapCleanEnv(argv []string) (wrapped, busEnv []string) {
	if s == nil || len(argv) == 0 {
		return argv, nil
	}
	wrapped = append(withUnit(s.prefix(false), s.newUnit()), s.m.envBin)
	for _, k := range busEnvKeys {
		if v := s.m.sys.Getenv(k); v != "" {
			busEnv = append(busEnv, k+"="+v)
		}
		wrapped = append(wrapped, "-u", k)
	}
	return append(wrapped, argv...), busEnv
}

// LimitError is a run whose scope was killed for going over its cap.
type LimitError struct {
	Limits Limits
	Unit   string
	Err    error
}

func (e *LimitError) Error() string {
	msg := "the run went over its memory limit (" + e.Limits.String() + ") and was killed by the kernel; raise runs.memoryMax in config.yaml or make the work use less memory"
	if e.Err != nil {
		msg += ": " + e.Err.Error()
	}
	return msg
}

func (e *LimitError) Unwrap() error { return e.Err }

// IsLimit reports whether err is, or wraps, a LimitError.
func IsLimit(err error) bool {
	var le *LimitError
	return errors.As(err, &le)
}

// Finish is called once the run's turn failed with runErr: when one of the
// scope's units was killed for going over its cap it returns a *LimitError
// wrapping runErr, otherwise runErr unchanged. Either way failed units are
// cleared. For a nil scope or a nil runErr it returns runErr (see Cleanup).
func (s *Scope) Finish(runErr error) error {
	if s == nil || runErr == nil {
		return runErr
	}
	if unit := s.settle(); unit != "" {
		return &LimitError{Limits: s.m.limits, Unit: unit, Err: runErr}
	}
	return runErr
}

// Cleanup clears the units of a turn that ended without an error, should
// one have failed anyway (a child killed at the cap while the run went on).
// It may wait for units to stop, so callers run it in the background.
func (s *Scope) Cleanup() {
	if s != nil {
		s.settle()
	}
}

// settle waits (at most the Manager's settle bound) for the scope's units
// to stop, resets the failed ones and returns the first that ended in
// oom-kill ("" for none). A unit that ended cleanly is already gone.
func (s *Scope) settle() (oomUnit string) {
	deadline := time.Now().Add(s.m.settle)
	for _, unit := range s.units() {
		state, result := s.settled(unit, deadline)
		if state == "failed" {
			s.systemctl("reset-failed", unit)
		}
		if result == "oom-kill" && oomUnit == "" {
			oomUnit = unit
		}
	}
	return oomUnit
}

func (s *Scope) systemctl(args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return s.m.sys.Run(ctx, s.m.systemctl, append([]string{"--user"}, args...)...)
}

// units lists the scope's units systemd still knows.
func (s *Scope) units() []string {
	out, err := s.systemctl("list-units", "--all", "--plain", "--no-legend", "--full", s.base+"-*.scope")
	if err != nil {
		return nil
	}
	var units []string
	for _, line := range strings.Split(out, "\n") {
		if f := strings.Fields(line); len(f) > 0 && strings.HasPrefix(f[0], s.base+"-") {
			units = append(units, f[0])
		}
	}
	return units
}

// settled polls unit until it is no longer running, at most until
// deadline, and returns its ActiveState and Result.
func (s *Scope) settled(unit string, deadline time.Time) (state, result string) {
	for {
		state, result = s.show(unit)
		switch state {
		case "active", "activating", "deactivating", "reloading":
		default:
			return state, result
		}
		if time.Now().After(deadline) {
			return state, result
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func (s *Scope) show(unit string) (state, result string) {
	out, err := s.systemctl("show", "--property=ActiveState,Result", unit)
	if err != nil {
		return "", ""
	}
	for _, line := range strings.Split(out, "\n") {
		k, v, _ := strings.Cut(strings.TrimSpace(line), "=")
		switch k {
		case "ActiveState":
			state = v
		case "Result":
			result = v
		}
	}
	return state, result
}
