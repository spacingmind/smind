package workspace

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/store"
)

func newFolderManager(t *testing.T) *Manager {
	t.Helper()
	t.Setenv("SMIND_HOME", t.TempDir())
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	return newTestManager(t)
}

func assertNewFolderMissing(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected %s absent, got %v", path, err)
	}
}

func TestNewFolder_RejectsInvalidName(t *testing.T) {
	m := newFolderManager(t)
	parent := t.TempDir()
	for _, name := range []string{"", ".", "..", "a/b", `a\b`, "a\x00b", " leading", "trailing ", "\tname", "name\n"} {
		t.Run(name, func(t *testing.T) {
			if err := validateNewFolderName(name); err == nil {
				t.Fatal("invalid name accepted")
			}
			if _, err := m.CreateWorkspaceWithNewFolder(NewFolder{Parent: parent, Name: name}, "", "", nil); err == nil {
				t.Fatal("invalid name created")
			}
		})
	}
	for _, name := range []string{"project", "my project", ".hidden", "dự án"} {
		if err := validateNewFolderName(name); err != nil {
			t.Errorf("valid name %q: %v", name, err)
		}
	}
	entries, err := os.ReadDir(parent)
	if err != nil || len(entries) != 0 {
		t.Fatalf("invalid names changed parent: %v, %v", entries, err)
	}
}

func TestNewFolder_RejectsExistingTarget(t *testing.T) {
	m := newFolderManager(t)
	for _, kind := range []string{"file", "directory", "symlink", "broken symlink"} {
		t.Run(kind, func(t *testing.T) {
			parent := t.TempDir()
			target := filepath.Join(parent, "project")
			var err error
			switch kind {
			case "file":
				err = os.WriteFile(target, []byte("keep"), 0600)
			case "directory":
				err = os.Mkdir(target, 0755)
			case "symlink":
				err = os.Symlink(parent, target)
			default:
				err = os.Symlink(filepath.Join(parent, "missing"), target)
			}
			if err != nil {
				t.Fatal(err)
			}
			before, err := os.Lstat(target)
			if err != nil {
				t.Fatal(err)
			}
			_, err = m.CreateWorkspaceWithNewFolder(NewFolder{Parent: parent, Name: "project", Git: true}, "", "", nil)
			if err == nil || !strings.Contains(err.Error(), "already exists") {
				t.Fatalf("got %v", err)
			}
			after, err := os.Lstat(target)
			if err != nil || !os.SameFile(before, after) {
				t.Fatalf("existing target changed: %v", err)
			}
		})
	}
}

