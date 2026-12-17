package fasttools

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/spacingmind/smind/internal/testutil"
)

func editTools(t *testing.T, check func(string) error) (*Tools, string) {
	t.Helper()
	tools, root := newTools(t, nil)
	tools.SetEditCheck(check)
	write(t, root, "one.txt", "alpha\nbeta\n")
	write(t, root, "two.txt", "gamma gamma\n")
	return tools, root
}

func read(t *testing.T, root, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(root, rel))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// Every replacement applies, or none does: a later edit that does not match
// leaves the earlier files untouched.
func TestFastEdit_AllOrNothing(t *testing.T) {
	tools, root := editTools(t, func(string) error { return nil })
	res, err := tools.Edit(context.Background(), []Edit{
		{Path: "one.txt", OldText: "alpha", NewText: "ALPHA"},
		{Path: "two.txt", OldText: "missing", NewText: "x"},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Applied || !strings.Contains(res.Error, "not found") || read(t, root, "one.txt") != "alpha\nbeta\n" {
		t.Fatalf("res = %+v, one = %q", res, read(t, root, "one.txt"))
	}
	res, err = tools.Edit(context.Background(), []Edit{
		{Path: "one.txt", OldText: "alpha", NewText: "ALPHA"},
		{Path: "one.txt", OldText: "beta", NewText: "BETA"},
		{Path: "two.txt", OldText: "gamma", NewText: "G", ReplaceAll: true},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Applied || len(res.Files) != 2 || res.Files[1].Replacements != 2 {
		t.Fatalf("res = %+v", res)
	}
	if read(t, root, "one.txt") != "ALPHA\nBETA\n" || read(t, root, "two.txt") != "G G\n" {
		t.Fatalf("files = %q %q", read(t, root, "one.txt"), read(t, root, "two.txt"))
	}
}

// An oldText that appears more than once needs replaceAll.
func TestFastEdit_AmbiguousRefused(t *testing.T) {
	tools, root := editTools(t, func(string) error { return nil })
	res, _ := tools.Edit(context.Background(), []Edit{{Path: "two.txt", OldText: "gamma", NewText: "x"}}, nil)
	if res.Applied || !strings.Contains(res.Error, "2 times") || read(t, root, "two.txt") != "gamma gamma\n" {
		t.Fatalf("res = %+v", res)
	}
}

// Every path goes to the edit check before anything is written; one refused
// path refuses the call.
func TestFastEdit_PolicyCheckedPerPath(t *testing.T) {
	var asked []string
	tools, root := editTools(t, func(abs string) error {
		asked = append(asked, filepath.Base(abs))
		if filepath.Base(abs) == "two.txt" {
			return errors.New("refused by the permission policy")
		}
		return nil
	})
	res, _ := tools.Edit(context.Background(), []Edit{
		{Path: "one.txt", OldText: "alpha", NewText: "ALPHA"},
		{Path: "two.txt", OldText: "gamma", NewText: "G", ReplaceAll: true},
	}, nil)
	if res.Applied || !strings.Contains(res.Error, "refused") || read(t, root, "one.txt") != "alpha\nbeta\n" {
		t.Fatalf("res = %+v", res)
	}
	if strings.Join(asked, ",") != "one.txt,two.txt" {
		t.Fatalf("asked = %v", asked)
	}
}

// Paths outside the root, under .git, or with no edit check are refused.
func TestFastEdit_ScopeRefused(t *testing.T) {
	tools, root := editTools(t, func(string) error { return nil })
	write(t, root, ".git/config", "[core]\n")
	outside := filepath.Join(t.TempDir(), "out.txt")
	if err := os.WriteFile(outside, []byte("alpha"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"../out.txt", outside, ".git/config"} {
		res, _ := tools.Edit(context.Background(), []Edit{{Path: p, OldText: "a", NewText: "b"}}, nil)
		if res.Applied || res.Error == "" {
			t.Fatalf("%s: res = %+v", p, res)
		}
	}
	if b, _ := os.ReadFile(outside); string(b) != "alpha" {
		t.Fatal("an outside file was written")
	}
	tools.SetEditCheck(nil)
	res, _ := tools.Edit(context.Background(), []Edit{{Path: "one.txt", OldText: "alpha", NewText: "x"}}, nil)
	if res.Applied || !strings.Contains(res.Error, ErrNoEditCheck.Error()) {
		t.Fatalf("no check: res = %+v", res)
	}
}

// A verify that fails puts every file back; one that passes keeps the change.
func TestFastEdit_VerifyFailureRestores(t *testing.T) {
	testutil.Integration(t)
	if runtime.GOOS == "windows" {
		t.Skip("check commands run with sh")
	}
	tools, root := editTools(t, func(string) error { return nil })
	tools.SetCommandCheck(func(string) error { return nil })
	res, err := tools.Edit(context.Background(), []Edit{
		{Path: "one.txt", OldText: "alpha", NewText: "ALPHA"},
		{Path: "two.txt", OldText: "gamma", NewText: "G", ReplaceAll: true},
	}, &CheckCommand{Command: "grep -q ALPHA one.txt && exit 1"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Applied || !res.Restored || res.Verify == nil || res.Verify.Status != CheckFailed {
		t.Fatalf("res = %+v", res)
	}
	if read(t, root, "one.txt") != "alpha\nbeta\n" || read(t, root, "two.txt") != "gamma gamma\n" {
		t.Fatal("files were not restored")
	}
	res, _ = tools.Edit(context.Background(), []Edit{{Path: "one.txt", OldText: "alpha", NewText: "ALPHA"}}, &CheckCommand{Command: "grep -q ALPHA one.txt"})
	if !res.Applied || res.Verify.Status != CheckPassed || read(t, root, "one.txt") != "ALPHA\nbeta\n" {
		t.Fatalf("passing verify: res = %+v", res)
	}
}

// A verify the command check refuses refuses the edit before any write.
func TestFastEdit_VerifyRefusedWritesNothing(t *testing.T) {
	tools, root := editTools(t, func(string) error { return nil })
	tools.SetCommandCheck(func(string) error { return errors.New("not allowed") })
	res, _ := tools.Edit(context.Background(), []Edit{{Path: "one.txt", OldText: "alpha", NewText: "ALPHA"}}, &CheckCommand{Command: "make test"})
	if res.Applied || res.Restored || !strings.Contains(res.Error, "verify") || read(t, root, "one.txt") != "alpha\nbeta\n" {
		t.Fatalf("res = %+v", res)
	}
}

func TestFastEdit_Limits(t *testing.T) {
	tools, _ := editTools(t, func(string) error { return nil })
	if _, err := tools.Edit(context.Background(), nil, nil); err == nil {
		t.Fatal("no edits accepted")
	}
	if _, err := tools.Edit(context.Background(), make([]Edit, MaxEdits+1), nil); err == nil {
		t.Fatal("too many edits accepted")
	}
	res, _ := tools.Edit(context.Background(), []Edit{{Path: "one.txt", OldText: "", NewText: "x"}}, nil)
	if res.Applied || !strings.Contains(res.Error, "empty") {
		t.Fatalf("empty oldText: %+v", res)
	}
}
