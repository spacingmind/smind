package profiles

import (
	"fmt"
	"strings"
)

// This file is the Lead-to-Peer brief template (#1281): the downward counterpart of the
// structured handoff. A seat whose profile sets Brief == BriefRequired refuses an
// agent-sent first prompt that lacks a required section, and the refusal names the
// section. A missing stop condition is only a warning: it is the one section a short,
// well-scoped task can honestly leave out.

// BriefRequired is the value of a profile's Brief setting that turns the check on.
const BriefRequired = "required"

// briefField is one section of the template.
type briefField struct {
	Name     string // shown in refusals and warnings
	Required bool   // false: a missing section only warns
}

// BriefFields is the template, in order.
var BriefFields = []briefField{
	{"goal", true},
	{"constraints", true},
	{"files", true},
	{"commands", true},
	{"out of scope", true},
	{"stop condition", false},
}

// BriefTemplate is the text a Lead can paste and fill in.
const BriefTemplate = `Goal: <the one outcome this brief asks for>
Constraints: <what must hold: no push, size, style, decisions already made>
Files: <the exact files to read and change>
Commands: <the exact test and proof commands to run>
Out of scope: <what the Peer must not touch>
Stop condition: <when to stop and report, e.g. tests green, or two failed attempts>`

// BriefCheck is the result of CheckBrief.
type BriefCheck struct {
	// Missing names the required sections the brief lacks.
	Missing []string
	// Warnings are advisory notes (a missing stop condition).
	Warnings []string
}

// Err is the refusal for a failed check, or nil.
func (c BriefCheck) Err() error {
	if len(c.Missing) == 0 {
		return nil
	}
	return fmt.Errorf("brief is missing %s: this seat requires a brief with goal, constraints, files, commands, out of scope and stop condition (a \"Name: text\" line or a \"## Name\" heading per section)", strings.Join(c.Missing, ", "))
}

// CheckBrief checks prompt against the template. A section is present when a line starts
// with its name (after optional heading marks, bullets or bold) followed by a colon and
// text, or alone on the line with text on a following line.
func CheckBrief(prompt string) BriefCheck {
	have := briefSections(prompt)
	var c BriefCheck
	for _, f := range BriefFields {
		if have[f.Name] {
			continue
		}
		if f.Required {
			c.Missing = append(c.Missing, f.Name)
		} else {
			c.Warnings = append(c.Warnings, fmt.Sprintf("brief has no %s: the peer may not know when to stop", f.Name))
		}
	}
	return c
}

// briefSections returns the template sections that have a non-empty body.
func briefSections(prompt string) map[string]bool {
	lines := strings.Split(prompt, "\n")
	out := map[string]bool{}
	for i, line := range lines {
		name, rest, ok := briefLabel(line)
		if !ok {
			continue
		}
		if strings.TrimSpace(rest) != "" {
			out[name] = true
			continue
		}
		// Heading form: the body is the next non-empty line unless that is another label.
		for _, next := range lines[i+1:] {
			if strings.TrimSpace(next) == "" {
				continue
			}
			if _, _, isLabel := briefLabel(next); !isLabel {
				out[name] = true
			}
			break
		}
	}
	return out
}

// briefLabel parses "## Goal", "- **Goal:** text" or "Goal: text".
func briefLabel(line string) (name, rest string, ok bool) {
	s := strings.TrimLeft(line, " \t#-*>_")
	lower := strings.ToLower(s)
	for _, f := range BriefFields {
		if !strings.HasPrefix(lower, f.Name) {
			continue
		}
		tail := s[len(f.Name):]
		tail = strings.TrimLeft(tail, "*_ \t")
		switch {
		case tail == "":
			return f.Name, "", true
		case tail[0] == ':':
			return f.Name, strings.TrimLeft(tail[1:], "*_ \t"), true
		}
	}
	return "", "", false
}
