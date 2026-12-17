package main

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/spacingmind/smind/internal/config"
	"github.com/spacingmind/smind/internal/gitsafe"
	"github.com/spacingmind/smind/internal/selfupdate"
	"github.com/spacingmind/smind/internal/server"
	"github.com/spacingmind/smind/internal/srcupdate"
	"github.com/spacingmind/smind/internal/store"
)

const cmdUpdateSourceUsage = "usage: smind update --from-source <ref> [--repo <path>] [--app] [--drain-timeout <duration>]"

// hasFromSource reports whether an update asks to build from a git ref.
func hasFromSource(args []string) bool {
	for _, a := range args {
		if a == "--from-source" || strings.HasPrefix(a, "--from-source=") {
			return true
		}
	}
	return false
}

// sourceUpdateFlags is the parsed command line of `smind update --from-source`.
type sourceUpdateFlags struct {
	ref          string
	repo         string
	app          bool
	drainTimeout time.Duration
}

func parseSourceUpdateArgs(args []string) (sourceUpdateFlags, error) {
	f := sourceUpdateFlags{drainTimeout: server.DefaultDrainTimeout}
	value := func(i *int, a, name string) (string, error) {
		if v, ok := strings.CutPrefix(a, name+"="); ok {
			return v, nil
		}
		if *i+1 >= len(args) {
			return "", fmt.Errorf("%s needs a value", name)
		}
		*i++
		return args[*i], nil
	}
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--from-source" || strings.HasPrefix(a, "--from-source="):
			v, err := value(&i, a, "--from-source")
			if err != nil {
				return f, err
			}
			f.ref = v
		case a == "--repo" || strings.HasPrefix(a, "--repo="):
			v, err := value(&i, a, "--repo")
			if err != nil {
				return f, err
			}
			f.repo = v
		case a == "--drain-timeout" || strings.HasPrefix(a, "--drain-timeout="):
			v, err := value(&i, a, "--drain-timeout")
			if err != nil {
				return f, err
			}
			d, err := time.ParseDuration(v)
			if err != nil || d <= 0 {
				return f, fmt.Errorf("--drain-timeout wants a positive duration like 10m, got %q", v)
			}
			f.drainTimeout = d
		case a == "--app":
			f.app = true
		default:
			return f, fmt.Errorf("unexpected argument %q", a)
		}
	}
	if strings.TrimSpace(f.ref) == "" || strings.HasPrefix(f.ref, "-") {
		return f, errors.New("--from-source needs a git ref, e.g. origin/develop")
	}
	return f, nil
}

// cmdUpdateFromSource implements `smind update --from-source <ref>` (#1424):
// the Human's way to dogfood a development build. It is on the human-only
// table, so an agent run is refused before this runs and the floor denies it
// in an agent's shell.
func cmdUpdateFromSource(args []string) int {
	f, err := parseSourceUpdateArgs(args)
	if err != nil {
		fmt.Fprintf(os.Stderr, "smind update: %v\n%s\n", err, cmdUpdateSourceUsage)
		return 2
	}
	exe, err := runningExecutable()
	if err != nil {
		fmt.Fprintf(os.Stderr, "smind update: locate the running binary: %v\n", err)
		return 1
	}
	exists := func(p string) bool { _, err := os.Stat(p); return err == nil }
	if selfupdate.InContainer(runtime.GOOS, os.Getenv, exists) {
		fmt.Fprintln(os.Stderr, "smind update: refused: running inside a container; build a new image instead")
		return 1
	}
	if reason, owned := selfupdate.DesktopOwned(exe, runtime.GOOS, os.Getenv, exists); owned {
		fmt.Fprintf(os.Stderr, "smind update: refused: %s (%s); use --app from a standalone install to rebuild the app\n", reason, exe)
		return 1
	}
	if err := selfupdate.CheckWritable(filepath.Dir(exe)); err != nil {
		fmt.Fprintf(os.Stderr, "smind update: %v\n", err)
		return 1
	}
	repo, err := sourceRepo(f.repo)
	if err != nil {
		fmt.Fprintf(os.Stderr, "smind update: %v\n", err)
		return 1
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	res, err := srcupdate.Run(ctx, srcupdate.Options{
		Ref:          f.ref,
		Exe:          exe,
		BackupRoot:   filepath.Join(config.Dir(), "backups"),
		DrainTimeout: f.drainTimeout,
		App:          f.app,
		Log:          os.Stdout,
	}, sourceUpdateSteps(repo, filepath.Join(config.Dir(), "build", "source-update"), exe))
	if res.BinaryBackup != "" {
		fmt.Printf("binary backup: %s\n", res.BinaryBackup)
	}
	if res.DBBackup != "" {
		fmt.Printf("database backup: %s\n", res.DBBackup)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "smind update: %v\n", err)
		return 1
	}
	return 0
}

