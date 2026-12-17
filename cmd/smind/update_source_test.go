package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/testutil"
)

// TestUpdateFromSource_RefusedInAgentRun: the command is on the human-only
// table, so an agent run is refused before anything is built (#1424 AC4).
func TestUpdateFromSource_RefusedInAgentRun(t *testing.T) {
	for _, env := range []string{"SMIND_RUN_ID", "SMIND_AGENT_RUN"} {
		t.Run(env, func(t *testing.T) {
			t.Setenv("SMIND_RUN_ID", "")
			t.Setenv("SMIND_AGENT_RUN", "")
			t.Setenv(env, "run-1")
			code := 0
			msg := captureStderr(t, func() { code = run([]string{"update", "--from-source", "origin/develop"}) })
			if code != 1 || !strings.Contains(msg, "is for humans") {
				t.Fatalf("code %d, stderr %q", code, msg)
			}
		})
	}
}

func TestParseSourceUpdateArgs(t *testing.T) {
	f, err := parseSourceUpdateArgs([]string{"--from-source", "origin/develop", "--repo=/src/smind", "--app", "--drain-timeout", "2m"})
	if err != nil || f.ref != "origin/develop" || f.repo != "/src/smind" || !f.app || f.drainTimeout != 2*time.Minute {
		t.Fatalf("f = %+v, err %v", f, err)
	}
	for _, bad := range [][]string{
		{"--from-source"}, {"--from-source", "--app"}, {"--from-source="}, {"--from-source", "x", "--check"},
		{"--from-source", "x", "--drain-timeout", "soon"}, {"--from-source", "x", "extra"},
	} {
		if _, err := parseSourceUpdateArgs(bad); err == nil {
			t.Errorf("parseSourceUpdateArgs(%q) accepted", bad)
		}
	}
	if !hasFromSource([]string{"--from-source=v"}) || hasFromSource([]string{"--check"}) {
		t.Fatal("hasFromSource")
	}
}

// TestUpdateFromSource_BuildFails_NoChange: a ref that is not a commit stops
// the build before any worktree or staged binary exists (#1424 AC2).
func TestUpdateFromSource_BuildFails_NoChange(t *testing.T) {
	testutil.Integration(t)
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("needs git")
	}
	repo := t.TempDir()
	if out, err := exec.Command("git", "init", "-q", repo).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	stage := t.TempDir()
	buildDir := filepath.Join(t.TempDir(), "build", "source-update")
	_, err := buildFromSource(context.Background(), repo, buildDir, "no-such-ref", stage)
	if err == nil || !strings.Contains(err.Error(), "not a commit") {
		t.Fatalf("err = %v", err)
	}
	if _, err := os.Stat(buildDir); !os.IsNotExist(err) {
		t.Fatalf("build dir created: %v", err)
	}
	if left, _ := os.ReadDir(stage); len(left) != 0 {
		t.Fatalf("staged files left: %v", left)
	}
}

func TestSourceRepo_RefusesOtherRepos(t *testing.T) {
	if _, err := sourceRepo(t.TempDir()); err == nil {
		t.Fatal("a directory without cmd/smind was accepted")
	}
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "cmd", "smind"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got, err := sourceRepo(dir); err != nil || got != dir {
		t.Fatalf("sourceRepo = %q, %v", got, err)
	}
}

func TestCopyExecutable(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "a")
	if err := os.WriteFile(src, []byte("bin"), 0o600); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(dir, "b")
	if err := copyExecutable(src, dst); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(dst); err != nil || string(b) != "bin" {
		t.Fatalf("dst = %q, %v", b, err)
	}
	if _, err := os.Stat(dst + ".tmp"); !os.IsNotExist(err) {
		t.Fatal("temp file left")
	}
}

func TestVacuumInto_NoDatabase(t *testing.T) {
	ok, err := vacuumInto(context.Background(), filepath.Join(t.TempDir(), "smind.db"), filepath.Join(t.TempDir(), "copy.db"))
	if ok || err != nil {
		t.Fatalf("ok %v err %v, want nothing to back up", ok, err)
	}
}
