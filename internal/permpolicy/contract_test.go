package permpolicy

import (
	"testing"
	"time"
)

func TestContractCommandFloor(t *testing.T) {
	req := func(cmd string) Request {
		r := aaReq(cmd)
		r.Seat = "validator-codex"
		return r
	}
	for _, cmd := range []string{
		`go test ./internal/validation -run TestX -count=1`,
		`bun run test`,
		`make lint`,
		`go vet ./...`,
		`smind validation mutate --task 12 m1`,
	} {
		if h, ok := ContractCommandFloor(req(cmd)); ok {
			t.Errorf("%q: unexpected hit %v", cmd, h)
		}
	}
	for cmd, want := range map[string]string{
		`git stash`:                       "no-stash",
		`git add -A`:                      "no-add-all",
		`git push --force origin develop`: "no-force-push",
		`cp x /other/worktree/f`:          "no-destructive-outside",
		`eval "go test ./..."`:            autoAcceptUnjudg,
		`smind stop`:                      daemonControlID,
		`cat ~/.smind/config.yaml`:        "",
	} {
		h, ok := ContractCommandFloor(req(cmd))
		if !ok || (want != "" && h.ID != want) {
			t.Errorf("%q: got (%v,%v), want hit %q", cmd, h, ok, want)
		}
	}
	noWt := req(`go test ./...`)
	noWt.Worktree, noWt.Cwd = "", ""
	if _, ok := ContractCommandFloor(noWt); !ok {
		t.Error("a command with no worktree must not pass")
	}
}

func TestContractAuditRow(t *testing.T) {
	row := ContractAuditRow(aaReq(`go test ./...`), "named by contract 3", time.Unix(0, 0))
	if row.Decision != "allow" || row.RuleID != ContractCommandRule || row.Reasons != "named by contract 3" || row.Target == "" {
		t.Fatalf("row = %+v", row)
	}
}
