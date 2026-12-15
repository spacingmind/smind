package workspace

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/testutil"
)

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// snapshotRepo is a small project folder: a Taskfile, package.json, a
// Makefile, a source tree, a dependency folder and a hidden folder.
func snapshotRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "Taskfile.yml"), "version: '3'\nvars:\n  X: 1\ntasks:\n  build:\n    cmds: [go build ./...]\n  test:\n    cmds: [go test ./...]\n  lint: golangci-lint run\n")
	writeFile(t, filepath.Join(dir, "package.json"), `{"name":"x","scripts":{"dev":"vite","test":"vitest"}}`)
	writeFile(t, filepath.Join(dir, "bun.lock"), "")
	writeFile(t, filepath.Join(dir, "Makefile"), ".PHONY: all\nall: build\nbuild:\n\tgo build\nVAR := 1\n%.o: %.c\n")
	writeFile(t, filepath.Join(dir, "cmd", "app", "main.go"), "package main\n")
	writeFile(t, filepath.Join(dir, "README.md"), "# x\n")
	writeFile(t, filepath.Join(dir, "node_modules", "dep", "index.js"), "")
	writeFile(t, filepath.Join(dir, ".cache", "x"), "")
	return dir
}

func allSections() store.WorkspaceAgentContext {
	c := store.DefaultWorkspaceAgentContext()
	c.Snapshot = true
	return c
}

func TestWorkspaceSnapshot_NonGitFolder(t *testing.T) {
	testutil.Integration(t) // runs git
	t.Parallel()
	dir := snapshotRepo(t)
	got := AgentSnapshot(context.Background(), dir, false, allSections())
	if strings.Contains(got, "Git:") {
		t.Errorf("a non-git folder must have no git line:\n%s", got)
	}
	for _, want := range []string{
		snapshotHeader, snapshotFooter,
		"cmd/\n  app/\n",
		"node_modules/ (not expanded)",
		"README.md\n",
		"- Taskfile.yml (task <name>): build, test, lint",
		"- package.json (bun run <name>): dev, test",
		"- Makefile (make <name>): all, build",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("snapshot lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, ".cache") {
		t.Errorf("hidden folders must be left out:\n%s", got)
	}
	if strings.Contains(got, ".PHONY") || strings.Contains(got, "%.o") || strings.Contains(got, "VAR") {
		t.Errorf("snapshot lists a special, pattern or variable line as a make target:\n%s", got)
	}
	// A gitless task never runs git, whatever the switch says.
	if g := AgentSnapshot(context.Background(), dir, true, allSections()); strings.Contains(g, "Git:") {
		t.Errorf("gitless snapshot has a git line:\n%s", g)
	}
}

func TestWorkspaceSnapshot_GitState(t *testing.T) {
	testutil.Integration(t) // runs git
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	dir := snapshotRepo(t)
	cmd := exec.Command("git", "init", "-q", "-b", "trunk", dir)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Skipf("git init: %v: %s", err, out)
	}
	got := AgentSnapshot(context.Background(), dir, false, allSections())
	if !strings.Contains(got, "Git: on trunk (no commits yet); 0 changed, ") || !strings.Contains(got, "untracked.") {
		t.Errorf("git line missing or wrong:\n%s", got)
	}
}

