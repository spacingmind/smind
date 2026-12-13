package plugins

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/spacingmind/smind/internal/permpolicy"
)

func guardrailsDir(t *testing.T) string {
	t.Helper()
	dir, err := filepath.Abs(filepath.Join("..", "..", "plugin-examples", "guardrails"))
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestGuardrailsPack_LoadsAndValidates(t *testing.T) {
	dir := guardrailsDir(t)
	raw, err := os.ReadFile(filepath.Join(dir, ManifestFile))
	if err != nil {
		t.Fatal(err)
	}
	m, err := ParseManifest(raw, "0.15.0")
	if err != nil {
		t.Fatalf("parse manifest: %v", err)
	}
	if err := m.loadContributions(dir); err != nil {
		t.Fatalf("load contributions: %v", err)
	}
	if len(m.profiles) != 2 || len(m.skills) != 1 || len(m.prompts) != 2 {
		t.Fatalf("profiles/skills/prompts = %d/%d/%d, want 2/1/2", len(m.profiles), len(m.skills), len(m.prompts))
	}
	for _, p := range m.profiles {
		switch p.Name {
		case "readonly-explorer":
			if p.PermissionMode != "plan" || p.OrchestrationTools == nil || *p.OrchestrationTools {
				t.Errorf("readonly-explorer = %+v, want plan mode and orchestrationTools false", p)
			}
		case "runner":
			if p.PermissionMode != "default" || p.Questions != "ask" {
				t.Errorf("runner = %+v, want default mode and questions ask", p)
			}
		default:
			t.Errorf("unexpected profile %q", p.Name)
		}
		if p.MaxTurns == nil || p.BudgetUSD == nil {
			t.Errorf("profile %q lacks maxTurns/budgetUsd", p.Name)
		}
	}
}

func TestGuardrailsPack_PolicySnippet_ParsesWithPolicyTest(t *testing.T) {
	readme, err := os.ReadFile(filepath.Join(guardrailsDir(t), "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	mm := regexp.MustCompile("(?s)```yaml\n(.*?)```").FindSubmatch(readme)
	if mm == nil {
		t.Fatal("README has no yaml policy block")
	}
	pol, err := permpolicy.Load(mm[1])
	if err != nil {
		t.Fatalf("policy snippet does not load: %v", err)
	}
	wt := t.TempDir()
	outside := filepath.Join(filepath.VolumeName(wt)+string(filepath.Separator), "smind-guardrails-test", "a.txt")
	cases := []struct {
		name  string
		req   permpolicy.Request
		want  permpolicy.Action
		floor string
	}{
		{"force push", permpolicy.Request{Tool: "Bash", Command: "git push --force origin feat"}, "deny", "no-force-push"},
		{"ordinary push", permpolicy.Request{Tool: "Bash", Command: "git push origin feat"}, "ask", ""},
		{"curl", permpolicy.Request{Tool: "Bash", Command: "curl https://example.com"}, "ask", ""},
		{"web fetch", permpolicy.Request{Tool: "WebFetch"}, "ask", ""},
		{"write in worktree", permpolicy.Request{Tool: "Write", Paths: []string{filepath.Join(wt, "a.txt")}}, "allow", ""},
		{"write outside worktree in temp zone", permpolicy.Request{Tool: "Write", Paths: []string{filepath.Join(filepath.Dir(wt), "a.txt")}}, "ask", ""},
		{"write outside worktree and temp zone", permpolicy.Request{Tool: "Write", Paths: []string{outside}}, "deny", "no-destructive-outside"},
	}
	for _, c := range cases {
		c.req.Worktree, c.req.Cwd = wt, wt
		if d := permpolicy.Decide(c.req, pol); d.Action != c.want || d.FloorID != c.floor {
			t.Errorf("%s: decision = %q (floor %q: %s), want %q (floor %q)", c.name, d.Action, d.FloorID, d.Why, c.want, c.floor)
		}
	}
}
