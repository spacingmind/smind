package permpolicy

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// ownScratchReq is a request of task 7: its own scratch dir is
// <SmindHome>/scratch/7 and its worktree is elsewhere.
func ownScratchReq(t *testing.T, cmd string) Request {
	t.Helper()
	req := floorReq(t, cmd)
	req.TaskID = 7
	return req
}

func TestFloor_OwnScratchDir_Allowed(t *testing.T) {
	t.Parallel()
	base := ownScratchReq(t, "")
	own := filepath.Join(base.SmindHome, "scratch", "7")
	for _, cmd := range []string{
		"cat " + own + "/notes.md",
		"ls " + own,
		"mkdir -p " + own + "/a/b",
		"touch " + own + "/x",
		"rm -rf " + own + "/a",
		"echo hi > " + own + "/x",
		"cp notes.md " + own + "/notes.md",
		"cd " + own + " && cat x",
	} {
		req := base
		req.Command = cmd
		checkFloorReq(t, req, "")
	}
	for _, tool := range []string{"Read", "Write", "Edit", "MultiEdit"} {
		req := base
		req.Tool, req.Paths = tool, []string{filepath.Join(own, "f.txt")}
		if hit, ok := CheckFloorPaths(req); ok {
			t.Errorf("CheckFloorPaths(%s own scratch) = %+v, want no hit", tool, hit)
		}
	}
}

func TestFloor_OtherTaskScratchDir_Denied(t *testing.T) {
	t.Parallel()
	base := ownScratchReq(t, "")
	root := filepath.Join(base.SmindHome, "scratch")
	own, other := filepath.Join(root, "7"), filepath.Join(root, "8")
	cases := []floorCase{
		{"cat " + other + "/notes.md", "no-install-state"},
		{"ls " + root, "no-install-state"},
		{"cat " + filepath.Join(root, "70", "x"), "no-install-state"},
		{"cat " + filepath.Join(root, "7x", "x"), "no-install-state"},
		{"cat " + own + "/../8/x", "no-install-state"},
		{"mkdir -p " + other + "/x", "no-install-state"},
		{"rm -rf " + other, "no-install-state"},
		{"echo hi > " + other + "/x", "no-install-state"},
		{"cp " + own + "/x " + other + "/x", "no-install-state"},
	}
	for _, tc := range cases {
		t.Run(tc.cmd, func(t *testing.T) {
			t.Parallel()
			req := base
			req.Command = tc.cmd
			checkFloorReq(t, req, tc.id)
		})
	}
	for _, tool := range []string{"Read", "Write"} {
		req := base
		req.Tool, req.Paths = tool, []string{filepath.Join(other, "f.txt")}
		if hit, ok := CheckFloorPaths(req); !ok || hit.ID != "no-install-state" {
			t.Errorf("CheckFloorPaths(%s other task scratch) = %+v, %v; want no-install-state", tool, hit, ok)
		}
	}
}

func TestFloor_ConfigAndDB_StillDenied(t *testing.T) {
	t.Parallel()
	base := ownScratchReq(t, "")
	own := filepath.Join(base.SmindHome, "scratch", "7")
	home, smindHome := base.Home, base.SmindHome
	cases := []floorCase{
		{"cat " + filepath.Join(smindHome, "config.yaml"), "no-install-state"},
		{"cat " + filepath.Join(smindHome, "smind.db"), "no-install-state"},
		{"cat " + filepath.Join(smindHome, "token"), "no-install-state"},
		{"cat " + filepath.Join(smindHome, "keys", "relay.pem"), "no-install-state"},
		{"cat " + filepath.Join(home, ".ssh", "config"), "no-install-state"},
		{"cat " + filepath.Join(home, ".gnupg", "pubring.kbx"), "no-install-state"},
		{"cp " + own + "/x " + filepath.Join(smindHome, "config.yaml"), "no-install-state"},
		{"rm " + filepath.Join(smindHome, "smind.db"), "no-install-state"},
		{"echo x > " + filepath.Join(smindHome, "steward", "policy.yaml"), "no-install-state"},
		{"cp x " + filepath.Join(home, ".local", "bin", "smind"), "no-replace-binary"},
		{"go build -o " + filepath.Join(home, ".local", "bin", "smind") + " ./cmd/smind", "no-replace-binary"},
		// Near misses: the same names inside the run's own scratch dir are fine.
		{"cat " + filepath.Join(own, "config.yaml"), ""},
		{"echo x > " + filepath.Join(own, "smind.db"), ""},
	}
	for _, tc := range cases {
		t.Run(tc.cmd, func(t *testing.T) {
			t.Parallel()
			req := base
			req.Command = tc.cmd
			checkFloorReq(t, req, tc.id)
		})
	}
}

// A link that leaves the own scratch dir is judged by where it resolves to,
// and a scratch dir that is itself a link widens nothing.
func TestFloor_ScratchSymlinkEscape_Denied(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("creating a symlink needs a privilege on Windows")
	}
	base := ownScratchReq(t, "")
	own := filepath.Join(base.SmindHome, "scratch", "7")
	if err := os.MkdirAll(own, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(base.SmindHome, filepath.Join(own, "link")); err != nil {
		t.Fatal(err)
	}
	req := base
	req.Command = "cat " + filepath.Join(own, "link", "config.yaml")
	checkFloorReq(t, req, "no-install-state")

	base = ownScratchReq(t, "")
	own = filepath.Join(base.SmindHome, "scratch", "7")
	if err := os.MkdirAll(filepath.Dir(own), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(base.SmindHome, own); err != nil {
		t.Fatal(err)
	}
	req = base
	req.Command = "cat " + filepath.Join(own, "config.yaml")
	checkFloorReq(t, req, "no-install-state")
}

// The audit tells the own-scratch exemption from an install-state deny.
func TestDecide_OwnScratchAuditReason(t *testing.T) {
	t.Parallel()
	base := ownScratchReq(t, "")
	own := filepath.Join(base.SmindHome, "scratch", "7")
	req := base
	req.Command = "cat " + filepath.Join(own, "notes.md")
	d := Decide(req, nil)
	if why := strings.Join(d.Reasons, "; "); !strings.Contains(why, "own scratch dir") || strings.Contains(why, "no-install-state") {
		t.Errorf("own scratch reasons = %q, want the exemption named and no install-state deny", why)
	}
	req.Command = "cat " + filepath.Join(base.SmindHome, "config.yaml")
	d = Decide(req, nil)
	if d.Action != ActionDeny || d.FloorID != "no-install-state" {
		t.Fatalf("install state = %s floor %q, want a no-install-state deny", d.Action, d.FloorID)
	}
	if why := strings.Join(d.Reasons, "; "); !strings.Contains(why, "no-install-state") || strings.Contains(why, "own scratch") {
		t.Errorf("install-state reasons = %q, want the deny named and no exemption", why)
	}
}
