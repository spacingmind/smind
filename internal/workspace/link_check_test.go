package workspace

import (
	"os"
	"strings"
	"testing"
)

// A Windows junction is not fs.ModeSymlink (it is ModeIrregular), so the deletion guard and the in-place directory walk
// must use fsutil.IsLink. A junction cannot be built on macOS/Linux, so this pins the source (internal/fsutil's drift test
// covers the rest of production code).
func Test_removal_guard_and_search_treat_every_kind_of_link_alike(t *testing.T) {
	for _, f := range []string{"removal_guard.go", "search.go"} {
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		text := string(src)
		if strings.Contains(text, "ModeSymlink") {
			t.Errorf("%s tests ModeSymlink directly: use fsutil.IsLink", f)
		}
		if !strings.Contains(text, "fsutil.IsLink(") {
			t.Errorf("%s does not use fsutil.IsLink", f)
		}
	}
}
