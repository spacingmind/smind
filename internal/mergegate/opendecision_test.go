package mergegate

import (
	"strings"
	"testing"
)

func TestOpenDecision_BlocksEnqueue_NamesMarker(t *testing.T) {
	body := "## Summary\nFixes #1405\n\nOPEN DECISION: should we auto-enqueue?\n"
	err := Enqueue(body, "abc123")
	if err == nil {
		t.Fatal("Enqueue() error = nil, want refusal naming OPEN DECISION marker")
	}
	if !strings.Contains(err.Error(), "OPEN DECISION") {
		t.Fatalf("error = %q, want it to name the OPEN DECISION marker", err.Error())
	}
}

func TestOpenDecisionResolved_EnqueueAllowed(t *testing.T) {
	body := "## Summary\nFixes #1405\n\nOPEN DECISION: should we auto-enqueue?\nRESOLVED: keep manual enqueue\n"
	if err := Enqueue(body, "abc123"); err != nil {
		t.Fatalf("Enqueue() error = %v, want allowed after resolution note", err)
	}
}
