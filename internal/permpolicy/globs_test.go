package permpolicy

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func globFile(t *testing.T, root, name string) string {
	t.Helper()
	p := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("x\n"), 0600); err != nil {
		t.Fatal(err)
	}
	r, err := ResolvePath(p, "")
	if err != nil {
		t.Fatal(err)
	}
	return r
}
func globPolicy(t *testing.T, name string) *Policy {
	t.Helper()
	return mustLoad(t, globRule(name))
}

func globRule(name string) string {
	return "- id: lv-" + name + "\n  action: allow\n  why: inspection\n  match:\n    tool: Bash\n    command:\n      argv0: " + name + "\n    paths:\n      within: [\"{worktree}\"]"
}

func TestPolicy_GlobReadOnly_InsideWorktree_Allowed(t *testing.T) {
	for _, name := range []string{"grep", "rg", "ls", "cat", "head", "tail", "wc", "find"} {
		t.Run(name, func(t *testing.T) {
			prefix := name
			if name == "grep" {
				prefix += " -rn x"
			}
			if name == "rg" {
				prefix += " -n x"
			}
			req := dReq(t, prefix+" (removed 2026-12-09, see git history)*.contract.md")
			a := globFile(t, req.Worktree, "(removed 2026-12-09, see git history)")
			b := globFile(t, req.Worktree, "(removed 2026-12-09, see git history)")
			d := Decide(req, globPolicy(t, name))
			wantAction(t, d, ActionAllow)
			for _, p := range []string{a, b} {
				if !slices.Contains(d.Paths, p) {
					t.Errorf("audit paths %v missing %s", d.Paths, p)
				}
			}
		})
	}
}

func TestPolicy_GlobReadOnly_OutsideWorktree_Asks(t *testing.T) {
	req := dReq(t, "")
	outside := t.TempDir()
	globFile(t, outside, "secrets")
	globFile(t, req.Worktree, "safe.txt")
	if err := os.Symlink(outside, filepath.Join(req.Worktree, "escape")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "secrets"), filepath.Join(req.Worktree, "escape.txt")); err != nil {
		t.Fatal(err)
	}
	for _, pattern := range []string{"../*/secrets", "~/*", filepath.Join(outside, "*"), "escape/*", "*.txt", "escape/../*.txt", "missing/*.go", "[bad", "**/*.go"} {
		t.Run(pattern, func(t *testing.T) {
			req.Command = "cat " + pattern
			wantAction(t, Decide(req, globPolicy(t, "cat")), ActionAsk)
			if ok, why := StewardScope(req); ok {
				t.Fatalf("Steward allowed escape %s: %s", pattern, why)
			}
		})
	}
}

func TestPolicy_GlobReadOnly_FloorsStillApply(t *testing.T) {
	req := dReq(t, "")
	globFile(t, req.Home, ".smind/secret")
	for _, cmd := range []string{"cat ~/.smind/*", "cat " + filepath.Join(req.Home, ".smind", "*")} {
		req.Command = cmd
		wantAction(t, Decide(req, globPolicy(t, "cat")), ActionDeny)
	}
	globFile(t, req.Worktree, "credentials.pem")
	req.Command = "cat *.pem"
	wantAction(t, Decide(req, globPolicy(t, "cat")), ActionDeny)
	if ok, _ := StewardScope(req); ok {
		t.Fatal("Steward allowed secret glob")
	}
}

func TestPolicy_GlobFlagValue_NotDynamic(t *testing.T) {
	for _, cmd := range []string{"grep -rn x --include=*.go --exclude=*.md .", "rg -g '*.go' -e 'x/y' .", "grep --include '*.go' --exclude '*.md' x .", "rg --glob=*.go x .", "grep --include=~/.smind/* x ."} {
		t.Run(cmd, func(t *testing.T) {
			req := dReq(t, cmd)
			name := SplitCommand(cmd).Segments[0].Argv[0]
			d := Decide(req, globPolicy(t, name))
			wantAction(t, d, ActionAllow)
			if ok, why := StewardScope(req); !ok {
				t.Fatal(why)
			}
			for _, p := range d.Paths {
				if strings.Contains(p, "/x/y") || slices.Contains([]string{"*.go", "*.md"}, filepath.Base(p)) {
					t.Fatalf("pattern counted as path: %s", p)
				}
			}
		})
	}
}

