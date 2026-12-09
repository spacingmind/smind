package permpolicy

import (
	"fmt"
	"path/filepath"
	"testing"
)

func TestStewardScope(t *testing.T) {
	t.Parallel()
	wt := t.TempDir()
	other := t.TempDir()
	bash := func(cmd string) Request {
		return Request{Tool: "Bash", Command: cmd, Worktree: wt, Cwd: wt}
	}
	edit := func(tool, path string) Request {
		return Request{Tool: tool, Paths: []string{path}, Worktree: wt, Cwd: wt}
	}
	cases := []struct {
		name string
		req  Request
		want bool
	}{
		{"test run", bash("go test ./internal/foo"), true},
		{"build", bash("go build ./..."), true},
		{"script in tree", bash("sh scripts/verify.sh"), true},
		{"git commit", bash("git add a.go && git commit -m x"), true},
		{"git status", bash("git status"), true},
		{"npm test", bash("npm test"), true},
		{"heredoc write inside", bash("cat > " + filepath.Join(wt, "a.txt") + " <<'EOF'\nhi\nEOF"), true},
		{"edit inside", edit("Edit", filepath.Join(wt, "a.go")), true},
		{"write relative", edit("Write", "b.go"), true},
		{"edit outside", edit("Edit", filepath.Join(other, "a.go")), false},
		{"edit dotdot", edit("Write", "../x.go"), false},
		{"read outside", bash("cat " + filepath.Join(other, "f")), false},
		{"redirect outside", bash("echo hi > " + filepath.Join(other, "f")), false},
		{"git push", bash("git push origin HEAD"), false},
		{"git fetch", bash("git fetch"), false},
		{"git -c", bash("git -c core.hooksPath=/x commit -m x"), false},
		{"git branch delete", bash("git branch -D other"), false},
		{"curl", bash("curl https://example.com"), false},
		{"bunx playwright install", bash("bunx playwright install chromium"), false},
		{"playwright install", bash("playwright install chromium"), false},
		{"npm install -g", bash("npm install -g typescript"), false},
		{"brew install", bash("brew install jq"), false},
		{"go install", bash("go install example.com/x@latest"), false},
		{"cargo install", bash("cargo install ripgrep"), false},
		{"uv tool install", bash("uv tool install ruff"), false},
		{"bun add -g", bash("bun add -g x"), false},
		{"npm install", bash("npm install left-pad"), false},
		{"go get", bash("go get example.com/x"), false},
		{"pip install", bash("pip install requests"), false},
		{"sudo", bash("sudo ls"), false},
		{"env assignment", bash("FOO=1 go test ./..."), false},
		{"dynamic word", bash("rm -rf $HOME"), false},
		{"eval", bash("eval foo"), false},
		{"sh -c inner outside", bash("sh -c 'rm /etc/x'"), false},
		{"mcp tool", Request{Tool: "mcp:foo.bar", Worktree: wt, Cwd: wt}, false},
		{"no worktree", Request{Tool: "Bash", Command: "go test ./..."}, false},
		{"unparsed", bash("echo 'unterminated"), false},
		{"release floor", bash("git tag v1 && git push --force origin main"), false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ok, why := StewardScope(c.req)
			if ok != c.want {
				t.Fatalf("StewardScope(%q) = %v (%s), want %v", c.req.Command, ok, why, c.want)
			}
			if !ok && why == "" {
				t.Fatal("a refusal must carry a reason")
			}
		})
	}
}

// Steward Mode is a policy boundary, not a sandbox: the scope check reads the
// command's words and paths, not the code an interpreter runs, so inline Python
// inside the worktree passes. docs/modes.md says so; this pins it.
func TestStewardMode_PythonHeredoc_InWorktreeAllowed_NotASandbox(t *testing.T) {
	t.Parallel()
	wt := t.TempDir()
	req := Request{
		Tool:     "Bash",
		Command:  "python3 - <<'EOF'\nimport os\nprint(os.listdir('/'))\nEOF",
		Worktree: wt,
		Cwd:      wt,
	}
	ok, why := StewardScope(req)
	if !ok {
		t.Fatalf("StewardScope refused an in-worktree python3 heredoc (%s); the scope check does not read interpreter code, update docs/modes.md if this changed", why)
	}
}

// TestStewardScope_PythonHeredocGoTestGitCommit_Classified reproduces the live
// request of #1349: a python3 heredoc editing two docs files in the worktree,
// a go test, a git add and a git commit. Steward Mode must either judge it or
// refuse it with the exact reason, never an unclassified refusal. The second
// case is the same command with the heredoc terminator glued to the next
// command: the splitter then cannot tell where the body ends, and the refusal
// must name the segment.
func TestStewardScope_PythonHeredocGoTestGitCommit_Classified(t *testing.T) {
	t.Parallel()
	wt := t.TempDir()
	body := "import pathlib\n" +
		"for f in ('docs/modes.md', 'docs/permissions-and-safety.md'):\n" +
		"    p = pathlib.Path(f)\n" +
		"    p.write_text(p.read_text())\n"
	rest := "go test ./internal/gitsafe ./internal/permpolicy -run 'TestStewardScope|TestNormalize'\n" +
		"git add docs/modes.md docs/permissions-and-safety.md\n" +
		"git commit -m \"docs: clarify steward mode\""

	clean := "python3 - <<E\n" + body + "E\n" + rest
	if ok, why := StewardScope(Request{Tool: "Bash", Command: clean, Worktree: wt, Cwd: wt}); !ok {
		t.Fatalf("StewardScope refused the in-worktree compound request (%s); update docs/modes.md if the scope narrowed", why)
	}

	glued := "python3 - <<E\n" + body + "E && " + rest
	ok, why := StewardScope(Request{Tool: "Bash", Command: glued, Worktree: wt, Cwd: wt})
	if ok {
		t.Fatal("StewardScope judged a command whose heredoc terminator is glued to the next command")
	}
	// The terminator line is not exactly E, so the body runs to the end of the
	// command: everything after the operator's line is the heredoc body.
	want := fmt.Sprintf("segment 0 (python3 - <<E [heredoc %d bytes]): the command cannot be fully parsed", len(glued)-len("python3 - <<E\n"))
	if why != want {
		t.Fatalf("StewardScope reason = %q, want exactly %q", why, want)
	}
}
