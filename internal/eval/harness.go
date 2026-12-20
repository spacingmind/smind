package eval

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"time"

	"github.com/spacingmind/smind/internal/validation"
)

// Failure kinds the harness itself assigns. An Agent may return any other
// kind (for example a provider's failureKind such as rate_limited); the
// harness records it verbatim.
const (
	KindAgentError  = "agent_error"  // the agent run failed without a classified kind
	KindCheckFailed = "check_failed" // the agent finished but a check did not pass
	KindTimeout     = "timeout"      // the case exceeded its time limit
	KindSetupError  = "setup_error"  // no worktree, so the agent never ran
)

// DefaultCaseTimeout bounds one case's agent run and its checks.
const DefaultCaseTimeout = 15 * time.Minute

// Target names what the set runs against. The harness only records it.
type Target struct {
	Profile  string `json:"profile,omitempty"`
	Provider string `json:"provider,omitempty"`
	Model    string `json:"model,omitempty"`
}

// Sandbox is the isolated place one case runs in.
type Sandbox struct {
	Dir string
	// TaskID is set when the sandbox is a daemon task (live runs); 0 otherwise.
	TaskID int64
	// Close releases the sandbox once the checks have run. May be nil.
	Close func()
}

// Worktrees hands out one isolated sandbox per case.
type Worktrees interface {
	Open(ctx context.Context, name, base string) (Sandbox, error)
}

// AgentRun is what the agent run reports for a case.
type AgentRun struct {
	RunID       string
	CostUSD     float64
	FailureKind string // "" when the run completed
	Err         string
}

// Agent runs one case's prompt in its sandbox. A non-nil error means the
// agent could not be driven at all; a run that failed is reported through
// AgentRun.FailureKind/Err instead.
type Agent interface {
	Run(ctx context.Context, sb Sandbox, c Case, t Target) (AgentRun, error)
}

// CheckRunner runs one validated check command (the validation runner shape).
type CheckRunner = validation.TestRunner

// Harness runs eval sets. Zero values: DefaultCaseTimeout and `go test`/
// vitest execution through os/exec.
type Harness struct {
	Worktrees Worktrees
	Agent     Agent
	Checks    CheckRunner
	Timeout   time.Duration
	Now       func() time.Time
	// Stop, if set, ends the run after a scored case and finalizes the partial result.
	Stop func() bool
}

// Run executes cases of set sequentially and returns the Result.
// A failing case never stops the set.
func (h *Harness) Run(ctx context.Context, set Set, t Target) (Result, error) {
	if err := set.Validate(); err != nil {
		return Result{}, err
	}
	if h.Worktrees == nil || h.Agent == nil {
		return Result{}, fmt.Errorf("eval harness needs Worktrees and an Agent")
	}
	now := h.Now
	if now == nil {
		now = time.Now
	}
	res := Result{ID: newRunID(now()), Set: set.Name, Target: t, StartedAt: now().UTC()}
	for _, c := range set.Cases {
		if err := ctx.Err(); err != nil {
			return res, err
		}
		res.Cases = append(res.Cases, h.runCase(ctx, set, c, t, now))
		if h.Stop != nil && h.Stop() {
			break
		}
	}
	res.finish(now().UTC())
	return res, nil
}

func (h *Harness) runCase(ctx context.Context, set Set, c Case, t Target, now func() time.Time) (cr CaseResult) {
	start := now()
	cr = CaseResult{ID: c.ID, Status: StatusFail}
	defer func() {
		cr.DurationMs = now().Sub(start).Milliseconds()
		if cr.Status == StatusFail && cr.RunID != "" {
			cr.RunLink = "smind task logs " + cr.RunID
		}
	}()

	limit := h.Timeout
	if limit <= 0 {
		limit = DefaultCaseTimeout
	}
	if c.TimeoutSec > 0 {
		limit = time.Duration(c.TimeoutSec) * time.Second
	}
	cctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()

	sb, err := h.Worktrees.Open(cctx, set.Name+"-"+c.ID, set.Base)
	if err != nil {
		cr.FailureKind, cr.FailureDetail = KindSetupError, err.Error()
		return cr
	}
	if sb.Close != nil {
		defer sb.Close()
	}
	cr.Worktree, cr.TaskID = sb.Dir, sb.TaskID

	run, err := h.Agent.Run(cctx, sb, c, t)
	cr.RunID, cr.CostUSD = run.RunID, run.CostUSD
	switch {
	case cctx.Err() != nil:
		cr.FailureKind, cr.FailureDetail = KindTimeout, fmt.Sprintf("case exceeded %s", limit)
		return cr
	case err != nil:
		cr.FailureKind, cr.FailureDetail = KindAgentError, err.Error()
		return cr
	case run.FailureKind != "" || run.Err != "":
		cr.FailureKind, cr.FailureDetail = run.FailureKind, run.Err
		if cr.FailureKind == "" {
			cr.FailureKind = KindAgentError
		}
		return cr
	}

	runner := h.Checks
	if runner == nil {
		runner = execCheck
	}
	for _, ck := range c.Checks {
		argv, dir, perr := validation.ParseTestCommand(ck.Run)
		if perr != nil {
			cr.FailureKind, cr.FailureDetail = KindCheckFailed, perr.Error()
			return cr
		}
		wd := sb.Dir
		if dir != "" {
			wd = sb.Dir + string(os.PathSeparator) + dir
		}
		code, out, rerr := runner(cctx, validation.TestCommand{Argv: argv, Dir: wd, Env: os.Environ()})
		pass := code == 0 && rerr == nil
		cr.Checks = append(cr.Checks, CheckResult{Name: ck.Name, Pass: pass, ExitCode: code, Output: tail(out, 2000)})
		if cctx.Err() != nil {
			cr.FailureKind, cr.FailureDetail = KindTimeout, fmt.Sprintf("case exceeded %s", limit)
			return cr
		}
		if !pass {
			cr.FailureKind, cr.FailureDetail = KindCheckFailed, "check "+ck.Name+" failed"
			return cr
		}
	}
	cr.Status = StatusPass
	return cr
}

func execCheck(ctx context.Context, c validation.TestCommand) (int, string, error) {
	cmd := exec.CommandContext(ctx, c.Argv[0], c.Argv[1:]...)
	cmd.Dir, cmd.Env = c.Dir, c.Env
	out, err := cmd.CombinedOutput()
	if cerr := ctx.Err(); cerr != nil {
		return -1, string(out), cerr
	}
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			return ee.ExitCode(), string(out), nil
		}
		return -1, string(out), err
	}
	return 0, string(out), nil
}

func tail(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[len(s)-n:]
}

func newRunID(t time.Time) string {
	var b [3]byte
	_, _ = rand.Read(b[:])
	return t.UTC().Format("20060102T150405Z") + "-" + hex.EncodeToString(b[:])
}
