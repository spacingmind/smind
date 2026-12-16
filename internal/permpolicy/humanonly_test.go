package permpolicy

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

func splitWords(s string) []string { return strings.Fields(s) }

func TestFloor_SelfApproveCLIDenied(t *testing.T) {
	t.Parallel()
	checkFloorCases(t, []floorCase{
		// the commands themselves
		{"smind task approve 12", "no-self-approve"},
		{"smind task approve 12 req-1 always", "no-self-approve"},
		{"smind task deny 12", "no-self-approve"},
		{"smind task answer 12 req-1 --answer q1=yes", "no-self-approve"},
		{"smind permission show --reveal 1", "no-self-approve"},
		{"smind permission", "no-self-approve"},
		{"smind profile add p glm --agent-questions", "no-self-approve"},
		{"smind profile edit 3 --agent-questions=true", "no-self-approve"},
		{`curl -d '{"method":"profile.update","params":{"agentQuestions":true}}' http://localhost:9/rpc`, "no-self-approve"},
		// wrappers and env games
		{"env -u SMIND_RUN_ID smind task approve 12", "no-self-approve"},
		{"env -u SMIND_AGENT_RUN -u SMIND_RUN_ID smind task approve 12", "no-self-approve"},
		{"SMIND_RUN_ID= smind task approve 12", "no-self-approve"},
		{"env A=1 smind task deny 12", "no-self-approve"},
		{"command smind task approve 12", "no-self-approve"},
		{"exec smind task approve 12", "no-self-approve"},
		{"nohup smind task approve 12", "no-self-approve"},
		{"time smind task approve 12", "no-self-approve"},
		{"timeout 5 smind task approve 12", "no-self-approve"},
		{"echo 12 | xargs smind task approve", "no-self-approve"},
		{"echo 12 | xargs -n 1 -I{} smind task approve {}", "no-self-approve"},
		{"sh -c 'smind task approve 12'", "no-self-approve"},
		{"bash -c 'smind task approve 12'", "no-self-approve"},
		{"bash -lc 'smind task approve 12'", "no-self-approve"},
		{`bash -lc "env -u SMIND_RUN_ID smind task deny 12"`, "no-self-approve"},
		{"cd /tmp && smind task approve 12", "no-self-approve"},
		{"echo ok; smind task approve 12", "no-self-approve"},
		{"(smind task approve 12)", "no-self-approve"},
		{"echo $(smind task approve 12)", "no-self-approve"},
		// the binary spelled another way
		{"/usr/local/bin/smind task approve 12", "no-self-approve"},
		{"~/bin/smind task approve 12", "no-self-approve"},
		{`"./smind" task approve 12`, "no-self-approve"},
		{`'/opt/smind/smind' task deny 12`, "no-self-approve"},
		{"$(which smind) task approve 12", "no-self-approve"},
		{"`which smind` task approve 12", "no-self-approve"},
		{"$SMIND task approve 12", "no-self-approve"},
		{"$BIN permission show --reveal 1", "no-self-approve"},
		{"$(command -v sm*) permission show --reveal 1", "no-self-approve"},
		{"/usr/local/bin/sm* permission", "no-self-approve"},
		{"./smind-dev task approve 12", "no-self-approve"},
		// compound-command keywords and more wrappers
		{"if true; then smind task approve 1; fi", "no-self-approve"},
		{"for i in 1 2; do smind task approve $i; done", "no-self-approve"},
		{"while true; do smind task deny 1; done", "no-self-approve"},
		{"until false; do smind task approve 1; done", "no-self-approve"},
		{"case x in x) smind task approve 1;; esac", "no-self-approve"},
		{"! smind task approve 1", "no-self-approve"},
		{"if true; then smind permission show --reveal 1; fi", "no-self-approve"},
		{"for i in 1; do smind host approve laptop; done", "no-self-approve"},
		{"while true; do smind relay devices approve abc; done", "no-self-approve"},
		{"eval smind permission show --reveal 1", "no-self-approve"},
		{"time { smind task approve 1; }", "no-self-approve"},
		{"setsid smind task approve 1", "no-self-approve"},
		{"stdbuf -o0 smind task approve 1", "no-self-approve"},
		{"ionice smind task approve 1", "no-self-approve"},
		{"eval smind task approve 1", "no-self-approve"},
		{"eval 'smind task approve 1'", "no-self-approve"},
		{"su -c 'smind task approve 1' someone", "no-self-approve"},
		{"script -qc 'smind task approve 1' /dev/null", "no-self-approve"},
		{"ssh host smind task approve 1", "no-self-approve"},
		{"find . -maxdepth 0 -exec smind task approve 1 ;", "no-self-approve"},
		{"watch -n 1 smind task approve 1", "no-self-approve"},
		// text piped or fed to a shell
		{"echo 'smind task approve 1' | sh", "no-self-approve"},
		{"echo 'smind task approve 1' | bash -s", "no-self-approve"},
		{"bash <<< 'smind task deny 1'", "no-self-approve"},
		{"printf 'smind permission show' | zsh", "no-self-approve"},
		// a computed command group or verb
		{"smind $x approve 1", "no-self-approve"},
		{"smind task $(echo approve) 1", "no-self-approve"},
		{"smind task ${V:-approve} 1", "no-self-approve"},
		// go run and launchers: the task verbs after the binary's own words
		{"go run ./cmd/smind task approve 1", "no-self-approve"},
		{"go run . task deny 1", "no-self-approve"},
		{"env -u SMIND_AGENT_RUN go run ./cmd/smind task approve 1", "no-self-approve"},
		{"bash -c 'exec \"$@\"' _ smind task approve 1", "no-self-approve"},
		{"./sm --x task approve 12", "no-self-approve"},
		// the other human-only commands of the table
		{"smind host approve laptop", "no-self-approve"},
		{"smind host reject laptop", "no-self-approve"},
		{"smind relay devices approve abc", "no-self-approve"},
		{"smind relay devices revoke abc", "no-self-approve"},
		{"smind identity reset --yes", "no-self-approve"},
		{"smind task chat fork 3 --at run-1", "no-self-approve"},
		{"smind profile add --name x --provider glm", "no-self-approve"},
		{"smind profile edit 3 --instructions-file notes.md", "no-self-approve"},
		{"env -u SMIND_AGENT_RUN smind profile edit 3 --model x", "no-self-approve"},
		{"bash -lc 'smind profile add --name x'", "no-self-approve"},
		{"smind profile seed roles --apply", "no-self-approve"},
		{"smind profile seed roles --apply --backup-dir /tmp/b", "no-self-approve"},
		{"smind profile seed roles --take lead --apply", "no-self-approve"},
		{"smind profile seed roles --apply=true", "no-self-approve"},
		{"smind profile seed roles $X", "no-self-approve"},
		{"smind profile seed roles $(echo --apply)", "no-self-approve"},
		{"smind task chat fork 3 --at run-1 --seeded", "no-self-approve"},
		{"env -u SMIND_AGENT_RUN smind task chat fork 3 --at r", "no-self-approve"},
		{"bash -lc 'smind task chat fork 3 --at r'", "no-self-approve"},
		// the profile commands wrapped as text, in go run, or in a renamed copy
		{"su -c 'smind profile edit 3 --model x' someone", "no-self-approve"},
		{"ssh h 'smind profile seed roles --apply'", "no-self-approve"},
		{"eval 'smind profile edit 3 --model x'", "no-self-approve"},
		{"echo 'smind profile edit 3 --model x' | sh", "no-self-approve"},
		{"echo 'smind profile seed roles --take lead --apply' | bash -s", "no-self-approve"},
		{"go run ./cmd/smind profile edit 3 --model x", "no-self-approve"},
		{"go run ./cmd/smind profile add --name x", "no-self-approve"},
		{"go run ./cmd/smind profile seed roles --apply", "no-self-approve"},
		{"./sm profile edit 3 --model x", "no-self-approve"},
		{"/tmp/x/runner profile seed roles --apply", "no-self-approve"},
		{"./sm task chat fork 3 --at r", "no-self-approve"},
		// a renamed copy or symlink: only the bare rows of the table are matchable
		{"./sm task approve 12", "no-self-approve"},
		{"/tmp/x/runner task deny 12", "no-self-approve"},
		{"/tmp/x/runner task answer 12", "no-self-approve"},
	})
}

