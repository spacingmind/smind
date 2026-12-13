// Package daemonid gives each copy of a machine image its own daemon identity
// (#1140). A daemon's identity is a handful of files in its home: the relay
// E2EE key pair, the fleet host key, the relay enrolment, the paired relay
// devices and their push registrations, the connected hosts' credentials, plus
// the connected-host rows in smind.db. A copied image shares all of them, so a
// device revoked on one copy still works on the others and peers cannot tell
// the copies apart.
//
// Check compares an optional instance id (instance.id or SMIND_INSTANCE_ID)
// with the one recorded in $SMIND_HOME/instance-id: the first id is only
// recorded; a different one resets the identity. Reset is also what the
// human-only `smind identity reset` runs. A reset first copies every file it
// replaces into a dated folder under identity-backups (the newest five are
// kept), writes the new keys beside the old ones, and only then swaps them in;
// if anything fails the old identity is put back and stays in service.
package daemonid

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/spacingmind/smind/internal/fleet/identity"
	"github.com/spacingmind/smind/internal/fleet/link"
	"github.com/spacingmind/smind/internal/push"
	"github.com/spacingmind/smind/internal/relay/devices"
	"github.com/spacingmind/smind/internal/relay/e2ee"
	"github.com/spacingmind/smind/internal/securefile"
	"github.com/spacingmind/smind/internal/store"
)

const (
	// RecordFile holds the instance id the daemon last ran under.
	RecordFile = "instance-id"
	// BackupDir is the folder under the home that keeps one dated folder per
	// reset.
	BackupDir = "identity-backups"
	// KeepBackups is how many reset folders are kept; older ones are removed.
	KeepBackups = 5
	// PeersFile is the backup's dump of the connected-host rows.
	PeersFile = "fleet-peers.json"

	// relay-connect.json is internal to relay/bridge; its name is repeated
	// here (and checked by a test) to keep this package off the bridge's
	// dependencies.
	relayConnectFile = "relay-connect.json"
	maxIDBytes       = 256
)

// hostKeyFile is the fleet host key, relative to the home (cmd/smind keeps it
// in the "fleet" folder).
var hostKeyFile = filepath.Join("fleet", identity.KeyFile)

// Files lists every identity file a reset replaces or removes, relative to
// the home. The relay key pair and the host key are regenerated when they
// exist; the rest are removed.
func Files() []string {
	return []string{
		filepath.Base(e2ee.KeyPairPath("")),
		hostKeyFile,
		relayConnectFile,
		devices.RegistryFileName,
		push.RegistryFileName,
		link.SecretsFile,
		RecordFile,
	}
}

// Peers is the slice of the store a reset needs: the connected hosts, to back
// them up and forget them. *store.Store implements it.
type Peers interface {
	ListFleetPeers() (store.FleetPeers, error)
	ClearFleetPeers() error
}

// Options configures Check and Reset.
type Options struct {
	// Home is the daemon's home ($SMIND_HOME).
	Home string
	// Peers forgets the connected hosts in smind.db; nil skips that step.
	Peers Peers
	// Now stamps the backup folder; nil means time.Now.
	Now func() time.Time

	// generate writes the new keys into staging; tests replace it to make
	// the write fail.
	generate func(staging string, have map[string]bool) error
}

// Result says what Check or Reset did.
type Result struct {
	// Recorded is true when the instance id was written for the first time.
	Recorded bool
	// Reset is true when a new identity was created.
	Reset bool
	// Previous is the id recorded before a reset ("" for a manual reset
	// with none).
	Previous string
	// Backup is the folder the replaced files were copied to.
	Backup string
}

// ReadRecord returns the recorded instance id; ok is false when none is.
func ReadRecord(home string) (id string, ok bool, err error) {
	data, err := os.ReadFile(filepath.Join(home, RecordFile))
	if errors.Is(err, fs.ErrNotExist) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("daemonid: read %s: %w", RecordFile, err)
	}
	return strings.TrimSpace(string(data)), true, nil
}

