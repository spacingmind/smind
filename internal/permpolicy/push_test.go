package permpolicy

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestMain pins git's global and system config: the push resolver reads them
// (as git itself does in production) and the tests build throwaway repos, so a
// developer's own config must not change a decision.
func TestMain(m *testing.M) {
	os.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	os.Setenv("GIT_CONFIG_SYSTEM", os.DevNull)
	os.Exit(m.Run())
}

// gitTool runs one git command in dir, failing the test on error.
func gitTool(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
}

// pushRepo turns the request's worktree into a real git repo on branch. When
// upstream is non-empty ("origin/<name>") the branch tracks it, as after a
// `git push -u`; the remote-tracking ref is created so git can resolve it.
func pushRepo(t *testing.T, req Request, branch, upstream string) Request {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	dir := req.Worktree
	gitTool(t, dir, "init", "-q")
	gitTool(t, dir, "config", "user.email", "test@example.com")
	gitTool(t, dir, "config", "user.name", "Test")
	gitTool(t, dir, "symbolic-ref", "HEAD", "refs/heads/"+branch)
	if err := os.WriteFile(filepath.Join(dir, "f.txt"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitTool(t, dir, "add", "f.txt")
	gitTool(t, dir, "commit", "-qm", "init")
	if upstream != "" {
		gitTool(t, dir, "remote", "add", "origin", dir)
		gitTool(t, dir, "update-ref", "refs/remotes/"+upstream, "HEAD")
		gitTool(t, dir, "config", "branch."+branch+".remote", "origin")
		gitTool(t, dir, "config", "branch."+branch+".merge", "refs/heads/"+strings.TrimPrefix(upstream, "origin/"))
	}
	return req
}

// The bare push is the branch's upstream: on the task branch, tracking
// origin/<taskBranch>, the existing lead push rule allows it and the audit
// shows the resolved target.
func TestPolicyPush_BarePush_TaskBranchUpstream_Allowed(t *testing.T) {
	t.Parallel()
	req := pushRepo(t, dReq(t, "git push"), "task-branch", "origin/task-branch")
	d := Decide(req, mustLoad(t, pushOwn))
	wantAction(t, d, ActionAllow)
	if d.RuleID != "lead-push-own-branch" {
		t.Errorf("RuleID = %q", d.RuleID)
	}
	if d.Normalized != "git push origin task-branch" {
		t.Errorf("audit target = %q, want the resolved target", d.Normalized)
	}
}

// `git push origin HEAD` (and its -u form) pushes the checked-out branch to
// origin; on the task branch the rule allows it.
func TestPolicyPush_HeadRefspec_OnTaskBranch_Allowed(t *testing.T) {
	t.Parallel()
	pol := mustLoad(t, pushOwn)
	for _, cmd := range []string{"git push origin HEAD", "git push -u origin HEAD"} {
		req := pushRepo(t, dReq(t, cmd), "task-branch", "origin/task-branch")
		d := Decide(req, pol)
		wantAction(t, d, ActionAllow)
		if d.Normalized != "git push origin task-branch" {
			t.Errorf("%q: audit target = %q, want the resolved target", cmd, d.Normalized)
		}
	}
}

// HEAD is whatever branch is checked out: off the task branch nothing is
// resolved, so the request asks.
func TestPolicyPush_HeadRefspec_OtherBranch_Asks(t *testing.T) {
	t.Parallel()
	pol := mustLoad(t, pushOwn)
	for _, cmd := range []string{"git push origin HEAD", "git push -u origin HEAD"} {
		req := pushRepo(t, dReq(t, cmd), "other-branch", "origin/other-branch")
		wantAction(t, Decide(req, pol), ActionAsk)
	}
}

// A bare push goes to the upstream, not necessarily to origin/<branch>: an
// upstream elsewhere is not the task branch push and asks.
func TestPolicyPush_BarePush_UpstreamElsewhere_Asks(t *testing.T) {
	t.Parallel()
	req := pushRepo(t, dReq(t, "git push"), "task-branch", "origin/other")
	wantAction(t, Decide(req, mustLoad(t, pushOwn)), ActionAsk)
}

// No upstream means git's bare push target is not known, so it asks.
func TestPolicyPush_BarePush_NoUpstream_Asks(t *testing.T) {
	t.Parallel()
	req := pushRepo(t, dReq(t, "git push"), "task-branch", "")
	wantAction(t, Decide(req, mustLoad(t, pushOwn)), ActionAsk)
}

// Force variants of the resolvable forms still hit the no-force-push floor,
// which runs before any resolution.
func TestPolicyPush_ForceVariants_HitFloor(t *testing.T) {
	t.Parallel()
	pol := mustLoad(t, pushOwn)
	for _, cmd := range []string{
		"git push --force",
		"git push -f",
		"git push --force-with-lease",
		"git push origin +HEAD",
		"git push --force origin HEAD",
		"git push -uf origin HEAD",
	} {
		d := Decide(dReq(t, cmd), pol)
		wantAction(t, d, ActionDeny)
		if d.FloorID != "no-force-push" {
			t.Errorf("%q: FloorID = %q, want no-force-push", cmd, d.FloorID)
		}
	}
}

// A bare push is allowed only when the repository's push configuration still
// sends it to its upstream on origin: a configured refspec list, a push
// remote, follow-tags or a matching default would push something else (and a
// force refspec would bypass the floor), so each asks.
func TestPolicyPush_BarePush_ConfigRedirect_Asks(t *testing.T) {
	t.Parallel()
	pol := mustLoad(t, pushOwn)
	for name, config := range map[string][][]string{
		"force refspec list": {{"remote.origin.push", "+refs/heads/*:refs/heads/*"}},
		"push remote":        {{"branch.task-branch.pushRemote", "mirror"}},
		"follow tags":        {{"push.followTags", "true"}},
		"matching default":   {{"push.default", "matching"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			req := pushRepo(t, dReq(t, "git push"), "task-branch", "origin/task-branch")
			if name == "push remote" {
				gitTool(t, req.Worktree, "remote", "add", "mirror", req.Worktree)
			}
			for _, kv := range config {
				gitTool(t, req.Worktree, "config", kv[0], kv[1])
			}
			wantAction(t, Decide(req, pol), ActionAsk)
		})
	}
}

// A worktree whose state cannot be read (detached HEAD here) resolves
// nothing: an error means ask, never allow.
func TestPolicyPush_ResolveError_Asks(t *testing.T) {
	t.Parallel()
	pol := mustLoad(t, pushOwn)
	for _, cmd := range []string{"git push", "git push origin HEAD"} {
		req := pushRepo(t, dReq(t, cmd), "task-branch", "origin/task-branch")
		gitTool(t, req.Worktree, "checkout", "-q", "--detach")
		wantAction(t, Decide(req, pol), ActionAsk)
	}
}

// Resolution only runs from inside the task worktree: a `cd` out (or a
// request whose cwd is elsewhere) leaves the shorthand unresolved and asks,
// even when the directory it moved to is itself a repo on the task branch.
func TestPolicyPush_CwdOutsideWorktree_Asks(t *testing.T) {
	t.Parallel()
	pol := mustLoad(t, pushOwn)
	elsewhere := t.TempDir()
	outside := dReq(t, "")
	outside.Worktree, outside.Cwd = elsewhere, elsewhere
	pushRepo(t, outside, "task-branch", "origin/task-branch")
	for _, cmd := range []string{
		"cd " + elsewhere + " && git push",
		"cd " + elsewhere + " && git push origin HEAD",
	} {
		req := pushRepo(t, dReq(t, cmd), "task-branch", "origin/task-branch")
		d := Decide(req, pol)
		wantAction(t, d, ActionAsk)
		if strings.Contains(d.Normalized, "git push origin task-branch") {
			t.Errorf("%q: resolved from a cwd outside the worktree: %q", cmd, d.Normalized)
		}
	}
}

// A harmless reporting or tracking flag does not break the match: the push is
// judged as `git push origin <branch>` with the flag dropped.
func TestPolicyPush_BenignFlags_Allowed(t *testing.T) {
	t.Parallel()
	pol := mustLoad(t, pushOwn)
	for _, cmd := range []string{
		"git push -q origin task-branch",
		"git push --quiet origin task-branch",
		"git push -v origin task-branch",
		"git push --porcelain origin task-branch",
		"git push --set-upstream origin task-branch",
		"git push -q",
		"git push -q origin HEAD",
		"git push -v -u origin HEAD",
	} {
		req := pushRepo(t, dReq(t, cmd), "task-branch", "origin/task-branch")
		d := Decide(req, pol)
		wantAction(t, d, ActionAllow)
		if d.Normalized != "git push origin task-branch" {
			t.Errorf("%q: audit target = %q", cmd, d.Normalized)
		}
	}
}

// Refusals stay refusals with a benign flag: another branch, a refspec, another
// remote, a non-benign flag, and a dynamic word (never resolved by the engine).
func TestPolicyPush_BenignFlags_OtherTargets_Ask(t *testing.T) {
	t.Parallel()
	pol := mustLoad(t, pushOwn)
	for _, cmd := range []string{
		"git push -q origin other-branch",
		"git push -q origin task-branch:main",
		"git push -q origin HEAD:main",
		"git push -q upstream task-branch",
		"git push -q --delete origin task-branch",
		"git push -q origin task-branch other-branch",
		"git push -q origin $b",
		"b=$(git branch --show-current); git push origin $b",
	} {
		req := pushRepo(t, dReq(t, cmd), "task-branch", "origin/task-branch")
		if d := Decide(req, pol); d.Action == ActionAllow {
			t.Errorf("%q = allow, want ask or deny", cmd)
		}
	}
	for _, cmd := range []string{"git push -q --tags origin task-branch", "git push -q --force origin task-branch", "git push -q origin +task-branch"} {
		d := Decide(pushRepo(t, dReq(t, cmd), "task-branch", "origin/task-branch"), pol)
		wantAction(t, d, ActionDeny)
	}
}

// Every flag that widens what a push sends or deletes stays refused (ask or
// deny, never allow), alone and next to a benign flag, on the task's own branch.
func TestPolicyPush_WideningFlags_NeverAllowed(t *testing.T) {
	t.Parallel()
	pol := mustLoad(t, pushOwn)
	for _, cmd := range []string{
		"git push -f origin task-branch",
		"git push --force origin task-branch",
		"git push --force-with-lease origin task-branch",
		"git push --force-with-lease=task-branch origin task-branch",
		"git push -q -f origin task-branch",
		"git push -u --force origin task-branch",
		"git push origin +task-branch",
		"git push -u origin +task-branch",
		"git push --delete origin task-branch",
		"git push -d origin task-branch",
		"git push -q --delete origin task-branch",
		"git push origin :task-branch",
		"git push --mirror origin",
		"git push -q --mirror origin task-branch",
		"git push --all origin",
		"git push -q --all origin task-branch",
		"git push --tags origin task-branch",
		"git push -u --tags origin task-branch",
		"git push --follow-tags origin task-branch",
		"git push --prune origin task-branch",
		"git push -q origin task-branch:other",
		"git push -u origin task-branch:refs/heads/main",
		"git push -q origin refs/heads/main",
		"git push -u origin main",
		"git push --porcelain origin other",
	} {
		req := pushRepo(t, dReq(t, cmd), "task-branch", "origin/task-branch")
		if d := Decide(req, pol); d.Action == ActionAllow {
			t.Errorf("%q = allow, want ask or deny", cmd)
		}
	}
}

// The benign list is pinned directly, not through the floor: a widening flag
// must never be dropped by pushShorthand, and only the listed flags are.
func TestPushShorthand_OnlyBenignFlagsDropped(t *testing.T) {
	t.Parallel()
	for _, flag := range []string{"--delete", "-d", "--tags", "--mirror", "--all", "--follow-tags", "--prune", "-f", "--force", "--force-with-lease", "--no-verify", "--atomic"} {
		kind, _, dropped := pushShorthand([]string{"git", "push", flag, "origin", "task-branch"})
		if dropped || kind == pushExplicit {
			t.Errorf("%s: dropped=%v kind=%v, want not dropped and not rewritten", flag, dropped, kind)
		}
	}
	for flag := range benignPushFlags {
		switch flag {
		case "-q", "--quiet", "-v", "--verbose", "-u", "--set-upstream", "--porcelain":
		default:
			t.Errorf("unexpected benign flag %q: the list is a Human decision", flag)
		}
	}
	if len(benignPushFlags) != 7 {
		t.Errorf("benign list has %d flags, want 7", len(benignPushFlags))
	}
}
