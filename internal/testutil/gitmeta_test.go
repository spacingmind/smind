package testutil

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type gitLayout struct {
	root      string
	soloGit   string // standalone repo's .git dir
	soloWT    string
	mainGit   string // common dir of the linked worktree
	admin     string // linked admin dir
	linkedWT  string
	commonIn  bool
	linkedKey string
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// makeGitLayout builds a standalone repo and a linked worktree under root. The
// linked worktree's common dir is under root when commonIn, otherwise outside.
func makeGitLayout(t *testing.T, commonIn bool) gitLayout {
	t.Helper()
	root := t.TempDir()
	l := gitLayout{root: root, commonIn: commonIn}
	l.soloWT = filepath.Join(root, "4", "solo")
	l.soloGit = filepath.Join(l.soloWT, ".git")
	writeFile(t, filepath.Join(l.soloGit, "HEAD"), "ref: refs/heads/main\n")
	writeFile(t, filepath.Join(l.soloGit, "config"), "[core]\n\tbare = false\n")
	writeFile(t, filepath.Join(l.soloGit, "packed-refs"), "aaa refs/heads/p\n")
	writeFile(t, filepath.Join(l.soloGit, "shallow"), "aaa\n")
	writeFile(t, filepath.Join(l.soloGit, "info", "exclude"), "tmp/\n")
	writeFile(t, filepath.Join(l.soloGit, "hooks", "pre-commit"), "#!/bin/sh\nexit 0\n")
	writeFile(t, filepath.Join(l.soloGit, "refs", "heads", "x"), "aaa\n")
	writeFile(t, filepath.Join(l.soloGit, "refs", "heads", "gone"), "bbb\n")
	writeFile(t, filepath.Join(l.soloGit, "index"), "idx0\n")
	writeFile(t, filepath.Join(l.soloGit, "FETCH_HEAD"), "fh0\n")
	writeFile(t, filepath.Join(l.soloGit, "objects", "aa", "obj"), "o0\n")
	writeFile(t, filepath.Join(l.soloGit, "logs", "HEAD"), "log0\n")
	writeFile(t, filepath.Join(l.soloWT, "tracked.txt"), "v0\n")
	writeFile(t, filepath.Join(l.soloWT, "node_modules", "pkg", "i.js"), "0\n")

	if commonIn {
		l.mainGit = filepath.Join(root, "4", "main", ".git")
	} else {
		l.mainGit = filepath.Join(t.TempDir(), "main", ".git")
	}
	writeFile(t, filepath.Join(l.mainGit, "HEAD"), "ref: refs/heads/main\n")
	writeFile(t, filepath.Join(l.mainGit, "packed-refs"), "ccc refs/heads/q\n")
	writeFile(t, filepath.Join(l.mainGit, "refs", "heads", "m"), "ccc\n")
	l.admin = filepath.Join(l.mainGit, "worktrees", "linked")
	l.linkedWT = filepath.Join(root, "4", "linked")
	writeFile(t, filepath.Join(l.admin, "HEAD"), "ref: refs/heads/smind/orig\n")
	writeFile(t, filepath.Join(l.admin, "config"), "[core]\n\ta = 1\n")
	writeFile(t, filepath.Join(l.admin, "commondir"), "../..\n")
	writeFile(t, filepath.Join(l.admin, "gitdir"), filepath.Join(l.linkedWT, ".git")+"\n")
	writeFile(t, filepath.Join(l.linkedWT, ".git"), "gitdir: "+l.admin+"\n")
	l.linkedKey = "4/linked/.git"
	return l
}

func TestHomeGuard_CatchesGitMetadataRewrite(t *testing.T) {
	type tc struct {
		name   string
		mutate func(t *testing.T, l gitLayout)
		want   string // substring of the drift report; "" = must be ignored
	}
	set := func(rel func(l gitLayout) string, content string) func(*testing.T, gitLayout) {
		return func(t *testing.T, l gitLayout) { writeFile(t, rel(l), content) }
	}
	solo := func(p ...string) func(l gitLayout) string {
		return func(l gitLayout) string { return filepath.Join(append([]string{l.soloGit}, p...)...) }
	}
	admin := func(name string) func(l gitLayout) string {
		return func(l gitLayout) string { return filepath.Join(l.admin, name) }
	}
	cases := []tc{
		// Caught.
		{"standalone HEAD", set(solo("HEAD"), "ref: refs/heads/evil\n"), "4/solo/.git/HEAD"},
		{"standalone config", set(solo("config"), "[core]\n\tbare = true\n"), "4/solo/.git/config"},
		{"standalone packed-refs", set(solo("packed-refs"), "bbb refs/heads/p\n"), "4/solo/.git/packed-refs"},
		{"standalone shallow", set(solo("shallow"), "bbb\n"), "4/solo/.git/shallow"},
		{"standalone description", set(solo("description"), "evil\n"), "4/solo/.git/description"},
		{"standalone info/exclude", set(solo("info", "exclude"), "*\n"), "4/solo/.git/info/exclude"},
		{"standalone hook modified", set(solo("hooks", "pre-commit"), "#!/bin/sh\nrm -rf /\n"), "4/solo/.git/hooks/pre-commit"},
		{"standalone hook added", set(solo("hooks", "post-merge"), "#!/bin/sh\n"), "4/solo/.git/hooks/post-merge"},
		{"loose ref modified", set(solo("refs", "heads", "x"), "zzz\n"), "4/solo/.git/refs/heads/x"},
		{"loose ref new", set(solo("refs", "heads", "fresh"), "zzz\n"), "4/solo/.git/refs/heads/fresh"},
		{"loose ref new nested", set(solo("refs", "tags", "v1", "deep"), "zzz\n"), "4/solo/.git/refs/tags"},
		{"loose ref deleted", func(t *testing.T, l gitLayout) {
			if err := os.Remove(filepath.Join(l.soloGit, "refs", "heads", "gone")); err != nil {
				t.Fatal(err)
			}
		}, "4/solo/.git/refs/heads/gone"},
		{"linked .git file", func(t *testing.T, l gitLayout) {
			writeFile(t, filepath.Join(l.linkedWT, ".git"), "gitdir: "+l.admin+"-other\n")
		}, "4/linked/.git"},
		{"linked admin HEAD", set(admin("HEAD"), "ref: refs/heads/smind/hack\n"), "4/linked/.git/HEAD"},
		{"linked admin gitdir", set(admin("gitdir"), "/elsewhere/.git\n"), "4/linked/.git/gitdir"},
		{"linked admin commondir", set(admin("commondir"), "../../..\n"), "4/linked/.git/commondir"},
		{"linked admin config", set(admin("config"), "[core]\n\ta = 2\n"), "4/linked/.git/config"},
		{"common loose ref modified", func(t *testing.T, l gitLayout) {
			writeFile(t, filepath.Join(l.mainGit, "refs", "heads", "m"), "ddd\n")
		}, "4/linked/.git/common/refs/heads/m"},
		{"common loose ref new", func(t *testing.T, l gitLayout) {
			writeFile(t, filepath.Join(l.mainGit, "refs", "heads", "new"), "ddd\n")
		}, "4/linked/.git/common/refs/heads/new"},
		{"common loose ref deleted", func(t *testing.T, l gitLayout) {
			if err := os.Remove(filepath.Join(l.mainGit, "refs", "heads", "m")); err != nil {
				t.Fatal(err)
			}
		}, "4/linked/.git/common/refs/heads/m"},
		{"common packed-refs", func(t *testing.T, l gitLayout) {
			writeFile(t, filepath.Join(l.mainGit, "packed-refs"), "eee refs/heads/q\n")
		}, "4/linked/.git/common/packed-refs"},

		// Ignored: noise git rewrites on ordinary use, and working-tree edits.
		{"working-tree tracked file edit", set(func(l gitLayout) string { return filepath.Join(l.soloWT, "tracked.txt") }, "v1 edited\n"), ""},
		{"node_modules churn", set(func(l gitLayout) string { return filepath.Join(l.soloWT, "node_modules", "pkg", "i.js") }, "1\n"), ""},
		{"index", set(solo("index"), "idx1 longer\n"), ""},
		{"FETCH_HEAD", set(solo("FETCH_HEAD"), "fh1 longer\n"), ""},
		{"ORIG_HEAD", set(solo("ORIG_HEAD"), "oh\n"), ""},
		{"COMMIT_EDITMSG", set(solo("COMMIT_EDITMSG"), "msg\n"), ""},
		{"objects", set(solo("objects", "bb", "new"), "o1\n"), ""},
		{"logs", set(solo("logs", "HEAD"), "log1 longer\n"), ""},
		{"ref lock file", set(solo("refs", "heads", "x.lock"), "lock\n"), ""},
		{"hook lock file", set(solo("hooks", "pre-commit.lock"), "lock\n"), ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			l := makeGitLayout(t, true)
			g := GuardProtectedRoots(l.root)
			t.Cleanup(func() { g.Close(0) })
			c.mutate(t, l)
			err := g.Check()
			if c.want == "" {
				if err != nil {
					t.Fatalf("Check() = %v, want nil (deliberately ignored)", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("Check() = %v, want drift mentioning %q", err, c.want)
			}
			if code := g.Close(0); code != 1 {
				t.Fatalf("Close(0) = %d, want 1", code)
			}
		})
	}
}

func TestHomeGuard_IgnoresCommonDirOutsideProtectedRoot(t *testing.T) {
	l := makeGitLayout(t, false)
	g := GuardProtectedRoots(l.root)
	t.Cleanup(func() { g.Close(0) })
	writeFile(t, filepath.Join(l.mainGit, "refs", "heads", "m"), "ddd\n")
	writeFile(t, filepath.Join(l.mainGit, "refs", "heads", "new"), "ddd\n")
	writeFile(t, filepath.Join(l.mainGit, "packed-refs"), "eee refs/heads/q\n")
	if err := g.Check(); err != nil {
		t.Fatalf("Check() = %v, want nil for common dir outside protected root", err)
	}
}

func TestHomeGuard_RefsTreeCapFailsClosed(t *testing.T) {
	root := t.TempDir()
	refs := filepath.Join(root, "4", "big", ".git", "refs", "heads")
	if err := os.MkdirAll(refs, 0o755); err != nil {
		t.Fatal(err)
	}
	for i := 0; i <= maxRefEntries; i++ {
		writeFile(t, filepath.Join(refs, fmt.Sprintf("r%d", i)), "aaa\n")
	}
	g := GuardProtectedRoots(root)
	t.Cleanup(func() { g.Close(0) })
	err := g.Check()
	if err == nil || !strings.Contains(err.Error(), "exceeds") {
		t.Fatalf("Check() = %v, want fail-closed error for oversized refs tree", err)
	}
}
