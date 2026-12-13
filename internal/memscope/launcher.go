package memscope

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
)

// ExecEnv carries a scoped command to a smind process started as a launcher
// (see Launcher and MaybeExec).
const ExecEnv = "SMIND_MEMSCOPE_EXEC"

// launchSpec is ExecEnv's JSON value.
type launchSpec struct {
	// Base is the scope's unit-name prefix; each exec gets its own unit.
	Base string `json:"base"`
	// Prefix is systemd-run's argv up to and including "--", without --unit.
	Prefix []string `json:"prefix"`
	Target string   `json:"target"`
}

// Launcher is for a process whose spawner takes only a program path, not
// argv (the Claude SDK's WithCLIPath): it returns this smind executable as
// the path and one env entry; started that way, smind's MaybeExec execs
// target, with the arguments it was given, in a new unit of the scope. A nil
// scope returns ("", nil, nil): start target directly.
func (s *Scope) Launcher(target string) (cliPath string, env []string, err error) {
	if s == nil {
		return "", nil, nil
	}
	self, err := os.Executable()
	if err != nil {
		return "", nil, fmt.Errorf("memscope: locating smind: %w", err)
	}
	b, err := json.Marshal(launchSpec{Base: s.base, Prefix: s.prefix(false), Target: target})
	if err != nil {
		return "", nil, err
	}
	return self, []string{ExecEnv + "=" + string(b)}, nil
}

// launchArgv is the argv MaybeExec execs: systemd-run with a fresh unit of
// the spec's scope, the target and the launcher's own arguments.
func launchArgv(raw string, args []string) ([]string, error) {
	var spec launchSpec
	if err := json.Unmarshal([]byte(raw), &spec); err != nil {
		return nil, fmt.Errorf("%s: %w", ExecEnv, err)
	}
	if len(spec.Prefix) == 0 || spec.Prefix[0] == "" || spec.Prefix[len(spec.Prefix)-1] != "--" || spec.Target == "" || spec.Base == "" {
		return nil, errors.New(ExecEnv + ": incomplete command")
	}
	argv := withUnit(spec.Prefix, spec.Base+"-"+randHex()+".scope")
	argv = append(argv, spec.Target)
	return append(argv, args...), nil
}

// withoutEnv returns env without any key= entry.
func withoutEnv(env []string, key string) []string {
	out := make([]string, 0, len(env))
	for _, e := range env {
		if !strings.HasPrefix(e, key+"=") {
			out = append(out, e)
		}
	}
	return out
}
