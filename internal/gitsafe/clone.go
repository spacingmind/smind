package gitsafe

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// CloneCommand isolates a network clone from all repository configuration,
// URL rewrites and inherited Git selectors. Only trusted host credential
// helpers are copied, in environment entries (never credential argv).
func CloneCommand(ctx context.Context, dir string, args ...string) ([]string, []string, error) {
	scanEnv := cloneScanEnv(os.Environ())
	scanCtx, cancel := context.WithTimeout(ctx, scanTimeout)
	defer cancel()
	// Read system and global credential helpers (including macOS Xcode's system
	// osxkeychain helper) without touching any repository-local config.
	cmd := exec.CommandContext(scanCtx, "git", Args("config", "--includes", "--show-scope", "--show-origin", "--null", "--get-regexp", `^credential\.`)...)
	cmd.Dir, cmd.Env = dir, append(scanEnv, "GIT_CEILING_DIRECTORIES="+filepath.Dir(dir))
	out, err := cmd.Output()
	if err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() != 1 {
			return nil, nil, errors.New("cannot read host git credentials")
		}
	}
	entries, err := parseConfigRecords(out)
	if err != nil {
		return nil, nil, errors.New("cannot read host git credentials")
	}
	env := CloneEnv(os.Environ())
	env = append(env, "GIT_CEILING_DIRECTORIES="+filepath.Dir(dir), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_SYSTEM="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1")
	count := 0
	for _, e := range entries {
		if !e.trusted(dir) || !(isCredentialHelperKey(e.key) || e.key == "credential.usehttppath" || isNamedKey(e.key, "credential.", ".usehttppath")) {
			continue
		}
		// Skip keys with '=' or NUL/newline (cannot be passed via GIT_CONFIG_KEY_n) rather than failing every clone.
		if strings.ContainsAny(e.key, "=\x00\n") || strings.ContainsAny(e.value, "\x00\n") {
			continue
		}
		env = append(env, "GIT_CONFIG_KEY_"+strconv.Itoa(count)+"="+e.key, "GIT_CONFIG_VALUE_"+strconv.Itoa(count)+"="+e.value)
		count++
	}
	env = append(env, "GIT_CONFIG_COUNT="+strconv.Itoa(count))
	// A ref-only call obtains StrippedArgs' static overrides without reading
	// ambient repository configuration; the isolated clone has none to scan.
	hardened, err := StrippedArgs(ctx, dir, "config")
	if err != nil {
		return nil, nil, err
	}
	hardened = hardened[:len(hardened)-1]
	hardened = append(hardened, "-c", "protocol.allow=never", "-c", "protocol.https.allow=always", "-c", "protocol.ssh.allow=always", "-c", "submodule.recurse=false", "-c", "fetch.recurseSubmodules=false", "-c", "core.sshCommand=ssh -o BatchMode=yes")
	return append(hardened, args...), env, nil
}

// cloneScanEnv strips inherited GIT_* and SSH_ASKPASS variables for the
// read-only credential config scan without setting GIT_CONFIG_NOSYSTEM=1, so
// trusted system/Xcode helpers (e.g. macOS osxkeychain) are discovered.
func cloneScanEnv(base []string) []string {
	var out []string
	for _, e := range base {
		key, _, _ := strings.Cut(e, "=")
		if strings.HasPrefix(key, "GIT_") || strings.HasPrefix(key, "SSH_ASKPASS") {
			continue
		}
		out = append(out, e)
	}
	out = StrippedEnv(out)
	return append(out, "GIT_TERMINAL_PROMPT=0", "GIT_ASKPASS=true", "SSH_ASKPASS=true", "GIT_SSH_COMMAND=ssh -o BatchMode=yes", "GIT_SSH_VARIANT=ssh")
}

// CloneEnv drops every inherited Git knob, including config injection and
// tracing destinations, before even the credential config read. HOME and the
// SSH agent remain available for the host's own login.
func CloneEnv(base []string) []string {
	out := cloneScanEnv(base)
	return append(out, "GIT_CONFIG_NOSYSTEM=1", "GIT_CEILING_DIRECTORIES=/")
}
