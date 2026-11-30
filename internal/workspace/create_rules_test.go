package workspace

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spacingmind/smind/internal/store"
)

func assertCreatedFolder(t *testing.T, m *Manager, path, vcs string) {
	t.Helper()
	w, err := m.CreateWorkspace(path, "", "hard", nil)
	if err != nil {
		t.Fatalf("CreateWorkspace(%q): %v", path, err)
	}
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		t.Fatal(err)
	}
	stored, err := m.GetWorkspace(w.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Path != real || stored.Vcs != vcs || stored.Title != filepath.Base(path) {
		t.Fatalf("stored workspace = %+v, want path %q, vcs %q, title %q", stored, real, vcs, filepath.Base(path))
	}
}

func assertRefusedFolder(t *testing.T, m *Manager, path, reason string) {
	t.Helper()
	_, err := m.CreateWorkspace(path, "", "hard", nil)
	var refused *FolderRefusedError
	if !errors.As(err, &refused) {
		t.Fatalf("CreateWorkspace(%q) error = %v (%T), want *FolderRefusedError", path, err, err)
	}
	real, resolveErr := filepath.EvalSymlinks(path)
	if resolveErr != nil {
		t.Fatal(resolveErr)
	}
	if refused.Path != real || refused.Reason != reason || !strings.Contains(err.Error(), reason) {
		t.Fatalf("refusal = %+v, want path %q and reason %q", refused, real, reason)
	}
}

func Test_create_workspace_accepts_a_folder_without_git(t *testing.T) {
	folder := t.TempDir()
	if err := os.WriteFile(filepath.Join(folder, "notes.txt"), []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}
	assertCreatedFolder(t, newTestManager(t), folder, store.VcsNone)
}

func Test_create_workspace_with_its_own_git_is_git(t *testing.T) {
	for _, kind := range []string{"directory", "file"} {
		t.Run(kind, func(t *testing.T) {
			folder := t.TempDir()
			entry := filepath.Join(folder, ".git")
			var err error
			if kind == "directory" {
				err = os.Mkdir(entry, 0o700)
			} else {
				err = os.WriteFile(entry, []byte("gitdir: /some/repo/.git/worktrees/linked\n"), 0o600)
			}
			if err != nil {
				t.Fatal(err)
			}
			assertCreatedFolder(t, newTestManager(t), folder, store.VcsGit)
		})
	}
}

func Test_create_workspace_refuses_root_home_and_the_data_dir(t *testing.T) {
	home, data := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("SMIND_HOME", data)
	m := newTestManager(t)
	for _, tc := range []struct{ path, reason string }{
		{"/", "the filesystem root"}, {home, "your home folder itself or a folder that contains it"}, {data, "sMind's own data folder"},
	} {
		t.Run(tc.reason, func(t *testing.T) { assertRefusedFolder(t, m, tc.path, tc.reason) })
	}
	child := filepath.Join(home, "project")
	if err := os.Mkdir(child, 0o700); err != nil {
		t.Fatal(err)
	}
	assertCreatedFolder(t, m, child, store.VcsNone)
	t.Run("data folder contents are allowed", func(t *testing.T) {
		child := filepath.Join(data, "worktrees", "nested")
		if err := os.MkdirAll(child, 0o700); err != nil {
			t.Fatal(err)
		}
		assertCreatedFolder(t, m, child, store.VcsNone)
	})
	t.Run("data folder name prefix is allowed", func(t *testing.T) {
		sibling := data + "-project"
		if err := os.Mkdir(sibling, 0o700); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.RemoveAll(sibling) })
		assertCreatedFolder(t, m, sibling, store.VcsNone)
	})
}

func Test_create_workspace_refuses_a_symlink_to_a_refused_folder(t *testing.T) {
	home, data := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("SMIND_HOME", data)
	m := newTestManager(t)
	for _, tc := range []struct{ name, path, reason string }{
		{"home", home, "your home folder itself or a folder that contains it"}, {"data", data, "sMind's own data folder"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			link := filepath.Join(t.TempDir(), "link")
			if err := os.Symlink(tc.path, link); err != nil {
				t.Fatal(err)
			}
			assertRefusedFolder(t, m, link, tc.reason)
		})
	}
}