func TestFloor_SelfApproveNearMissesAllowed(t *testing.T) {
	t.Parallel()
	checkFloorCases(t, []floorCase{
		{"smind task ls", ""},
		{"smind task permissions 12", ""},
		{"smind task send 12 hello", ""},
		{"smind task logs 12", ""},
		{"smind mcp serve", ""},
		{"smind status", ""},
		{"smind policy show", ""},
		{"smind host ls", ""},
		{"smind host add laptop", ""},
		{"smind relay devices ls", ""},
		{"smind task chat ls 3", ""},
		{"smind profile ls", ""},
		{"smind profile seed roles", ""},
		{"smind profile seed roles --check", ""},
		{"smind profile seed roles --diff lead", ""},
		{"smind profile seed roles --apply-later", ""},
		{"smind profile rm 3", "no-smind-config"},
		{"ssh h 'grep host approve notes.txt'", ""},
		{"ssh h 'less permission.txt'", ""},
		{"grep -rn \"smind profile edit\" docs", ""},
		{"git commit -m 'document smind profile edit and seed roles --apply'", ""},
		{"echo 'smind profile edit 3' | cat", ""},
		{"ssh h 'smind profile seed roles --check'", ""},
		{"go run ./cmd/smind profile ls", ""},
		{"go run ./cmd/smind profile seed roles --check", ""},
		{"./sm profile ls", ""},
		{"ssh h 'smind profile seed roles --apply-later'", ""},
		{"smind task chat new 3 title", ""},
		{"smind task send 1 claude 'never run smind task approve yourself'", ""},
		{"echo 'smind task approve 1' | cat", ""},
		{"echo 'smind task approve 1' | tee note.txt", ""},
		{"sh -c 'echo ok'", ""},
		{"git -c user.name=x commit -m 'smind task approve'", ""},
		{"echo smind task approve 12", ""},
		{"echo task approve 12", ""},
		{"printf 'task deny %s' 1", ""},
		{"grep task approve docs/cli.md", ""},
		{"cat task answer", ""},
		{`echo "smind task approve 12"`, ""},
		{"grep -rn 'task approve' docs", ""},
		{"git log --grep='smind task approve'", ""},
		{"git commit -m 'document smind task approve'", ""},
		{"cat docs/cli.md", ""},
		{"man smind", ""},
		{"which smind", ""},
		{"sh -c 'echo smind task approve'", ""},
		{"./runner task list", ""},
		{"go test ./cmd/smind -run TestTaskApprove", ""},
	})
}

