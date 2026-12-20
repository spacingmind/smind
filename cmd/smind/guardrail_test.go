package main

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func TestGuardrailCLI_ArgumentErrors(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		args []string
		want string
	}{
		{nil, "usage:"},
		{[]string{"show"}, "give --workspace or --profile"},
		{[]string{"show", "--workspace", "1", "--profile", "2"}, "give --workspace or --profile"},
		{[]string{"set", "--workspace", "1"}, "give --prompts, --tool-results or --detectors"},
		{[]string{"hits"}, "--workspace is required"},
		{[]string{"allow"}, "want one id"},
		{[]string{"revoke", "x"}, "invalid id"},
		{[]string{"nope"}, "unknown command"},
	} {
		var out, errb bytes.Buffer
		if code := runGuardrail(context.Background(), c.args, &out, &errb); code != 2 || !strings.Contains(errb.String(), c.want) {
			t.Errorf("%v: code %d stderr %q, want %q", c.args, code, errb.String(), c.want)
		}
	}
}

func TestGuardrailCLI_PrintsSettingAndHits(t *testing.T) {
	t.Parallel()
	var out, errb bytes.Buffer
	raw := []byte(`{"setting":{"config":{"prompts":"redact","toolResults":"off","detectors":["secrets","injection"]},"set":true,"updatedBy":"local"},"exceptions":[{"id":3,"kind":"api-key","hitId":9,"reason":"fixture","createdBy":"local"}]}`)
	if code := printGuardrail("show", raw, &out, &errb); code != 0 {
		t.Fatal(errb.String())
	}
	for _, w := range []string{"prompts: redact", "tool results: off", "detectors: secrets, injection", "set by local", "hit 9", "active"} {
		if !strings.Contains(out.String(), w) {
			t.Errorf("show output lacks %q:\n%s", w, out.String())
		}
	}
	out.Reset()
	if code := printGuardrail("hits", []byte(`{"hits":[]}`), &out, &errb); code != 0 || !strings.Contains(out.String(), "no guardrail hits") {
		t.Fatalf("hits: %q", out.String())
	}
}
