package plugins

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spacingmind/smind/internal/store"

	pluginexamples "github.com/spacingmind/smind/plugin-examples"
)

// builtinSub is the embedded engineering pack.
func builtinSub(t *testing.T) fs.FS {
	t.Helper()
	sub, err := pluginexamples.Sub(engineeringPackID)
	if err != nil {
		t.Fatal(err)
	}
	return sub
}

// TestBuiltin_InstallOfflineFreshHome: `builtin:engineering` installs into a
// fresh home with no repository checkout and no network: the bytes on disk
// are the embedded pack's, the tree hash equals a directory install of the
// same content, the copy records the daemon version it came from, and it
// enables like any plugin.
func TestBuiltin_InstallOfflineFreshHome(t *testing.T) {
	e := newEnv(t)
	sub := builtinSub(t)
	in := mustInstall(t, e, BuiltinSourcePrefix+engineeringPackID)
	if in.ID != engineeringPackID {
		t.Fatalf("id = %q", in.ID)
	}
	if in.Source != BuiltinSourcePrefix+engineeringPackID || in.SourceKind != string(SourceBuiltin) {
		t.Fatalf("source = %q (%s), want builtin:%s", in.Source, in.SourceKind, engineeringPackID)
	}
	for _, p := range []string{"smind-plugin.json", "NOTICE", "skills/plan/SKILL.md", "profiles/supervisor.json"} {
		emb, err := fs.ReadFile(sub, p)
		if err != nil {
			t.Fatalf("embedded %s: %v", p, err)
		}
		disk, err := os.ReadFile(filepath.Join(e.home, "plugins", engineeringPackID, filepath.FromSlash(p)))
		if err != nil {
			t.Fatalf("installed %s: %v", p, err)
		}
		if string(emb) != string(disk) {
			t.Errorf("installed %s is not the embedded copy", p)
		}
	}
	if _, err := os.Stat(filepath.Join(e.home, "plugins", engineeringPackID, "data")); err != nil {
		t.Errorf("no data/ directory: %v", err)
	}
	// The tree hash ignores file modes, so a builtin install and a directory
	// install of the same content hash the same.
	other := newEnv(t)
	d := mustInstall(t, other, engineeringPackDir(t))
	if in.Hash != d.Hash {
		t.Fatalf("builtin hash %s != directory hash %s", in.Hash, d.Hash)
	}
	// The installed copy records the daemon version it came from.
	if in.Consent.DaemonVersion != "0.15.0" {
		t.Fatalf("daemonVersion = %q, want the manager's version", in.Consent.DaemonVersion)
	}
	if _, err := e.m.Enable(engineeringPackID, in.Consent.Fingerprint); err != nil {
		t.Fatalf("enable: %v", err)
	}
	if got := len(e.m.Skills()); got != len(engineeringSkills) {
		t.Errorf("enabled skills = %d, want %d", got, len(engineeringSkills))
	}
}

// TestBuiltin_UnknownNameListsAvailable: an unknown builtin:<name> fails
// with a clear error that lists what this smind ships, before anything is
// touched on disk; link never takes a builtin.
func TestBuiltin_UnknownNameListsAvailable(t *testing.T) {
	e := newEnv(t)
	before := snapshot(t, e.home)
	for _, bad := range []string{"builtin:nope", "builtin:", "builtin:Engineering", "builtin:../engineering"} {
		_, err := e.m.Install(bg, bad)
		if CodeOf(err) != CodeBadSource {
			t.Errorf("install %q: %v", bad, err)
			continue
		}
		if !strings.Contains(err.Error(), "engineering") || !strings.Contains(err.Error(), BuiltinSourcePrefix+engineeringPackID) {
			t.Errorf("install %q: the error does not list the available builtins: %v", bad, err)
		}
	}
	sameSnapshot(t, "unknown builtin", before, snapshot(t, e.home))
	if _, err := e.m.Link(bg, BuiltinSourcePrefix+engineeringPackID); CodeOf(err) != CodeBadSource {
		t.Fatalf("link accepted a builtin: %v", err)
	}
	if _, err := ParseSource(BuiltinSourcePrefix+engineeringPackID, true); CodeOf(err) != CodeBadSource {
		t.Fatalf("ParseSource link=true accepted a builtin: %v", err)
	}
}

