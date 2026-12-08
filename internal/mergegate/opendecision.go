package mergegate

import (
	"fmt"
	"regexp"
	"strings"
)

var openDecisionMarker = regexp.MustCompile(`(?i)\bOPEN DECISION\b`)

// OpenDecisionBlock reports whether prBody contains an OPEN DECISION marker
// that must block enqueue. The returned reason names the marker; ok means the
// body is clear.
func OpenDecisionBlock(prBody string) (reason string, blocked bool) {
	if !openDecisionMarker.MatchString(prBody) {
		return "", false
	}
	// A human resolution note unblocks: a line like "RESOLVED: ..." or
	// "DECISION RESOLVED" near the marker is treated as resolution.
	// The marker itself being removed is the normal unblock path (handled above).
	for _, line := range strings.Split(prBody, "\n") {
		trim := strings.TrimSpace(line)
		upper := strings.ToUpper(trim)
		if strings.HasPrefix(upper, "RESOLVED:") || strings.HasPrefix(upper, "DECISION RESOLVED") {
			return "", false
		}
	}
	return "PR body contains an OPEN DECISION marker; resolve or remove it before enqueue", true
}

// Enqueue validates that a PR is safe to enqueue into the merge queue.
// expectedHeadOid is the head SHA the validation passed on; it is required so
// the merge queue refuses to merge a different head.
func Enqueue(prBody, expectedHeadOid string) error {
	if strings.TrimSpace(expectedHeadOid) == "" {
		return fmt.Errorf("merge enqueue: expectedHeadOid is required")
	}
	if reason, blocked := OpenDecisionBlock(prBody); blocked {
		return fmt.Errorf("merge enqueue: %s", reason)
	}
	return nil
}
