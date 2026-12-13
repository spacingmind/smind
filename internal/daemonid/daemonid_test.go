package daemonid

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/fleet/identity"
	"github.com/spacingmind/smind/internal/fleet/link"
	"github.com/spacingmind/smind/internal/push"
	"github.com/spacingmind/smind/internal/relay/bridge"
	"github.com/spacingmind/smind/internal/relay/devices"
	"github.com/spacingmind/smind/internal/relay/e2ee"
	"github.com/spacingmind/smind/internal/store"
)

// seeded is a home with a full identity: both keys, a relay enrolment, a
// paired device with a push registration, a connected host's credentials and
// its rows in smind.db.
type seeded struct {
	home    string
	db      *store.Store
	relay   []byte
	hostID  string
	hostKey []byte
}

func seedHome(t *testing.T) seeded {
	t.Helper()
	home := t.TempDir()
	kp, err := e2ee.LoadOrCreateKeyPair(home)
	if err != nil {
		t.Fatal(err)
	}
	hk, err := identity.LoadOrCreate(filepath.Join(home, "fleet"))
	if err != nil {
		t.Fatal(err)
	}
	if err := bridge.SaveConfig(home, bridge.Config{RelayAddress: "relay.example:443", WorkspaceID: "w1", SecretHex: "00"}); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{devices.RegistryFileName, push.RegistryFileName} {
		if err := os.WriteFile(filepath.Join(home, f), []byte(`{"paired":"phone"}`), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := link.OpenSecrets(home).Put("peer-host", link.Entry{Password: "pw"}); err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(filepath.Join(home, "smind.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	links := []store.FleetLink{{HostID: "peer-host", Direction: store.FleetOutbound, Enabled: true}}
	if err := db.CreateFleetPair(store.FleetHost{HostID: "peer-host", Alias: "laptop", Pub: []byte{1}, State: "paired"}, links); err != nil {
		t.Fatal(err)
	}
	keyBytes, _ := os.ReadFile(filepath.Join(home, "fleet", identity.KeyFile))
	return seeded{home: home, db: db, relay: kp.Public(), hostID: hk.HostID(), hostKey: keyBytes}
}

func exists(t *testing.T, path string) bool {
	t.Helper()
	_, err := os.Stat(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	return err == nil
}

func relayPub(t *testing.T, home string) []byte {
	t.Helper()
	kp, err := e2ee.LoadOrCreateKeyPair(home)
	if err != nil {
		t.Fatal(err)
	}
	return kp.Public()
}

func hostID(t *testing.T, home string) string {
	t.Helper()
	k, err := identity.Load(filepath.Join(home, "fleet"))
	if err != nil {
		t.Fatal(err)
	}
	return k.HostID()
}

// assertOldIdentity checks nothing of s's identity changed.
func assertOldIdentity(t *testing.T, s seeded) {
	t.Helper()
	if !bytes.Equal(relayPub(t, s.home), s.relay) {
		t.Error("relay key pair changed")
	}
	if hostID(t, s.home) != s.hostID {
		t.Error("host key changed")
	}
	for _, f := range []string{relayConnectFile, devices.RegistryFileName, push.RegistryFileName, link.SecretsFile} {
		if !exists(t, filepath.Join(s.home, f)) {
			t.Errorf("%s is gone, want it kept", f)
		}
	}
	if n, _ := s.db.CountFleetHosts(); n != 1 {
		t.Errorf("connected hosts = %d, want 1", n)
	}
}

func TestIdentity_FirstInstanceID_OnlyRecorded(t *testing.T) {
	s := seedHome(t)
	res, err := Check(Options{Home: s.home, Peers: s.db}, "vm-a")
	if err != nil {
		t.Fatal(err)
	}
	if !res.Recorded || res.Reset {
		t.Fatalf("Check() = %+v, want only recorded", res)
	}
	if id, ok, _ := ReadRecord(s.home); !ok || id != "vm-a" {
		t.Fatalf("record = %q, %v; want vm-a", id, ok)
	}
	assertOldIdentity(t, s)

	// The same id again keeps everything.
	res, err = Check(Options{Home: s.home, Peers: s.db}, " vm-a\n")
	if err != nil || res != (Result{}) {
		t.Fatalf("Check(same id) = %+v, %v; want no change", res, err)
	}
	assertOldIdentity(t, s)
	if exists(t, filepath.Join(s.home, BackupDir)) {
		t.Error("a backup folder was made without a reset")
	}
}

func TestIdentity_NoInstanceID_ChangesNothing(t *testing.T) {
	s := seedHome(t)
	if res, err := Check(Options{Home: s.home, Peers: s.db}, "  "); err != nil || res != (Result{}) {
		t.Fatalf("Check(\"\") = %+v, %v; want no change", res, err)
	}
	if exists(t, filepath.Join(s.home, RecordFile)) {
		t.Error("an empty id was recorded")
	}
	assertOldIdentity(t, s)
}

func TestIdentity_InstanceIDChange_ResetsPairings(t *testing.T) {
	s := seedHome(t)
	if _, err := Check(Options{Home: s.home, Peers: s.db}, "vm-a"); err != nil {
		t.Fatal(err)
	}
	// The image is copied: this home is now the copy, started as vm-b.
	res, err := Check(Options{Home: s.home, Peers: s.db}, "vm-b")
	if err != nil {
		t.Fatal(err)
	}
	if !res.Reset || res.Previous != "vm-a" || res.Backup == "" {
		t.Fatalf("Check(vm-b) = %+v, want a reset from vm-a with a backup", res)
	}
	if bytes.Equal(relayPub(t, s.home), s.relay) {
		t.Error("relay key pair kept, want a new one")
	}
	if hostID(t, s.home) == s.hostID {
		t.Error("host key kept, want a new one")
	}
	for _, f := range []string{relayConnectFile, devices.RegistryFileName, push.RegistryFileName, link.SecretsFile} {
		if exists(t, filepath.Join(s.home, f)) {
			t.Errorf("%s still exists after the reset", f)
		}
	}
	if n, _ := s.db.CountFleetHosts(); n != 0 {
		t.Errorf("connected hosts = %d, want 0", n)
	}
	if id, _, _ := ReadRecord(s.home); id != "vm-b" {
		t.Errorf("record = %q, want vm-b", id)
	}
	// The old identity is in the backup.
	for _, f := range Files() {
		if !exists(t, filepath.Join(res.Backup, f)) {
			t.Errorf("backup lacks %s", f)
		}
	}
	if got, _ := os.ReadFile(filepath.Join(res.Backup, hostKeyFile)); !bytes.Equal(got, s.hostKey) {
		t.Error("backed-up host key differs from the old one")
	}
	if !exists(t, filepath.Join(res.Backup, PeersFile)) {
		t.Error("backup lacks the connected-host rows")
	}
	// No staging folder is left behind.
	if m, _ := filepath.Glob(filepath.Join(s.home, ".identity-new-*")); len(m) != 0 {
		t.Errorf("staging left behind: %v", m)
	}

	// The next start under vm-b keeps the new identity.
	newRelay := relayPub(t, s.home)
	if res, err := Check(Options{Home: s.home, Peers: s.db}, "vm-b"); err != nil || res.Reset {
		t.Fatalf("Check(vm-b again) = %+v, %v; want no reset", res, err)
	}
	if !bytes.Equal(relayPub(t, s.home), newRelay) {
		t.Error("the new relay key changed on an unchanged id")
	}
}

func TestIdentity_ResetDoesNotCreateMissingKeys(t *testing.T) {
	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, devices.RegistryFileName), []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Reset(Options{Home: home}, ""); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"relay-keypair.json", hostKeyFile, RecordFile} {
		if exists(t, filepath.Join(home, f)) {
			t.Errorf("reset created %s, which the home did not have", f)
		}
	}
}

func TestIdentity_ResetWriteFails_KeepsServing(t *testing.T) {
	s := seedHome(t)
	if _, err := Check(Options{Home: s.home, Peers: s.db}, "vm-a"); err != nil {
		t.Fatal(err)
	}
	opts := Options{Home: s.home, Peers: s.db, generate: func(string, map[string]bool) error {
		return errors.New("disk full")
	}}
	if _, err := Check(opts, "vm-b"); err == nil {
		t.Fatal("Check() = nil error, want the write failure")
	}
	assertOldIdentity(t, s)
	if id, _, _ := ReadRecord(s.home); id != "vm-a" {
		t.Errorf("record = %q, want vm-a kept so the next start tries again", id)
	}
	if entries, _ := os.ReadDir(filepath.Join(s.home, BackupDir)); len(entries) != 0 {
		t.Errorf("failed reset left %d backup folder(s)", len(entries))
	}
}

func TestIdentity_ResetCommitFails_RestoresOldIdentity(t *testing.T) {
	s := seedHome(t)
	if _, err := Check(Options{Home: s.home, Peers: s.db}, "vm-a"); err != nil {
		t.Fatal(err)
	}
	if _, err := Check(Options{Home: s.home, Peers: failingPeers{s.db}}, "vm-b"); err == nil {
		t.Fatal("Check() = nil error, want the store failure")
	}
	assertOldIdentity(t, s)
	if id, _, _ := ReadRecord(s.home); id != "vm-a" {
		t.Errorf("record = %q, want vm-a restored", id)
	}
}

type failingPeers struct{ *store.Store }

func (failingPeers) ClearFleetPeers() error { return errors.New("database is locked") }

func TestIdentityReset_BacksUpFiles_KeepsFive(t *testing.T) {
	home := t.TempDir()
	clock := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	var backups []string
	for i := 0; i < 7; i++ {
		if _, err := e2ee.LoadOrCreateKeyPair(home); err != nil {
			t.Fatal(err)
		}
		before, _ := os.ReadFile(filepath.Join(home, "relay-keypair.json"))
		now := clock.Add(time.Duration(i) * time.Hour)
		res, err := Reset(Options{Home: home, Now: func() time.Time { return now }}, "")
		if err != nil {
			t.Fatal(err)
		}
		got, err := os.ReadFile(filepath.Join(res.Backup, "relay-keypair.json"))
		if err != nil || !bytes.Equal(got, before) {
			t.Fatalf("reset %d: backup holds %q (%v), want the replaced key pair", i, got, err)
		}
		backups = append(backups, filepath.Base(res.Backup))
	}
	entries, err := os.ReadDir(filepath.Join(home, BackupDir))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	want := backups[2:]
	if len(names) != KeepBackups || names[0] != want[0] || names[len(names)-1] != want[len(want)-1] {
		t.Fatalf("backups = %v, want the newest five %v", names, want)
	}
}

func TestIdentity_RejectsMultiLineID(t *testing.T) {
	if _, err := Check(Options{Home: t.TempDir()}, "a\nb"); err == nil {
		t.Fatal("Check(multi-line id) = nil error")
	}
}

// relayConnectFile repeats the bridge's file name; this keeps them in step.
func TestIdentity_RelayConnectFileName(t *testing.T) {
	if got := filepath.Base(bridge.ConfigPath("")); got != relayConnectFile {
		t.Fatalf("bridge config file = %q, daemonid removes %q", got, relayConnectFile)
	}
}
