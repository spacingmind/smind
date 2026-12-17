package toolcache

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func writeFile(t *testing.T, path string, size int, mtime time.Time) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, make([]byte, size), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, mtime, mtime); err != nil {
		t.Fatal(err)
	}
}

// fakeGoCache builds a directory that looks like a Go build cache.
func fakeGoCache(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "go-build")
	writeFile(t, filepath.Join(dir, "README"), 0, time.Now())
	if err := os.WriteFile(filepath.Join(dir, "README"), []byte(goBuildReadme+"\nSee 'go help cache' for more information.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dir, "trim.txt"), 10, time.Now().Add(-400*24*time.Hour))
	return dir
}

func TestCacheUsage_FixtureSizes(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	day := 24 * time.Hour
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "a"), 100, now)
	writeFile(t, filepath.Join(dir, "sub", "b"), 200, now.Add(-8*day))
	writeFile(t, filepath.Join(dir, "sub", "c"), 300, now.Add(-31*day))
	writeFile(t, filepath.Join(dir, "sub", "deep", "d"), 400, now.Add(-91*day))

	u := Measure(Root{Name: GoMod, Path: dir}, now)
	if u.Missing || u.Skipped != 0 {
		t.Fatalf("missing=%v skipped=%d", u.Missing, u.Skipped)
	}
	check := func(name string, got Count, bytes int64, files int) {
		t.Helper()
		if got.Bytes != bytes || got.Files != files {
			t.Errorf("%s = %+v, want %d bytes in %d files", name, got, bytes, files)
		}
	}
	check("total", u.Total, 1000, 4)
	check("untouched7", u.Untouched7, 900, 3)
	check("untouched30", u.Untouched30, 700, 2)
	check("untouched90", u.Untouched90, 400, 1)
}

func TestCacheUsage_MissingRoot(t *testing.T) {
	u := Measure(Root{Name: Bun, Path: filepath.Join(t.TempDir(), "nope")}, time.Now())
	if !u.Missing || u.Total.Files != 0 {
		t.Fatalf("got %+v, want missing", u)
	}
	if u := Measure(Root{Name: Npm}, time.Now()); !u.Missing {
		t.Fatalf("empty path: got %+v, want missing", u)
	}
}

func TestCacheUsage_UnreadableSkipped(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs a non-root POSIX user to make a directory unreadable")
	}
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "ok"), 50, time.Now())
	locked := filepath.Join(dir, "locked")
	writeFile(t, filepath.Join(locked, "hidden"), 70, time.Now())
	if err := os.Chmod(locked, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })
	u := Measure(Root{Name: GoMod, Path: dir}, time.Now())
	if u.Skipped == 0 {
		t.Fatalf("skipped = 0, want the locked dir counted")
	}
	if u.Total.Bytes != 50 || u.Total.Files != 1 {
		t.Fatalf("total = %+v, want only the readable file", u.Total)
	}
}

func TestCacheTrim_DryRunDefault(t *testing.T) {
	dir := fakeGoCache(t)
	now := time.Now()
	writeFile(t, filepath.Join(dir, "0a", "x-a"), 600, now.Add(-time.Hour))
	writeFile(t, filepath.Join(dir, "1b", "y-d"), 600, now)
	res, err := TrimGoBuild(dir, 700, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Applied || res.Evict.Files != 1 || res.After.Bytes != 600 {
		t.Fatalf("plan = %+v, want one eviction planned and not applied", res)
	}
	for _, p := range []string{"0a/x-a", "1b/y-d"} {
		if _, err := os.Stat(filepath.Join(dir, p)); err != nil {
			t.Fatalf("dry run removed %s: %v", p, err)
		}
	}
}

func TestCacheTrim_BudgetEvictsOldestFirst(t *testing.T) {
	dir := fakeGoCache(t)
	now := time.Now()
	day := 24 * time.Hour
	writeFile(t, filepath.Join(dir, "00", "old-a"), 400, now.Add(-20*day))
	writeFile(t, filepath.Join(dir, "01", "mid-a"), 400, now.Add(-10*day))
	writeFile(t, filepath.Join(dir, "02", "new-a"), 400, now)
	res, err := TrimGoBuild(dir, 800, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Applied || res.Before.Bytes != 1200 || res.After.Bytes != 800 || res.Evict.Files != 1 || res.Failed != 0 {
		t.Fatalf("result = %+v", res)
	}
	if _, err := os.Stat(filepath.Join(dir, "00", "old-a")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("oldest entry still there: %v", err)
	}
	for _, p := range []string{"01/mid-a", "02/new-a", "README", "trim.txt"} {
		if _, err := os.Stat(filepath.Join(dir, p)); err != nil {
			t.Fatalf("%s removed: %v", p, err)
		}
	}
}

func TestCacheTrim_RespectsBudget(t *testing.T) {
	dir := fakeGoCache(t)
	now := time.Now()
	for i, name := range []string{"0a", "0b", "0c", "0d"} {
		writeFile(t, filepath.Join(dir, name, "e-a"), 250, now.Add(-time.Duration(i)*time.Hour))
	}
	// Already under budget: nothing is evicted.
	res, err := TrimGoBuild(dir, 5000, true, nil)
	if err != nil || res.Evict.Files != 0 || res.After.Bytes != 1000 {
		t.Fatalf("under budget: res=%+v err=%v", res, err)
	}
	// Budget 0 empties the entry dirs.
	res, err = TrimGoBuild(dir, 0, true, nil)
	if err != nil || res.After.Bytes != 0 || res.Evict.Files != 4 {
		t.Fatalf("budget 0: res=%+v err=%v", res, err)
	}
	if _, err := TrimGoBuild(dir, -1, false, nil); err == nil {
		t.Fatal("negative budget accepted")
	}
}

func TestCacheTrim_RefusesModCacheAndOtherDirs(t *testing.T) {
	dir := fakeGoCache(t)
	if _, err := TrimGoBuild(dir, 0, false, []string{dir}); err == nil {
		t.Fatal("trim of a protected dir accepted")
	}
	if _, err := TrimGoBuild(dir, 0, false, []string{filepath.Join(dir, "mod")}); err == nil {
		t.Fatal("trim of a dir holding the module cache accepted")
	}
	if _, err := TrimGoBuild(filepath.Join(dir, "00"), 0, false, []string{filepath.Dir(dir)}); err == nil {
		t.Fatal("trim under the module cache accepted")
	}
	plain := t.TempDir()
	writeFile(t, filepath.Join(plain, "00", "keep"), 10, time.Now())
	if _, err := TrimGoBuild(plain, 0, true, nil); !errors.Is(err, ErrNotGoBuildCache) {
		t.Fatalf("plain dir: err = %v, want ErrNotGoBuildCache", err)
	}
	if _, err := os.Stat(filepath.Join(plain, "00", "keep")); err != nil {
		t.Fatalf("plain dir touched: %v", err)
	}
	if _, err := TrimGoBuild("", 0, false, nil); err == nil {
		t.Fatal("empty dir accepted")
	}
	if _, err := TrimGoBuild("/", 0, false, nil); err == nil {
		t.Fatal("filesystem root accepted")
	}
}