func Test_create_workspace_stores_the_resolved_real_path(t *testing.T) {
	real := t.TempDir()
	link := filepath.Join(t.TempDir(), "chosen-name")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	assertCreatedFolder(t, newTestManager(t), link, store.VcsNone)
}

func Test_subfolder_of_a_repo_is_a_non_git_workspace(t *testing.T) {
	repo := newTestRepo(t)
	child := filepath.Join(repo, "subfolder")
	if err := os.Mkdir(child, 0o700); err != nil {
		t.Fatal(err)
	}
	m := newTestManager(t)
	bin := t.TempDir()
	marker := filepath.Join(bin, "git-called")
	t.Setenv("SMIND_CREATE_GIT_MARKER", marker)
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte("#!/bin/sh\nprintf 'called\\n' >> \"$SMIND_CREATE_GIT_MARKER\"\nexit 0\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	assertCreatedFolder(t, m, child, store.VcsNone)
	if _, err := os.Stat(marker); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("git marker stat = %v, want not exist", err)
	}
}

func Test_create_workspace_preserves_invalid_path_errors(t *testing.T) {
	m := newTestManager(t)
	missing := filepath.Join(t.TempDir(), "missing")
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	_, statErr := os.Stat(missing)
	for _, tc := range []struct{ path, want string }{
		{"relative/path", `workspace path "relative/path" must be absolute`},
		{missing, fmt.Sprintf("workspace path %q: %v", missing, statErr)},
		{file, fmt.Sprintf("workspace path %q is not a directory", file)},
	} {
		t.Run(tc.path, func(t *testing.T) {
			_, err := m.CreateWorkspace(tc.path, "", "hard", nil)
			if err == nil || err.Error() != tc.want {
				t.Fatalf("error = %v, want %q", err, tc.want)
			}
		})
	}
}

// ADR-0063 decision 4 refuses root, home and the data folder only WITHOUT git: a git repository keeps working wherever it is.
func Test_create_workspace_git_repo_at_home_is_still_accepted(t *testing.T) {
	m := newTestManager(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	if out, err := exec.Command("git", "-C", home, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	ws, err := m.CreateWorkspace(home, "dotfiles", "", nil)
	if err != nil {
		t.Fatalf("a git repository at the home folder was refused: %v", err)
	}
	if ws.Vcs != store.VcsGit {
		t.Fatalf("vcs = %q, want git", ws.Vcs)
	}
}

// A git workspace may not be added over a workspace WITHOUT git (daemon git work on it could rewrite files an in-place
// agent is writing); git over git keeps today's behaviour.
func Test_create_workspace_git_over_a_folder_without_git_is_refused(t *testing.T) {
	m := newTestManager(t)
	outer := t.TempDir()
	inner := filepath.Join(outer, "proj")
	if err := os.Mkdir(inner, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := m.CreateWorkspace(inner, "plain", "", nil); err != nil {
		t.Fatalf("plain folder: %v", err)
	}
	// the folder itself, and an enclosing folder, become git repositories afterwards
	if err := os.Mkdir(filepath.Join(inner, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := m.CreateWorkspace(inner, "again", "", nil); err == nil {
		t.Fatal("a git workspace over a folder without git was accepted")
	}
	if err := os.Mkdir(filepath.Join(outer, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := m.CreateWorkspace(outer, "outer", "", nil); err == nil {
		t.Fatal("a git workspace containing a folder without git was accepted")
	}
	var refused *FolderRefusedError
	if _, err := m.CreateWorkspace(outer, "outer", "", nil); !errors.As(err, &refused) {
		t.Fatalf("want a FolderRefusedError, got %v", err)
	}
}
