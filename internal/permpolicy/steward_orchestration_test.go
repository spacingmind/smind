package permpolicy

import (
	"os"
	"path/filepath"
	"testing"
)

// supRequest is a Supervisor seat (task 1512, workspace 7) in a real git
// worktree, like the publish tests.
func supRequest(t *testing.T) Request {
	t.Helper()
	req := pubRequest(t)
	req.Seat, req.TaskID, req.WorkspaceID = "supervisor-claude-default", 1512, 7
	req.OrchestrationScope = func(kind, id string) bool {
		switch kind {
		case "task":
			return id == "1512" || id == "1516"
		case "run":
			return id == "307eb4aa"
		case "chat":
			return id == "9"
		case "validation":
			return id == "4"
		}
		return false
	}
	if err := os.MkdirAll(filepath.Join(req.Worktree, "tmp"), 0o755); err != nil {
		t.Fatal(err)
	}
	return req
}

func TestSteward_SupervisorOrchestrationCommands_Allowed(t *testing.T) {
	t.Parallel()
	req := supRequest(t)
	for _, cmd := range []string{
		"smind task follow 1512 1516 --kinds run,failure,handoff",
		"smind task unfollow 1512 1516",
		"smind task new 7 'next lead' --parent 1512 --profile lead-agy --base origin/develop",
		"smind task new 7 'next lead'",
		"smind task ls 7 --json",
		"smind task send 1516 'continue, see /etc/hosts is not a path' --chat 9 --detach",
		"smind task runs 1516 --json",
		"smind task logs 307eb4aa --tail 50",
		"smind task show 1516",
		"smind task queue ls --chat 9",
		"smind task chat new 1516 'fresh start' --no-seed",
		"smind task chat ls 1516",
		"smind validation request 1516",
		"smind validation request 1516 --commit abc123 --no-ci-gate",
		"smind validation list 1516",
		"smind validation show 4 --json",
		"smind validation status 1516",
		"smind validation contract show 1516",
		"smind validation contract submit 1516 tmp/contract.md",
	} {
		if ok, why := stewardJudges(req, cmd); !ok {
			t.Errorf("%q refused: %s", cmd, why)
		}
	}
}

func TestSteward_SupervisorForbiddenSmindCommands_Skipped(t *testing.T) {
	t.Parallel()
	req := supRequest(t)
	for _, cmd := range []string{
		"smind stop",
		"smind serve",
		"smind task approve 307eb4aa",
		"smind task deny 307eb4aa",
		"smind task answer 307eb4aa yes",
		"smind task stop 307eb4aa",
		"smind task mode 1516 auto",
		"smind task budget 1516 50",
		"smind permission grants add x",
		"smind profile edit lead",
		"smind config set a b",
		"smind --host other task ls 7",
		"smind task ls 7 --host other",
		"smind task ls 7 --url http://x",
		"smind task ls 7 --token abc",
		"smind task follow 1512 1516 --host other",
		"smind task ls 8",                  // another workspace
		"smind task new 8 x",               // another workspace
		"smind task new 7 x --space 3",     // another space
		"smind task new 7 x --budget 500",  // spend
		"smind task new 7 x --no-worktree", // main checkout
		"smind task new 7 x --parent 1",    // not its own task
		"smind task send 1516 x --auto-accept",
		"smind task send 1516 x --mode auto",
		"smind task follow 99 1516", // follower is not the caller
		"smind task send 99 continue",
		"smind task runs 99",
		"smind task show 99",
		"smind task logs unrelated-run",
		"smind task chat new 99 title",
		"smind task queue ls --chat 99",
		"smind task queue ls",
		"smind task send 1516 continue --chat 99",
		"smind task follow 1512 99",
		"smind task follow 1512 1516 --chat 99",
		"smind validation request 99",
		"smind validation list 99",
		"smind validation show 99",
		"smind validation contract submit 99 tmp/contract.md",
		"smind task new 7 x --parent 99 --parent 1512",
		"smind task send 1516 continue --parent 1512",
		"smind validation contract submit 1516 /etc/passwd",
		"smind validation contract submit 1516 ../outside.md",
		"smind task send 1516 \"$(cat ~/.ssh/id_rsa)\"",
		"smind task ls 7 > /tmp/out",
		"smind task ls 7 && smind stop",
		"smind task ls 7; smind stop",
		"smind task ls 7 | cat",
		"smind task ls 7\nsmind stop",
		"smind task ls 7 & smind stop",
		"smind task send 1516 `cat /etc/passwd`",
		"FOO=1 smind task ls 7",
		"env smind task ls 7",
	} {
		if ok, _ := stewardJudges(req, cmd); ok {
			t.Errorf("%q judged, want the Human", cmd)
		}
	}
}

