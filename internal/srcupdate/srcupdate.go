// Package srcupdate is the flow behind the Human's
// `smind update --from-source <ref>` (#1424): build a git ref, back up the
// installed binary and the database, drain the daemon, swap the binary,
// restart the daemon and check that it reports the new version, rolling back
// to the backed-up binary when it does not.
//
// The package only orders the steps; every side effect (git, the go
// toolchain, the daemon's HTTP API, SQLite, starting processes) comes in
// through Steps, so the order and the rollback are tested without any of
// them. A failure before the swap changes nothing that is installed.
package srcupdate

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
)

// Built is a binary the Build step produced.
type Built struct {
	// Path is the new binary, in the same directory as the installed one so
	// the swap is a rename.
	Path string
	// Commit is the full commit the ref resolved to.
	Commit string
	// Cleanup removes what the build left behind; nil is fine. It runs after
	// the update whatever happened.
	Cleanup func()
}

// Status is the daemon as its /healthz shows it.
type Status struct {
	Running bool
	Version string
	// Managed is true when an OS service manager supervises the daemon.
	Managed bool
}

// Steps are the side effects of an update. Every field but App is required.
type Steps struct {
	Build      func(ctx context.Context, ref string) (Built, error)
	RunVersion func(ctx context.Context, exe string) (string, error)
	Status     func(ctx context.Context) (Status, error)
	// BackupBinary copies the installed binary to dst.
	BackupBinary func(exe, dst string) error
	// BackupDB writes a consistent copy of the database to dst (VACUUM
	// INTO); it returns ok false when there is no database to copy.
	BackupDB func(ctx context.Context, dst string) (ok bool, err error)
	// Drain asks the running daemon to finish its runs and stop, within timeout.
	Drain func(ctx context.Context, timeout time.Duration) error
	// Swap installs staged as exe and keeps the old binary for Restore.
	Swap    func(exe, staged string) error
	Restore func(exe string) error
	// Discard drops what Swap kept once the update is known good.
	Discard func(exe string)
	// Start starts the daemon from exe, detached: through the service
	// manager when managed, else from a login shell.
	Start func(ctx context.Context, exe string, managed bool) error
	// Stop stops a daemon that came up wrong, before the rollback.
	Stop func(ctx context.Context) error
	// Smoke runs a quick check against the new daemon once it reports the
	// new version; nil skips it.
	Smoke func(ctx context.Context, exe string) error
	// App rebuilds and installs the desktop app (--app); nil when the
	// platform has none.
	App *AppSteps
}

// AppSteps are the desktop app's steps.
type AppSteps struct {
	// Running reports whether the app is open: it is never replaced then.
	Running func() bool
	Install func(ctx context.Context) error
}

// Options are one update's settings.
type Options struct {
	Ref string
	// Exe is the installed binary (symlinks resolved).
	Exe string
	// BackupRoot holds one directory per update (update-<UTC time>).
	BackupRoot    string
	DrainTimeout  time.Duration
	HealthTimeout time.Duration
	HealthPoll    time.Duration
	App           bool
	Log           io.Writer
	Now           func() time.Time
}

// Result is what an update did.
type Result struct {
	Ref    string `json:"ref"`
	Commit string `json:"commit,omitempty"`
	// From and To are the versions before and after (To is the built one).
	From string `json:"from,omitempty"`
	To   string `json:"to,omitempty"`
	// BinaryBackup and DBBackup are where the backups were written.
	BinaryBackup    string `json:"binaryBackup,omitempty"`
	DBBackup        string `json:"dbBackup,omitempty"`
	Updated         bool   `json:"updated"`
	DaemonRestarted bool   `json:"daemonRestarted"`
	RolledBack      bool   `json:"rolledBack,omitempty"`
	AppInstalled    bool   `json:"appInstalled,omitempty"`
	AppSkipped      string `json:"appSkipped,omitempty"`
}

// ErrBuild wraps a failed build: nothing was changed.
var ErrBuild = errors.New("build failed; nothing was changed")

func (o *Options) defaults() {
	if o.DrainTimeout <= 0 {
		o.DrainTimeout = 10 * time.Minute
	}
	if o.HealthTimeout <= 0 {
		o.HealthTimeout = 60 * time.Second
	}
	if o.HealthPoll <= 0 {
		o.HealthPoll = 500 * time.Millisecond
	}
	if o.Log == nil {
		o.Log = io.Discard
	}
	if o.Now == nil {
		o.Now = time.Now
	}
}

func (o *Options) logf(format string, a ...any) { fmt.Fprintf(o.Log, format+"\n", a...) }

