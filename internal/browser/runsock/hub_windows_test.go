//go:build windows

package runsock

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

// The browser is not offered on Windows until its per-run pipe can tell the
// run's processes from other processes of the same user (see hub_windows.go):
// the system hub refuses to exist.
func TestWindowsHubIsSwitchedOff(t *testing.T) {
	if windowsHubEnabled {
		t.Fatal("the Windows hub must stay off until the Windows threat model is decided and its checks exist (hub_windows.go)")
	}
	if _, err := NewSystemHub(""); !errors.Is(err, ErrWindowsUnsupported) {
		t.Fatalf("NewSystemHub on Windows: %v", err)
	}
}

// testHub is a hub built past the off switch, for the pipe-level tests only.
func testHub(t *testing.T) *Hub {
	t.Helper()
	u, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	sddl, err := pipeSDDL(u.User.Sid.String())
	if err != nil {
		t.Fatal(err)
	}
	h := newHub(SystemProcTree(), sddl)
	t.Cleanup(h.CloseAll)
	return h
}

// The child reaches the daemon's own pipe: the server end is the pid its name
// carries.
func TestDialAcceptsTheDaemonsPipe(t *testing.T) {
	h := testHub(t)
	name, err := h.Open("run-ok", os.Getpid(), func(context.Context, Request) (any, error) { return "ok", nil })
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := serverPIDFromPipeName(name); !ok || got != os.Getpid() {
		t.Fatalf("pipe name %q does not carry this process's pid", name)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, err := Dial(ctx, name)
	if err != nil {
		t.Fatalf("Dial the daemon's pipe: %v", err)
	}
	_ = c.Close()
}

// A same-user process that creates an instance under a name promising another
// server pid (the squatting the first-instance flag cannot stop) is refused
// before the child writes anything.
func TestDialRefusesAPipeServedByAnotherProcess(t *testing.T) {
	h := testHub(t)
	other := os.Getppid()
	if other <= 0 || other == os.Getpid() {
		t.Skip("no other pid to name")
	}
	name := pipeName("run-squatted", other)
	inst, err := h.newInstance(name, true) // served by this process, not by `other`
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(inst)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if c, err := Dial(ctx, name); !errors.Is(err, ErrUntrustedServer) {
		if c != nil {
			_ = c.Close()
		}
		t.Fatalf("Dial a pipe served by another process: %v", err)
	}
}

// A name the daemon does not build (the old pid-less form included) is refused
// without opening anything.
func TestDialRefusesANameWithoutAServerPID(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	for _, name := range []string{`\\.\pipe\smind-browser-` + sockName("run-x")[:12], `\\.\pipe\other`} {
		if _, err := Dial(ctx, name); !errors.Is(err, ErrUntrustedServer) {
			t.Errorf("%q: %v", name, err)
		}
	}
}
