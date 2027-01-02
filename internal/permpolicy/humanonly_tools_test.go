package permpolicy

import (
	"strings"
	"testing"
)

// `smind tools enable|disable` changes config.yaml, so it follows config set:
// a person may, an agent may only look.
func TestHumanOnly_ToolsSwitch(t *testing.T) {
	for _, c := range []struct {
		args string
		want bool
	}{
		{"tools enable goals", true},
		{"tools disable validation", true},
		{"tools --x enable goals", true},
		{"tools", false},
		{"tools ls --json", false},
	} {
		if got := HumanOnlyCLI(strings.Fields(c.args)); got != c.want {
			t.Errorf("HumanOnlyCLI(%q) = %v, want %v", c.args, got, c.want)
		}
	}
}