// Check applies the configured instance id. An empty id changes nothing; the
// first id is only recorded; the recorded id leaves everything as it is; a
// different one resets the identity. On error nothing has changed: the old
// identity and the old record stay, so the next start tries again.
func Check(opts Options, instanceID string) (Result, error) {
	instanceID = strings.TrimSpace(instanceID)
	if instanceID == "" {
		return Result{}, nil
	}
	if err := validID(instanceID); err != nil {
		return Result{}, err
	}
	prev, ok, err := ReadRecord(opts.Home)
	if err != nil {
		return Result{}, err
	}
	if !ok {
		if err := os.MkdirAll(opts.Home, 0o700); err != nil {
			return Result{}, fmt.Errorf("daemonid: create %s: %w", opts.Home, err)
		}
		if err := securefile.WriteFile(filepath.Join(opts.Home, RecordFile), []byte(instanceID+"\n")); err != nil {
			return Result{}, fmt.Errorf("daemonid: record instance id: %w", err)
		}
		return Result{Recorded: true}, nil
	}
	if prev == instanceID {
		return Result{}, nil
	}
	res, err := Reset(opts, instanceID)
	if err != nil {
		return Result{}, err
	}
	res.Previous = prev
	return res, nil
}

func validID(id string) error {
	if len(id) > maxIDBytes || strings.ContainsAny(id, "\r\n\x00") {
		return fmt.Errorf("daemonid: instance id must be one line of at most %d bytes", maxIDBytes)
	}
	return nil
}

// Reset creates a new identity under opts.Home: it backs up the identity
// files, regenerates the relay key pair and host key that exist, removes the
// relay enrolment, paired devices, push registrations and host credentials,
// and forgets the connected hosts. newID, when not empty, becomes the recorded
// instance id; otherwise the record is left as it is. If any step fails the
// old files are put back and an error is returned.
func Reset(opts Options, newID string) (Result, error) {
	newID = strings.TrimSpace(newID)
	if newID != "" {
		if err := validID(newID); err != nil {
			return Result{}, err
		}
	}
	now := time.Now
	if opts.Now != nil {
		now = opts.Now
	}
	gen := opts.generate
	if gen == nil {
		gen = generate
	}
	home := opts.Home
	prev, _, err := ReadRecord(home)
	if err != nil {
		return Result{}, err
	}

	have := map[string]bool{}
	for _, f := range Files() {
		if _, err := os.Lstat(filepath.Join(home, f)); err == nil {
			have[f] = true
		} else if !errors.Is(err, fs.ErrNotExist) {
			return Result{}, fmt.Errorf("daemonid: %s: %w", f, err)
		}
	}

	backup, err := backupFiles(home, have, opts.Peers, now())
	if err != nil {
		return Result{}, err
	}
	fail := func(err error) (Result, error) {
		_ = os.RemoveAll(backup)
		return Result{}, err
	}

	staging, err := os.MkdirTemp(home, ".identity-new-")
	if err != nil {
		return fail(fmt.Errorf("daemonid: staging: %w", err))
	}
	defer os.RemoveAll(staging)
	if err := gen(staging, have); err != nil {
		return fail(fmt.Errorf("daemonid: write new identity: %w", err))
	}
	if newID != "" {
		if err := securefile.WriteFile(filepath.Join(staging, RecordFile), []byte(newID+"\n")); err != nil {
			return fail(fmt.Errorf("daemonid: write new identity: %w", err))
		}
	}

	if err := commit(home, staging, have, newID != "", opts.Peers); err != nil {
		if rerr := restore(home, backup, have); rerr != nil {
			// The backup folder is the only copy left: keep it.
			return Result{}, fmt.Errorf("daemonid: %w; restoring the old identity also failed: %v (the old files are in %s)", err, rerr, backup)
		}
		return fail(err)
	}
	pruneBackups(filepath.Join(home, BackupDir), KeepBackups)
	return Result{Reset: true, Previous: prev, Backup: backup}, nil
}