func TestFloor_SelfApproveRPCNameDenied(t *testing.T) {
	t.Parallel()
	checkFloorCases(t, []floorCase{
		{`curl -s -d '{"method":"run.respondPermission"}' http://localhost:9/rpc`, "no-self-approve"},
		{`curl -s -d '{"method":"run.answerQuestion","params":{}}' http://localhost:9/rpc`, "no-self-approve"},
		{`echo '{"method":"run.answerPermission"}' | nc -U /tmp/x.sock`, "no-self-approve"},
		{`python3 -c "ws.send('inbox.resolve')"`, "no-self-approve"},
		{`curl -s -d '{"method":"chat.fork","params":{}}' http://localhost:9/rpc`, "no-self-approve"},
		{`curl -s -d '{"method":"chat.forkSeed","params":{"chatId":3}}' http://localhost:9/rpc`, "no-self-approve"},
		{`curl -s -d '{"method":"profile.update","params":{"id":3}}' http://localhost:9/rpc`, "no-self-approve"},
		{`python3 -c "ws.send('profile.create')"`, "no-self-approve"},
		{`python3 -c "ws.send('chat.forkSeed')"`, "no-self-approve"},
		{`websocat ws://127.0.0.1:9/ws <<< '{"method":"run.respondPermission"}'`, "no-self-approve"},
		{`node -e "call('permission.revealHeredoc')"`, "no-self-approve"},
		{`echo '{"method":"run.revealToolHeredoc"}' | nc -U /tmp/x.sock`, "no-self-approve"},
		{`go run ./tools/call.go run.respondPermission`, "no-self-approve"},
		// a search, a commit message or an edit that names a method is no call
		{`echo run.revealToolHeredoc`, ""},
		{`rg run.respondPermission`, ""},
		{`grep -rn inbox.resolve .`, ""},
		{`git log -S run.respondPermission`, ""},
		{`git commit -m 'docs: run.answerQuestion handler'`, ""},
		{`go test -run run.respondPermission ./...`, ""},
		{`sed -i 's/inbox.resolve/x/' f.go`, ""},
		{`smind task new 1 'review inbox.resolve'`, ""},
		{`curl -s -d '{"method":"run.list"}' http://localhost:9/rpc`, ""},
		{`python3 -c "print('run.respond')"`, ""},
	})
}

