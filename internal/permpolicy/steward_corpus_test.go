package permpolicy

import (
	"testing"
)

// stewardCorpusCase is one command with what StewardScope said before #1479
// (before) and says now (after). A case that flips from refused to allowed
// must be marked flip: those are exactly the shapes #1479 lists, and nothing
// else may widen.
type stewardCorpusCase struct {
	cmd           string
	before, after bool
	flip          bool
}

// stewardCorpus is the pre-existing TestStewardScope corpus, the issue's
// real fixtures and the look-alike writes. before is what the code at the
// pre-change scope returned (checked against the frozen implementation).
func stewardCorpus(wt string) []stewardCorpusCase {
	b := pubBranch
	return []stewardCorpusCase{
		// Unchanged: the existing allow/refuse corpus.
		{"go test ./internal/foo", true, true, false},
		{"go build ./...", true, true, false},
		{"git add a.go && git commit -m x", true, true, false},
		{"git status", true, true, false},
		{"npm test", true, true, false},
		{"cat /etc/hosts", false, false, false},
		{"git push --force origin main", false, false, false},
		{"git fetch", false, false, false},
		{"git pull", false, false, false},
		{"git -c core.hooksPath=/x commit -m x", false, false, false},
		{"git branch -D other", false, false, false},
		{"curl https://example.com", false, false, false},
		{"npm install left-pad", false, false, false},
		{"go get example.com/x", false, false, false},
		{"pip install requests", false, false, false},
		{"sudo ls", false, false, false},
		{"FOO=1 go test ./...", false, false, false},
		{"rm -rf $HOME", false, false, false},
		{"eval foo", false, false, false},
		{"sh -c 'rm /etc/x'", false, false, false},
		{"git tag v1 && git push --force origin main", false, false, false},
		{"gh pr merge 1", false, false, false},
		{"gh release create v1", false, false, false},
		{"gh api -X DELETE repos/a/b", false, false, false},
		{"smind stop", false, false, false},
		// Look-alike writes and risky neighbours: still refused.
		{"echo x > $f", false, false, false},
		{"$cmd a", false, false, false},
		{"for f in *; do rm $f; done", false, false, false},
		{"cd /elsewhere && git status", false, false, false},
		{"git push origin " + b + "-v2", false, false, false},
		{"git push -f origin HEAD", false, false, false},
		{"git push origin +" + b, false, false, false},
		{"git push origin --delete " + b, false, false, false},
		{"git push --mirror origin", false, false, false},
		{"git checkout -B master origin/master && git push origin HEAD", false, false, false},
		{"git switch -c other && git commit -m x && git push origin HEAD", false, false, false},
		{"git checkout other && gh pr create --base develop --head " + b + " --title x", false, false, false},
		{"git checkout -B master origin/master && git cherry-pick deadbeef && git push origin HEAD", false, false, false},
		{"git push origin " + b + " && git push origin master", false, false, false},
		{"gh pr create --base master --title x", false, false, false},
		{"gh pr create --title x", false, false, false},
		{"git cat-file --batch", false, false, false},
		{"git ls-remote origin", false, false, false},
		{"echo $HOME", false, false, false},
		{"cat $HOME/.ssh/id_rsa", false, false, false},
		// The shapes #1479 allows.
		{"git add f.txt && git commit -m x && git push origin HEAD", false, true, true},
		{"git push origin " + b + " | tail -1", false, true, true},
		{"git push -q -u origin HEAD 2>&1 | tail -2", false, true, true},
		{"gh pr create --repo spacingmind/smind --base develop --head " + b + ` --title "x"`, false, true, true},
		{"git push origin " + b + `; gh pr create --base develop --title "x" --body-file /private/tmp/body.md`, false, true, true},
		{"git log --oneline --all -- plugin-examples/ | head -10; echo ---; git ls-tree origin/develop plugin-examples/", false, true, true},
		{"git rev-list --count origin/develop..HEAD", false, true, true},
		{"git merge-base origin/develop HEAD", false, true, true},
		{"git cat-file -p origin/develop:f.txt", false, true, true},
		{`ls -la tmp/frames-1473/ && cmp -s tmp/frames-1473/a.png tmp/frames-1473/b.png; echo "card light==dark: $?"`, false, true, true},
		{`for d in plan verify code-review; do echo "== $d"; head -5 .claude/skills/$d/SKILL.md; done`, false, true, true},
		{"cd " + wt + " && git push -q -u origin HEAD 2>&1 | tail -2", false, true, true},
	}
}

func TestStewardCorpusEquivalence(t *testing.T) {
	t.Parallel()
	req := pubRequest(t)
	engine, st, _ := newTestEngine(t, true, "")
	for _, c := range stewardCorpus(req.Worktree) {
		req.Command = c.cmd
		before, _ := baseline1479StewardScope(req)
		if before != c.before {
			t.Errorf("%q: frozen pre-1479 scope = %v, recorded baseline = %v", c.cmd, before, c.before)
		}
		// Evaluate the actual policy input and audit, before considering the
		// Steward. A scope allow must never bypass a floor deny. The engine
		// itself is unchanged by #1479. With no rules loaded it must remain
		// ask/deny; trace that evaluated input before comparing scope below.
		decision, on := engine.Evaluate(req)
		if !on || decision.Action == ActionAllow {
			t.Fatalf("%q: engine allowed without a policy: %+v", c.cmd, decision)
		}
		rows := auditRows(t, st)
		row := rows[0]
		if row.Target != engine.auditRow(req, decision, 0).Target || row.Decision != string(decision.Action) {
			t.Fatalf("%q: audit did not trace evaluated input: %+v", c.cmd, row)
		}
		got, why := stewardJudges(req, c.cmd)
		want := c.after
		if got != want {
			t.Errorf("%q: StewardScope = %v (%s), want %v", c.cmd, got, why, want)
		}
		if c.after && !c.before && !c.flip {
			t.Errorf("%q flips from refused to allowed without being a listed #1479 shape", c.cmd)
		}
		if c.before && !c.after {
			t.Errorf("%q was allowed before and is refused now: a narrowing nobody asked for", c.cmd)
		}
		// Effective permission outcomes with an affirmative Steward judgement:
		// only an engine ask may reach that judgement, and only listed flips
		// may change an old ask/deny into an allow.
		beforeAction, afterAction := decision.Action, decision.Action
		if decision.Action == ActionAsk {
			if before {
				beforeAction = ActionAllow
			}
			if got {
				afterAction = ActionAllow
			}
		}
		if beforeAction != afterAction && !c.flip {
			t.Errorf("%q: unintended effective decision flip: %s -> %s", c.cmd, beforeAction, afterAction)
		}
		if c.flip && afterAction != ActionAllow {
			t.Errorf("%q: listed allow blocked by engine: %+v", c.cmd, decision)
		}
	}
}
