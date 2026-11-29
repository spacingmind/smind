package workspace

import (
	"os"
	"path/filepath"
	"testing"
)

func swapCase(s string) string {
	b := []rune(s)
	for i, r := range b {
		switch {
		case r >= 'a' && r <= 'z':
			b[i] = r - 32
		case r >= 'A' && r <= 'Z':
			b[i] = r + 32
		}
	}
	return string(b)
}

func Test_folder_rules_refuse_parents_of_home_and_data(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "users", "x")
	data := filepath.Join(root, "dataparent", "smind")
	for _, d := range []string{home, data} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HOME", home)
	t.Setenv("SMIND_HOME", data)
	m := newTestManager(t)
	for _, tc := range []struct{ path, reason string }{
		{filepath.Dir(home), "your home folder itself or a folder that contains it"},
		{filepath.Dir(data), "sMind's own data folder"},
	} {
		if err := os.MkdirAll(tc.path, 0o700); err != nil {
			t.Fatal(err)
		}
		assertRefusedFolder(t, m, tc.path, tc.reason)
	}
}

func Test_folder_rules_refuse_home_spelled_in_another_case(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "homeDir")
	if err := os.MkdirAll(home, 0o700); err != nil {
		t.Fatal(err)
	}
	swapped := filepath.Join(root, swapCase("homeDir"))
	a, errA := os.Stat(home)
	b, errB := os.Stat(swapped)
	if errA != nil || errB != nil || !os.SameFile(a, b) {
		t.Skip("filesystem is case-sensitive")
	}
	t.Setenv("HOME", home)
	t.Setenv("SMIND_HOME", t.TempDir())
	m := newTestManager(t)
	_, err := m.CreateWorkspace(swapped, "", "hard", nil)
	if _, ok := err.(*FolderRefusedError); !ok {
		t.Fatalf("err = %v, want FolderRefusedError", err)
	}
}

func Test_folder_rules_same_folder_or_within_uses_identity(t *testing.T) {
	root := t.TempDir()
	real := filepath.Join(root, "real")
	if err := os.MkdirAll(filepath.Join(real, "a", "b"), 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "link")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(root, "other")
	if err := os.Mkdir(other, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		parent, child string
		want          bool
	}{
		{real, link, true},
		{link, real, true},
		{link, filepath.Join(real, "a", "b"), true},
		{real, filepath.Join(link, "a", "missing", "deeper"), true},
		{real, other, false},
		{filepath.Join(real, "a"), real, false},
		{filepath.Join(root, "nope"), filepath.Join(root, "nope", "x"), true},
	} {
		if got := sameFolderOrWithin(tc.parent, tc.child); got != tc.want {
			t.Errorf("sameFolderOrWithin(%q, %q) = %v, want %v", tc.parent, tc.child, got, tc.want)
		}
	}
	// A case-swapped spelling is the same folder on a case-insensitive volume.
	swapped := filepath.Join(root, swapCase("real"))
	a, _ := os.Stat(real)
	if b, err := os.Stat(swapped); err == nil && os.SameFile(a, b) {
		if !sameFolderOrWithin(real, swapped) || !sameFolderOrWithin(swapped, filepath.Join(real, "a")) {
			t.Error("case-swapped spelling not recognised")
		}
	}
}

func Test_folder_rules_removal_overlap_through_symlinks_and_nesting(t *testing.T) {
	m, ws := inPlaceWorkspace(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	worktrees := filepath.Join(os.Getenv("SMIND_HOME"), "worktrees")
	if err := os.MkdirAll(worktrees, 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(worktrees, "viaLink")
	if err := os.Symlink(ws.Path, link); err != nil {
		t.Fatal(err)
	}
	if err := m.assertRemovable(link); err == nil {
		t.Error("symlink to a workspace folder accepted")
	}
	// direct unit cases on assertRemovablePath
	if err := assertRemovablePath(home, nil); err == nil {
		t.Error("home accepted")
	}
	if err := assertRemovablePath(filepath.Dir(home), nil); err == nil {
		t.Error("parent of home accepted")
	}
	if err := assertRemovablePath(link, []string{ws.Path}); err == nil {
		t.Error("symlink under worktree root accepted")
	}
	outer := t.TempDir()
	inner := filepath.Join(outer, "inner")
	if err := os.Mkdir(inner, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := assertRemovablePath(inner, []string{outer}); err == nil {
		t.Error("path inside a workspace accepted")
	}
	if err := assertRemovablePath(outer, []string{inner}); err == nil {
		t.Error("path containing a workspace accepted")
	}
	if err := assertRemovablePath(t.TempDir(), []string{inner}); err != nil {
		t.Errorf("unrelated path refused: %v", err)
	}
}

func Test_folder_rules_accept_repos_inside_the_data_folder(t *testing.T) {
	data := t.TempDir()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("SMIND_HOME", data)
	m := newTestManager(t)
	git := filepath.Join(data, "repos", "seeded")
	plain := filepath.Join(data, "repos", "plain")
	for _, d := range []string{filepath.Join(git, ".git"), plain} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	assertCreatedFolder(t, m, git, "git")
	assertCreatedFolder(t, m, plain, "none")
}

func Test_folder_rules_no_git_folder_cannot_overlap_another_project(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("SMIND_HOME", t.TempDir())
	m := newTestManager(t)
	root := t.TempDir()
	outer := filepath.Join(root, "outer")
	inner := filepath.Join(outer, "inner")
	if err := os.MkdirAll(inner, 0o700); err != nil {
		t.Fatal(err)
	}
	const reason = "this folder is already a project, or is inside or contains another project"
	assertCreatedFolder(t, m, outer, "none")
	assertRefusedFolder(t, m, outer, reason)
	assertRefusedFolder(t, m, inner, reason)
	link := filepath.Join(root, "link")
	if err := os.Symlink(outer, link); err != nil {
		t.Fatal(err)
	}
	assertRefusedFolder(t, m, link, reason)
	// Contains an existing one.
	root2 := t.TempDir()
	in2 := filepath.Join(root2, "in")
	if err := os.Mkdir(in2, 0o700); err != nil {
		t.Fatal(err)
	}
	assertCreatedFolder(t, m, in2, "none")
	assertRefusedFolder(t, m, root2, reason)
}

func Test_folder_rules_git_workspaces_may_still_overlap(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("SMIND_HOME", t.TempDir())
	m := newTestManager(t)
	repo := t.TempDir()
	if err := os.Mkdir(filepath.Join(repo, ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	assertCreatedFolder(t, m, repo, "git")
	assertCreatedFolder(t, m, repo, "git")
	sub := filepath.Join(repo, "sub")
	if err := os.Mkdir(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	// A folder without git inside any existing project is refused.
	assertRefusedFolder(t, m, sub, "this folder is already a project, or is inside or contains another project")
}
