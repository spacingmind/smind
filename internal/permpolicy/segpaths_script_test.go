package permpolicy

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func segPathsOf(t *testing.T, cmd, dir string) []string {
	t.Helper()
	p := SplitCommand(cmd)
	if len(p.Segments) != 1 {
		t.Fatalf("segments = %d for %q", len(p.Segments), cmd)
	}
	got, err := SegmentPaths(p.Segments[0], dir)
	if err != nil {
		t.Fatalf("%q: %v", cmd, err)
	}
	return got
}

func TestSegmentPaths_PerlScriptArgNotAPath(t *testing.T) {
	dir := segCanon(t, t.TempDir())
	want := []string{filepath.Join(dir, "file.go")}
	for _, cmd := range []string{
		"perl -0pi -e 's/a/b/' file.go",
		"perl -pi -e 's/a/b/' file.go",
		"perl -E 'say 1' file.go",
		"perl -e 's/a/b/;s/c/d/' file.go",
		"perl -i.bak -pe 's/a=b/c/' file.go",
		"/usr/bin/perl5.38 -pi -e s/x/y/ file.go",
		"perl -pe's/a=b/c/' file.go",
		"perl -0777 -ne 'print' file.go",
	} {
		if got := segPathsOf(t, cmd, dir); !reflect.DeepEqual(got, want) {
			t.Errorf("%q paths = %q, want %q", cmd, got, want)
		}
	}
	// With the cwd unknown the script no longer aborts the call; only the
	// relative file operand does, which is the correct escalation.
	p := SplitCommand("perl -0pi -e 's/old/new/' /abs/file.go")
	if got, err := SegmentPaths(p.Segments[0], ""); err != nil || len(got) != 1 {
		t.Errorf("unknown cwd: %q, %v", got, err)
	}
}

func TestSegmentPaths_SedScriptArgNotAPath(t *testing.T) {
	dir := segCanon(t, t.TempDir())
	want := []string{filepath.Join(dir, "file.go")}
	for _, cmd := range []string{
		"sed -i 's/a/b/' file.go",
		"sed -i '' 's/a/b/' file.go",
		"sed -i.bak 's/a/b/' file.go",
		"sed -n 5p file.go",
		"sed -e 's/a/b/' file.go",
		"sed -ne 's/a/b/p' file.go",
		"sed -e s/a/b/ -e s/c/d/ file.go",
		"sed --expression 's/a/b/' file.go",
		"sed --expression=s/a=b/c/ file.go",
		"gsed -E 's/(a)/\\1/' file.go",
	} {
		if got := segPathsOf(t, cmd, dir); !reflect.DeepEqual(got, want) {
			t.Errorf("%q paths = %q, want %q", cmd, got, want)
		}
	}
}

func TestSegmentPaths_SedScriptFileIsAPath(t *testing.T) {
	dir := segCanon(t, t.TempDir())
	for cmd, want := range map[string][]string{
		"sed -f fix.sed file.go":     {"fix.sed", "file.go"},
		"sed --file=fix.sed file.go": {"fix.sed", "file.go"},
		"sed --file fix.sed file.go": {"fix.sed", "file.go"},
		"sed -ffix.sed file.go":      {"fix.sed", "file.go"},
		"sed -n -f /abs/x.sed a.go":  {"/abs/x.sed", "a.go"},
	} {
		var w []string
		for _, x := range want {
			if !filepath.IsAbs(x) {
				x = filepath.Join(dir, x)
			}
			w = append(w, x)
		}
		got := segPathsOf(t, cmd, dir)
		// -ffile is appended after the other words; compare as sets.
		if len(got) != len(w) {
			t.Errorf("%q paths = %q, want %q", cmd, got, w)
			continue
		}
		for _, x := range w {
			if !containsWord(got, x) {
				t.Errorf("%q paths = %q, missing %q", cmd, got, x)
			}
		}
	}
}

func TestPolicy_PerlInWorktreeFile_Allowed_OutsideFile_Asks(t *testing.T) {
	t.Parallel()
	pol := mustLoad(t,
		bashRule("perl-edit", ActionAllow, "perl", ""),
		bashRule("sed-edit", ActionAllow, "sed", ""),
	)
	req := dReq(t, "")
	if err := os.WriteFile(filepath.Join(req.Worktree, "file.go"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "rc")
	for cmd, want := range map[string]Action{
		"perl -0pi -e 's/a/b/' file.go":            ActionAllow,
		"sed -i 's/a/b/' file.go":                  ActionAllow,
		"perl -0pi -e 's/a/b/' " + outside:         ActionAsk,
		"sed -i 's/a/b/' " + outside:               ActionAsk,
		"perl -0pi -e 's/a/b/' ../escape.go":       ActionAsk,
		"perl -0pi -e 's/a/b/' ~/.zshrc":           ActionAsk,
		"sed -i 's/a/b/' /etc/hosts":               ActionAsk,
		"sed -f " + outside + " file.go":           ActionAsk, // script file outside
		"perl -0pi -e 's/a/b/' file.go " + outside: ActionAsk,
	} {
		r := req
		r.Command = cmd
		d := Decide(r, pol)
		// The floor may deny what the rule would only ask about; both stop it.
		if (want == ActionAllow) != (d.Action == ActionAllow) {
			t.Errorf("%q = %s (%q floor %q), want %s", cmd, d.Action, d.Reasons, d.FloorID, want)
		}
	}
}

func TestPolicy_UnknownCwd_ScriptArg_NoResolveError(t *testing.T) {
	t.Parallel()
	pol := mustLoad(t, bashRule("perl-edit", ActionAllow, "perl", ""))
	req := dReq(t, "perl -0pi -e 's/old/new/' /abs/outside/file.go")
	req.Cwd = ""
	d := Decide(req, pol)
	for _, r := range d.Reasons {
		if strings.HasPrefix(r, "cannot resolve path") {
			t.Fatalf("script arg aborted resolution: %q", d.Reasons)
		}
	}
	if d.Action == ActionAllow {
		t.Fatalf("outside file allowed: %+v", d)
	}
	// The script is not a path even when it is the only candidate.
	if got, err := SegmentPaths(SplitCommand("perl -e 's/a/b/'").Segments[0], ""); err != nil || len(got) != 0 {
		t.Fatalf("paths = %q err = %v", got, err)
	}
}
