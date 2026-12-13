//go:build linux

package memscope

import (
	"errors"
	"os"
	"os/exec"
	"testing"

	"github.com/spacingmind/smind/internal/testutil"
)

// TestRunScope_LiveOOMKill runs a memory hog under a real 64M cap. It needs a
// host with cgroup v2 and a systemd user manager that has the memory
// controller, so it runs only when SMIND_MEMSCOPE_LIVE=1 is set.
func TestRunScope_LiveOOMKill(t *testing.T) {
	testutil.Integration(t)
	if os.Getenv("SMIND_MEMSCOPE_LIVE") != "1" {
		t.Skip("set SMIND_MEMSCOPE_LIVE=1 on a systemd host to run")
	}
	m := New(Limits{MemoryMax: "64M", SwapMax: "0"})
	m.logf = t.Logf
	if ok, reason := m.Check(); !ok {
		t.Fatalf("host cannot enforce caps: %s", reason)
	}
	s := m.Begin("live-test")
	argv := s.Wrap([]string{"sh", "-c", `x=$(head -c 400000000 /dev/zero | tr '\0' a); echo survived`})
	out, runErr := exec.Command(argv[0], argv[1:]...).CombinedOutput()
	if runErr == nil {
		t.Fatalf("the hog finished under a 64M cap: %s", out)
	}
	err := s.Finish(runErr)
	var le *LimitError
	if !errors.As(err, &le) {
		t.Fatalf("Finish = %v; want a LimitError (output %s)", err, out)
	}
}
