//go:build windows

package runsock

import (
	"errors"
	"testing"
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
