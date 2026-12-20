package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func lintJSON(issues ...[3]string) string {
	var parts []string
	for _, i := range issues {
		parts = append(parts, `{"FromLinter":"`+i[1]+`","Text":"`+i[2]+`","Pos":{"Filename":"`+i[0]+`","Line":3}}`)
	}
	return `{"Issues":[` + strings.Join(parts, ",") + `]}`
}

func ratchet(t *testing.T, baseline, report string) (int, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "baseline.txt")
	if err := os.WriteFile(path, []byte(baseline), 0o644); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	code, err := run(strings.NewReader(report), &out, path, false)
	if err != nil {
		t.Fatal(err)
	}
	return code, out.String()
}

func baselineOf(t *testing.T, report string) string {
	t.Helper()
	found, err := parseReport(strings.NewReader(report))
	if err != nil {
		t.Fatal(err)
	}
	return formatBaseline(found)
}

var (
	unusedF = [3]string{"a/x.go", "unused", "func f is unused"}
	errG    = [3]string{"b/y.go", "errcheck", "Error return value is not checked"}
)

// A finding the baseline lists passes, also twice when it is listed twice.
func TestRatchet_BaselinedPasses(t *testing.T) {
	report := lintJSON(unusedF, errG, errG)
	if code, out := ratchet(t, baselineOf(t, report), report); code != 0 {
		t.Fatalf("code %d: %s", code, out)
	}
}

// A seeded unused function fails; removing it passes again.
func TestRatchet_NewFindingFails(t *testing.T) {
	base := baselineOf(t, lintJSON(errG))
	code, out := ratchet(t, base, lintJSON(errG, unusedF))
	if code != 1 || !strings.Contains(out, "new finding: a/x.go:3") {
		t.Fatalf("code %d: %s", code, out)
	}
	// One more of a baselined key is new too.
	if code, out := ratchet(t, base, lintJSON(errG, errG)); code != 1 {
		t.Fatalf("second errcheck: code %d: %s", code, out)
	}
	if code, out := ratchet(t, base, lintJSON(errG)); code != 0 {
		t.Fatalf("after removal: code %d: %s", code, out)
	}
}

// A fixed baselined finding that is still listed fails until the baseline
// shrinks.
func TestRatchet_FixedButListedFails(t *testing.T) {
	base := baselineOf(t, lintJSON(errG, unusedF))
	code, out := ratchet(t, base, lintJSON(errG))
	if code != 1 || !strings.Contains(out, "fixed but still in the baseline") || !strings.Contains(out, "func f is unused") {
		t.Fatalf("code %d: %s", code, out)
	}
	if code, out := ratchet(t, baselineOf(t, lintJSON(errG)), lintJSON(errG)); code != 0 {
		t.Fatalf("shrunk: code %d: %s", code, out)
	}
}

// The line number is not part of the key, so moving a finding does not churn.
func TestRatchet_LineMovesDoNotChurn(t *testing.T) {
	base := baselineOf(t, lintJSON(errG))
	moved := strings.Replace(lintJSON(errG), `"Line":3`, `"Line":40`, 1)
	if code, out := ratchet(t, base, moved); code != 0 {
		t.Fatalf("code %d: %s", code, out)
	}
}

// The repo's own baseline parses.
func TestRatchet_RepoBaselineParses(t *testing.T) {
	f, err := os.Open(filepath.Join("..", "..", ".golangci-baseline.txt"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := parseBaseline(f); err != nil {
		t.Fatal(err)
	}
}
