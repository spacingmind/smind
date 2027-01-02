package toolsets

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/spacingmind/smind/internal/config"
)

func TestSets_KeysAreWritableAndOffByDefault(t *testing.T) {
	seen := map[string]bool{}
	for _, s := range All() {
		if seen[s.ID] {
			t.Errorf("duplicate id %q", s.ID)
		}
		seen[s.ID] = true
		ck, ok := config.LookupConfigKey(s.Key)
		if !ok {
			t.Errorf("%s: config key %q is not in the allowlist", s.ID, s.Key)
			continue
		}
		if !ck.Writable || ck.Default != "false" {
			t.Errorf("%s: key %s writable=%v default=%s, want writable and off", s.ID, s.Key, ck.Writable, ck.Default)
		}
	}
}

func TestOn_FollowsConfigFile(t *testing.T) {
	home := t.TempDir()
	t.Setenv("SMIND_HOME", home)
	for _, s := range All() {
		if On(s.ID) {
			t.Errorf("%s is on with no config file", s.ID)
		}
	}
	if err := config.Set("tools.goals", "true"); err != nil {
		t.Fatal(err)
	}
	if !On(Goals) || On(Memory) {
		t.Errorf("goals=%v memory=%v, want true, false", On(Goals), On(Memory))
	}
	if err := os.WriteFile(filepath.Join(home, "config.yaml"), []byte("tools: [broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	if !On(Goals) || On(Memory) {
		t.Errorf("unreadable config: goals=%v memory=%v, want the last values read", On(Goals), On(Memory))
	}
}

func TestToolVisible(t *testing.T) {
	none := func(string) bool { return false }
	only := func(id string) func(string) bool { return func(s string) bool { return s == id } }
	for _, c := range []struct {
		tool string
		on   func(string) bool
		want bool
	}{
		{"task_new", none, true},
		{"goal_read", none, false},
		{"goal_read", only(Goals), true},
		{"handoff_submit", none, false},
		{"handoff_submit", only(Validation), true},
		{"handoff_submit", only(Handoffs), true},
		{"memory_write", only(Goals), false},
	} {
		if got := ToolVisible(c.tool, c.on); got != c.want {
			t.Errorf("ToolVisible(%s) = %v, want %v", c.tool, got, c.want)
		}
	}
}
