package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode"
)

// permissionDetail mirrors internal/taskrunner.PermissionDetail's wire JSON,
// the optional `detail` on a permission_request. Typed fields only: the MCP
// SDK infers a bad schema for json.RawMessage (see mcpRunEvent).
type permissionDetail struct {
	// Heredocs lists the heredoc bodies elided from Command.
	Heredocs []struct {
		Index int `json:"index"`
		Bytes int `json:"bytes"`
	} `json:"heredocs,omitempty"`
	Kind             string `json:"kind"`
	Path             string `json:"path,omitempty"`
	NewBytes         int    `json:"newBytes,omitempty"`
	NewLines         int    `json:"newLines,omitempty"`
	ExistingBytes    int    `json:"existingBytes,omitempty"`
	ExistingLines    int    `json:"existingLines,omitempty"`
	ReplacesExisting bool   `json:"replacesExisting,omitempty"`
	OutsideWorktree  bool   `json:"outsideWorktree,omitempty"`
	LargeShrink      bool   `json:"largeShrink,omitempty"`
	Preview          string `json:"preview,omitempty"`
	Diff             string `json:"diff,omitempty"`
	Command          string `json:"command,omitempty"`
	Truncated        bool   `json:"truncated,omitempty"`
	Redacted         bool   `json:"redacted,omitempty"`
	// Policy is the policy engine's (or the Steward's) footprint on the
	// request: the rule id, its why, and the action. A skipped Steward Mode ask
	// carries RuleID "steward-skip" and the reason it came to the Human (#1349).
	// It is decoded by UnmarshalJSON but kept out of the JSON schema: the MCP
	// tools/list payload is size-capped and no MCP client needs this field.
	Policy *permissionPolicy `json:"-"`
}

// permissionPolicy mirrors internal/taskrunner.PolicyInfo's wire JSON.
type permissionPolicy struct {
	RuleID string `json:"ruleId,omitempty"`
	Why    string `json:"why,omitempty"`
	Action string `json:"action,omitempty"`
}

// UnmarshalJSON decodes the wire detail, including the policy footprint that
// the struct keeps out of the schema (Policy is json:"-" so the size-capped
// MCP tools/list payload does not grow; only the CLI renders it).
func (d *permissionDetail) UnmarshalJSON(b []byte) error {
	type plain permissionDetail
	var p plain
	if err := json.Unmarshal(b, &p); err != nil {
		return err
	}
	var extra struct {
		Policy *permissionPolicy `json:"policy,omitempty"`
	}
	if err := json.Unmarshal(b, &extra); err != nil {
		return err
	}
	*d = permissionDetail(p)
	d.Policy = extra.Policy
	return nil
}

const (
	detailMaxBodyLines    = 40
	detailMaxCommandLines = 10
)

// sanitizeForTerminal drops control characters (ESC, CR, BEL, C1, ...) except
// \n and \t, so agent-controlled text cannot move the cursor or inject ANSI.
func sanitizeForTerminal(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' {
			return r
		}
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
}

// terminalLine makes agent- or PR-derived text safe to print on one line: tabs
// and line breaks become spaces, so a value cannot forge another output line,
// and sanitizeForTerminal drops the rest.
func terminalLine(s string) string {
	return sanitizeForTerminal(strings.NewReplacer("\n", " ", "\r", " ", "\t", " ").Replace(s))
}

func formatKB(n int) string { return fmt.Sprintf("%.1f KB", float64(n)/1024) }

// renderPermissionDetail formats d as indented lines for a permission request.
func renderPermissionDetail(d *permissionDetail) string {
	if d == nil {
		return ""
	}
	var b strings.Builder
	if d.Path != "" {
		fmt.Fprintf(&b, "  path: %s\n", sanitizeForTerminal(d.Path))
	}
	if d.Kind == "execute" {
		lines := strings.Split(strings.TrimRight(sanitizeForTerminal(d.Command), "\n"), "\n")
		if len(lines) > detailMaxCommandLines {
			lines = lines[:detailMaxCommandLines]
			lines = append(lines, "...")
		}
		if d.Command != "" {
			fmt.Fprintf(&b, "  command: %s\n", strings.Join(lines, "\n    "))
		}
	}
	switch {
	case d.Redacted && d.ReplacesExisting && d.ExistingBytes == 0 && d.ExistingLines == 0:
		// Existing stats are deliberately withheld (the zero values below
		// are "absent", not "empty"): never print a made-up "0 -> N".
		fmt.Fprintf(&b, "  replaces existing file with %d lines, %s\n", d.NewLines, formatKB(d.NewBytes))
	case d.ExistingBytes > 0 || d.ExistingLines > 0 || d.ReplacesExisting:
		fmt.Fprintf(&b, "  %d -> %d lines, %s -> %s\n", d.ExistingLines, d.NewLines, formatKB(d.ExistingBytes), formatKB(d.NewBytes))
	case d.NewLines > 0 || d.NewBytes > 0:
		fmt.Fprintf(&b, "  new file, %d lines, %s\n", d.NewLines, formatKB(d.NewBytes))
	}
	if d.ReplacesExisting {
		b.WriteString("  WARNING: replaces an existing file\n")
	}
	if d.LargeShrink {
		fmt.Fprintf(&b, "  DANGER: overwrites %d lines with %d -- most of the file will be lost\n", d.ExistingLines, d.NewLines)
	}
	if d.OutsideWorktree {
		b.WriteString("  WARNING: outside the task folder\n")
	}
	if d.Redacted {
		b.WriteString("  existing contents hidden (restricted path)\n")
	}
	if d.Policy != nil && d.Policy.Why != "" {
		rule := d.Policy.RuleID
		if rule != "" {
			rule += ": "
		}
		fmt.Fprintf(&b, "  policy: %s%s\n", sanitizeForTerminal(rule), sanitizeForTerminal(d.Policy.Why))
	}
	body := d.Diff
	if body == "" {
		body = d.Preview
	}
	if body = strings.TrimRight(sanitizeForTerminal(body), "\n"); body != "" {
		lines := strings.Split(body, "\n")
		more := 0
		if len(lines) > detailMaxBodyLines {
			more = len(lines) - detailMaxBodyLines
			lines = lines[:detailMaxBodyLines]
		}
		for _, l := range lines {
			fmt.Fprintf(&b, "    %s\n", l)
		}
		if more > 0 {
			fmt.Fprintf(&b, "    ... (%d more lines; see smind task logs)\n", more)
		}
	}
	if d.Truncated {
		b.WriteString("    (truncated)\n")
	}
	return b.String()
}

// stopNote explains a stop reason a human or driver could mistake for a
// clean finish: the run state stays done, but the work may be incomplete.
func stopNote(stopReason string) string {
	switch stopReason {
	case "max_turn_requests":
		return `The agent hit its turn limit before finishing, so the work may be incomplete. Send a follow-up prompt such as "continue" to resume.`
	case "max_tokens":
		return "The agent hit its output token limit; the last answer may be cut off."
	case "budget_exceeded":
		return "The run hit its budget limit, so the work may be incomplete. Raise the budget if needed, then send a follow-up prompt such as \"continue\" to resume."
	case "refusal":
		return "The agent refused the request."
	default:
		return ""
	}
}

// renderDone is the "run finished" line, followed by the stop note when the
// stop reason has one.
func renderDone(runID, stopReason string) string {
	out := fmt.Sprintf("run %s finished: %s\n", runID, stopReason)
	if note := stopNote(stopReason); note != "" {
		out += note + "\n"
	}
	return out
}
