package wsapi

// builder_gate.go -- the builder gate (#1431): when a run submits a
// delivered handoff, the daemon runs the workspace's verify command in the
// task worktree at the candidate SHA. PASS attaches the result to the
// handoff, FAIL refuses it with the output tail, INCONCLUSIVE is accepted
// but marked unverified (never a pass), and one run happens per (task, SHA).
//
// The command comes from <workspace root>/.smind/gate.json, read from the
// human-owned workspace checkout and never from the task worktree, so the
// agent being gated cannot edit its own gate. No file means no gate.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/spacingmind/smind/internal/config"
	"github.com/spacingmind/smind/internal/crash"
	"github.com/spacingmind/smind/internal/gitstate"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/workspace"
)

const (
	gateDefaultTimeout = 15 * time.Minute
	gateMaxTimeout     = time.Hour
	gateTailBytes      = 3000
	gateCommandMax     = 500
	gateOutputCap      = 1 << 20
)

// gateConfig is the content of <workspace root>/.smind/gate.json.
type gateConfig struct {
	// Command is run as `sh -c Command` in the task worktree.
	Command string `json:"command"`
	// TimeoutSec is the run's deadline; 0 = 900 (15 minutes), max 3600.
	TimeoutSec int `json:"timeoutSec"`
}

// gateRunResult is what a gateRunner reports.
type gateRunResult struct {
	ExitCode int
	Output   string
	TimedOut bool
}

// gateRunner executes the gate command; tests replace it.
type gateRunner func(ctx context.Context, dir, command string, timeout time.Duration) (gateRunResult, error)

// builderGate holds what a gate check needs.
type builderGate struct {
	wm  *workspace.Manager
	db  *store.Store
	run gateRunner
	// off, when set, reports that the builder-gate tool set is off.
	off func() bool

	mu    sync.Mutex
	locks map[string]*sync.Mutex
}

func newBuilderGate(wm *workspace.Manager, db *store.Store) *builderGate {
	return &builderGate{wm: wm, db: db, run: runGateCommand, locks: map[string]*sync.Mutex{}}
}

// keyLock serialises checks of one (task, sha), so a double submit runs the
// command once and the second caller reads the stored result.
func (g *builderGate) keyLock(key string) *sync.Mutex {
	g.mu.Lock()
	defer g.mu.Unlock()
	l := g.locks[key]
	if l == nil {
		l = &sync.Mutex{}
		g.locks[key] = l
	}
	return l
}

// loadGateConfig reads the workspace's gate file. ok is false when the
// workspace has none (no gate configured: behaviour as before).
func loadGateConfig(workspaceRoot string) (cfg gateConfig, timeout time.Duration, ok bool, err error) {
	raw, err := os.ReadFile(filepath.Join(workspaceRoot, ".smind", "gate.json"))
	if errors.Is(err, os.ErrNotExist) {
		return gateConfig{}, 0, false, nil
	}
	if err != nil {
		return gateConfig{}, 0, false, fmt.Errorf("read gate config: %w", err)
	}
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return gateConfig{}, 0, false, fmt.Errorf("gate config .smind/gate.json is not valid: %w", err)
	}
	cfg.Command = strings.TrimSpace(cfg.Command)
	if cfg.Command == "" {
		return gateConfig{}, 0, false, nil
	}
	if len(cfg.Command) > gateCommandMax {
		return gateConfig{}, 0, false, fmt.Errorf("gate config command is over %d bytes", gateCommandMax)
	}
	timeout = gateDefaultTimeout
	if cfg.TimeoutSec > 0 {
		timeout = time.Duration(cfg.TimeoutSec) * time.Second
	}
	if timeout > gateMaxTimeout {
		timeout = gateMaxTimeout
	}
	return cfg, timeout, true, nil
}

// classifyGate maps a run to a state: exit 0 PASS, exit 2 INCONCLUSIVE (the
// verify.sh convention), a timeout INCONCLUSIVE, anything else FAIL.
func classifyGate(r gateRunResult) string {
	switch {
	case r.TimedOut:
		return store.GateInconclusive
	case r.ExitCode == 0:
		return store.GatePass
	case r.ExitCode == 2:
		return store.GateInconclusive
	default:
		return store.GateFail
	}
}

