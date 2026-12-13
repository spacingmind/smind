package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/spacingmind/smind/internal/config"
	"github.com/spacingmind/smind/internal/daemonid"
	"github.com/spacingmind/smind/internal/store"
)

const identityUsage = `usage: smind identity reset [--yes]
  Give this copy of the daemon a new identity (#1140): a new relay key pair and
  host key; paired devices, push registrations, the relay enrolment and
  connected hosts are forgotten. The replaced files are copied to
  $SMIND_HOME/identity-backups/<UTC time>/ (the newest five are kept).
  The daemon must be stopped. Humans only.
`

// applyInstanceID runs the instance-id check (#1140) at daemon start, before
// anything reads the identity files. A failure keeps the old identity in
// service and is logged; the next start tries again.
func applyInstanceID(cfg config.Config, db *store.Store) {
	res, err := daemonid.Check(daemonid.Options{Home: config.Dir(), Peers: db}, cfg.Instance.ID)
	switch {
	case err != nil:
		log.Printf("identity: ERROR: instance id changed but the new identity could not be written; still serving the old one: %v", err)
	case res.Recorded:
		log.Printf("identity: recorded instance id %q", strings.TrimSpace(cfg.Instance.ID))
	case res.Reset:
		log.Printf("identity: instance id changed from %q to %q: created a new relay and host identity and forgot paired devices, the relay enrolment and connected hosts on this copy (old files in %s)",
			res.Previous, strings.TrimSpace(cfg.Instance.ID), res.Backup)
	}
}

// identityDeps is what runIdentity needs from the outside, so tests can run
// it against a temporary home without a daemon.
type identityDeps struct {
	home       string
	instanceID string
	// running reports whether a daemon is serving this home.
	running func() (bool, error)
	// openPeers opens the store, or returns nil when there is none yet.
	openPeers func() (daemonid.Peers, func(), error)
}

func cmdIdentity(args []string) int {
	return runIdentity(args, os.Stdin, os.Stdout, os.Stderr, defaultIdentityDeps)
}

func defaultIdentityDeps() (identityDeps, error) {
	cfg, err := config.Load()
	if err != nil {
		return identityDeps{}, fmt.Errorf("config: %w", err)
	}
	addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(cfg.Server.ClientPort()))
	return identityDeps{
		home:       config.Dir(),
		instanceID: cfg.Instance.ID,
		running:    func() (bool, error) { return daemonAnswers(addr) },
		openPeers: func() (daemonid.Peers, func(), error) {
			path := store.DefaultPath()
			if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
				return nil, func() {}, nil
			}
			db, err := store.Open(path)
			if err != nil {
				return nil, nil, err
			}
			return db, func() { _ = db.Close() }, nil
		},
	}, nil
}

// daemonAnswers reports whether an smind daemon answers /healthz at addr. A
// refused connection is "not running"; any other failure is returned, so the
// reset is refused rather than run beside a daemon that may be busy.
func daemonAnswers(addr string) (bool, error) {
	svc, _, _, _, err := probeHealth(context.Background(), addr)
	if err != nil {
		if isNoDaemon(err) {
			return false, nil
		}
		return false, err
	}
	return svc == "smind", nil
}

func runIdentity(args []string, stdin io.Reader, stdout, stderr io.Writer, deps func() (identityDeps, error)) int {
	if len(args) == 0 || args[0] != "reset" {
		fmt.Fprint(stderr, identityUsage)
		return 2
	}
	yes := false
	for _, a := range args[1:] {
		switch a {
		case "--yes", "-y":
			yes = true
		case "-h", "--help":
			fmt.Fprint(stdout, identityUsage)
			return 0
		default:
			fmt.Fprint(stderr, identityUsage)
			return 2
		}
	}
	d, err := deps()
	if err != nil {
		fmt.Fprintf(stderr, "smind identity reset: %v\n", err)
		return 1
	}
	up, err := d.running()
	if err != nil {
		fmt.Fprintf(stderr, "smind identity reset: cannot tell whether the daemon is running (%v); stop it with `smind stop` and try again\n", err)
		return 1
	}
	if up {
		fmt.Fprintln(stderr, "smind identity reset: the daemon is running; stop it first (`smind stop`, or `smind service stop` for a service)")
		return 1
	}

	fmt.Fprintf(stdout, "This gives the daemon in %s a new identity:\n", d.home)
	fmt.Fprintln(stdout, "  - a new relay key pair and host key (where they exist)")
	fmt.Fprintln(stdout, "  - paired devices, push registrations, the relay enrolment and connected hosts are forgotten")
	fmt.Fprintf(stdout, "  - the replaced files are copied to %s\n", filepath.Join(d.home, daemonid.BackupDir))
	fmt.Fprintln(stdout, "Devices and hosts must pair again, and the relay needs `smind relay connect` again.")
	if !yes {
		fmt.Fprint(stdout, "Type reset to continue: ")
		line, _ := bufio.NewReader(stdin).ReadString('\n')
		if strings.TrimSpace(line) != "reset" {
			fmt.Fprintln(stderr, "smind identity reset: not confirmed; nothing changed")
			return 1
		}
	}

	peers, closePeers, err := d.openPeers()
	if err != nil {
		fmt.Fprintf(stderr, "smind identity reset: open store: %v\n", err)
		return 1
	}
	defer closePeers()
	opts := daemonid.Options{Home: d.home}
	if peers != nil {
		opts.Peers = peers
	}
	res, err := daemonid.Reset(opts, d.instanceID)
	if err != nil {
		fmt.Fprintf(stderr, "smind identity reset: %v (the old identity is kept)\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "New identity created. The old files are in %s\n", res.Backup)
	return 0
}