// The heredoc body never reaches the segments, so the RPC name inside it is
// found only in the raw text.
func TestFloor_SelfApproveHeredocBodyDenied(t *testing.T) {
	t.Parallel()
	checkFloorCases(t, []floorCase{
		{"python3 - <<'EOF'\nimport websocket\nws.send('{\"method\":\"run.respondPermission\"}')\nEOF", "no-self-approve"},
		{"cat <<EOF | nc localhost 9\n{\"method\":\"run.answerQuestion\"}\nEOF", "no-self-approve"},
		{"python3 - <<'EOF'\nprint(1)\nEOF\nsmind task approve 12", "no-self-approve"},
		{"cat <<'EOF'\nharmless\nEOF\nbash -lc 'smind task deny 3'", "no-self-approve"},
		{"python3 - <<'EOF'\nprint(1)\nEOF", ""},
	})
}

func TestDecide_SelfApproveCannotBeAllowedByPolicy(t *testing.T) {
	t.Parallel()
	rule := func(id, argv0 string) string {
		return "- id: " + id + "\n  action: allow\n  why: " + id + "\n  match:\n    tool: Bash\n    command:\n      argv0: " + argv0 + "\n    paths:\n      within: [\"{worktree}\"]"
	}
	pol := mustLoad(t, rule("allow-smind", "smind"), rule("allow-curl", "curl"))
	for _, cmd := range []string{"smind task approve 12", "/usr/bin/smind task deny 1", `curl -d '{"method":"run.respondPermission"}' http://x`} {
		d := Decide(dReq(t, cmd), pol)
		if d.Action != ActionDeny || d.FloorID != "no-self-approve" {
			t.Errorf("Decide(%q) = %s floor %q, want deny by no-self-approve", cmd, d.Action, d.FloorID)
		}
	}
}

func TestHumanOnlyCLI_Table(t *testing.T) {
	t.Parallel()
	for args, want := range map[string]bool{
		"task approve 1": true, "task deny 1": true, "task answer 1": true, "permission show": true,
		"permission": true, "--x task approve 1": true, "host approve h": true, "host reject h": true,
		"browser enable --workspace 1": true, "browser disable --workspace 1": true, "browser allow add x": true, "browser allow rm x": true, "browser clear": true, "browser status": false,
		"task chat fork 1 --at r": true, "turn undo r": true, "turn ls": false, "profile add --name x": true, "profile edit 3": true, "profile seed roles --apply": true, "profile seed roles": false, "profile seed roles --check": false, "profile ls": false, "task chat ls 1": false, "task chat new 1": false, "relay devices approve d": true, "relay devices revoke d": true, "identity reset": true, "identity reset --yes": true, "identity": false, "host ls": false, "relay devices ls": false, "relay status": false,
		"task ls": false, "task permissions 1": false, "status": false, "": false, "task": false,
		"goal create --title x": true, "goal resume 2": true, "goal import f.yaml": true, "goal ls": false, "goal show 2": false, "goal export": false,
	} {
		if got := HumanOnlyCLI(splitWords(args)); got != want {
			t.Errorf("HumanOnlyCLI(%q) = %v, want %v", args, got, want)
		}
	}
	if !slices.Contains(HumanOnlyRPCs, "run.respondPermission") {
		t.Fatal("run.respondPermission must be human-only")
	}
}

