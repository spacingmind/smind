package workspace

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/spacingmind/smind/internal/gitsafe"
	"github.com/spacingmind/smind/internal/realpath"
	"github.com/spacingmind/smind/internal/store"
)

func cloneTestManager(t *testing.T) *Manager {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	return newFolderManager(t)
}
func cloneReq(t *testing.T) CloneRequest {
	t.Helper()
	return CloneRequest{URL: "owner/repo", Parent: t.TempDir(), Name: "project"}
}
func seededClone(t *testing.T) cloneRunner {
	t.Helper()
	return func(ctx context.Context, stage *os.File, args, env []string, out io.Writer) error {
		t.Helper()
		for _, argv := range [][]string{{"init", "--template=", "-b", "trunk"}, {"-c", "user.name=Test", "-c", "user.email=test@example.invalid", "commit", "--allow-empty", "-m", "seed"}} {
			cmd := exec.CommandContext(ctx, "git", argv...)
			cmd.Dir = stage.Name()
			cmd.Env = append(gitsafe.CloneEnv(os.Environ()), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_SYSTEM="+os.DevNull)
			if b, e := cmd.CombinedOutput(); e != nil {
				return errors.New(string(b))
			}
		}
		_, _ = out.Write([]byte("Receiving objects: done\n"))
		return nil
	}
}
func noCloneRows(t *testing.T, m *Manager) {
	t.Helper()
	rows, e := m.store.ListWorkspaces()
	if e != nil || len(rows) != 0 {
		t.Fatalf("rows=%v err=%v", rows, e)
	}
}
func noStages(t *testing.T, parent string) {
	t.Helper()
	entries, e := os.ReadDir(parent)
	if e != nil {
		t.Fatal(e)
	}
	for _, x := range entries {
		if strings.HasPrefix(x.Name(), ".smind-clone-") {
			t.Fatalf("staging leaked: %s", x.Name())
		}
	}
}

func TestClone_URLAllowlist(t *testing.T) {
	for _, raw := range []string{"https://github.com/owner/repo.git", "ssh://git@example.com/owner/repo.git", "git@example.com:owner/repo.git", "owner/repo", "ssh://git@example.com:2222/repo", "https://[::1]/repo"} {
		t.Run(raw, func(t *testing.T) {
			got, e := NormalizeCloneURL(raw)
			if e != nil {
				t.Fatal(e)
			}
			if raw == "owner/repo" && got != "https://github.com/owner/repo.git" {
				t.Fatal(got)
			}
		})
	}
}
func TestClone_URLRefusals(t *testing.T) {
	for name, raw := range map[string]string{"empty": "", "file": "file:///repo", "ext": "ext::sh", "fd": "fd::1", "local": "/repo", "relative": "./repo", "parent": "../repo", "option": "--upload-pack=sh", "helper": "https::https://host/repo", "http": "http://host/repo", "uppercase-scheme": "HTTPS://host/repo", "bidi-zero-width": "git@host:re\u200bpo", "https-user": "https://token@host/repo", "https-password": "https://u:p@host/repo", "ssh-password": "ssh://u:p@host/repo", "ssh-option": "ssh://-oProxyCommand=sh@host/repo", "scp-option": "-oProxyCommand=sh@host:repo", "bad-host": "https://-host/repo", "bad-port": "ssh://host:abc/repo", "whitespace": "https://host/repo x", "control": "ssh://host/repo\n", "encoded-control": "https://host/repo%0a", "query": "https://host/repo?token=secret", "fragment": "https://host/repo#token", "hostless": "https:///repo", "bare-local": "repo", "scp-no-user": "host:repo"} {
		t.Run(name, func(t *testing.T) {
			if _, e := NormalizeCloneURL(raw); e == nil {
				t.Fatalf("accepted %q", raw)
			}
		})
	}
}
func TestClone_DestinationValidation(t *testing.T) {
	m := cloneTestManager(t)
	for _, name := range []string{"", ".", "..", "a/b", `a\b`, " leading", "trailing ", "a\x00b"} {
		r := cloneReq(t)
		r.Name = name
		if _, e := m.cloneWorkspace(context.Background(), r, nil, seededClone(t)); e == nil {
			t.Fatalf("accepted name %q", name)
		}
	}
	for _, parent := range []string{"", "relative", filepath.Join(t.TempDir(), "missing")} {
		r := cloneReq(t)
		r.Parent = parent
		if _, e := m.cloneWorkspace(context.Background(), r, nil, seededClone(t)); e == nil {
			t.Fatalf("accepted parent %q", parent)
		}
	}
	for _, kind := range []string{"file", "directory", "broken-symlink"} {
		t.Run(kind, func(t *testing.T) {
			r := cloneReq(t)
			p := filepath.Join(r.Parent, r.Name)
			switch kind {
			case "file":
				_ = os.WriteFile(p, []byte("keep"), 0600)
			case "directory":
				_ = os.Mkdir(p, 0700)
			default:
				_ = os.Symlink("missing", p)
			}
			before, _ := os.Lstat(p)
			if _, e := m.cloneWorkspace(context.Background(), r, nil, seededClone(t)); e == nil {
				t.Fatal("existing accepted")
			}
			after, _ := os.Lstat(p)
			if !os.SameFile(before, after) {
				t.Fatal("target replaced")
			}
		})
	}
	noCloneRows(t, m)
}
func TestClone_ExistingTargetAtPublish(t *testing.T) {
	m := cloneTestManager(t)
	for _, kind := range []string{"file", "empty-directory", "broken-symlink"} {
		t.Run(kind, func(t *testing.T) {
			r := cloneReq(t)
			runner := seededClone(t)
			var before os.FileInfo
			_, e := m.cloneWorkspace(context.Background(), r, nil, func(c context.Context, f *os.File, a, v []string, o io.Writer) error {
				if e := runner(c, f, a, v, o); e != nil {
					return e
				}
				p := filepath.Join(r.Parent, r.Name)
				switch kind {
				case "file":
					_ = os.WriteFile(p, []byte("keep"), 0600)
				case "empty-directory":
					_ = os.Mkdir(p, 0700)
				default:
					_ = os.Symlink("missing", p)
				}
				before, _ = os.Lstat(p)
				return nil
			})
			if e == nil {
				t.Fatal("published over target")
			}
			after, _ := os.Lstat(filepath.Join(r.Parent, r.Name))
			if !os.SameFile(before, after) {
				t.Fatal("target replaced")
			}
			noStages(t, r.Parent)
			noCloneRows(t, m)
		})
	}
}
func TestClone_Cleanup(t *testing.T) {
	for _, kind := range []string{"runner-failure", "registration-failure", "empty-upstream"} {
		t.Run(kind, func(t *testing.T) {
			m := cloneTestManager(t)
			r := cloneReq(t)
			seed := seededClone(t)
			_, e := m.cloneWorkspace(context.Background(), r, nil, func(c context.Context, f *os.File, a, v []string, o io.Writer) error {
				_ = os.WriteFile(filepath.Join(f.Name(), "partial"), nil, 0600)
				if kind == "runner-failure" {
					return errors.New("secret-token")
				}
				if kind == "empty-upstream" {
					return nil
				}
				if e := seed(c, f, a, v, o); e != nil {
					return e
				}
				_, e := m.store.DB().Exec(`CREATE TRIGGER fail_clone BEFORE INSERT ON workspaces BEGIN SELECT RAISE(FAIL, 'injected'); END`)
				return e
			})
			if e == nil {
				t.Fatal("failure accepted")
			}
			if strings.Contains(e.Error(), "secret-token") {
				t.Fatal("secret leaked")
			}
			noStages(t, r.Parent)
			assertNewFolderMissing(t, filepath.Join(r.Parent, r.Name))
			noCloneRows(t, m)
		})
	}
}
func TestClone_SymlinkSafety(t *testing.T) {
	for _, kind := range []string{"staging-replaced", "ancestor-replaced"} {
		t.Run(kind, func(t *testing.T) {
			m := cloneTestManager(t)
			r := cloneReq(t)
			outside := t.TempDir()
			keep := filepath.Join(outside, "keep")
			_ = os.WriteFile(keep, []byte("safe"), 0600)
			seed := seededClone(t)
			_, e := m.cloneWorkspace(context.Background(), r, nil, func(c context.Context, f *os.File, a, v []string, o io.Writer) error {
				if err := seed(c, f, a, v, o); err != nil {
					return err
				}
				if kind == "staging-replaced" {
					if e := os.Rename(f.Name(), f.Name()+"-moved"); e != nil {
						return e
					}
					return os.Symlink(outside, f.Name())
				}
				if e := os.Rename(r.Parent, r.Parent+"-moved"); e != nil {
					return e
				}
				return os.Symlink(outside, r.Parent)
			})
			if e == nil {
				t.Fatal("substitution accepted")
			}
			if b, e := os.ReadFile(keep); e != nil || string(b) != "safe" {
				t.Fatal("outside data changed")
			}
			noCloneRows(t, m)
		})
	}
}
func TestClone_Hardening(t *testing.T) {
	m := cloneTestManager(t)
	r := cloneReq(t)
	for _, k := range []string{"GIT_CONFIG_GLOBAL", "GIT_CONFIG_SYSTEM", "GIT_CONFIG_COUNT", "GIT_CONFIG_PARAMETERS", "GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_OBJECT_DIRECTORY", "GIT_TEMPLATE_DIR", "GIT_SSH", "GIT_SSH_COMMAND", "GIT_PROXY_COMMAND", "GIT_TRACE", "GIT_ALLOW_PROTOCOL"} {
		t.Setenv(k, "hostile-secret")
	}
	// Host-global URL rewrites and helpers from the parent repository must
	// never reach clone. A trusted global credential helper remains available.
	home := os.Getenv("HOME")
	_ = os.WriteFile(filepath.Join(home, ".gitconfig"), []byte("[url \"ext::sh hostile\"]\n insteadOf = https://\n[credential]\n helper = trusted-host-login\n"), 0600)
	var checked bool
	_, e := m.cloneWorkspace(context.Background(), r, nil, func(c context.Context, f *os.File, a, v []string, o io.Writer) error {
		checked = true
		for _, flag := range []string{"protocol.allow=never", "protocol.https.allow=always", "protocol.ssh.allow=always", "submodule.recurse=false", "fetch.recurseSubmodules=false", "--no-recurse-submodules", "--template=", "--progress", "--"} {
			if !slices.Contains(a, flag) {
				t.Errorf("missing %s: %v", flag, a)
			}
		}
		for _, entry := range v {
			if strings.Contains(entry, "hostile") {
				t.Errorf("inherited injection %s", entry)
			}
		}
		joined := strings.Join(v, "\n")
		if !strings.Contains(joined, "trusted-host-login") || !strings.Contains(joined, "GIT_SSH_COMMAND=ssh -o BatchMode=yes") {
			t.Errorf("credentials/SSH missing: %s", joined)
		}
		return errors.New("stop")
	})
	if !checked || e == nil {
		t.Fatalf("runner checked=%v err=%v", checked, e)
	}
}
func TestClone_ProgressCap(t *testing.T) {
	var outputs []string
	p := &cloneProgress{emit: func(s string) { outputs = append(outputs, s) }}
	raw := []byte(strings.Repeat("secret", cloneOutputCap))
	for range 100 {
		n, e := p.Write(raw)
		if n != len(raw) || e != nil {
			t.Fatal(n, e)
		}
	}
	if p.seen != cloneOutputCap || len(outputs) > 17 || len(strings.Join(outputs, "")) > cloneOutputCap || strings.Contains(strings.Join(outputs, ""), "secret") {
		t.Fatalf("unbounded or leaked progress: %d %d", p.seen, len(outputs))
	}
}

// A manually triggered deadline drives the production timeout path without
// wall-clock races or a ten-minute test sleep.
type cloneDeadlineContext struct {
	context.Context
	done chan struct{}
}

func (c *cloneDeadlineContext) Done() <-chan struct{} { return c.done }
func (c *cloneDeadlineContext) Err() error {
	select {
	case <-c.done:
		return context.DeadlineExceeded
	default:
		return nil
	}
}
func TestClone_CancelTimeout(t *testing.T) {
	for _, deadline := range []bool{false, true} {
		t.Run(map[bool]string{false: "cancel", true: "timeout"}[deadline], func(t *testing.T) {
			m := cloneTestManager(t)
			r := cloneReq(t)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			var parent context.Context = ctx
			trigger := cancel
			if deadline {
				d := &cloneDeadlineContext{Context: context.Background(), done: make(chan struct{})}
				parent = d
				trigger = func() { close(d.done) }
			}
			called := false
			_, err := m.cloneWorkspace(parent, r, nil, func(c context.Context, f *os.File, a, v []string, o io.Writer) error {
				called = true
				_ = os.WriteFile(filepath.Join(f.Name(), "partial"), nil, 0600)
				trigger()
				<-c.Done()
				return c.Err()
			})
			want := context.Canceled
			if deadline {
				want = context.DeadlineExceeded
			}
			if !called || !errors.Is(err, want) {
				t.Fatalf("runner called=%v got %v want %v", called, err, want)
			}
			noStages(t, r.Parent)
			noCloneRows(t, m)
		})
	}
}
func TestClone_RegistersGitAndDefaultBranch(t *testing.T) {
	m := cloneTestManager(t)
	r := cloneReq(t)
	r.Title = "Cloned project"
	w, e := m.cloneWorkspace(context.Background(), r, nil, seededClone(t))
	if e != nil {
		t.Fatal(e)
	}
	wantParent, e := realpath.Resolve(r.Parent)
	if e != nil {
		t.Fatal(e)
	}
	if w.Vcs != store.VcsGit || w.Title != r.Title || w.Path != filepath.Join(wantParent, r.Name) {
		t.Fatalf("bad workspace %+v", w)
	}
	b, _, e := m.DefaultBase(w.ID)
	if e != nil || b != "trunk" {
		t.Fatalf("default=%q err=%v", b, e)
	}
	noStages(t, r.Parent)
}
func TestClone_HTTPSIntegration(t *testing.T) {
	remote := os.Getenv("SMIND_CLONE_HTTPS_INTEGRATION_URL")
	if remote == "" {
		t.Skip("opt in with SMIND_CLONE_HTTPS_INTEGRATION_URL")
	}
	m := cloneTestManager(t)
	r := cloneReq(t)
	r.URL = remote
	if !strings.HasPrefix(remote, "https://") {
		t.Fatal("integration requires HTTPS")
	}
	if _, e := m.CloneWorkspace(context.Background(), r, nil); e != nil {
		t.Fatal(e)
	}
}
