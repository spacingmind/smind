package sshtarget

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
)

// BaseArgs is the ssh argv up to and including the destination. BatchMode means
// ssh never prompts: the SSH agent and ssh config are the only credentials.
// StrictHostKeyChecking=yes refuses an unknown or changed host key, so a host is
// trusted only after the user has verified it with a plain `ssh` once; there is
// no trust-on-first-use. Forwarding (agent, X11, ports) is off.
func BaseArgs(t Target) []string {
	args := []string{
		"-T",
		"-o", "BatchMode=yes",
		"-o", "StrictHostKeyChecking=yes",
		"-o", "ForwardAgent=no",
		"-o", "ForwardX11=no",
		"-o", "ClearAllForwardings=yes",
		"-o", "ConnectTimeout=15",
		"-o", "ServerAliveInterval=30",
	}
	if t.Port != 0 {
		args = append(args, "-p", strconv.Itoa(t.Port))
	}
	if t.User != "" {
		args = append(args, "-l", t.User)
	}
	return append(args, "--", t.Host)
}

// Quote single-quotes s for a POSIX shell.
func Quote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// ExecRunner runs commands with the system ssh client.
type ExecRunner struct {
	// SSHPath is the ssh binary; empty means "ssh" from PATH.
	SSHPath string
}

// Output implements Runner.
func (e ExecRunner) Output(ctx context.Context, t Target, remoteCmd string) ([]byte, error) {
	if err := t.Validate(); err != nil {
		return nil, err
	}
	bin := e.SSHPath
	if bin == "" {
		bin = "ssh"
	}
	cmd := exec.CommandContext(ctx, bin, append(BaseArgs(t), remoteCmd)...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if len(msg) > 1024 {
			msg = msg[len(msg)-1024:]
		}
		return nil, fmt.Errorf("ssh %s: %w: %s", t.Host, err, msg)
	}
	return stdout.Bytes(), nil
}