// check runs (or reads the cached) gate for the candidate commit. It
// returns nil, nil when no gate is configured. A FAIL is returned as the
// stored result plus a model-readable refusal error.
func (g *builderGate) check(ctx context.Context, taskID int64, commit string) (*store.HandoffGate, error) {
	if g.off != nil && g.off() {
		return nil, nil
	}
	task, err := g.wm.GetTask(taskID)
	if err != nil {
		return nil, fmt.Errorf("task %d: %w", taskID, err)
	}
	ws, err := g.wm.GetWorkspace(task.WorkspaceID)
	if err != nil {
		return nil, fmt.Errorf("workspace %d: %w", task.WorkspaceID, err)
	}
	cfg, timeout, ok, err := loadGateConfig(ws.Path)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, nil
	}
	lk := g.keyLock(fmt.Sprintf("%d/%s", taskID, commit))
	lk.Lock()
	defer lk.Unlock()

	if cached, found, err := g.db.GetHandoffGate(taskID, commit); err != nil {
		return nil, err
	} else if found && cached.Command == cfg.Command {
		return &cached, refusalFor(cached)
	}
	if task.WorktreePath == nil || *task.WorktreePath == "" {
		return nil, fmt.Errorf("builder gate: task %d has no worktree", taskID)
	}
	dir := *task.WorktreePath
	if err := requireCleanAt(ctx, dir, commit); err != nil {
		return nil, err
	}
	start := time.Now()
	res, err := g.run(ctx, dir, cfg.Command, timeout)
	if err != nil {
		return nil, fmt.Errorf("builder gate: cannot run %q: %w", cfg.Command, err)
	}
	stored := store.HandoffGate{
		TaskID: taskID, SHA: commit, Command: cfg.Command, State: classifyGate(res),
		ExitCode: res.ExitCode, DurationMs: time.Since(start).Milliseconds(),
		OutputTail: tailOf(res.Output, gateTailBytes),
	}
	if res.TimedOut {
		stored.OutputTail = tailOf("timed out after "+timeout.String()+"\n"+res.Output, gateTailBytes)
	}
	// The command must leave the candidate as it found it: a gate that
	// commits, merges or checks out something else did not judge the SHA.
	if err := requireCleanAt(ctx, dir, commit); err != nil {
		stored.State = store.GateFail
		stored.OutputTail = tailOf(res.Output+"\nthe gate command changed the worktree: "+err.Error(), gateTailBytes)
	}
	if err := g.db.PutHandoffGate(stored); err != nil {
		return nil, err
	}
	return &stored, refusalFor(stored)
}

// refusalFor is the refusal for a failed gate, nil otherwise.
func refusalFor(g store.HandoffGate) error {
	if g.State != store.GateFail {
		return nil
	}
	return fmt.Errorf("builder gate FAILED (`%s` exited %d at %s, %dms); fix it and submit again. Output tail:\n%s",
		g.Command, g.ExitCode, g.SHA, g.DurationMs, g.OutputTail)
}

// requireCleanAt refuses a check whose worktree is not exactly the
// candidate: the gate must judge the SHA the handoff names.
func requireCleanAt(ctx context.Context, dir, commit string) error {
	head, err := gateGit(ctx, dir, "rev-parse", "HEAD")
	if err != nil {
		return fmt.Errorf("builder gate: cannot read HEAD: %w", err)
	}
	if strings.TrimSpace(head) != commit {
		return fmt.Errorf("builder gate: the worktree HEAD is %s, not the candidate %s; check out the candidate commit before submitting", strings.TrimSpace(head), commit)
	}
	st, err := gateGit(ctx, dir, "status", "--porcelain", "--untracked-files=no")
	if err != nil {
		return fmt.Errorf("builder gate: cannot read git status: %w", err)
	}
	if strings.TrimSpace(st) != "" {
		return fmt.Errorf("builder gate: the worktree has uncommitted tracked changes, so the gate would not judge %s; commit them first", commit)
	}
	return nil
}

