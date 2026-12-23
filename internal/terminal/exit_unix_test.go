//go:build !windows

package terminal

import (
	"testing"
	"time"
)

// TestRegistry_NaturalExit_ClosesSession proves a shell that ends on its own (the user types `exit`) closes its
// session: subscribers' streams end with the shell's last output delivered, and the session lists as closed. It is the
// Unix twin of the ConPTY test in windows_test.go.
func TestRegistry_NaturalExit_ClosesSession(t *testing.T) {
	t.Parallel()
	reg := newTestRegistry(t)

	id, err := reg.Create(1, t.TempDir())
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	t.Cleanup(func() { _ = reg.Close(id) })
	events, unsubscribe, err := reg.Subscribe(id)
	if err != nil {
		t.Fatalf("Subscribe() error = %v", err)
	}
	defer unsubscribe()

	if err := reg.Write(id, []byte(writeLine("echo last-$((40+2)); exit"))); err != nil {
		t.Fatalf("Write() error = %v", err)
	}
	collectUntil(t, events, "last-42", 8*time.Second)

	timeout := time.After(8 * time.Second)
	for open := true; open; {
		select {
		case _, open = <-events:
		case <-timeout:
			t.Fatal("the subscriber's stream did not end within 8s of `exit`")
		}
	}
	for _, s := range reg.List(1) {
		if s.ID == id && s.Status != StatusClosed {
			t.Fatalf("Status = %q, want %q", s.Status, StatusClosed)
		}
	}
}