func TestSteward_SupervisorUnknownOwnership_Skipped(t *testing.T) {
	req := supRequest(t)
	req.OrchestrationScope = nil
	for _, cmd := range []string{"smind task send 1516 continue", "smind task follow 1512 1516", "smind task logs 307eb4aa", "smind task queue ls --chat 9", "smind validation show 4", "smind validation contract submit 1516 tmp/contract.md"} {
		if ok, _ := stewardJudges(req, cmd); ok {
			t.Errorf("%q judged without ownership", cmd)
		}
	}
}

func TestSteward_NonSupervisorSeat_NotAllowed(t *testing.T) {
	t.Parallel()
	for _, seat := range []string{"lead-agy", "peer-oc-beam", "validator-codex", "steward", "", "claude-default", "supervisorish", "lead-supervisor"} {
		req := supRequest(t)
		req.Seat = seat
		for _, cmd := range []string{
			"smind task new 7 title", "smind task send 1516 continue",
			"smind task follow 1512 1516", "smind task unfollow 1512 1516",
			"smind task runs 1516", "smind task logs 307eb4aa", "smind task show 1516",
			"smind task queue ls --chat 9", "smind task chat new 1516 title",
			"smind validation request 1516", "smind validation list 1516",
			"smind validation show 4", "smind validation contract submit 1516 tmp/contract.md",
			"smind task ls 7",
		} {
			if ok, _ := stewardJudges(req, cmd); ok {
				t.Errorf("seat %q: %q judged, want the Human", seat, cmd)
			}
		}
	}
	// the role "supervisor" itself and a supervisor-* profile are covered
	req := supRequest(t)
	req.Seat = "supervisor"
	if ok, why := stewardJudges(req, "smind task ls 7"); !ok {
		t.Errorf("seat supervisor refused: %s", why)
	}
}

func TestSteward_GhJqFilterNotAPath(t *testing.T) {
	t.Parallel()
	req := pubRequest(t)
	for _, cmd := range []string{
		`gh pr list --state merged --json number,title,body --jq '.[]|select(.title|test("a/b"))'`,
		`gh pr list --json number --jq=/etc/passwd`,
		`gh pr view 12 --json files -q /etc/passwd`,
		`gh pr view 12 --json title --template '/etc/{{.title}}'`,
		`gh pr view 12 --json title --template='/etc/{{.title}}'`,
		`gh pr view 12 --json title -t='/etc/{{.title}}'`,
		`gh pr view 12 --json title -q=/etc/passwd`,
		`gh pr checks 12 --required`,
		`gh pr diff 12 --name-only`,
		`gh issue list --label bug --limit 5 --json number,title`,
		`gh issue view 1493 --comments`,
		`gh pr list --repo spacingmind/smind --json number`,
		`gh pr list --json number --jq '.[] | select(.number == 3)'`,
	} {
		if ok, why := stewardJudges(req, cmd); !ok {
			t.Errorf("%q refused: %s", cmd, why)
		}
	}
	for _, cmd := range []string{
		`gh pr list --web`,
		`gh pr checks 12 --watch`,
		`gh pr list --repo someone/else --json number`,
		`gh pr merge 12`,
		`gh pr close 12`,
		`gh pr view https://github.com/someone/else/pull/1`,
		`gh api repos/x/y`,
		`gh issue list --jq /etc/passwd > /tmp/x`,
		`gh pr list --body /etc/passwd`,
		`gh pr list --json title --jq "$(cat /etc/passwd)"`,
		`gh pr list --json title --jq '.[]' && smind stop`,
	} {
		if ok, _ := stewardJudges(req, cmd); ok {
			t.Errorf("%q judged, want the Human", cmd)
		}
	}
}
