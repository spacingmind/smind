package main

import (
	"strings"
	"testing"
)

func TestTaskAttach_UnknownFlagNamed(t *testing.T) {
	code, _, stderr := sendCaptured(t, []string{"task", "attach", "--bogus"})
	if code != 2 {
		t.Fatalf("exit=%d want 2 stderr=%q", code, stderr)
	}
	if !strings.Contains(stderr, "bogus") || !strings.Contains(stderr, "unknown flag") {
		t.Fatalf("stderr should name the unknown flag, got %q", stderr)
	}
}
