package projection

import (
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"sync"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/testutil"
)

// makeWritable undoes the read-only modes so cleanup and tampering work.
func makeWritable(path string) {
	_ = filepath.WalkDir(path, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.Type()&fs.ModeSymlink != 0 {
			return nil
		}
		if d.IsDir() {
			_ = os.Chmod(p, 0o755)
		} else {
			_ = os.Chmod(p, 0o644)
		}
		return nil
	})
}

func newRoot(t *testing.T) string {
	t.Helper()
	root := filepath.Join(t.TempDir(), "proj")
	t.Cleanup(func() { makeWritable(root) })
	return root
}

func skipPerms(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("chmod-based assertions are not meaningful on windows")
	}
}

func TestProjection_IsReadOnlyAndContentAddressed(t *testing.T) {
	root := newRoot(t)
	skills := map[string][]byte{".claude/skills/plugin-a/SKILL.md": []byte("body a"), ".claude/skills/plugin-b/SKILL.md": []byte("body b")}
	p1, err := ProjectFileSet(root, 7, skills)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(p1.SkillsDir, "plugin-a", "SKILL.md")
	st1, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(20 * time.Millisecond)
	p2, err := ProjectFileSet(root, 7, skills)
	if err != nil {
		t.Fatal(err)
	}
	if p1 != p2 {
		t.Fatalf("same input, different projection: %+v vs %+v", p1, p2)
	}
	st2, _ := os.Stat(file)
	if !st1.ModTime().Equal(st2.ModTime()) {
		t.Fatal("file rewritten on identical input")
	}
	if len(p1.Hash) != 16 {
		t.Fatalf("hash %q", p1.Hash)
	}
	if want := filepath.Join(root, "7", p1.Hash); p1.Dir != want {
		t.Fatalf("dir %q want %q", p1.Dir, want)
	}
	if want := filepath.Join(p1.Dir, ".claude", "skills"); p1.SkillsDir != want {
		t.Fatalf("skills dir %q want %q", p1.SkillsDir, want)
	}
	p3, err := ProjectFileSet(root, 7, map[string][]byte{".claude/skills/plugin-a/SKILL.md": []byte("changed"), ".claude/skills/plugin-b/SKILL.md": []byte("body b")})
	if err != nil {
		t.Fatal(err)
	}
	if p3.Hash == p1.Hash || p3.Dir == p1.Dir {
		t.Fatal("changed body must yield a new hash")
	}
	// Order of input must not matter.
	p4, err := ProjectFileSet(root, 7, map[string][]byte{".claude/skills/plugin-b/SKILL.md": []byte("body b"), ".claude/skills/plugin-a/SKILL.md": []byte("changed")})
	if err != nil || p4 != p3 {
		t.Fatalf("order changed projection: %+v %v", p4, err)
	}

	skipPerms(t)
	if st2.Mode().Perm() != 0o444 {
		t.Fatalf("file mode %v", st2.Mode().Perm())
	}
	dst, _ := os.Stat(filepath.Join(p1.SkillsDir, "plugin-a"))
	if dst.Mode().Perm() != 0o555 {
		t.Fatalf("skill dir mode %v", dst.Mode().Perm())
	}
	top, _ := os.Stat(p1.Dir)
	if top.Mode().Perm() != 0o555 {
		t.Fatalf("dir mode %v", top.Mode().Perm())
	}
	if os.Geteuid() != 0 {
		if err := os.WriteFile(file, []byte("x"), 0o644); err == nil {
			t.Fatal("overwrite of projected file succeeded")
		}
		if err := os.WriteFile(filepath.Join(p1.SkillsDir, "plugin-a", "new.md"), []byte("x"), 0o644); err == nil {
			t.Fatal("create in projected dir succeeded")
		}
	}
}

func TestProjection_OnlyGivenSkills(t *testing.T) {
	root := newRoot(t)
	skills := map[string][]byte{".claude/skills/plugin-one/SKILL.md": []byte("1"), ".claude/skills/plugin-two/SKILL.md": []byte("2"), ".claude/skills/plugin-three/SKILL.md": []byte("3")}
	p, err := ProjectFileSet(root, 1, skills)
	if err != nil {
		t.Fatal(err)
	}
	ents, err := os.ReadDir(p.SkillsDir)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range ents {
		got = append(got, e.Name())
	}
	sort.Strings(got)
	want := []string{"plugin-one", "plugin-three", "plugin-two"}
	if len(got) != 3 || got[0] != want[0] || got[1] != want[1] || got[2] != want[2] {
		t.Fatalf("skills %v want %v", got, want)
	}
	for name, content := range skills {
		b, err := os.ReadFile(filepath.Join(p.Dir, name))
		if err != nil {
			t.Fatal(err)
		}
		if string(b) != string(content) {
			t.Fatalf("%s content mismatch", name)
		}
	}
}