func TestFormatGitStatus(t *testing.T) {
	t.Parallel()
	cases := []struct{ in, want string }{
		{"## main...origin/main\n", "Git: on main, up to date with origin/main; clean."},
		{"## main...origin/main [ahead 2, behind 1]\n M a.go\n?? b.go\n", "Git: on main, ahead 2, behind 1 vs origin/main; 1 changed, 1 untracked."},
		{"## feat\n", "Git: on feat (no upstream); clean."},
		{"## feat...origin/feat [gone]\n", "Git: on feat, upstream origin/feat is gone; clean."},
		{"## HEAD (no branch)\nA  x\n", "Git: detached HEAD; 1 changed, 0 untracked."},
		{"## No commits yet on main\n", "Git: on main (no commits yet); clean."},
		{"garbage", ""},
	}
	for _, c := range cases {
		if got := formatGitStatus(c.in); got != c.want {
			t.Errorf("formatGitStatus(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestWorkspaceSnapshot_CapAndTimeBudget(t *testing.T) {
	testutil.Integration(t) // runs git
	t.Parallel()
	dir := snapshotRepo(t)
	for i := 0; i < 30; i++ {
		writeFile(t, filepath.Join(dir, fmt.Sprintf("pkg%02d", i), "a.go"), "")
	}
	// Over readDirMax entries in one folder: read is bounded, shown as a count.
	for i := 0; i < readDirMax+20; i++ {
		writeFile(t, filepath.Join(dir, "huge", fmt.Sprintf("f%04d", i)), "")
	}
	c := allSections()
	start := time.Now()
	full := AgentSnapshot(context.Background(), dir, false, c)
	if elapsed := time.Since(start); elapsed > 2*AgentSnapshotTimeBudget {
		t.Errorf("snapshot took %v, budget %v", elapsed, AgentSnapshotTimeBudget)
	}
	if !strings.Contains(full, "huge/ (over ") {
		t.Errorf("a huge folder should show as a count:\n%s", full)
	}
	for _, limit := range []int{store.AgentContextMinByteCap, 400, 700, c.ByteCap} {
		c.ByteCap = limit
		got := AgentSnapshot(context.Background(), dir, false, c)
		if len(got) > limit {
			t.Errorf("cap %d: snapshot is %d bytes:\n%s", limit, len(got), got)
		}
		if got != "" && (!strings.HasPrefix(got, snapshotHeader) || !strings.HasSuffix(got, snapshotFooter)) {
			t.Errorf("cap %d: snapshot lost its frame:\n%s", limit, got)
		}
	}
	c.ByteCap = 700
	if got := AgentSnapshot(context.Background(), dir, false, c); !strings.Contains(got, "tree cut to fit") && len(full) > 700 {
		t.Errorf("a cut tree must say so:\n%s", got)
	}
}

func TestSnapshot_SkipsHomeAndRoot(t *testing.T) {
	t.Parallel()
	c := allSections()
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		if got := AgentSnapshot(context.Background(), home, true, c); got != "" {
			t.Errorf("home directory snapshot = %q, want none", got)
		}
	}
	root := string(filepath.Separator)
	if v := filepath.VolumeName(os.TempDir()); v != "" {
		root = v + root
	}
	if got := AgentSnapshot(context.Background(), root, true, c); got != "" {
		t.Errorf("filesystem root snapshot = %q, want none", got)
	}
	if got := AgentSnapshot(context.Background(), filepath.Join(t.TempDir(), "missing"), true, c); got != "" {
		t.Errorf("missing folder snapshot = %q, want none", got)
	}
}

func TestSnapshotToggles_Applied(t *testing.T) {
	t.Parallel()
	dir := snapshotRepo(t)
	c := allSections()
	c.Tree = false
	got := AgentSnapshot(context.Background(), dir, true, c)
	if strings.Contains(got, "Tree (") || !strings.Contains(got, "Commands found") {
		t.Errorf("tree off, commands on:\n%s", got)
	}
	c.Tree, c.Commands = true, false
	got = AgentSnapshot(context.Background(), dir, true, c)
	if !strings.Contains(got, "Tree (") || strings.Contains(got, "Commands found") {
		t.Errorf("tree on, commands off:\n%s", got)
	}
	c.Tree = false
	if got := AgentSnapshot(context.Background(), dir, true, c); got != "" {
		t.Errorf("every section off: snapshot = %q, want none", got)
	}
}

func TestAgentContextSeed_SnapshotSwitchAndNotes(t *testing.T) {
	t.Parallel()
	dir := snapshotRepo(t)
	c := store.DefaultWorkspaceAgentContext()
	if !c.Snapshot {
		t.Fatal("the snapshot is off by default; it is on by default (Human decision 2026-12-15)")
	}
	c.Snapshot = false
	if got := AgentContextSeed(context.Background(), dir, true, c); got != "" {
		t.Errorf("snapshot off, no notes = %q, want nothing", got)
	}
	c.Notes = "Use task test.\nNever touch vendor/."
	got := AgentContextSeed(context.Background(), dir, true, c)
	if got != notesHeader+"Use task test.\nNever touch vendor/.\n"+notesFooter+"\n" {
		t.Errorf("notes only = %q", got)
	}
	c.Snapshot = true
	got = AgentContextSeed(context.Background(), dir, true, c)
	if !strings.HasPrefix(got, snapshotHeader) || !strings.Contains(got, snapshotFooter+notesHeader) || !strings.HasSuffix(got, notesFooter+"\n") {
		t.Errorf("snapshot then notes, then a blank line:\n%s", got)
	}
}
