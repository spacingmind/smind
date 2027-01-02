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

// "all" never lifts a protection: those sets are turned on by name, and the
// list says which they are.
func TestTools_EnableAllLeavesProtections(t *testing.T) {
	t.Setenv("SMIND_HOME", t.TempDir())
	run := func(args ...string) string {
		var out, errb bytes.Buffer
		if code := runTools(args, &out, &errb); code != 0 {
			t.Fatalf("smind tools %v = %d %q", args, code, errb.String())
		}
		return out.String()
	}
	// state returns the ids that are on, and those that lift a protection.
	state := func() (on, loosens []string) {
		var r toolSetsReply
		if err := json.Unmarshal([]byte(run("ls", "--json")), &r); err != nil {
			t.Fatal(err)
		}
		for _, s := range r.Sets {
			if s.Enabled {
				on = append(on, s.ID)
			}
			if s.Loosens {
				loosens = append(loosens, s.ID)
			}
		}
		return on, loosens
	}
	guards := []string{"full-auto", "any-workspace", "auto-continue", "permission-answers", "workspaces", "terminals"}

	if out := run("enable", "all"); !strings.Contains(out, "Not turned on, because each lifts a protection: full-auto, any-workspace, auto-continue, permission-answers, workspaces, terminals.") {
		t.Errorf("enable all = %q, want it to say what it left off", out)
	}
	on, loosens := state()
	if !slices.Equal(loosens, guards) {
		t.Errorf("loosens = %v, want %v", loosens, guards)
	}
	if len(on) != len(toolsets.All())-len(guards) || slices.ContainsFunc(on, func(id string) bool { return slices.Contains(guards, id) }) {
		t.Errorf("on after enable all = %v, want every set but %v", on, guards)
	}

	run("enable", "all", "full-auto")
	if on, _ := state(); !slices.Contains(on, "full-auto") || slices.Contains(on, "any-workspace") {
		t.Errorf("on after enable all full-auto = %v, want full-auto and not any-workspace", on)
	}
	if out := run("ls"); strings.Count(out, "Lifts a protection.") != len(guards) {
		t.Errorf("ls = %q, want %d sets marked as lifting a protection", out, len(guards))
	}
	run("disable", "all")
	if on, _ := state(); len(on) != 0 {
		t.Errorf("on after disable all = %v, want none", on)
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
	for _, text := range []string{"Full auto is on", "Auto-continue is on"} {
		if strings.Contains(guide, text) || !strings.Contains(mcpInstructions, text) {
			t.Errorf("%q must be in the guide only while its set is on", text)
		}
	}
}