// TestBuiltin_UpdateRecopiesFromBinary: plugin.update on a builtin install
// re-copies the files from the running binary and re-stamps the daemon
// version; a reload keeps the stamp.
func TestBuiltin_UpdateRecopiesFromBinary(t *testing.T) {
	home := t.TempDir()
	st, err := store.Open(filepath.Join(home, "smind.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	on := true
	mk := func(v string) *Manager {
		return New(Options{Home: home, Store: st, Version: v, Enabled: func() bool { return on }})
	}
	// The old daemon installs the pack...
	old := mk("0.25.0")
	in, err := old.Install(bg, BuiltinSourcePrefix+engineeringPackID)
	if err != nil {
		t.Fatal(err)
	}
	if in.Consent.DaemonVersion != "0.25.0" {
		t.Fatalf("daemonVersion = %q, want 0.25.0", in.Consent.DaemonVersion)
	}
	// ...its files get tampered with on disk...
	target := filepath.Join(home, "plugins", engineeringPackID, "skills", "plan", "SKILL.md")
	if err := os.WriteFile(target, []byte("tampered"), 0o644); err != nil {
		t.Fatal(err)
	}
	// ...and a new daemon version re-copies from the running binary.
	sub := builtinSub(t)
	res, err := mk("0.26.0").Update(bg, engineeringPackID, "", false)
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if !res.Applied {
		t.Fatalf("update = %+v, want applied", res)
	}
	emb, err := fs.ReadFile(sub, "skills/plan/SKILL.md")
	if err != nil {
		t.Fatal(err)
	}
	disk, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if string(emb) != string(disk) {
		t.Fatal("the tampered file is still there: update did not re-copy from the binary")
	}
	got, err := mk("0.26.0").Get(engineeringPackID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Hash != in.Hash {
		t.Fatalf("re-copy changed the content hash: %s -> %s", in.Hash, got.Hash)
	}
	if got.Consent.DaemonVersion != "0.26.0" {
		t.Fatalf("daemonVersion = %q, want the running daemon's 0.26.0", got.Consent.DaemonVersion)
	}
	// The daemon version is informational: it never changes the fingerprint,
	// so an update never forces a re-consent.
	if got.Consent.Fingerprint != in.Consent.Fingerprint {
		t.Fatal("the daemon version changed the consent fingerprint")
	}
	// A reload re-reads the same copy and keeps the stamp.
	rl, err := mk("0.26.0").Reload(engineeringPackID)
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if rl.Consent.DaemonVersion != "0.26.0" {
		t.Fatalf("reload lost the daemon version: %q", rl.Consent.DaemonVersion)
	}
}

// TestBuiltin_ListReportsSource: after a builtin install, plugin.list
// reports the source `builtin:engineering`, and Manager.Builtins describes
// the pack with the counts the Recommended card shows.
func TestBuiltin_ListReportsSource(t *testing.T) {
	e := newEnv(t)
	mustInstall(t, e, BuiltinSourcePrefix+engineeringPackID)
	l, err := e.m.List()
	if err != nil || len(l.Plugins) != 1 {
		t.Fatalf("list: %v %+v", err, l)
	}
	p := l.Plugins[0]
	if p.Source != BuiltinSourcePrefix+engineeringPackID {
		t.Fatalf("source = %q, want builtin:%s", p.Source, engineeringPackID)
	}
	if p.SourceKind != string(SourceBuiltin) {
		t.Fatalf("sourceKind = %q, want builtin", p.SourceKind)
	}
	all := e.m.Builtins()
	if len(all) != 3 || all[0].ID != engineeringPackID || all[1].ID != growthPackID || all[2].ID != supportPackID {
		t.Fatalf("builtins = %+v, want the engineering, growth and support packs", all)
	}
	b := all[:1]
	if b[0].ID != engineeringPackID || b[0].Name == "" || b[0].Version == "" || b[0].Description == "" {
		t.Fatalf("builtins[0] = %+v", b[0])
	}
	if b[0].Skills != len(engineeringSkills) {
		t.Errorf("skills = %d, want %d", b[0].Skills, len(engineeringSkills))
	}
	if b[0].Commands != len(engineeringCommands) {
		t.Errorf("commands = %d, want %d", b[0].Commands, len(engineeringCommands))
	}
	if b[0].Profiles != 3 {
		t.Errorf("profiles = %d, want 3", b[0].Profiles)
	}
	// The list is computed once and stable across calls.
	if again := e.m.Builtins(); len(again) != len(all) || again[0].ID != b[0].ID {
		t.Fatalf("builtins is not stable: %+v", again)
	}
}

// TestBuiltin_EnablesOnDevAndOldDaemon: a builtin:* plugin is never rejected by
// its own engines range, on a develop build (x.y.z-dev+sha) or on a daemon
// older than the range.
func TestBuiltin_EnablesOnDevAndOldDaemon(t *testing.T) {
	for _, ver := range []string{"0.26.0-dev+bb3ed8605", "0.1.0"} {
		e := newEnv(t)
		on := true
		e.m = New(Options{Home: e.home, Store: e.st, Version: ver, Enabled: func() bool { return on }})
		in := mustInstall(t, e, BuiltinSourcePrefix+engineeringPackID)
		if _, err := e.m.Enable(engineeringPackID, in.Consent.Fingerprint); err != nil {
			t.Fatalf("%s: enable: %v", ver, err)
		}
		if got := len(e.m.Skills()); got != len(engineeringSkills) {
			t.Errorf("%s: enabled skills = %d, want %d", ver, got, len(engineeringSkills))
		}
		infos, _ := e.m.List()
		for _, i := range infos.Plugins {
			if i.ID == engineeringPackID && i.LastError != "" {
				t.Errorf("%s: last error %q", ver, i.LastError)
			}
		}
	}
}