// sourceRepo is --repo, else the git checkout the current directory is in;
// either must hold the smind sources.
func sourceRepo(flag string) (string, error) {
	dir := flag
	if dir == "" {
		out, err := exec.Command("git", gitsafe.Args("rev-parse", "--show-toplevel")...).Output()
		if err != nil {
			return "", errors.New("not inside a git checkout of smind; pass --repo <path>")
		}
		dir = strings.TrimSpace(string(out))
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	if _, err := os.Stat(filepath.Join(abs, "cmd", "smind")); err != nil {
		return "", fmt.Errorf("%s does not look like the smind repository (no cmd/smind)", abs)
	}
	return abs, nil
}

// sourceUpdateSteps are the real side effects of an update from source.
func sourceUpdateSteps(repo, buildDir, exe string) srcupdate.Steps {
	base := daemonBaseURL()
	probe := &selfupdate.HealthzDaemon{BaseURL: base}
	aside := selfupdate.RenameAside
	steps := srcupdate.Steps{
		Build: func(ctx context.Context, ref string) (srcupdate.Built, error) {
			return buildFromSource(ctx, repo, buildDir, ref, filepath.Dir(exe))
		},
		RunVersion: binaryVersion,
		Status: func(ctx context.Context) (srcupdate.Status, error) {
			st, err := probe.Status(ctx)
			return srcupdate.Status{Running: st.Running, Version: st.Version, Managed: st.Managed}, err
		},
		BackupBinary: copyExecutable,
		BackupDB: func(ctx context.Context, dst string) (bool, error) {
			return vacuumInto(ctx, store.DefaultPath(), dst)
		},
		Drain: func(_ context.Context, timeout time.Duration) error {
			if code := cmdDrain(timeout); code != 0 {
				return errors.New("the daemon did not drain")
			}
			return nil
		},
		Swap:    func(exe, staged string) error { return selfupdate.Swap(exe, staged, aside) },
		Restore: func(exe string) error { return selfupdate.Restore(exe, aside) },
		Discard: selfupdate.Discard,
		Start: func(ctx context.Context, exe string, managed bool) error {
			if managed {
				return probe.Restart(ctx, exe)
			}
			return startDetachedDaemon(exe)
		},
		Stop: func(context.Context) error {
			if code := cmdStop(nil); code != 0 {
				return errors.New("stop failed")
			}
			return nil
		},
		Smoke: func(ctx context.Context, exe string) error {
			ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
			defer cancel()
			if out, err := exec.CommandContext(ctx, exe, "status").CombinedOutput(); err != nil {
				return fmt.Errorf("`smind status`: %w: %s", err, strings.TrimSpace(string(out)))
			}
			return nil
		},
	}
	if runtime.GOOS == "darwin" {
		steps.App = &srcupdate.AppSteps{
			Running: func() bool { return exec.Command("pgrep", "-x", "smind-desktop").Run() == nil },
			Install: func(ctx context.Context) error {
				return runIn(ctx, buildDir, os.Stdout, "task", "desktop:mac:install")
			},
		}
	}
	return steps
}

// buildFromSource checks ref out in a dedicated build worktree of repo (never
// the Human's own checkout) and builds it with the repository's own `task
// build`, which embeds the web UI and stamps the version with the commit. The
// binary is staged in stageDir, next to the installed one.
func buildFromSource(ctx context.Context, repo, buildDir, ref, stageDir string) (srcupdate.Built, error) {
	var b srcupdate.Built
	out, err := exec.CommandContext(ctx, "git", gitsafe.Args("-C", repo, "rev-parse", "--verify", "--end-of-options", ref+"^{commit}")...).Output()
	if err != nil {
		return b, fmt.Errorf("%q is not a commit in %s (fetch it first?)", ref, repo)
	}
	b.Commit = strings.TrimSpace(string(out))
	if _, err := exec.LookPath("task"); err != nil {
		return b, errors.New("the build needs go-task (`task`) on PATH, like the repository's own build")
	}
	if _, err := os.Stat(filepath.Join(buildDir, ".git")); err == nil {
		if err := runIn(ctx, buildDir, io.Discard, "git", gitsafe.Args("checkout", "--quiet", "--detach", "--force", b.Commit)...); err != nil {
			return b, err
		}
	} else {
		if err := os.MkdirAll(filepath.Dir(buildDir), 0o755); err != nil {
			return b, err
		}
		// A build dir git no longer knows as a worktree is pruned first.
		_ = runIn(ctx, repo, io.Discard, "git", gitsafe.Args("worktree", "prune")...)
		if err := runIn(ctx, repo, io.Discard, "git", gitsafe.Args("worktree", "add", "--quiet", "--detach", "--force", buildDir, b.Commit)...); err != nil {
			return b, err
		}
	}
	if err := runIn(ctx, buildDir, os.Stdout, "task", "build"); err != nil {
		return b, err
	}
	staged := filepath.Join(stageDir, fmt.Sprintf(".smind-source-%d%s", os.Getpid(), filepath.Ext(selfupdate.BinaryName(runtime.GOOS))))
	if err := copyExecutable(filepath.Join(buildDir, "bin", "smind"), staged); err != nil {
		return b, fmt.Errorf("stage the built binary: %w", err)
	}
	b.Path = staged
	b.Cleanup = func() { _ = os.Remove(staged) }
	return b, nil
}

// runIn runs name args in dir, its output to w; a failure carries the last
// lines of stderr.
func runIn(ctx context.Context, dir string, w io.Writer, name string, args ...string) error {
	var stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	cmd.Stdout = w
	cmd.Stderr = io.MultiWriter(&stderr, w)
	if err := cmd.Run(); err != nil {
		tail := strings.TrimSpace(stderr.String())
		if lines := strings.Split(tail, "\n"); len(lines) > 5 {
			tail = strings.Join(lines[len(lines)-5:], "\n")
		}
		return fmt.Errorf("%s %s: %w: %s", name, strings.Join(args, " "), err, tail)
	}
	return nil
}

// binaryVersion runs `<exe> version` and returns the version word.
func binaryVersion(ctx context.Context, exe string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, exe, "version").Output()
	if err != nil {
		return "", err
	}
	f := strings.Fields(string(out))
	if len(f) < 2 || f[0] != "smind" {
		return "", fmt.Errorf("unexpected `version` output %q", strings.TrimSpace(string(out)))
	}
	return f[1], nil
}

// copyExecutable copies src to dst (0755), through a temp file and a rename.
func copyExecutable(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	tmp := dst + ".tmp"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, dst)
}

// vacuumInto writes a consistent snapshot of the database at src to dst with
// VACUUM INTO, safe while the daemon runs. No database means nothing to back
// up (ok false).
func vacuumInto(ctx context.Context, src, dst string) (bool, error) {
	if _, err := os.Stat(src); errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	u := url.URL{Path: filepath.ToSlash(src)}
	db, err := sql.Open("sqlite", "file:"+u.EscapedPath()+"?mode=ro&_pragma=busy_timeout(10000)")
	if err != nil {
		return false, err
	}
	defer func() { _ = db.Close() }()
	if _, err := db.ExecContext(ctx, "VACUUM INTO ?", dst); err != nil {
		return false, fmt.Errorf("VACUUM INTO: %w", err)
	}
	return true, nil
}
