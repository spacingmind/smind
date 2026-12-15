package sshtarget

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
)

// ExecEnv carries a launch spec to a smind process started as the agent's
// launcher (see Launcher and MaybeExec).
const ExecEnv = "SMIND_SSH_EXEC"

// ForwardEnvKeys are the only variables that travel to the remote agent: the
// CLI's own dialog deadline and client label. Nothing else from the daemon's
// environment (tokens, task env) leaves the machine.
var ForwardEnvKeys = []string{"CLAUDE_CODE_USER_DIALOG_TIMEOUT_MS", "CLAUDE_AGENT_SDK_CLIENT_APP"}

type launchSpec struct {
	Target Target   `json:"target"`
	Dir    string   `json:"dir"`
	Env    []string `json:"env,omitempty"`
}

// Launcher is for a spawner that takes only a program path, not argv (the
// Claude SDK's WithCLIPath): it returns this smind executable and one env entry.
// Started that way, smind's MaybeExec runs the remote agent in remoteDir over
// ssh with the arguments it was given, and its stdio is the ssh pipe.
// forwardEnv is the run's environment; only ForwardEnvKeys survive.
func Launcher(t Target, remoteDir string, forwardEnv []string) (cliPath string, env []string, err error) {
	if err := t.Validate(); err != nil {
		return "", nil, err
	}
	if err := checkAbs(remoteDir); err != nil {
		return "", nil, fmt.Errorf("ssh launcher: %w", err)
	}
	self, err := os.Executable()
	if err != nil {
		return "", nil, fmt.Errorf("ssh launcher: locating smind: %w", err)
	}
	spec := launchSpec{Target: t, Dir: remoteDir}
	for _, e := range forwardEnv {
		for _, k := range ForwardEnvKeys {
			if strings.HasPrefix(e, k+"=") {
				spec.Env = append(spec.Env, e)
			}
		}
	}
	b, err := json.Marshal(spec)
	if err != nil {
		return "", nil, err
	}
	return self, []string{ExecEnv + "=" + string(b)}, nil
}

// RemoteCommand is the shell command the remote runs for the agent.
func RemoteCommand(t Target, dir string, env, args []string) string {
	var b strings.Builder
	b.WriteString("cd " + Quote(dir) + " && exec env")
	for _, e := range env {
		b.WriteString(" " + Quote(e))
	}
	b.WriteString(" " + Quote(t.ClaudeCommand()))
	for _, a := range args {
		b.WriteString(" " + Quote(a))
	}
	return b.String()
}

// LaunchArgv is the argv MaybeExec runs: ssh (BatchMode, host keys verified)
// with the remote agent command.
func LaunchArgv(raw string, args []string) ([]string, error) {
	var spec launchSpec
	if err := json.Unmarshal([]byte(raw), &spec); err != nil {
		return nil, fmt.Errorf("%s: %w", ExecEnv, err)
	}
	if err := spec.Target.Validate(); err != nil {
		return nil, err
	}
	if spec.Dir == "" {
		return nil, errors.New(ExecEnv + ": incomplete command")
	}
	for _, e := range spec.Env {
		if !hasForwardKey(e) {
			return nil, errors.New(ExecEnv + ": unexpected environment entry")
		}
	}
	argv := append([]string{"ssh"}, BaseArgs(spec.Target)...)
	return append(argv, RemoteCommand(spec.Target, spec.Dir, spec.Env, args)), nil
}

func hasForwardKey(e string) bool {
	for _, k := range ForwardEnvKeys {
		if strings.HasPrefix(e, k+"=") {
			return true
		}
	}
	return false
}

func withoutEnv(env []string, key string) []string {
	out := make([]string, 0, len(env))
	for _, e := range env {
		if !strings.HasPrefix(e, key+"=") {
			out = append(out, e)
		}
	}
	return out
}