// Run updates the installed binary from opts.Ref.
func Run(ctx context.Context, opts Options, s Steps) (Result, error) {
	opts.defaults()
	res := Result{Ref: opts.Ref}
	if opts.Ref == "" || opts.Exe == "" || opts.BackupRoot == "" {
		return res, errors.New("ref, binary and backup directory are required")
	}

	before, err := s.Status(ctx)
	if err != nil {
		return res, fmt.Errorf("could not tell whether the daemon is running: %w; nothing was changed", err)
	}
	if from, err := s.RunVersion(ctx, opts.Exe); err == nil {
		res.From = from
	}

	opts.logf("building %s...", opts.Ref)
	built, err := s.Build(ctx, opts.Ref)
	if built.Cleanup != nil {
		defer built.Cleanup()
	}
	if err != nil {
		return res, fmt.Errorf("%w: %v", ErrBuild, err)
	}
	res.Commit = built.Commit
	to, err := s.RunVersion(ctx, built.Path)
	if err != nil {
		return res, fmt.Errorf("%w: the built binary does not run: %v", ErrBuild, err)
	}
	res.To = to
	opts.logf("built smind %s (%s)", to, built.Commit)

	dir := filepath.Join(opts.BackupRoot, "update-"+opts.Now().UTC().Format("20060102T150405Z"))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return res, fmt.Errorf("backup directory: %w; nothing was changed", err)
	}
	bin := filepath.Join(dir, filepath.Base(opts.Exe))
	if err := s.BackupBinary(opts.Exe, bin); err != nil {
		return res, fmt.Errorf("back up the binary: %w; nothing was changed", err)
	}
	res.BinaryBackup = bin
	db := filepath.Join(dir, "smind.db")
	if ok, err := s.BackupDB(ctx, db); err != nil {
		return res, fmt.Errorf("back up the database: %w; nothing was changed", err)
	} else if ok {
		res.DBBackup = db
	}
	opts.logf("backups in %s", dir)

	if before.Running {
		opts.logf("draining the daemon (timeout %s)...", opts.DrainTimeout)
		if err := s.Drain(ctx, opts.DrainTimeout); err != nil {
			return res, fmt.Errorf("drain the daemon: %w; the binary was not changed", err)
		}
	}

	if err := s.Swap(opts.Exe, built.Path); err != nil {
		if before.Running {
			if serr := s.Start(context.WithoutCancel(ctx), opts.Exe, before.Managed); serr != nil {
				err = fmt.Errorf("%w (starting the old daemon again also failed: %v)", err, serr)
			}
		}
		return res, fmt.Errorf("install the new binary: %w; the binary was not changed", err)
	}
	res.Updated = true

	rollback := func(cause error) (Result, error) {
		res.Updated = false
		rctx := context.WithoutCancel(ctx)
		_ = s.Stop(rctx) // the new daemon may be up but wrong
		if err := s.Restore(opts.Exe); err != nil {
			return res, fmt.Errorf("%w; ROLLBACK FAILED, the previous binary is backed up at %s: %v", cause, bin, err)
		}
		res.RolledBack = true
		if err := s.Start(rctx, opts.Exe, before.Managed); err != nil {
			return res, fmt.Errorf("%w; rolled back to smind %s, but starting it failed: %v", cause, res.From, err)
		}
		if err := waitVersion(rctx, opts, s, res.From); err != nil {
			return res, fmt.Errorf("%w; rolled back to smind %s, but the daemon is not healthy: %v", cause, res.From, err)
		}
		return res, fmt.Errorf("%w; rolled back to smind %s and restarted it", cause, res.From)
	}

	if got, err := s.RunVersion(ctx, opts.Exe); err != nil || got != to {
		if err == nil {
			err = fmt.Errorf("it reports %q, expected %q", got, to)
		}
		return rollback(fmt.Errorf("the installed binary does not run: %w", err))
	}

	opts.logf("starting the daemon...")
	if err := s.Start(ctx, opts.Exe, before.Managed); err != nil {
		return rollback(fmt.Errorf("start the new daemon: %w", err))
	}
	if err := waitVersion(ctx, opts, s, to); err != nil {
		return rollback(fmt.Errorf("health check: %w", err))
	}
	if s.Smoke != nil {
		if err := s.Smoke(ctx, opts.Exe); err != nil {
			return rollback(fmt.Errorf("smoke test: %w", err))
		}
	}
	res.DaemonRestarted = true
	s.Discard(opts.Exe)
	opts.logf("updated smind %s -> %s; the daemon is healthy", res.From, to)

	if opts.App {
		switch {
		case s.App == nil:
			res.AppSkipped = "this platform has no desktop app build"
		case s.App.Running():
			res.AppSkipped = "the desktop app is running; quit it and run the update again with --app"
		default:
			opts.logf("building and installing the desktop app...")
			if err := s.App.Install(ctx); err != nil {
				return res, fmt.Errorf("the daemon was updated, but the desktop app install failed: %w", err)
			}
			res.AppInstalled = true
		}
		if res.AppSkipped != "" {
			opts.logf("desktop app not installed: %s", res.AppSkipped)
		}
	}
	return res, nil
}

// waitVersion polls Status until the daemon reports want.
func waitVersion(ctx context.Context, opts Options, s Steps, want string) error {
	deadline := opts.Now().Add(opts.HealthTimeout)
	last := ""
	for {
		st, err := s.Status(ctx)
		if err == nil && st.Running {
			last = st.Version
			if want == "" || st.Version == want {
				return nil
			}
		}
		if !opts.Now().Before(deadline) {
			if last == "" {
				return fmt.Errorf("the daemon did not answer within %s", opts.HealthTimeout)
			}
			return fmt.Errorf("the daemon reports %s after %s, wanted %s", last, opts.HealthTimeout, want)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(opts.HealthPoll):
		}
	}
}
