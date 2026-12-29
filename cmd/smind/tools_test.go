package main

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/spacingmind/smind/internal/toolsets"
)

func TestTools_EnableDisableAndList(t *testing.T) {
	t.Setenv("SMIND_HOME", t.TempDir())
	run := func(args ...string) (int, string, string) {
		var out, errb bytes.Buffer
		code := runTools(args, &out, &errb)
		return code, out.String(), errb.String()
	}
	if code, out, _ := run("enable", "goals", "memory"); code != 0 || !strings.Contains(out, "goals: on") {
		t.Fatalf("enable = %d %q", code, out)
	}
	if code, _, errs := run("enable", "nope"); code != 2 || !strings.Contains(errs, `no tool set "nope"`) {
		t.Fatalf("enable unknown = %d %q", code, errs)
	}
	if code, _, _ := run("disable", "memory"); code != 0 {
		t.Fatal("disable failed")
	}
	_, out, _ := run("ls", "--json")
	var r toolSetsReply
	if err := json.Unmarshal([]byte(out), &r); err != nil {
		t.Fatal(err)
	}
	var on []string
	for _, s := range r.Sets {
		if s.Enabled {
			on = append(on, s.ID)
		}
	}
	if !slices.Equal(on, []string{"goals"}) {
		t.Errorf("on = %v, want [goals]", on)
	}
}

// The default catalogue is small: no tool of an optional set, and the guide
// does not name one.
func TestMCPServer_OptionalToolsHiddenByDefault(t *testing.T) {
	off := func(string) bool { return false }
	guide := mcpInstructionsFor(off)
	for _, s := range toolsets.All() {
		for _, name := range s.Tools {
			if toolsets.ToolVisible(name, off) {
				t.Errorf("%s is visible with every set off", name)
			}
			if strings.Contains(guide, name) {
				t.Errorf("the default guide names %s", name)
			}
			if !strings.Contains(mcpInstructions, name) {
				t.Errorf("the full guide does not name %s", name)
			}
		}
	}
	if !strings.Contains(guide, "tools_list") {
		t.Error("the default guide does not point at tools_list")
	}
}
