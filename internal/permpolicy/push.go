package permpolicy

import (
	"context"
	"os/exec"
	"strings"
	"time"

	"github.com/spacingmind/smind/internal/gitsafe"
)

// pushResolveTimeout bounds the read-only git calls that resolve one push
// shorthand. A slow or hung git is an error, and an error means ask.
const pushResolveTimeout = 2 * time.Second

// pushShorthand reports a `git push` whose real target is only known from the
// worktree's state: the bare form (current branch to its upstream), or HEAD
// pushed to origin, with or without -u. Anything else (an explicit refspec,
// another remote, any other flag) is left to the rules exactly as written.
func pushShorthand(argv []string) (bare, ok bool) {
	if len(argv) < 2 || argv[0] != "git" || argv[1] != "push" {
		return false, false
	}
	switch rest := argv[2:]; {
	case len(rest) == 0:
		return true, true
	case len(rest) == 2 && rest[0] == "origin" && rest[1] == "HEAD":
		return false, true
	case len(rest) == 3 && rest[0] == "-u" && rest[1] == "origin" && rest[2] == "HEAD":
		return false, true
	}
	return false, false
}

// gitRead runs one read-only git command in dir, hardened like every
// daemon-side git call, and returns its trimmed stdout. The refs it names are
// fixed text: nothing from the request is ever passed to git as an argument,
// so no command text can change what is run.
func gitRead(ctx context.Context, dir string, args ...string) (string, error) {
	full, err := gitsafe.StrippedArgs(ctx, dir, args...)
	if err != nil {
		return "", err
	}
	cmd := exec.CommandContext(ctx, "git", full...)
	cmd.Dir = dir
	cmd.Env = gitsafe.StrippedEnv(nil)
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

// resolvePushTarget rewrites one shorthand push into the explicit form
// `git push origin <branch>` the lead push rule matches, and returns that
// text for the audit. "" means nothing was resolved and the segment stays as
// it is, so the request asks.
//
// Git runs only when cwd is inside the task worktree: that is the one
// repository state the daemon vouches for, and a cwd the command chose (a
// `cd` out of the worktree, or a request from elsewhere) must never decide
// what git reads. For a bare push git sends the branch to its upstream, so
// the upstream must be origin/<branch>; a HEAD refspec names origin and the
// current branch itself, so only the branch is read.
func resolvePushTarget(req Request, seg *Segment, cwd string) string {
	bare, ok := pushShorthand(seg.Argv)
	if !ok || cwd == "" || req.Worktree == "" {
		return ""
	}
	rc, err := req.pl().resolve(cwd, "")
	if err != nil || !withinScope([]string{"{worktree}"}, req, seg, nil, rc) {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), pushResolveTimeout)
	defer cancel()
	branch, err := gitRead(ctx, rc, "symbolic-ref", "--short", "HEAD")
	if err != nil || branch == "" {
		return ""
	}
	if bare {
		up, err := gitRead(ctx, rc, "rev-parse", "--abbrev-ref", "@{u}")
		if err != nil || up != "origin/"+branch {
			return ""
		}
		cfg, err := gitRead(ctx, rc, "config", "--null", "--list")
		if err != nil || !barePushConfigSafe(cfg, branch) {
			return ""
		}
	}
	seg.Argv = []string{"git", "push", "origin", branch}
	return "git push origin " + branch
}

// barePushConfigSafe reports whether the repository's push configuration
// leaves a bare `git push` sending the current branch to its upstream on
// origin. A configured refspec list, mirror, tag option, follow-tags or
// another push remote would make git push something else than what the
// policy resolved - and a force refspec there would bypass the no-force-push
// floor, which reads the command text, not config.
func barePushConfigSafe(cfg, branch string) bool {
	pushRemote, pushDefault := "", ""
	for _, rec := range strings.Split(cfg, "\x00") {
		k, v, _ := strings.Cut(rec, "\n")
		switch k {
		case "remote.origin.push", "remote.origin.tagopt":
			return false
		case "remote.origin.mirror":
			if v == "true" {
				return false
			}
		case "push.followtags":
			if v == "true" {
				return false
			}
		case "push.default":
			switch v {
			case "matching", "nothing":
				return false
			}
		case "branch." + branch + ".pushremote":
			pushRemote = v
		case "remote.pushdefault":
			pushDefault = v
		}
	}
	switch {
	case pushRemote != "":
		return pushRemote == "origin"
	case pushDefault != "":
		return pushDefault == "origin"
	}
	return true
}

// resolvePushSegments rewrites every shorthand push whose target the
// worktree proves, and returns the command text with those segments shown in
// their resolved form, so the audit records what was judged. The walk follows
// `cd` exactly like bashUnits, so a segment is resolved from where it runs.
func resolvePushSegments(req Request, segs []Segment, cwd, norm string) string {
	var b strings.Builder
	cursor := 0
	for i := range segs {
		raw := segs[i].Raw
		at := -1
		if raw != "" {
			if k := strings.Index(norm[cursor:], raw); k >= 0 {
				at = cursor + k
			}
		}
		canon := ""
		if at >= 0 {
			canon = resolvePushTarget(req, &segs[i], cwd)
		}
		if at >= 0 {
			b.WriteString(norm[cursor:at])
			if canon != "" {
				b.WriteString(canon)
			} else {
				b.WriteString(raw)
			}
			cursor = at + len(raw)
		}
		cwd = newFloorSeg(req, segs[i], cwd).cwdAfter()
	}
	b.WriteString(norm[cursor:])
	return b.String()
}
