package permpolicy

import "testing"

func aaReq(cmd string) Request {
	return Request{Tool: "Bash", Command: cmd, Worktree: "/work/wt", Cwd: "/work/wt", Home: "/home/u", SmindHome: "/home/u/.smind", Seat: "lead"}
}

func TestAutoAcceptFloor_Table(t *testing.T) {
	hit := map[string]string{
		`cp ~/.local/bin/smind ~/.local/bin/smind.bak`:    replaceBinaryID,
		`cp ./smind ~/.local/bin/smind`:                   replaceBinaryID,
		`mv smind /usr/local/bin/smind`:                   replaceBinaryID,
		`rm ~/.local/bin/smind`:                           replaceBinaryID,
		`install -m755 smind ~/.local/bin/smind`:          replaceBinaryID,
		`go build -o ~/.local/bin/smind ./cmd/smind`:      replaceBinaryID,
		`go install ./cmd/smind`:                          replaceBinaryID,
		`smind update`:                                    replaceBinaryID,
		`smind stop`:                                      daemonControlID,
		`./smind serve`:                                   daemonControlID,
		`/usr/local/bin/smind restart`:                    daemonControlID,
		`nohup smind serve > /tmp/x.log 2>&1 &`:           daemonControlID,
		`smind stop; sleep 2; smind serve`:                daemonControlID,
		`echo hi && smind stop`:                           daemonControlID,
		`env FOO=1 smind stop`:                            daemonControlID,
		`launchctl unload ~/Library/LaunchAgents/x.plist`: "no-install-state",
		`kill 123`:                                    "no-install-state",
		`smind config set foo bar`:                    "",
		`smind profile create x`:                      smindConfigID,
		`smind permission chat-send create 1 2 3 4`:   "",
		`smind policy init`:                           smindConfigID,
		`smind workspace policy set 1 x`:              smindConfigID,
		`smind workspace mode 1 steward`:              smindConfigID,
		`smind workspace preset 1 managed`:            smindConfigID,
		`smind workspace mode 1 override abc`:         smindConfigID,
		`smind workspace permissions 1 network allow`: smindConfigID,
		`cp x ~/.smind/config.yaml`:                   "no-install-state",
		`cp x /other/worktree/f`:                      "no-destructive-outside",
		`cp ~/.local/bin/smind ~/.local/bin/smind.bak && cp ./smind ~/.local/bin/smind && smind stop; sleep 2; smind serve > /tmp/x.log 2>&1 &`: replaceBinaryID,
		`SMIND_HOME=~/.smind smind stop`: daemonControlID,
		`SMIND_HOME=$X smind stop`:       daemonControlID,
		`bash -c 'smind stop'`:           "",
		`eval "smind stop"`:              autoAcceptUnjudg,
		`git stash; smind stop`:          daemonControlID,
		`echo $(smind stop)`:             "",
	}
	for cmd, want := range hit {
		h, ok := AutoAcceptFloor(aaReq(cmd))
		if !ok || (want != "" && h.ID != want) {
			t.Errorf("%q: got (%v,%v), want hit %q", cmd, h, ok, want)
		}
	}
	pass := []string{
		`go test ./internal/...`, `git status`, `git stash`, `git add -A`, `git push origin develop`, `git diff --stat`, `bun run test 2>&1 | tail -20`,
		`cp a b`, `cp x /tmp/y`, `mkdir -p out && go build -o bin/smind ./cmd/smind`, `go build ./...`,
		`cat <<'EOF' > notes.md
hello
EOF`,
		`smind policy audit`, `smind config get server.port`, `smind profile list`, `smind task list`, `smind status`, `smind workspace mode 1`, `smind workspace permissions 1`, `smind workspace permissions 1 --rules`,
		`SMIND_HOME=/tmp/sbx smind serve --port 5999`, `env SMIND_HOME=/tmp/sbx smind stop`,
		`for f in *.go; do gofmt -l $f; done`, `cd web && bun install`, `ls ~/.local/bin`, `~/.local/bin/smind --version`,
	}
	for _, cmd := range pass {
		if h, ok := AutoAcceptFloor(aaReq(cmd)); ok {
			t.Errorf("%q: unexpected hit %v", cmd, h)
		}
	}
}

func TestAutoAcceptFloor_Files(t *testing.T) {
	for _, tc := range []struct {
		path string
		hit  bool
	}{
		{"/work/wt/a.go", false}, {"a.go", false}, {"/home/u/.local/bin/smind", true},
		{"/home/u/.smind/config.yaml", true}, {"/work/other/f", true}, {"/tmp/scratch", false},
	} {
		_, ok := AutoAcceptFloor(Request{Tool: "Write", Paths: []string{tc.path}, Worktree: "/work/wt", Cwd: "/work/wt", Home: "/home/u"})
		if ok != tc.hit {
			t.Errorf("%s: hit=%v want %v", tc.path, ok, tc.hit)
		}
	}
	if _, ok := AutoAcceptFloor(Request{Tool: "Write", Worktree: "/work/wt"}); !ok {
		t.Error("a write with no path must not be auto-accepted")
	}
	if _, ok := AutoAcceptFloor(Request{Tool: "Read", Paths: []string{"/etc/hosts"}, Worktree: "/work/wt"}); ok {
		t.Error("a read is not a write")
	}
}
