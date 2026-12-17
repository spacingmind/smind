package fasttools

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

// The check runner (#1653, stage 2): fast_check runs a few check commands
// (build, test, lint) in the root in one call. Every command is passed to the
// command check first, as a shell command; anything but an allow stops that
// command. Each command has its own timeout, its process tree is killed when
// the timeout passes, and its output is capped.
const (
	// MaxChecks is the most commands in one fast_check call.
	MaxChecks = 5
	// MaxCheckCommandBytes caps the length of one command.
	MaxCheckCommandBytes = 4 << 10
	// DefaultCheckTimeout bounds a command that names no timeout.
	DefaultCheckTimeout = 120 * time.Second
	// MaxCheckTimeout is the longest timeout a command may ask for.
	MaxCheckTimeout = 600 * time.Second
	// MaxCheckOutputBytes caps one command's output (stdout and stderr
	// together); the end is kept, since that is where failures are reported.
	MaxCheckOutputBytes = 12 << 10
	// checkWaitDelay is how long a killed command's pipes may stay open.
	checkWaitDelay = 2 * time.Second
)

// Check statuses.
const (
	CheckPassed  = "passed"
	CheckFailed  = "failed"
	CheckTimeout = "timeout"
	CheckRefused = "refused"
	CheckSkipped = "skipped"
	CheckError   = "error"
)

// ErrNoCommandCheck refuses a command when no command check is set.
var ErrNoCommandCheck = errors.New("no command check is configured")

// CheckCommand is one command of a fast_check call.
type CheckCommand struct {
	// Command is a shell command, run with sh -c in the root.
	Command string
	// TimeoutSeconds is the command's timeout; 0 means DefaultCheckTimeout,
	// and it may not exceed MaxCheckTimeout.
	TimeoutSeconds int
}

// CheckResult is what one command did.
type CheckResult struct {
	Command    string `json:"command"`
	Status     string `json:"status"`
	ExitCode   *int   `json:"exitCode,omitempty"`
	DurationMs int64  `json:"durationMs"`
	Output     string `json:"output,omitempty"`
	// Truncated says the output was cut to its last MaxCheckOutputBytes.
	Truncated bool   `json:"truncated,omitempty"`
	Error     string `json:"error,omitempty"`
}

// SetCommandCheck sets the check that decides whether a command may run. It
// is called with each command's text before the command starts; an error
// refuses that command.
func (t *Tools) SetCommandCheck(check func(command string) error) { t.cmdCheck = check }

// Check runs up to MaxChecks commands in order. A refused command is not run
// and does not stop the others; with stopOnFailure, the commands after the
// first one that does not pass are skipped.
func (t *Tools) Check(ctx context.Context, cmds []CheckCommand, stopOnFailure bool) ([]CheckResult, error) {
	if len(cmds) == 0 {
		return nil, errors.New("fast_check: no commands")
	}
	if len(cmds) > MaxChecks {
		return nil, fmt.Errorf("fast_check: at most %d commands per call", MaxChecks)
	}
	out := make([]CheckResult, 0, len(cmds))
	stop := false
	for _, c := range cmds {
		cmd := strings.TrimSpace(c.Command)
		res := CheckResult{Command: cmd}
		switch {
		case stop:
			res.Status = CheckSkipped
		case cmd == "":
			res.Status, res.Error = CheckError, "empty command"
		case len(cmd) > MaxCheckCommandBytes:
			res.Status, res.Error = CheckError, fmt.Sprintf("command longer than %d bytes", MaxCheckCommandBytes)
		case c.TimeoutSeconds < 0 || time.Duration(c.TimeoutSeconds)*time.Second > MaxCheckTimeout:
			res.Status, res.Error = CheckError, fmt.Sprintf("timeoutSeconds must be 0 to %d", int(MaxCheckTimeout/time.Second))
		default:
			if err := t.allowCommand(cmd); err != nil {
				res.Status, res.Error = CheckRefused, err.Error()
			} else {
				timeout := DefaultCheckTimeout
				if c.TimeoutSeconds > 0 {
					timeout = time.Duration(c.TimeoutSeconds) * time.Second
				}
				res = t.runCheck(ctx, cmd, timeout)
			}
		}
		if ctx.Err() != nil && res.Status == "" {
			res.Status = CheckSkipped
		}
		if stopOnFailure && res.Status != CheckPassed && res.Status != CheckSkipped {
			stop = true
		}
		out = append(out, res)
	}
	return out, nil
}

func (t *Tools) allowCommand(cmd string) error {
	if t.cmdCheck == nil {
		return ErrNoCommandCheck
	}
	return t.cmdCheck(cmd)
}

// runCheck runs one allowed command in the root with its timeout.
func (t *Tools) runCheck(ctx context.Context, command string, timeout time.Duration) CheckResult {
	res := CheckResult{Command: command}
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(cctx, "sh", "-c", command)
	cmd.Dir = t.root
	cmd.Env = checkEnv(os.Environ())
	cmd.Stdin = nil
	checkOwnProcessGroup(cmd)
	cmd.Cancel = func() error { return checkKillTree(cmd) }
	cmd.WaitDelay = checkWaitDelay
	buf := &tailBuffer{max: MaxCheckOutputBytes}
	cmd.Stdout, cmd.Stderr = buf, buf
	start := time.Now()
	err := cmd.Run()
	res.DurationMs = time.Since(start).Milliseconds()
	res.Output, res.Truncated = buf.String(), buf.cut
	switch {
	case errors.Is(cctx.Err(), context.DeadlineExceeded) && ctx.Err() == nil:
		res.Status = CheckTimeout
		res.Error = fmt.Sprintf("killed after %s", timeout)
	case ctx.Err() != nil:
		res.Status, res.Error = CheckError, "cancelled"
	case err == nil:
		code := 0
		res.ExitCode, res.Status = &code, CheckPassed
	default:
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			code := exit.ExitCode()
			res.ExitCode, res.Status = &code, CheckFailed
		} else {
			res.Status, res.Error = CheckError, err.Error()
		}
	}
	return res
}

// checkEnv is the agent's environment without smind's own run identity and
// daemon home, so a check command runs as plain project tooling.
func checkEnv(base []string) []string {
	out := make([]string, 0, len(base)+1)
	for _, kv := range base {
		k, _, _ := strings.Cut(kv, "=")
		if strings.HasPrefix(strings.ToUpper(k), "SMIND_") || k == "GIT_TERMINAL_PROMPT" {
			continue
		}
		out = append(out, kv)
	}
	return append(out, "GIT_TERMINAL_PROMPT=0")
}

// tailBuffer keeps the last max bytes written to it.
type tailBuffer struct {
	max int
	buf []byte
	cut bool
}

func (b *tailBuffer) Write(p []byte) (int, error) {
	b.buf = append(b.buf, p...)
	if over := len(b.buf) - b.max; over > 0 {
		b.buf = append(b.buf[:0], b.buf[over:]...)
		b.cut = true
	}
	return len(p), nil
}

func (b *tailBuffer) String() string { return strings.ToValidUTF8(string(b.buf), "") }
