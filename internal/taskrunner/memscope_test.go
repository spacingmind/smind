package taskrunner

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os/exec"
	"strings"
	"testing"

	"github.com/spacingmind/smind/internal/memscope"
)

// capableHost is a fake Linux host that can enforce caps; nothing it does
// reaches the real machine.
func capableHost() memscope.Host {
	return memscope.Host{
		GOOS:     "linux",
		LookPath: func(name string) (string, error) { return "/usr/bin/" + name, nil },
		ReadFile: func(p string) ([]byte, error) {
			if strings.HasSuffix(p, "cgroup.controllers") {
				return []byte("memory pids\n"), nil
			}
			return nil, fs.ErrNotExist
		},
		Getenv: func(string) string { return "" },
		Run: func(_ context.Context, _ string, args ...string) (string, error) {
			if len(args) > 2 && args[2] == "--property=ControlGroup" {
				return "/user.slice/user-1000.slice/user@1000.service\n", nil
			}
			return "", nil
		},
	}
}

func testScope(t *testing.T) *memscope.Scope {
	t.Helper()
	s := memscope.NewOn(memscope.Limits{MemoryMax: "2G"}, capableHost(), t.Logf).Begin("task-1")
	if s == nil {
		t.Fatal("no scope on a capable host")
	}
	return s
}

func launchTarget(t *testing.T, env []string) string {
	t.Helper()
	if len(env) != 1 || !strings.HasPrefix(env[0], memscope.ExecEnv+"=") {
		t.Fatalf("env = %q", env)
	}
	var spec struct{ Target string }
	if err := json.Unmarshal([]byte(strings.TrimPrefix(env[0], memscope.ExecEnv+"=")), &spec); err != nil {
		t.Fatal(err)
	}
	return spec.Target
}

// TestClaudeScopedLaunch: a claude-native turn with a scope starts the CLI
// through smind's launcher, aimed at the CLI the turn would have run; no
// scope (or no CLI to find) changes nothing.
func TestClaudeScopedLaunch(t *testing.T) {
	noClaude := func(string) (string, error) { return "", exec.ErrNotFound }
	if p, env, err := claudeScopedLaunch(nil, "/opt/claude", noClaude); p != "" || env != nil || err != nil {
		t.Fatalf("no scope: %q %q %v", p, env, err)
	}
	s := testScope(t)

	p, env, err := claudeScopedLaunch(s, "/opt/pinned/claude", noClaude)
	if err != nil || p == "" {
		t.Fatalf("explicit target: %q %v", p, err)
	}
	if got := launchTarget(t, env); got != "/opt/pinned/claude" {
		t.Fatalf("launcher target = %q, want the instance's pinned CLI", got)
	}

	_, env, err = claudeScopedLaunch(s, "", func(name string) (string, error) {
		if name == "claude" {
			return "/home/u/.local/bin/claude", nil
		}
		return "", exec.ErrNotFound
	})
	if err != nil || launchTarget(t, env) != "/home/u/.local/bin/claude" {
		t.Fatalf("discovered target: %q %v", env, err)
	}

	t.Setenv("HOME", t.TempDir())
	if discoverClaudeCLI(noClaude) == "" {
		if p, env, err := claudeScopedLaunch(s, "", noClaude); p != "" || env != nil || err != nil {
			t.Fatalf("no CLI anywhere must leave the SDK to report it: %q %q %v", p, env, err)
		}
	}
}

func TestEndMemScope(t *testing.T) {
	cause := errors.New("boom")
	if err := endMemScope(nil, cause); err != cause {
		t.Fatalf("nil scope: %v", err)
	}
	if err := endMemScope(nil, nil); err != nil {
		t.Fatalf("nil scope, nil err: %v", err)
	}
	s := testScope(t)
	if err := endMemScope(s, cause); err != cause {
		t.Fatalf("a failure with no unit killed at its cap must stay itself: %v", err)
	}
	if err := endMemScope(s, nil); err != nil {
		t.Fatalf("clean turn: %v", err)
	}
	if memScopeFrom(context.Background()) != nil || memScopeFrom(withMemScope(context.Background(), nil)) != nil {
		t.Fatal("no scope in ctx must read nil")
	}
	if memScopeFrom(withMemScope(context.Background(), s)) != s {
		t.Fatal("scope lost in ctx")
	}
}
