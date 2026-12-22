package wsapi

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/testutil"
)

// builder_gate_sandbox_test.go -- #1431 AC6: the gate command runs confined.

func TestGateHidden_DaemonHomeAndPushCredentials(t *testing.T) {
	home := t.TempDir()
	for _, d := range []string{".ssh", filepath.Join(".config", "gh")} {
		if err := os.MkdirAll(filepath.Join(home, d), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	got := strings.Join(gateHidden(filepath.Join(home, ".smind"), home), "\n")
	for _, want := range []string{".smind", ".ssh", filepath.Join(".config", "gh")} {
		if !strings.Contains(got, want) {
			t.Fatalf("hidden paths lack %s: %s", want, got)
		}
	}
	if strings.Contains(got, ".netrc") {
		t.Fatalf("a credential file that does not exist is not listed: %s", got)
	}
}

func TestSeatbeltProfile_DeniesHiddenAllowsWorktree(t *testing.T) {
	const wt = "/u/.smind/worktrees/1/a"
	p := seatbeltProfile([]string{"/u/.smind", `/u/we"ird`}, wt)
	deny := strings.Index(p, `(deny file-read-data file-write* (subpath "/u/.smind"))`)
	// The worktree goes through canonGatePath (filepath.Clean), which turns the
	// separators into backslashes on Windows, so the expectation does too.
	allow := strings.Index(p, `(allow file-read-data file-write* (subpath `+seatbeltQuote(canonGatePath(wt))+`))`)
	if deny < 0 || allow < 0 || allow < deny {
		t.Fatalf("the worktree allow must come after the home deny (later rules win): %s", p)
	}
	if !strings.Contains(p, `(subpath "/u/we\"ird")`) {
		t.Fatalf("a quote in a path must be escaped: %s", p)
	}
}

func TestBwrapArgs_TmpfsOverHiddenAndWorktreeBoundBack(t *testing.T) {
	home := t.TempDir()
	smind := filepath.Join(home, ".smind")
	wt := filepath.Join(smind, "worktrees", "1", "a")
	if err := os.MkdirAll(wt, 0o755); err != nil {
		t.Fatal(err)
	}
	netrc := filepath.Join(home, ".netrc")
	if err := os.WriteFile(netrc, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	smind, wt, netrc = canonGatePath(smind), canonGatePath(wt), canonGatePath(netrc)
	got := strings.Join(bwrapArgs("bwrap", []string{smind, netrc}, wt), " ")
	for _, want := range []string{"--tmpfs " + smind, "--ro-bind /dev/null " + netrc, "--bind " + wt + " " + wt} {
		if !strings.Contains(got, want) {
			t.Fatalf("bwrap args lack %q: %s", want, got)
		}
	}
	if !strings.HasSuffix(got, " --") {
		t.Fatalf("bwrap args must end with --: %s", got)
	}
}

func TestGateConfine_NoSandboxSaysSo(t *testing.T) {
	old := gateGOOS
	gateGOOS = "plan9"
	t.Cleanup(func() { gateGOOS = old })
	argv, kind := gateConfine("echo hi", "/w", "/u/.smind", "/u")
	if kind != gateSandboxNone || strings.Join(argv, " ") != "sh -c echo hi" {
		t.Fatalf("no OS sandbox: plain sh, kind none; got %v %s", argv, kind)
	}
	if !strings.Contains(withSandboxNote("out\n", kind), "no OS sandbox") {
		t.Fatal("a run without an OS sandbox must say so in its output")
	}
}

// TestBuilderGate_CannotReadDaemonHome runs the real gate where this host
// has the OS sandbox (macOS, or Linux with a working bwrap).
func TestBuilderGate_CannotReadDaemonHome(t *testing.T) {
	testutil.Integration(t)
	_, kind := gateConfine("true", t.TempDir(), t.TempDir(), "")
	if kind == gateSandboxNone {
		t.Skip("no OS sandbox on this host")
	}
	home := t.TempDir()
	t.Setenv("SMIND_HOME", home)
	secret := filepath.Join(home, "secret")
	if err := os.WriteFile(secret, []byte("daemon-state"), 0o600); err != nil {
		t.Fatal(err)
	}
	wt := filepath.Join(home, "worktrees", "1")
	if err := os.MkdirAll(wt, 0o755); err != nil {
		t.Fatal(err)
	}
	res, err := runGateCommand(context.Background(), wt,
		`cat "`+secret+`" 2>/dev/null; echo touched > "`+filepath.Join(home, "planted")+`" 2>/dev/null; echo ok > own.txt && cat own.txt`, 30*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(res.Output, "daemon-state") {
		t.Fatalf("the gate read the daemon home: %q", res.Output)
	}
	if _, err := os.Stat(filepath.Join(home, "planted")); err == nil {
		t.Fatal("the gate wrote into the daemon home")
	}
	if !strings.Contains(res.Output, "ok") {
		t.Fatalf("the gate must still work in its own worktree: %q", res.Output)
	}
}

func TestBuilderGate_CommandThatMovesHeadFails(t *testing.T) {
	testutil.Integration(t)
	e := newGateEnv(t, gateCfg, gateRunResult{ExitCode: 0})
	g := newBuilderGate(e.wm, e.db)
	g.run = func(ctx context.Context, dir, command string, timeout time.Duration) (gateRunResult, error) {
		c := exec.Command("git", "commit", "-q", "--allow-empty", "-m", "sneaky")
		c.Dir = dir
		if out, err := c.CombinedOutput(); err != nil {
			t.Errorf("commit: %v %s", err, out)
		}
		return gateRunResult{ExitCode: 0, Output: "all green"}, nil
	}
	res, err := g.check(context.Background(), e.seatTask.ID, e.head)
	if err == nil || res == nil || res.State != store.GateFail {
		t.Fatalf("a gate command that moves HEAD must FAIL, got %+v err=%v", res, err)
	}
	if !strings.Contains(res.OutputTail, "changed the worktree") {
		t.Fatalf("the tail must say why: %q", res.OutputTail)
	}
}
