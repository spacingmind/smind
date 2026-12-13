package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spacingmind/smind/internal/daemonid"
	"github.com/spacingmind/smind/internal/relay/e2ee"
)

func identityTestDeps(home string, running bool, runErr error) func() (identityDeps, error) {
	return func() (identityDeps, error) {
		return identityDeps{
			home:       home,
			instanceID: "vm-b",
			running:    func() (bool, error) { return running, runErr },
			openPeers:  func() (daemonid.Peers, func(), error) { return nil, func() {}, nil },
		}, nil
	}
}

func seedRelayKey(t *testing.T) (home string, pub []byte) {
	t.Helper()
	home = t.TempDir()
	kp, err := e2ee.LoadOrCreateKeyPair(home)
	if err != nil {
		t.Fatal(err)
	}
	return home, kp.Public()
}

func currentRelayKey(t *testing.T, home string) []byte {
	t.Helper()
	kp, err := e2ee.LoadOrCreateKeyPair(home)
	if err != nil {
		t.Fatal(err)
	}
	return kp.Public()
}

func TestIdentityReset_RefusedWhileDaemonRuns(t *testing.T) {
	for name, tc := range map[string]struct {
		running bool
		err     error
	}{
		"running":   {running: true},
		"uncertain": {err: errors.New("context deadline exceeded")},
	} {
		t.Run(name, func(t *testing.T) {
			home, pub := seedRelayKey(t)
			var out, errOut bytes.Buffer
			code := runIdentity([]string{"reset", "--yes"}, strings.NewReader(""), &out, &errOut, identityTestDeps(home, tc.running, tc.err))
			if code != 1 || !strings.Contains(errOut.String(), "smind stop") {
				t.Fatalf("exit %d, stderr %q; want 1 and a hint to stop the daemon", code, errOut.String())
			}
			if !bytes.Equal(currentRelayKey(t, home), pub) {
				t.Fatal("the relay key changed while the daemon ran")
			}
			if _, err := os.Stat(filepath.Join(home, daemonid.BackupDir)); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("backup folder made by a refused reset: %v", err)
			}
		})
	}
}

func TestIdentityReset_NeedsConfirmation(t *testing.T) {
	home, pub := seedRelayKey(t)
	var out, errOut bytes.Buffer
	if code := runIdentity([]string{"reset"}, strings.NewReader("yes\n"), &out, &errOut, identityTestDeps(home, false, nil)); code != 1 {
		t.Fatalf("exit %d with a wrong confirmation, want 1", code)
	}
	if !bytes.Equal(currentRelayKey(t, home), pub) {
		t.Fatal("the relay key changed without confirmation")
	}

	out.Reset()
	errOut.Reset()
	if code := runIdentity([]string{"reset"}, strings.NewReader("reset\n"), &out, &errOut, identityTestDeps(home, false, nil)); code != 0 {
		t.Fatalf("exit %d, stderr %q; want 0", code, errOut.String())
	}
	if bytes.Equal(currentRelayKey(t, home), pub) {
		t.Fatal("relay key kept after a confirmed reset")
	}
	if id, _, _ := daemonid.ReadRecord(home); id != "vm-b" {
		t.Fatalf("record = %q, want the configured instance id", id)
	}
	if !strings.Contains(out.String(), daemonid.BackupDir) {
		t.Fatalf("stdout %q does not name the backup folder", out.String())
	}
}

func TestIdentityReset_Usage(t *testing.T) {
	var out, errOut bytes.Buffer
	for _, args := range [][]string{nil, {"rotate"}, {"reset", "--force"}} {
		if code := runIdentity(args, strings.NewReader(""), &out, &errOut, identityTestDeps(t.TempDir(), false, nil)); code != 2 {
			t.Fatalf("runIdentity(%v) = %d, want 2", args, code)
		}
	}
}