func TestNewFolder_ParentValidation(t *testing.T) {
	m := newFolderManager(t)
	root := t.TempDir()
	file := filepath.Join(root, "file")
	if err := os.WriteFile(file, nil, 0600); err != nil {
		t.Fatal(err)
	}
	for _, parent := range []string{"", "relative", "bad\x00parent", file, filepath.Join(root, "missing")} {
		if _, err := m.CreateWorkspaceWithNewFolder(NewFolder{Parent: parent, Name: "project"}, "", "", nil); err == nil {
			t.Errorf("accepted parent %q", parent)
		}
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(root, link); err != nil {
		t.Fatal(err)
	}
	w, err := m.CreateWorkspaceWithNewFolder(NewFolder{Parent: link, Name: "project"}, "", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	real, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	if w.Path != filepath.Join(real, "project") {
		t.Fatalf("path = %q", w.Path)
	}
}

func TestNewFolder_CreatesPlainFolderWhenGitFalse(t *testing.T) {
	m := newFolderManager(t)
	w, err := m.CreateWorkspaceWithNewFolder(NewFolder{Parent: t.TempDir(), Name: "project"}, "My project", "hard", nil)
	if err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(w.Path)
	if err != nil || len(entries) != 0 || w.Vcs != store.VcsNone || w.Title != "My project" || w.RoutingPolicy != "hard" {
		t.Fatalf("workspace = %+v, entries = %v, err = %v", w, entries, err)
	}
	got, err := m.GetWorkspace(w.ID)
	if err != nil || got.ID != w.ID || got.Path != w.Path || got.Title != w.Title || got.Vcs != w.Vcs {
		t.Fatalf("registered workspace = %+v, %v", got, err)
	}
}

func TestNewFolder_CreatesGitRepoAndEmptyCommitWhenGitTrue(t *testing.T) {
	m := newFolderManager(t)
	w, err := m.CreateWorkspaceWithNewFolder(NewFolder{Parent: t.TempDir(), Name: "project", Git: true}, "", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if w.Vcs != store.VcsGit || w.Title != "project" {
		t.Fatalf("workspace = %+v", w)
	}
	if got := strings.TrimSpace(runGitOutputT(t, w.Path, "log", "-1", "--format=%s")); got != "Initial commit" {
		t.Fatalf("commit = %q", got)
	}
	if got := runGitOutputT(t, w.Path, "ls-tree", "-r", "HEAD"); got != "" {
		t.Fatalf("initial tree = %q", got)
	}
	if got := strings.TrimSpace(runGitOutputT(t, w.Path, "rev-list", "--count", "HEAD")); got != "1" {
		t.Fatalf("commits = %s", got)
	}
	task, err := m.CreateTask(w.ID, nil, "First task")
	if err != nil {
		t.Fatal(err)
	}
	if task.WorktreePath == nil || *task.WorktreePath == w.Path {
		t.Fatalf("no separate worktree: %+v", task)
	}
	if got := strings.TrimSpace(runGitOutputT(t, *task.WorktreePath, "rev-parse", "HEAD")); got != strings.TrimSpace(runGitOutputT(t, w.Path, "rev-parse", "HEAD")) {
		t.Fatal("task did not branch from initial commit")
	}
}

func TestNewFolder_GitInitUsesStrippedModeAndFallbackIdentity(t *testing.T) {
	for _, mode := range []string{"unset", "configured", "name only", "email only"} {
		t.Run(mode, func(t *testing.T) {
			m := newFolderManager(t)
			// Point GIT_DIR / GIT_WORK_TREE at an unrelated sentinel repo to
			// prove creation strips repository selectors and never mutates it.
			unrelated := t.TempDir()
			runGitT(t, unrelated, "init", "-q")
			runGitT(t, unrelated, "-c", "user.name=Unrelated", "-c", "user.email=u@example.com", "commit", "--allow-empty", "-q", "-m", "sentinel")
			unrelatedBefore := strings.TrimSpace(runGitOutputT(t, unrelated, "rev-parse", "HEAD"))
			t.Setenv("GIT_DIR", filepath.Join(unrelated, ".git"))
			t.Setenv("GIT_WORK_TREE", unrelated)

			// Point GIT_TEMPLATE_DIR at a template whose config is a symlink to
			// an external sentinel file; `--template=` + env stripping must not
			// copy the template or modify the external file.
			template := t.TempDir()
			extSentinel := filepath.Join(t.TempDir(), "external-config")
			const extContent = "# external sentinel\n"
			if err := os.WriteFile(extSentinel, []byte(extContent), 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(extSentinel, filepath.Join(template, "config")); err != nil {
				t.Fatal(err)
			}
			t.Setenv("GIT_TEMPLATE_DIR", template)

			expectedName, expectedEmail := "sMind", "smind@local"
			global := filepath.Join(t.TempDir(), "gitconfig")
			contents := "[user]\n"
			if mode == "configured" || mode == "name only" {
				contents += " name = Configured Person\n"
				expectedName = "Configured Person"
			}
			if mode == "configured" || mode == "email only" {
				contents += " email = person@example.com\n"
				expectedEmail = "person@example.com"
			}
			if mode != "unset" {
				if err := os.WriteFile(global, []byte(contents), 0600); err != nil {
					t.Fatal(err)
				}
				t.Setenv("GIT_CONFIG_GLOBAL", global)
			}
			w, err := m.CreateWorkspaceWithNewFolder(NewFolder{Parent: t.TempDir(), Name: "project", Git: true}, "", "", nil)
			if err != nil {
				t.Fatal(err)
			}
			if w.Vcs != store.VcsGit {
				t.Fatalf("vcs = %q, want git", w.Vcs)
			}
			// Unset GIT_DIR / GIT_WORK_TREE before inspecting the two repos with git
			// (t.Setenv above still restores their prior values on test cleanup).
			_ = os.Unsetenv("GIT_DIR")
			_ = os.Unsetenv("GIT_WORK_TREE")
			if after := strings.TrimSpace(runGitOutputT(t, unrelated, "rev-parse", "HEAD")); after != unrelatedBefore {
				t.Fatalf("unrelated repo mutated: HEAD %s -> %s", unrelatedBefore, after)
			}
			if b, err := os.ReadFile(extSentinel); err != nil || string(b) != extContent {
				t.Fatalf("external template sentinel modified: %q, err=%v", string(b), err)
			}
			got := strings.TrimSpace(runGitOutputT(t, w.Path, "log", "-1", "--format=%an <%ae>|%cn <%ce>"))
			identity := expectedName + " <" + expectedEmail + ">"
			if got != identity+"|"+identity {
				t.Fatalf("identity = %q", got)
			}
			// Install hostile local hooks, clean filter, and gpg signing config
			// directly inside the repository and re-run defaultInitNewFolderGit
			// to prove stripped mode neutralises every repository program.
			marker := filepath.Join(t.TempDir(), "executed")
			hooks := filepath.Join(w.Path, ".git", "hooks")
			if err := os.MkdirAll(hooks, 0755); err != nil {
				t.Fatal(err)
			}
			script := "#!/bin/sh\necho executed > '" + marker + "'\nexit 1\n"
			for _, hook := range []string{"pre-commit", "prepare-commit-msg", "commit-msg", "post-commit"} {
				if err := os.WriteFile(filepath.Join(hooks, hook), []byte(script), 0755); err != nil {
					t.Fatal(err)
				}
			}
			localCfgPath := filepath.Join(w.Path, ".git", "config")
			existingCfg, err := os.ReadFile(localCfgPath)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(existingCfg), "sMind") || strings.Contains(string(existingCfg), "smind@local") {
				t.Fatal("fallback persisted in local config")
			}
			hostileCfg := "\n[filter \"hostile\"]\n clean = \"echo filter > '" + marker + "'\"\n required = true\n[commit]\n gpgsign = true\n[gpg]\n program = \"echo signing > '" + marker + "'\"\n"
			if err := os.WriteFile(localCfgPath, append(existingCfg, []byte(hostileCfg)...), 0600); err != nil {
				t.Fatal(err)
			}
			payload := filepath.Join(w.Path, "payload")
			if err := os.WriteFile(payload, []byte("payload\n"), 0600); err != nil {
				t.Fatal(err)
			}
			if err := runGitCtx(context.Background(), w.Path, "add", "payload"); err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(filepath.Join(w.Path, ".git", "info"), 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(w.Path, ".git", "info", "attributes"), []byte("payload filter=hostile\n"), 0600); err != nil {
				t.Fatal(err)
			}
			later := time.Now().Add(time.Hour)
			if err := os.Chtimes(payload, later, later); err != nil {
				t.Fatal(err)
			}
			if err := defaultInitNewFolderGit(w.Path); err != nil {
				t.Fatal(err)
			}
			assertNewFolderMissing(t, marker)
		})
	}
}

func TestNewFolder_CleanupOnGitInitFailure(t *testing.T) {
	for _, mode := range []string{"empty", "extra file", "git symlink", "target replaced", "ancestor replaced"} {
		t.Run(mode, func(t *testing.T) {
			m := newFolderManager(t)
			original := initNewFolderGit
			t.Cleanup(func() { initNewFolderGit = original })
			outside := t.TempDir()
			outsideGit := filepath.Join(outside, ".git")
			if err := os.Mkdir(outsideGit, 0755); err != nil {
				t.Fatal(err)
			}
			sentinel := filepath.Join(outsideGit, "keep")
			if err := os.WriteFile(sentinel, []byte("keep"), 0600); err != nil {
				t.Fatal(err)
			}
			base := t.TempDir()
			parent := filepath.Join(base, "sub")
			if err := os.Mkdir(parent, 0755); err != nil {
				t.Fatal(err)
			}
			moved := filepath.Join(t.TempDir(), "moved")
			decoyParent := t.TempDir()
			decoyTarget := filepath.Join(decoyParent, "project")
			if err := os.MkdirAll(filepath.Join(decoyTarget, ".git"), 0755); err != nil {
				t.Fatal(err)
			}
			decoySentinel := filepath.Join(decoyTarget, ".git", "keep")
			if err := os.WriteFile(decoySentinel, []byte("decoy"), 0600); err != nil {
				t.Fatal(err)
			}
			initNewFolderGit = func(target string) error {
				switch mode {
				case "git symlink":
					if err := os.Symlink(outsideGit, filepath.Join(target, ".git")); err != nil {
						return err
					}
				case "target replaced":
					if err := os.Rename(target, moved); err != nil {
						return err
					}
					if err := os.Symlink(outside, target); err != nil {
						return err
					}
				case "ancestor replaced":
					if err := os.Mkdir(filepath.Join(target, ".git"), 0755); err != nil {
						return err
					}
					if err := os.Rename(parent, moved); err != nil {
						return err
					}
					if err := os.Symlink(decoyParent, parent); err != nil {
						return err
					}
				default:
					if err := os.Mkdir(filepath.Join(target, ".git"), 0755); err != nil {
						return err
					}
					if mode == "extra file" {
						if err := os.WriteFile(filepath.Join(target, "unexpected"), []byte("keep"), 0600); err != nil {
							return err
						}
					}
				}
				return errors.New("injected git failure")
			}
			target := filepath.Join(parent, "project")
			if _, err := m.CreateWorkspaceWithNewFolder(NewFolder{Parent: parent, Name: "project", Git: true}, "", "", nil); err == nil || !strings.Contains(err.Error(), "injected git failure") {
				t.Fatalf("got %v", err)
			}
			switch mode {
			case "empty":
				assertNewFolderMissing(t, target)
			case "extra file":
				assertNewFolderMissing(t, filepath.Join(target, ".git"))
				if b, err := os.ReadFile(filepath.Join(target, "unexpected")); err != nil || string(b) != "keep" {
					t.Fatalf("unexpected file lost: %v", err)
				}
			case "git symlink":
				if _, err := os.Lstat(filepath.Join(target, ".git")); err != nil {
					t.Fatal(err)
				}
				if b, err := os.ReadFile(sentinel); err != nil || string(b) != "keep" {
					t.Fatal("symlink destination changed")
				}
			case "target replaced":
				// Replacing target with a symlink to outside must refuse cleanup
				// and leave the external repository's .git completely untouched.
				if b, err := os.ReadFile(sentinel); err != nil || string(b) != "keep" {
					t.Fatalf("external repo .git damaged after target replacement: %v", err)
				}
			case "ancestor replaced":
				// Replacing parent with a symlink to decoyParent must never touch
				// decoyParent/project/.git; the anchored parentRoot cleaned up only
				// the real created folder in moved/project.
				if b, err := os.ReadFile(decoySentinel); err != nil || string(b) != "decoy" {
					t.Fatalf("decoy repo .git damaged after ancestor replacement: %v", err)
				}
				assertNewFolderMissing(t, filepath.Join(moved, "project"))
			}
			rows, err := m.ListWorkspaces()
			if err != nil || len(rows) != 0 {
				t.Fatalf("partial rows: %v, %v", rows, err)
			}
		})
	}
}

func TestNewFolder_CleanupOnRegistrationFailure(t *testing.T) {
	for _, mode := range []string{"insert", "account", "overlap"} {
		for _, git := range []bool{false, true} {
			t.Run(mode+map[bool]string{false: " plain", true: " git"}[git], func(t *testing.T) {
				t.Setenv("SMIND_HOME", t.TempDir())
				t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
				t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
				dbPath := filepath.Join(t.TempDir(), "test.db")
				s, err := store.Open(dbPath)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = s.Close() })
				m := New(s)
				parent := t.TempDir()
				target := filepath.Join(parent, "project")
				var accounts []int64
				switch mode {
				case "insert":
					db, err := sql.Open("sqlite", dbPath)
					if err != nil {
						t.Fatal(err)
					}
					defer db.Close()
					if _, err := db.Exec("CREATE TRIGGER fail_workspace BEFORE INSERT ON workspaces BEGIN SELECT RAISE(FAIL, 'injected registration failure'); END"); err != nil {
						t.Fatal(err)
					}
				case "account":
					a, err := s.CreateAccount(store.Account{Provider: "anthropic", Label: "valid", CredentialType: "oauth", CredentialData: "token"})
					if err != nil {
						t.Fatal(err)
					}
					accounts = []int64{a.ID, -999}
				case "overlap":
					if _, err := m.CreateWorkspace(parent, "parent", "", nil); err != nil {
						t.Fatal(err)
					}
				}
				if _, err := m.CreateWorkspaceWithNewFolder(NewFolder{Parent: parent, Name: "project", Git: git}, "", "", accounts); err == nil {
					t.Fatal("registration unexpectedly succeeded")
				}
				assertNewFolderMissing(t, target)
				rows, err := m.ListWorkspaces()
				if err != nil {
					t.Fatal(err)
				}
				want := 0
				if mode == "overlap" {
					want = 1
				}
				if len(rows) != want {
					t.Fatalf("partial workspace rows: %+v", rows)
				}
			})
		}
	}
}