// generate writes a fresh relay key pair and host key into staging, each
// only if the home has one today: a daemon that never enabled the fleet does
// not grow a host key.
func generate(staging string, have map[string]bool) error {
	if have[filepath.Base(e2ee.KeyPairPath(""))] {
		if _, err := e2ee.LoadOrCreateKeyPair(staging); err != nil {
			return err
		}
	}
	if have[hostKeyFile] {
		if _, err := identity.LoadOrCreate(filepath.Join(staging, filepath.Dir(hostKeyFile))); err != nil {
			return err
		}
	}
	return nil
}

// backupFiles copies every present identity file, and the connected-host
// rows, into a new dated folder under identity-backups.
func backupFiles(home string, have map[string]bool, peers Peers, now time.Time) (string, error) {
	root := filepath.Join(home, BackupDir)
	if err := os.MkdirAll(root, 0o700); err != nil {
		return "", fmt.Errorf("daemonid: backup: %w", err)
	}
	stamp := now.UTC().Format("20060102T150405Z")
	dir := filepath.Join(root, stamp)
	for i := 2; ; i++ {
		err := os.Mkdir(dir, 0o700)
		if err == nil {
			break
		}
		if !errors.Is(err, fs.ErrExist) {
			return "", fmt.Errorf("daemonid: backup: %w", err)
		}
		dir = filepath.Join(root, fmt.Sprintf("%s-%d", stamp, i))
	}
	_ = securefile.RestrictDir(dir)
	fail := func(err error) (string, error) {
		_ = os.RemoveAll(dir)
		return "", fmt.Errorf("daemonid: backup: %w", err)
	}
	for _, f := range Files() {
		if !have[f] {
			continue
		}
		if err := copyFile(filepath.Join(home, f), filepath.Join(dir, f)); err != nil {
			return fail(err)
		}
	}
	if peers != nil {
		p, err := peers.ListFleetPeers()
		if err != nil {
			return fail(err)
		}
		if len(p.Hosts) > 0 {
			data, err := json.MarshalIndent(p, "", "  ")
			if err != nil {
				return fail(err)
			}
			if err := securefile.WriteFile(filepath.Join(dir, PeersFile), data); err != nil {
				return fail(err)
			}
		}
	}
	return dir, nil
}

// commit swaps the staged identity in: regenerated keys and the new record
// replace the old files, the other identity files are removed, and the
// connected hosts are forgotten last, so a failure before it can still be
// undone from the backup.
func commit(home, staging string, have map[string]bool, newRecord bool, peers Peers) error {
	for _, f := range Files() {
		dst := filepath.Join(home, f)
		src := filepath.Join(staging, f)
		staged := false
		if _, err := os.Stat(src); err == nil {
			staged = true
		}
		switch {
		case staged:
			if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
				return fmt.Errorf("daemonid: install %s: %w", f, err)
			}
			if err := os.Rename(src, dst); err != nil {
				return fmt.Errorf("daemonid: install %s: %w", f, err)
			}
		case f == RecordFile && !newRecord:
			// A manual reset with no configured id keeps the record.
		case have[f]:
			if err := os.Remove(dst); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return fmt.Errorf("daemonid: remove %s: %w", f, err)
			}
		}
	}
	if peers != nil {
		if err := peers.ClearFleetPeers(); err != nil {
			return fmt.Errorf("daemonid: forget connected hosts: %w", err)
		}
	}
	return nil
}

// restore puts the backed-up files back and removes any identity file the
// home did not have before.
func restore(home, backup string, have map[string]bool) error {
	var firstErr error
	for _, f := range Files() {
		dst := filepath.Join(home, f)
		var err error
		if have[f] {
			err = copyFile(filepath.Join(backup, f), dst)
		} else if rerr := os.Remove(dst); rerr != nil && !errors.Is(rerr, fs.ErrNotExist) {
			err = rerr
		}
		if err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// copyFile copies src to dst, private to the current user, through a
// temporary file so dst is never half written.
func copyFile(src, dst string) error {
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return err
	}
	tmp := dst + ".tmp"
	if err := securefile.WriteFile(tmp, data); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// pruneBackups keeps the newest keep folders under root. Folder names are
// UTC stamps, so they sort by age.
func pruneBackups(root string, keep int) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	for len(names) > keep {
		_ = os.RemoveAll(filepath.Join(root, names[0]))
		names = names[1:]
	}
}
