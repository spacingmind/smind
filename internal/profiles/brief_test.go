package profiles

import (
	"strings"
	"testing"
)

const fullBrief = `Goal: fix the bug
Constraints: no push
Files: a.go
Commands: go test ./...
Out of scope: docs
Stop condition: tests green`

func TestCheckBrief_FullTemplatePasses(t *testing.T) {
	t.Parallel()
	c := CheckBrief(fullBrief)
	if c.Err() != nil || len(c.Warnings) != 0 {
		t.Fatalf("CheckBrief(full) = %+v, want clean", c)
	}
	if c := CheckBrief(BriefTemplate); len(c.Missing) != 0 {
		t.Fatalf("the shipped template itself is missing %v", c.Missing)
	}
}

func TestCheckBrief_HeadingForm(t *testing.T) {
	t.Parallel()
	b := "## Goal\nx\n\n## Constraints\ny\n- **Files:** a.go\nCommands:\n  go test\n### Out of scope\nz\n## Stop condition\nwhen green"
	if c := CheckBrief(b); c.Err() != nil || len(c.Warnings) != 0 {
		t.Fatalf("CheckBrief(headings) = %+v, want clean", c)
	}
}

func TestCheckBrief_EmptySectionIsMissing(t *testing.T) {
	t.Parallel()
	c := CheckBrief("Goal:\nConstraints: x\nFiles: y\nCommands: z\nOut of scope: w")
	if strings.Join(c.Missing, ",") != "goal" {
		t.Fatalf("Missing = %v, want [goal] (a label followed by another label is empty)", c.Missing)
	}
}