func TestPolicy_GlobWriteCommand_StillDynamic(t *testing.T) {
	for _, cmd := range []string{"rm *.txt", "mv *.txt dest", "sed -i s/a/b/ *.txt", "find *.txt -exec echo x ;", "find *.txt -delete", "find *.txt -fprint out", "cat $FILES *.txt", "cat $(echo x) *.txt", "cat {a,b}*.txt", "env cat *.txt", "cat *.txt > out", "X=y cat *.txt"} {
		t.Run(cmd, func(t *testing.T) {
			req := dReq(t, cmd)
			globFile(t, req.Worktree, "a.txt")
			name := SplitCommand(cmd).Segments[0].Argv[0]
			if name == "env" {
				name = "cat"
			}
			d := Decide(req, globPolicy(t, name))
			if d.Action == ActionAllow {
				t.Fatalf("allowed %s", cmd)
			}
			if ok, why := StewardScope(req); ok {
				t.Fatalf("Steward allowed %s: %s", cmd, why)
			}
		})
	}
}

func TestStewardScope_GlobReadOnly_InScope(t *testing.T) {
	req := dReq(t, "cd src && grep -rn x *.go")
	globFile(t, req.Worktree, "src/a.go")
	if ok, why := StewardScope(req); !ok {
		t.Fatal(why)
	}
	req.Command = "grep -rn x src/*.go"
	wantAction(t, Decide(req, globPolicy(t, "grep")), ActionAllow)
}

func TestPolicy_GitCommitMessageWithSlash_NotAPath(t *testing.T) {
	for _, flags := range []string{"-m 'fix(web): x/y'", "--message='fix(web): x/y'", "-m'fix(web): x/y' -m 'more a/b'"} {
		req := dReq(t, "git commit "+flags)
		d := Decide(req, globPolicy(t, "git"))
		wantAction(t, d, ActionAllow)
		for _, p := range d.Paths {
			if filepath.Base(p) == "y" || filepath.Base(p) == "b" {
				t.Fatalf("message is a path: %v", d.Paths)
			}
		}
		if ok, why := StewardScope(req); !ok {
			t.Fatal(why)
		}
	}
}

func TestPolicy_GlobReadOnly_LiteralAndOptionEscapesRefused(t *testing.T) {
	req := dReq(t, "")
	outside := globFile(t, t.TempDir(), "outside.txt")
	if err := os.Symlink(outside, filepath.Join(req.Worktree, "*.txt")); err != nil {
		t.Fatal(err)
	}
	for _, cmd := range []string{"cat '*.txt'", `cat \*.txt`} {
		req.Command = cmd
		wantAction(t, Decide(req, globPolicy(t, "cat")), ActionAsk)
		if ok, _ := StewardScope(req); ok {
			t.Fatalf("Steward allowed literal symlink: %s", cmd)
		}
	}
	req = dReq(t, "cat *.txt")
	globFile(t, req.Worktree, "-option.txt")
	wantAction(t, Decide(req, globPolicy(t, "cat")), ActionAsk)
	req = dReq(t, "grep -e *.go .")
	globFile(t, req.Worktree, "a.go")
	if err := os.Symlink(outside, filepath.Join(req.Worktree, "b.go")); err != nil {
		t.Fatal(err)
	}
	wantAction(t, Decide(req, globPolicy(t, "grep")), ActionAsk)
}

func TestPolicy_GlobReadOnly_AbsoluteInsideAndMultipleGlobs(t *testing.T) {
	req := dReq(t, "")
	a := globFile(t, req.Worktree, "a.go")
	b := globFile(t, req.Worktree, "b.md")
	req.Command = "cat " + filepath.Join(req.Worktree, "*.go") + " *.md"
	d := Decide(req, globPolicy(t, "cat"))
	wantAction(t, d, ActionAllow)
	if !slices.Equal(d.Paths, []string{a, b}) {
		t.Fatalf("paths = %v", d.Paths)
	}
}