func gateGit(ctx context.Context, dir string, args ...string) (string, error) {
	return gitstate.DefaultRunner(ctx, dir, args...)
}

// tailOf returns the last n bytes of s, cut at a line boundary when it can.
func tailOf(s string, n int) string {
	s = strings.TrimRight(s, "\n")
	if len(s) <= n {
		return s
	}
	s = s[len(s)-n:]
	if i := strings.IndexByte(s, '\n'); i >= 0 && i < len(s)-1 {
		s = s[i+1:]
	}
	return "...\n" + s
}

// gateEnv is the scrubbed environment of a gate run (AC6): no daemon home or
// secrets, no ssh agent or prompts, an isolated HOME (a gate-owned temp dir,
// never the user's home, so nothing under ~/.smind is reachable through it),
// and a TMPDIR/GOTMPDIR under the worktree's .scratch (verify.sh refuses a
// TMPDIR inside the daemon home). GOCACHE and GOMODCACHE are pinned to the
// caches the daemon's own HOME would have used, so verify.sh still builds
// without a cold cache.
func gateEnv(base []string, tmp, home string) []string {
	var out []string
	get := map[string]string{}
	for _, kv := range base {
		k, v, _ := strings.Cut(kv, "=")
		get[k] = v
		u := strings.ToUpper(k)
		switch {
		case strings.HasPrefix(u, "SMIND_"), strings.HasPrefix(u, "GH_"), strings.HasPrefix(u, "GITHUB_"),
			strings.HasPrefix(u, "XDG_"), strings.HasPrefix(u, "GIT_CONFIG"),
			strings.Contains(u, "TOKEN"), strings.Contains(u, "SECRET"), strings.Contains(u, "PASSWORD"),
			strings.Contains(u, "API_KEY"), strings.HasSuffix(u, "_KEY"),
			u == "HOME", u == "SSH_AUTH_SOCK", u == "TMPDIR", u == "GOTMPDIR", u == "GOCACHE", u == "GOMODCACHE",
			u == "GIT_ASKPASS", u == "GIT_TERMINAL_PROMPT":
			continue
		}
		out = append(out, kv)
	}
	realHome := get["HOME"]
	gocache := get["GOCACHE"]
	if gocache == "" && realHome != "" {
		if runtime.GOOS == "darwin" {
			gocache = filepath.Join(realHome, "Library", "Caches", "go-build")
		} else {
			cache := get["XDG_CACHE_HOME"]
			if cache == "" {
				cache = filepath.Join(realHome, ".cache")
			}
			gocache = filepath.Join(cache, "go-build")
		}
	}
	gomod := get["GOMODCACHE"]
	if gomod == "" {
		gopath := get["GOPATH"]
		if i := strings.IndexByte(gopath, os.PathListSeparator); i >= 0 {
			gopath = gopath[:i]
		}
		if gopath == "" && realHome != "" {
			gopath = filepath.Join(realHome, "go")
		}
		if gopath != "" {
			gomod = filepath.Join(gopath, "pkg", "mod")
		}
	}
	// GIT_CONFIG_COUNT resets the credential helper list a repository's own
	// config may set, so git has no stored credential to push with.
	out = append(out, "HOME="+home, "TMPDIR="+tmp, "GOTMPDIR="+tmp, "GIT_TERMINAL_PROMPT=0", "GIT_ASKPASS=/usr/bin/false",
		"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=credential.helper", "GIT_CONFIG_VALUE_0=", "CI=1")
	if gocache != "" {
		out = append(out, "GOCACHE="+gocache)
	}
	if gomod != "" {
		out = append(out, "GOMODCACHE="+gomod)
	}
	return out
}

