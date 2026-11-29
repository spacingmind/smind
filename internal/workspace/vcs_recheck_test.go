package workspace

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/spacingmind/smind/internal/store"
)

func Test_git_init_by_the_agent_flips_the_workspace_at_the_next_run(t *testing.T) {
	m := newTestManager(t)
	dir := t.TempDir()
	ws, err := m.store.CreateWorkspaceWithVcs(dir, "Folder", "hard", store.VcsNone)
	if err != nil {
		t.Fatal(err)
	}
	task, err := m.store.CreateTask(store.Task{WorkspaceID: ws.ID, Title: "In place", Status: "created", InPlace: true, WorktreePath: &dir})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.RecheckVcs(ws.ID); err != nil {
		t.Fatal(err)
	}
	untouched, err := m.GetWorkspace(ws.ID)
	if err != nil || untouched.Vcs != store.VcsNone || !untouched.UpdatedAt.Equal(ws.UpdatedAt) {
		t.Fatalf("unchanged folder = %+v, %v", untouched, err)
	}
	runGitT(t, dir, "init")
	before, err := m.GetWorkspace(ws.ID)
	if err != nil || before.Vcs != store.VcsNone {
		t.Fatalf("workspace flipped before recheck: %+v, %v", before, err)
	}
	if err := m.RecheckVcs(ws.ID); err != nil {
		t.Fatal(err)
	}
	after, err := m.GetWorkspace(ws.ID)
	if err != nil || after.Vcs != store.VcsGit {
		t.Fatalf("workspace after recheck = %+v, %v", after, err)
	}
	existing, err := m.GetTask(task.ID)
	if err != nil || !existing.InPlace || existing.WorktreePath == nil || *existing.WorktreePath != dir || existing.Branch != nil {
		t.Fatalf("existing task changed = %+v, %v", existing, err)
	}
	// An initial commit gives the new git task a base to branch from.
	runGitT(t, dir, "config", "user.name", "Test")
	runGitT(t, dir, "config", "user.email", "test@example.com")
	runGitT(t, dir, "-c", "commit.gpgsign=false", "commit", "--allow-empty", "-m", "Initial")
	next, err := m.CreateTask(ws.ID, nil, "New git task")
	if err != nil {
		t.Fatal(err)
	}
	if next.InPlace || next.WorktreePath == nil || *next.WorktreePath == dir || next.Branch == nil || *next.Branch == "" {
		t.Fatalf("new task = %+v", next)
	}
	if _, err := os.Lstat(filepath.Join(*next.WorktreePath, ".git")); err != nil {
		t.Fatalf("new task lacks real worktree: %v", err)
	}

	// RecheckVcs must never spawn git, even for a malformed .git entry.
	fakeDir := t.TempDir()
	marker := filepath.Join(fakeDir, "git-called")
	script := "#!/bin/sh\nprintf invoked >> '" + marker + "'\nexit 99\n"
	if err := os.WriteFile(filepath.Join(fakeDir, "git"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", fakeDir)
	// A git workspace is a no-op, including its update timestamp.
	if err := m.RecheckVcs(ws.ID); err != nil {
		t.Fatal(err)
	}
	same, err := m.GetWorkspace(ws.ID)
	if err != nil || same.Vcs != store.VcsGit || !same.UpdatedAt.Equal(after.UpdatedAt) {
		t.Fatalf("git workspace changed: %+v, %v", same, err)
	}
	for _, entry := range []string{"absent", "directory", "file", "dangling-symlink"} {
		t.Run(entry, func(t *testing.T) {
			path := t.TempDir()
			w, err := m.store.CreateWorkspaceWithVcs(path, entry, "hard", store.VcsNone)
			if err != nil {
				t.Fatal(err)
			}
			dotgit := filepath.Join(path, ".git")
			switch entry {
			case "directory":
				if err = os.Mkdir(dotgit, 0700); err == nil {
					err = os.WriteFile(filepath.Join(dotgit, "HEAD"), []byte("ref: refs/heads/main\n"), 0600)
				}
			case "file":
				err = os.WriteFile(dotgit, []byte("gitdir: elsewhere"), 0600)
			case "dangling-symlink":
				err = os.Symlink(filepath.Join(path, "missing"), dotgit)
			}
			if err != nil {
				t.Fatal(err)
			}
			if err := m.RecheckVcs(w.ID); err != nil {
				t.Fatal(err)
			}
			got, err := m.GetWorkspace(w.ID)
			want := store.VcsGit
			// A dangling symlink is not a repository (the stricter rule).
			if entry == "absent" || entry == "dangling-symlink" {
				want = store.VcsNone
			}
			if err != nil || got.Vcs != want {
				t.Fatalf("workspace = %+v, %v; want %s", got, err, want)
			}
		})
	}
	if _, err := os.Lstat(marker); !os.IsNotExist(err) {
		t.Fatalf("RecheckVcs invoked git: %v", err)
	}
	if err := m.RecheckVcs(-1); err == nil {
		t.Fatal("missing workspace should report a load error")
	}
}

func Test_recheck_flips_only_for_a_real_git_entry(t *testing.T) {
	for _, tc := range []struct {
		name  string
		setup func(dotGit string) error
		want  string
	}{
		{"empty dir", func(p string) error { return os.Mkdir(p, 0o700) }, store.VcsNone},
		{"dir without HEAD", func(p string) error {
			if err := os.Mkdir(p, 0o700); err != nil {
				return err
			}
			return os.WriteFile(filepath.Join(p, "config"), nil, 0o600)
		}, store.VcsNone},
		{"empty file", func(p string) error { return os.WriteFile(p, nil, 0o600) }, store.VcsNone},
		{"junk file", func(p string) error { return os.WriteFile(p, []byte("hello\n"), 0o600) }, store.VcsNone},
		{"dir with HEAD", func(p string) error {
			if err := os.Mkdir(p, 0o700); err != nil {
				return err
			}
			return os.WriteFile(filepath.Join(p, "HEAD"), []byte("ref: refs/heads/main\n"), 0o600)
		}, store.VcsGit},
		{"gitdir file", func(p string) error { return os.WriteFile(p, []byte("gitdir: /x/.git/worktrees/y\n"), 0o600) }, store.VcsGit},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := newTestManager(t)
			dir := t.TempDir()
			ws, err := m.store.CreateWorkspaceWithVcs(dir, "F", "hard", store.VcsNone)
			if err != nil {
				t.Fatal(err)
			}
			if err := tc.setup(filepath.Join(dir, ".git")); err != nil {
				t.Fatal(err)
			}
			if err := m.RecheckVcs(ws.ID); err != nil {
				t.Fatal(err)
			}
			got, _ := m.GetWorkspace(ws.ID)
			if got.Vcs != tc.want {
				t.Fatalf("vcs = %q, want %q", got.Vcs, tc.want)
			}
		})
	}
}
