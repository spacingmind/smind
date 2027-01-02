package plugins

import (
	"path/filepath"
	"strings"
	"testing"
)

func enableTriagePack(t *testing.T) (*Manager, Info) {
	t.Helper()
	dir, err := filepath.Abs(filepath.Join("..", "..", "plugin-examples", "triage"))
	if err != nil {
		t.Fatal(err)
	}
	e := newEnv(t)
	e.m.version = "0.28.0"
	in := mustInstall(t, e, dir)
	if in.ID != "triage" {
		t.Fatalf("installed id = %q, want triage", in.ID)
	}
	if _, err := e.m.Enable(in.ID, in.Consent.Fingerprint); err != nil {
		t.Fatalf("enable: %v", err)
	}
	return e.m, in
}

func TestTriagePack_FixerSkill_RequiresFailingCommand(t *testing.T) {
	m, in := enableTriagePack(t)
	s := packSkill(t, m.loadedManifest(in), "fixer-loop")
	for _, w := range []string{
		"Run it and keep the failing output.",
		"Without a failing command, do not change any code",
		"Run the same command again",
		"Count every fix attempt that leaves the command failing. After two failed tries, stop.",
	} {
		if !strings.Contains(s, w) {
			t.Errorf("fixer-loop skill lacks %q", w)
		}
	}
}