// runGateCommand runs `sh -c command` in dir under timeout, in its own
// process group (a Job Object on Windows) so a timeout kills the whole tree.
func runGateCommand(ctx context.Context, dir, command string, timeout time.Duration) (gateRunResult, error) {
	tmp := filepath.Join(dir, ".scratch", "tmp")
	if err := os.MkdirAll(tmp, 0o755); err != nil {
		return gateRunResult{}, err
	}
	home, err := os.MkdirTemp(filepath.Join(dir, ".scratch"), "gate-home-")
	if err != nil {
		return gateRunResult{}, err
	}
	defer os.RemoveAll(home)
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	realHome, _ := os.UserHomeDir()
	argv, sandbox := gateConfine(command, dir, config.Dir(), realHome)
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Dir = dir
	cmd.Env = gateEnv(os.Environ(), tmp, home)
	var buf capBuffer
	cmd.Stdout, cmd.Stderr = &buf, &buf
	killTree, release, err := gateStart(cmd)
	if err != nil {
		return gateRunResult{}, err
	}
	defer release()
	done := make(chan error, 1)
	crash.GoThen("wsapi.builderGateWait", func() { done <- cmd.Wait() }, func() { done <- errors.New("gate wait panicked") })
	select {
	case err := <-done:
		return gateRunResult{ExitCode: exitCodeOf(err), Output: withSandboxNote(buf.String(), sandbox)}, nil
	case <-cctx.Done():
		killTree()
		<-done
		return gateRunResult{ExitCode: -1, Output: withSandboxNote(buf.String(), sandbox), TimedOut: cctx.Err() == context.DeadlineExceeded}, nil
	}
}

// withSandboxNote ends the output with how the command was confined; it is
// the last line, so the stored tail always keeps it.
func withSandboxNote(out, sandbox string) string {
	out = strings.TrimRight(out, "\n")
	if out != "" {
		out += "\n"
	}
	return out + gateSandboxNote(sandbox)
}

func exitCodeOf(err error) int {
	if err == nil {
		return 0
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return ee.ExitCode()
	}
	return -1
}

// capBuffer keeps the last gateOutputCap bytes written to it.
type capBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (c *capBuffer) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.b.Write(p)
	if c.b.Len() > 2*gateOutputCap {
		keep := append([]byte(nil), c.b.Bytes()[c.b.Len()-gateOutputCap:]...)
		c.b.Reset()
		c.b.Write(keep)
	}
	return len(p), nil
}

func (c *capBuffer) String() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.b.String()
}

// gateSummary is the gate result a handoff.submit result and the stored
// verification carry.
type gateSummary struct {
	Command    string `json:"command"`
	SHA        string `json:"sha"`
	State      string `json:"state"`
	ExitCode   int    `json:"exit"`
	DurationMs int64  `json:"durationMs"`
	// ValidatorRequired is true for INCONCLUSIVE: it never counts as a pass.
	ValidatorRequired bool `json:"validatorRequired,omitempty"`
}

func summarizeGate(g store.HandoffGate) gateSummary {
	return gateSummary{Command: g.Command, SHA: g.SHA, State: g.State, ExitCode: g.ExitCode, DurationMs: g.DurationMs,
		ValidatorRequired: g.State == store.GateInconclusive}
}

// attachGate records the gate result in the handoff's verification: PASS as
// verified, INCONCLUSIVE as unknown (unverified, validator required).
func attachGate(v *store.HandoffVerification, g store.HandoffGate) {
	line := fmt.Sprintf("builder gate `%s` at %s: %s (exit %d, %dms)", g.Command, g.SHA, g.State, g.ExitCode, g.DurationMs)
	if g.State == store.GatePass {
		v.Verified = append(v.Verified, line)
		return
	}
	v.Unknown = append(v.Unknown, line+"; unverified, a validator is required")
}

// gateEvidence is the validator-prompt section for the gate result stored
// for (taskID, sha); "" when there is none.
func gateEvidence(db *store.Store, taskID int64, sha string) string {
	g, ok, err := db.GetHandoffGate(taskID, sha)
	if err != nil || !ok {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "\n## Builder gate (daemon-run before the handoff, evidence)\n")
	fmt.Fprintf(&b, "`%s` at %s: %s (exit %d, %dms).\n", g.Command, g.SHA, g.State, g.ExitCode, g.DurationMs)
	if g.State == store.GateInconclusive {
		b.WriteString("INCONCLUSIVE is not a pass: check what the gate could not verify yourself.\n")
	}
	if g.OutputTail != "" {
		fmt.Fprintf(&b, "Output tail:\n%s\n", g.OutputTail)
	}
	return b.String()
}
