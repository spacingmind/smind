package permpolicy

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const (
	pubBranch = "smind/task-1447-wsapi-run-health-dnfzxuqc9ug8"
	pubOther  = pubBranch + "-v2"
)

// pubRequest is a real git worktree on the task branch with an origin whose
// URL names the repo, so the publish rules can read branch and remote.
func pubRequest(t *testing.T) Request {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	wt := t.TempDir()
	gitTool(t, wt, "init", "-q")
	gitTool(t, wt, "config", "user.email", "test@example.com")
	gitTool(t, wt, "config", "user.name", "Test")
	gitTool(t, wt, "symbolic-ref", "HEAD", "refs/heads/"+pubBranch)
	if err := os.WriteFile(filepath.Join(wt, "f.txt"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitTool(t, wt, "add", "f.txt")
	gitTool(t, wt, "commit", "-qm", "init")
	gitTool(t, wt, "remote", "add", "origin", "git@github.com:spacingmind/smind.git")
	gitTool(t, wt, "update-ref", "refs/remotes/origin/develop", "HEAD")
	return Request{Tool: "Bash", Worktree: wt, Cwd: wt, TaskBranch: pubBranch, BaseBranch: "develop"}
}

func stewardJudges(req Request, cmd string) (bool, string) {
	req.Command = cmd
	return StewardScope(req)
}

func TestStewardAllowsPushOwnTaskBranch(t *testing.T) {
	t.Parallel()
	req := pubRequest(t)
	for _, cmd := range []string{
		"git push origin " + pubBranch + " | tail -1",
		"git push origin " + pubBranch + " | tail -2; echo done",
		"git push -q -u origin HEAD 2>&1 | tail -2",
		"git push origin HEAD",
		"git push --set-upstream origin " + pubBranch,
		"cd " + req.Worktree + " && git push -q -u origin HEAD 2>&1 | tail -2",
	} {
		if ok, why := stewardJudges(req, cmd); !ok {
			t.Errorf("%q refused: %s", cmd, why)
		}
	}
}

func TestStewardAllowsPushHeadOnTaskBranch(t *testing.T) {
	t.Parallel()
	req := pubRequest(t)
	if ok, why := stewardJudges(req, "git push origin HEAD"); !ok {
		t.Fatalf("refused: %s", why)
	}
	// HEAD on another branch is not the task branch.
	gitTool(t, req.Worktree, "symbolic-ref", "HEAD", "refs/heads/someone-else")
	if ok, _ := stewardJudges(req, "git push origin HEAD"); ok {
		t.Fatal("HEAD on another branch must stay the Human's")
	}
	if ok, _ := stewardJudges(req, "git push origin "+pubBranch); ok {
		t.Fatal("the task branch name from a worktree on another branch must stay the Human's")
	}
}

func TestStewardSkipsPublishAfterBranchChange(t *testing.T) {
	t.Parallel()
	req := pubRequest(t)
	for _, cmd := range []string{
		"git checkout -B master origin/master && git push origin HEAD",
		"git switch -c other && git commit -m x && git push origin HEAD",
		"git checkout other && gh pr create --base develop --head " + pubBranch + " --title x",
		"git checkout -B master origin/master && git cherry-pick deadbeef && git push origin HEAD",
		"git checkout other && git checkout " + pubBranch + " && git push origin HEAD",
		"git branch other && git push origin HEAD",
		"GIT checkout -B master origin/master && git push origin HEAD",
	} {
		t.Run(cmd, func(t *testing.T) {
			if ok, why := stewardJudges(req, cmd); ok {
				t.Fatalf("publish after a branch-changing segment was allowed: %s", why)
			}
		})
	}
}

func TestStewardAllowsPublishAfterBranchStableGit(t *testing.T) {
	t.Parallel()
	req := pubRequest(t)
	for _, cmd := range []string{
		"git add -A && git commit -m x && git push origin HEAD",
		"git add f.txt && git commit -m x && git push origin HEAD",
		"git status && git diff && git log -1 && git push origin HEAD",
		"git push origin HEAD && gh pr create --base develop --head " + pubBranch + " --title x",
	} {
		if ok, why := stewardJudges(req, cmd); !ok {
			t.Errorf("branch-stable publish chain %q refused: %s", cmd, why)
		}
	}
}

func TestStewardAsksForceOrOtherBranchPush(t *testing.T) {
	t.Parallel()
	req := pubRequest(t)
	for _, cmd := range []string{
		"git push origin " + pubOther,
		"git push --force origin " + pubBranch,
		"git push -f origin HEAD",
		"git push --force-with-lease origin " + pubBranch,
		"git push origin +" + pubBranch,
		"git push origin :" + pubBranch,
		"git push origin --delete " + pubBranch,
		"git push --delete origin " + pubBranch,
		"git push origin " + pubBranch + ":master",
		"git push origin HEAD:master",
		"git push origin master",
		"git push --mirror origin",
		"git push --all origin",
		"git push --tags origin " + pubBranch,
		"git push origin " + pubBranch + " " + pubOther,
		"git push upstream " + pubBranch,
		"git push",
		"git push https://example.com/x.git " + pubBranch,
		"git -C /elsewhere push origin " + pubBranch,
		"git -c core.sshCommand=x push origin " + pubBranch,
		"GIT_SSH_COMMAND=x git push origin " + pubBranch,
		"git push origin " + pubBranch + " && git push origin master",
		"git push origin $BRANCH",
		"cd /elsewhere && git push origin " + pubBranch,
	} {
		if ok, _ := stewardJudges(req, cmd); ok {
			t.Errorf("%q must stay the Human's", cmd)
		}
	}
	// A request with no known task branch never allows a push.
	noBranch := req
	noBranch.TaskBranch = ""
	if ok, _ := stewardJudges(noBranch, "git push origin HEAD"); ok {
		t.Fatal("no task branch: a push must stay the Human's")
	}
}

func TestStewardAllowsPRCreateTaskHeadDefaultBase(t *testing.T) {
	t.Parallel()
	req := pubRequest(t)
	for _, cmd := range []string{
		`gh pr create --repo spacingmind/smind --base develop --head ` + pubBranch + ` --title "feat: x" --body "Fixes #1"`,
		`gh pr create --base develop --title "x" --body-file /private/tmp/pr-body.md`,
		`gh pr create --base=develop --head=` + pubBranch + ` --draft --fill`,
		"git push origin " + pubBranch + ` | tail -1 && gh pr create --base develop --title "x y" --body-file /private/tmp/body.md`,
		"git push origin " + pubBranch + `; gh pr create --base develop --title "x"`,
		`gh pr create --base develop --title "x" --body-file ` + filepath.Join(req.Worktree, "tmp", "body.md"),
	} {
		if ok, why := stewardJudges(req, cmd); !ok {
			t.Errorf("%q refused: %s", cmd, why)
		}
	}
}

func TestStewardAsksPRCreateOtherBase(t *testing.T) {
	t.Parallel()
	req := pubRequest(t)
	for _, cmd := range []string{
		`gh pr create --base master --title x`,
		`gh pr create --title x`, // no explicit base: gh picks the repo default
		`gh pr create --base develop --head someone:branch --title x`,
		`gh pr create --base develop --head ` + pubOther + ` --title x`,
		`gh pr create --base develop --repo other/repo --title x`,
		`gh pr create --base develop --repo spacingmind/smind/../x --title x`,
		`gh pr create --base develop --web`,
		`gh pr create --base develop --reviewer someone`,
		`gh pr create --base develop --body-file /etc/passwd`,
		`gh pr create --base develop --body-file ~/.ssh/id_ed25519`,
		`gh pr create --base develop --body-file -`,
		`gh pr create --base develop --title $T`,
		`gh pr merge 1`,
		`gh pr create --base develop --title x && gh pr merge --auto`,
		`gh release create v1`,
		`gh api -X DELETE repos/a/b`,
	} {
		if ok, _ := stewardJudges(req, cmd); ok {
			t.Errorf("%q must stay the Human's", cmd)
		}
	}
	noBase := req
	noBase.BaseBranch = ""
	if ok, _ := stewardJudges(noBase, `gh pr create --base develop --title x`); ok {
		t.Fatal("an unknown workspace base keeps gh pr create the Human's")
	}
}

func TestStewardAllowsReadonlyRemoteRefGit(t *testing.T) {
	t.Parallel()
	req := pubRequest(t)
	for _, cmd := range []string{
		"git log --oneline --all -- plugin-examples/ | head -10; echo ---; git ls-tree origin/develop plugin-examples/",
		"git ls-tree origin/develop plugin-examples/",
		"git rev-list --count origin/develop..HEAD",
		"git merge-base origin/develop HEAD",
		"git cat-file -p origin/develop:f.txt",
		"git show origin/develop:f.txt",
		"git diff origin/develop --stat",
		"git rev-parse origin/develop",
	} {
		if ok, why := stewardJudges(req, cmd); !ok {
			t.Errorf("%q refused: %s", cmd, why)
		}
	}
	for _, cmd := range []string{
		"git cat-file --batch",
		"git cat-file --textconv origin/develop:f.txt",
		"git cat-file blob origin/develop:f.txt",
		"git fetch origin",
		"git ls-remote origin",
		"git pull",
		"git ls-tree origin/develop ../../etc",
		"git rev-list --count origin/develop..HEAD > /tmp/x",
	} {
		if ok, _ := stewardJudges(req, cmd); ok {
			t.Errorf("%q must stay refused", cmd)
		}
	}
}

func TestStewardAllowsDynamicWordInReadonlyArgs(t *testing.T) {
	t.Parallel()
	req := pubRequest(t)
	for _, cmd := range []string{
		`ls -la tmp/frames-1473/ && cmp -s tmp/frames-1473/a.png tmp/frames-1473/b.png; echo "card light==dark: $?"`,
		`ls .claude/skills/ && echo --- && for d in plan verify code-review; do echo "== $d"; head -5 .claude/skills/$d/SKILL.md; done`,
		`for d in a b; do echo "${d}"; done`,
		`cmp -s a b; echo $?`,
	} {
		if ok, why := stewardJudges(req, cmd); !ok {
			t.Errorf("%q refused: %s", cmd, why)
		}
	}
}

func TestStewardSkipsDynamicWordInCommandOrWrite(t *testing.T) {
	t.Parallel()
	req := pubRequest(t)
	for _, cmd := range []string{
		`echo x > $f`,
		`echo x > "$f"`,
		`$cmd a`,
		`$cmd && git push origin HEAD`,
		`git checkout $branch && git push origin HEAD`,
		`for f in *; do rm $f; done`,
		`for f in a b; do rm $f; done`,
		`for f in a b; do $f; done`,
		`for f in a b; do echo x > $f; done`,
		`for f in a/b c; do cat $f; done`,
		`for f in .. c; do cat $f/x; done`,
		`for f in ../../etc a; do cat $f/passwd; done`,
		`for f in a b; do cat $g; done`,
		`for f in $(ls); do echo $f; done`,
		`for f in a b; do echo $(whoami); done`,
		"echo `whoami`",
		`echo $HOME`,
		`cat $HOME/.ssh/id_rsa`,
		`echo ${x:-y}`,
		`FOO=1 echo $?`,
		`env echo $?`,
		`xargs echo $?`,
		`rm -rf $?`,
		`cat {a,b}`,
		`echo "x" | sh -c "$cmd"`,
		`git push origin ` + pubBranch + ` && echo $?; git push origin master`,
	} {
		if ok, _ := stewardJudges(req, cmd); ok {
			t.Errorf("%q must stay refused", cmd)
		}
	}
}

func TestStewardAllowsCdInsideWorktree(t *testing.T) {
	t.Parallel()
	req := pubRequest(t)
	if err := os.MkdirAll(filepath.Join(req.Worktree, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, cmd := range []string{
		"cd " + req.Worktree + " && git status",
		"cd " + filepath.Join(req.Worktree, "sub") + " && ls",
	} {
		if ok, why := stewardJudges(req, cmd); !ok {
			t.Errorf("%q refused: %s", cmd, why)
		}
	}
}

func TestStewardSkipsCdOutsideWorktree(t *testing.T) {
	t.Parallel()
	req := pubRequest(t)
	other := t.TempDir()
	for _, cmd := range []string{
		"cd /elsewhere && git status",
		"cd " + other + " && ls",
		"cd " + req.Worktree + "/.. && ls",
		"cd / && git push origin " + pubBranch,
		"cd " + other + " && cd " + req.Worktree + " && git push origin HEAD",
		"cd " + other + " && cd " + req.Worktree + " && gh pr create --base develop --head " + pubBranch + " --title x",
	} {
		if ok, _ := stewardJudges(req, cmd); ok {
			t.Errorf("%q must stay refused", cmd)
		}
	}
}

func TestStewardPRCreate_OutOfWorktreeBodyFileExplainsPath(t *testing.T) {
	t.Parallel()
	req := pubRequest(t)
	outsidePath := "/opt/non-temp-outside/body.md"
	cmd := `gh pr create --base develop --head ` + pubBranch + ` --title "x" --body-file ` + outsidePath
	ok, why := stewardJudges(req, cmd)
	if ok {
		t.Fatalf("%q must not be Steward-eligible", cmd)
	}
	if !strings.Contains(why, outsidePath) || !strings.Contains(why, "outside the task worktree") {
		t.Fatalf("why = %q, want reason naming %q and outside the task worktree", why, outsidePath)
	}
	if strings.Contains(why, "network, host or infra") {
		t.Fatalf("why = %q must not fall back to generic gh reason", why)
	}
}
