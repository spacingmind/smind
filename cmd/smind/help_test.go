package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestShortHelp(t *testing.T) {
	var short, full bytes.Buffer
	printUsage(&full)
	for _, args := range [][]string{{"help"}, {"--help"}} {
		out := captureStdout(t, func() { run(args) })
		if n := strings.Count(out, "\n"); n > 30 {
			t.Errorf("smind %s printed %d lines, want at most 30", args[0], n)
		}
		if !strings.Contains(out, "smind help --all") {
			t.Errorf("smind %s does not name `help --all`: %q", args[0], out)
		}
		short.Reset()
		short.WriteString(out)
	}
	if out := captureStdout(t, func() { run([]string{"help", "--all"}) }); out != full.String() {
		t.Error("smind help --all did not print the full text")
	}
	for _, m := range helpLineRe.FindAllStringSubmatch(short.String(), -1) {
		words := strings.Fields(m[1])
		// The command and its subcommand; later words are arguments.
		cmd := "smind " + strings.Join(words[:min(len(words), 2)], " ")
		if !strings.Contains(full.String(), "  "+cmd) {
			t.Errorf("short help lists %q, which the full help does not", cmd)
		}
	}
}