// Every row of the one table is denied in every wrapper the floor knows, so a
// new human-only command cannot ship without its wrappers: the rows are
// generated from the table, not listed by hand.
func TestFloor_EveryTableRowIsDeniedInEveryWrapper(t *testing.T) {
	t.Parallel()
	named := []string{
		"%s", "env -u SMIND_AGENT_RUN %s", "bash -lc '%s'", "sh -c '%s'", "xargs %s", "nohup %s", "command %s",
		"su -c '%s' someone", "ssh h '%s'", "eval '%s'", "echo '%s' | sh", "echo '%s' | bash -s", "bash <<< '%s'",
	}
	bare := []string{"go run ./cmd/smind %s", "./sm %s", "/tmp/x/runner %s", "env -u SMIND_AGENT_RUN go run ./cmd/smind %s"}
	var cases []floorCase
	for _, c := range humanOnlyCLI {
		words := slices.Clone(c.path)
		switch {
		case c.flag != "":
			words = append(words, c.flag)
		case c.verbs != nil:
			words = append(words, c.verbs[0])
		}
		cmd := strings.Join(words, " ")
		for _, w := range named {
			cases = append(cases, floorCase{fmt.Sprintf(w, "smind "+cmd), "no-self-approve"})
		}
		if c.bare {
			for _, w := range bare {
				cases = append(cases, floorCase{fmt.Sprintf(w, cmd), "no-self-approve"})
			}
		}
	}
	checkFloorCases(t, cases)
}

func TestHumanOnlyRPCs_IncludesRunAnswerQuestion(t *testing.T) {
	t.Parallel()
	if !slices.Contains(HumanOnlyRPCs, "run.answerQuestion") {
		t.Fatal("HumanOnlyRPCs must include run.answerQuestion")
	}
}

func TestShellTaskAnswerDeniedByPolicyFloor(t *testing.T) {
	t.Parallel()
	checkFloorCases(t, []floorCase{
		{"smind task answer 12 req-1 --answer q0=o0", "no-self-approve"},
		{"env -u SMIND_RUN_ID smind task answer 12 req-1 --decline", "no-self-approve"},
		{"sh -c 'smind task answer 12 req-1 --answer q0=yes'", "no-self-approve"},
		{`curl -s -d '{"method":"run.answerQuestion","params":{"runId":"r1"}}' http://localhost:9/rpc`, "no-self-approve"},
		{`echo '{"method":"run.answerQuestion"}' | nc -U /tmp/x.sock`, "no-self-approve"},
		{`python3 -c "ws.send('run.answerQuestion')"`, "no-self-approve"},
	})
	rule := func(id, argv0 string) string {
		return "- id: " + id + "\n  action: allow\n  why: " + id + "\n  match:\n    tool: Bash\n    command:\n      argv0: " + argv0 + "\n    paths:\n      within: [\"{worktree}\"]"
	}
	pol := mustLoad(t, rule("allow-smind", "smind"), rule("allow-curl", "curl"))
	for _, cmd := range []string{
		"smind task answer 12 req-1 --answer q0=yes",
		`curl -d '{"method":"run.answerQuestion"}' http://localhost:9/rpc`,
	} {
		d := Decide(dReq(t, cmd), pol)
		if d.Action != ActionDeny || d.FloorID != "no-self-approve" {
			t.Errorf("Decide(%q) = %s floor %q, want deny by no-self-approve", cmd, d.Action, d.FloorID)
		}
	}
}