func TestProjection_EmptyCreatesNothing(t *testing.T) {
	root := newRoot(t)
	for _, in := range []map[string][]byte{nil, {}} {
		p, err := ProjectFileSet(root, 3, in)
		if err != nil {
			t.Fatal(err)
		}
		if p != (Projection{}) {
			t.Fatalf("got %+v", p)
		}
	}
	if _, err := os.Lstat(root); !os.IsNotExist(err) {
		t.Fatalf("root created for empty skills: %v", err)
	}
}

func TestProjection_EmptyDoesNotRemoveStale(t *testing.T) {
	root := newRoot(t)
	p, err := ProjectFileSet(root, 3, map[string][]byte{".claude/skills/plugin-a/SKILL.md": []byte("x")})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ProjectFileSet(root, 3, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p.Dir); err != nil {
		t.Fatalf("empty Project removed the tree: %v", err)
	}
}

func TestProjection_RefusesSymlinkRoot(t *testing.T) {
	base := t.TempDir()
	real := filepath.Join(base, "real")
	if err := os.Mkdir(real, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(base, "link")
	testutil.Link(t, real, link)
	if _, err := ProjectFileSet(link, 1, map[string][]byte{".claude/skills/plugin-a/SKILL.md": []byte("b")}); err == nil {
		t.Fatal("symlink root accepted")
	}
	if ents, _ := os.ReadDir(real); len(ents) != 0 {
		t.Fatalf("wrote through symlink: %v", ents)
	}
}

func TestProjection_RefusesSymlinkWorkspaceDir(t *testing.T) {
	root := newRoot(t)
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	victim := t.TempDir()
	testutil.Link(t, victim, filepath.Join(root, "1"))
	if _, err := ProjectFileSet(root, 1, map[string][]byte{".claude/skills/plugin-a/SKILL.md": []byte("b")}); err == nil {
		t.Fatal("symlinked workspace dir accepted")
	}
	if ents, _ := os.ReadDir(victim); len(ents) != 0 {
		t.Fatalf("wrote through symlink: %v", ents)
	}
	if _, err := os.Stat(victim); err != nil {
		t.Fatal(err)
	}
}

func TestProjection_RepairsTamperedDir(t *testing.T) {
	skipPerms(t)
	root := newRoot(t)
	skills := map[string][]byte{".claude/skills/plugin-a/SKILL.md": []byte("good body")}
	p, err := ProjectFileSet(root, 1, skills)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(p.SkillsDir, "plugin-a", "SKILL.md")
	if err := os.Chmod(file, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("evil"), 0o644); err != nil {
		t.Fatal(err)
	}
	p2, err := ProjectFileSet(root, 1, skills)
	if err != nil || p2 != p {
		t.Fatalf("%+v %v", p2, err)
	}
	b, _ := os.ReadFile(file)
	if string(b) != "good body" {
		t.Fatalf("not restored: %q", b)
	}
	st, _ := os.Stat(file)
	if st.Mode().Perm() != 0o444 {
		t.Fatalf("mode %v", st.Mode().Perm())
	}

	// An extra planted file is also repaired.
	if err := os.Chmod(filepath.Join(p.SkillsDir, "plugin-a"), 0o755); err != nil {
		t.Fatal(err)
	}
	extra := filepath.Join(p.SkillsDir, "plugin-a", "extra.md")
	if err := os.WriteFile(extra, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ProjectFileSet(root, 1, skills); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(extra); !os.IsNotExist(err) {
		t.Fatal("extra file survived repair")
	}
}

func TestProjection_GCKeepsNewestTwo(t *testing.T) {
	root := newRoot(t)
	mk := func(body string) Projection {
		p, err := ProjectFileSet(root, 5, map[string][]byte{".claude/skills/plugin-a/SKILL.md": []byte(body)})
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	age := func(p Projection, d time.Duration) {
		at := time.Now().Add(-d)
		if err := os.Chtimes(p.Dir, at, at); err != nil {
			t.Fatal(err)
		}
	}
	exists := func(p Projection) bool { _, err := os.Stat(p.Dir); return err == nil }
	a := mk("a")
	age(a, 3*time.Hour)
	b := mk("b")
	age(b, 2*time.Hour)
	if !exists(a) || !exists(b) {
		t.Fatal("two projections must both survive")
	}
	c := mk("c")
	age(c, time.Hour)
	if exists(a) || !exists(b) || !exists(c) {
		t.Fatalf("after c: a=%v b=%v c=%v", exists(a), exists(b), exists(c))
	}
	d := mk("d")
	if exists(b) || !exists(c) || !exists(d) {
		t.Fatalf("after d: b=%v c=%v d=%v", exists(b), exists(c), exists(d))
	}
	// Re-projecting an old hash makes it current; it must never GC itself.
	age(c, 5*time.Hour)
	age(d, 4*time.Hour)
	c2 := mk("c")
	if c2 != c || !exists(c) || !exists(d) {
		t.Fatalf("reuse: c=%v d=%v", exists(c), exists(d))
	}
	// Other workspaces are untouched.
	other, err := ProjectFileSet(root, 6, map[string][]byte{".claude/skills/plugin-a/SKILL.md": []byte("z")})
	if err != nil {
		t.Fatal(err)
	}
	mk("e")
	if !exists(other) {
		t.Fatal("GC crossed workspaces")
	}
}

func TestProjection_ConcurrentSameContent(t *testing.T) {
	root := newRoot(t)
	skills := map[string][]byte{".claude/skills/plugin-a/SKILL.md": []byte("a"), ".claude/skills/plugin-b/SKILL.md": []byte("b")}
	var wg sync.WaitGroup
	res := make([]Projection, 16)
	errs := make([]error, 16)
	for i := range res {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res[i], errs[i] = ProjectFileSet(root, 9, skills)
		}()
	}
	wg.Wait()
	for i := range res {
		if errs[i] != nil {
			t.Fatal(errs[i])
		}
		if res[i] != res[0] {
			t.Fatalf("divergent results %+v %+v", res[i], res[0])
		}
	}
	ents, _ := os.ReadDir(filepath.Join(root, "9"))
	if len(ents) != 1 {
		t.Fatalf("leftover entries: %v", ents)
	}
}

func snapshot(t *testing.T, dirs ...string) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, d := range dirs {
		_ = filepath.WalkDir(d, func(p string, e fs.DirEntry, err error) error {
			if err != nil {
				t.Fatal(err)
			}
			info, err := os.Lstat(p)
			if err != nil {
				t.Fatal(err)
			}
			v := info.ModTime().String() + "|" + info.Mode().String()
			switch {
			case info.Mode()&fs.ModeSymlink != 0:
				tgt, _ := os.Readlink(p)
				v += "|->" + tgt
			case info.Mode().IsRegular():
				b, _ := os.ReadFile(p)
				h := sha256.Sum256(b)
				v += "|" + hex.EncodeToString(h[:])
			}
			out[p] = v
			return nil
		})
	}
	return out
}

func TestNeverTouchesHumanSkills(t *testing.T) {
	base := t.TempDir()
	repo := filepath.Join(base, "repo")
	home := filepath.Join(base, "home")
	for p, c := range map[string]string{
		filepath.Join(repo, ".agents", "skills", "human", "SKILL.md"): "human",
		filepath.Join(home, ".claude", "skills", "mine", "SKILL.md"):  "mine",
	} {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	testutil.Link(t, ".agents", filepath.Join(repo, ".claude"))
	before := snapshot(t, repo, home)
	root := filepath.Join(base, "projections")
	t.Cleanup(func() { makeWritable(root) })
	_, err := ProjectFileSet(root, 1, map[string][]byte{".claude/skills/plugin-a/SKILL.md": []byte("a")})
	if err != nil {
		t.Fatal(err)
	}

	after := snapshot(t, repo, home)
	if len(before) != len(after) {
		t.Fatalf("entry count changed %d -> %d", len(before), len(after))
	}
	for k, v := range before {
		if after[k] != v {
			t.Fatalf("%s changed: %q -> %q", k, v, after[k])
		}
	}
}