// This tests expansion itself: the later paths.within gate must not be the
// only thing preventing traversal outside the worktree.
func TestPolicy_GlobReadOnly_ExpansionRefusesEscape(t *testing.T) {
	req := dReq(t, "")
	outside := t.TempDir()
	globFile(t, outside, "a.go")
	if err := os.Symlink(outside, filepath.Join(req.Worktree, "link")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "a.go"), filepath.Join(req.Worktree, "file.go")); err != nil {
		t.Fatal(err)
	}
	for _, pattern := range []string{"link/*.go", "*.go", "../*/*.go", filepath.Join(outside, "*.go")} {
		if paths, err := confinedGlob(req, pattern, req.Cwd); err == nil {
			t.Fatalf("expanded escape %q: %v", pattern, paths)
		}
	}
}

func TestPolicy_GlobReadOnly_CwdWithMetacharacters(t *testing.T) {
	req := dReq(t, "cat *.go")
	req.Cwd = filepath.Join(req.Worktree, "[src]")
	path := globFile(t, req.Cwd, "a.go")
	d := Decide(req, globPolicy(t, "cat"))
	wantAction(t, d, ActionAllow)
	if !slices.Contains(d.Paths, path) {
		t.Fatalf("missing path: %v", d.Paths)
	}
}

func TestPolicy_GlobReadOnly_AuditListsExpandedPaths(t *testing.T) {
	req := dReq(t, "grep -rn x docs/*.md")
	globFile(t, req.Worktree, "docs/a.md")
	engine, db, _ := newTestEngine(t, true, policyDoc(globRule("grep")))
	d, ok := engine.Evaluate(req)
	if !ok {
		t.Fatal("policy evaluation disabled")
	}
	wantAction(t, d, ActionAllow)
	rows := auditRows(t, db)
	// Audit redaction may replace high-entropy temporary path components.
	found := false
	if len(rows) == 1 {
		for _, p := range rows[0].Paths {
			if strings.HasSuffix(p, "/docs/a.md") {
				found = true
			}
		}
	}
	if !found {
		t.Fatalf("audit rows = %+v", rows)
	}
}

func TestPolicy_GlobReadOnly_HiddenNamesRequireDot(t *testing.T) {
	req := dReq(t, "cat *")
	globFile(t, req.Worktree, "visible.txt")
	globFile(t, req.Worktree, ".env")
	wantAction(t, Decide(req, globPolicy(t, "cat")), ActionAllow)
	req.Command = "cat .*"
	wantAction(t, Decide(req, globPolicy(t, "cat")), ActionDeny)
}

func TestPolicy_GlobReadOnly_ShellNegationCannotHideEscape(t *testing.T) {
	req := dReq(t, "cat [!z]*.go")
	globFile(t, req.Worktree, "z.go")
	outside := globFile(t, t.TempDir(), "a.go")
	if err := os.Symlink(outside, filepath.Join(req.Worktree, "a.go")); err != nil {
		t.Fatal(err)
	}
	wantAction(t, Decide(req, globPolicy(t, "cat")), ActionAsk)
	if _, err := confinedGlob(req, "[!z]*.go", req.Cwd); err == nil {
		t.Fatal("shell negation hid outside symlink")
	}
	for _, pattern := range []string{"[a-z]*.go", "[[:alpha:]]*.go"} {
		if _, err := confinedGlob(req, pattern, req.Cwd); err == nil {
			t.Fatalf("unsupported class expanded: %s", pattern)
		}
	}
}

func TestPolicy_GlobReadOnly_NamedHomeIsNotRelative(t *testing.T) {
	req := dReq(t, "cat ~root/*.go")
	globFile(t, req.Worktree, "~root/inside.go")
	wantAction(t, Decide(req, globPolicy(t, "cat")), ActionAsk)
	if ok, _ := StewardScope(req); ok {
		t.Fatal("Steward treated named home as relative")
	}
}

func TestPolicy_GlobFlagValue_SeparateLeadingDashStillConfined(t *testing.T) {
	req := dReq(t, "grep -e -* .")
	globFile(t, req.Worktree, "-gmatch")
	outside := globFile(t, t.TempDir(), "outside.go")
	if err := os.Symlink(outside, filepath.Join(req.Worktree, "-goutside")); err != nil {
		t.Fatal(err)
	}
	wantAction(t, Decide(req, globPolicy(t, "grep")), ActionAsk)
	if ok, _ := StewardScope(req); ok {
		t.Fatal("Steward skipped separate pattern expansion")
	}
}
