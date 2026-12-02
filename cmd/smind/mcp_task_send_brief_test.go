package main

import (
	"strings"
	"testing"
)

// TestRenderBrief renders the fixed template (#1068, R8): every named
// section appears in order, the write scope joins as a comma list, an
// omitted section is skipped rather than emitted empty, and a too-long
// field is cut rather than blowing up the prompt.
func TestRenderBrief(t *testing.T) {
	t.Parallel()
	got := renderBrief(&taskSendBrief{
		Outcome:    "own the store limits",
		WriteScope: []string{"internal/store", "internal/runs"},
		Invariants: "keep the five statuses",
		Acceptance: "the named tests pass",
		Checks:     "task test",
		ReopenWhen: "a named test fails",
	})
	for _, want := range []string{
		"[brief]",
		"Outcome: own the store limits",
		"Write scope: internal/store, internal/runs",
		"Invariants: keep the five statuses",
		"Acceptance: the named tests pass",
		"Checks: task test",
		"Reopen when: a named test fails",
		"[end brief]",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("rendered brief is missing %q:\n%s", want, got)
		}
	}
	if i := strings.Index(got, "Outcome:"); i > strings.Index(got, "Write scope:") {
		t.Error("Outcome must lead the brief template")
	}

	// An empty brief renders nothing at all.
	if got := renderBrief(nil); got != "" {
		t.Fatalf("renderBrief(nil) = %q, want empty", got)
	}

	// A sparse brief skips its empty sections instead of padding them.
	got = renderBrief(&taskSendBrief{Outcome: "one thing"})
	if strings.Contains(got, "Write scope:") || strings.Contains(got, "Invariants:") {
		t.Fatalf("a sparse brief padded its empty sections: %q", got)
	}

	// A runaway field is cut to the cap, marked with an ellipsis.
	long := strings.Repeat("x", briefFieldCap+100)
	got = renderBrief(&taskSendBrief{Outcome: long})
	if len([]rune(got)) > briefFieldCap+2*len("[brief]\nOutcome: [end brief]\n\n") {
		t.Fatalf("a runaway brief field was not capped: %d runes", len([]rune(got)))
	}
	if !strings.Contains(got, "…") {
		t.Error("a cut brief field is not marked with an ellipsis")
	}
}
