//go:build linux

package terminal

import (
	"context"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/memscope"
)

// TestRegistry_Create_ShellInMemoryScope (#1141): with caps set, a terminal's
// shell starts through systemd-run in its own collected scope with the caps,
// and still works as a shell. systemd-run is a stand-in script that records
// its options and runs the command after "--"; the real machine's cgroups
// are never touched.
func TestRegistry_Create_ShellInMemoryScope(t *testing.T) {
	t.Parallel()
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh")
	}
	dir := t.TempDir()
	fake := filepath.Join(dir, "systemd-run")
	script := "#!" + sh + "\necho \"$*\" > \"$0.argv\"\nwhile [ \"$1\" != -- ]; do shift; done\nshift\nexec \"$@\"\n"
	if err := os.WriteFile(fake, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	host := memscope.Host{
		GOOS: "linux",
		LookPath: func(name string) (string, error) {
			if name == "systemd-run" {
				return fake, nil
			}
			return "/usr/bin/" + name, nil
		},
		ReadFile: func(p string) ([]byte, error) {
			if strings.HasSuffix(p, "cgroup.controllers") {
				return []byte("memory\n"), nil
			}
			return nil, fs.ErrNotExist
		},
		Getenv: func(string) string { return "" },
		Run: func(context.Context, string, ...string) (string, error) {
			return "/user.slice/user-1000.slice/user@1000.service\n", nil
		},
	}
	reg := newTestRegistry(t)
	reg.SetMemoryScopes(memscope.NewOn(memscope.Limits{MemoryMax: "1G"}, host, t.Logf))
	id, err := reg.Create(1, t.TempDir())
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	events, unsubscribe, err := reg.Subscribe(id)
	if err != nil {
		t.Fatal(err)
	}
	defer unsubscribe()
	if err := reg.Write(id, []byte("echo scoped-$((40+2))\n")); err != nil {
		t.Fatal(err)
	}
	var out string
	deadline := time.After(5 * time.Second)
	for !strings.Contains(out, "scoped-42") {
		select {
		case e, ok := <-events:
			if !ok {
				t.Fatalf("events closed; got %q", out)
			}
			out += string(e.Data)
		case <-deadline:
			t.Fatalf("the scoped shell did not answer; got %q", out)
		}
	}
	argv, err := os.ReadFile(fake + ".argv")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"--unit=smind-terminal-1-", "--user", "--scope", "--collect", "--property=MemoryMax=1G", "-- " + resolveShell()} {
		if !strings.Contains(string(argv), want) {
			t.Fatalf("systemd-run got %q, missing %q", argv, want)
		}
	}
}
