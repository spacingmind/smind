package plugins

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const engineeringPackID = "engineering"

// engineeringPackDir is the shipped pack's directory (the source of truth the
// daemon embeds at build time).
func engineeringPackDir(t *testing.T) string {
	t.Helper()
	dir, err := filepath.Abs(filepath.Join("..", "..", "plugin-examples", engineeringPackID))
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

// loadEngineeringPack parses and loads the pack exactly as install does.
func loadEngineeringPack(t *testing.T) *Manifest {
	t.Helper()
	dir := engineeringPackDir(t)
	raw, err := os.ReadFile(filepath.Join(dir, ManifestFile))
	if err != nil {
		t.Fatalf("read manifest: %v", err)
	}
	m, err := ParseManifest(raw, "0.15.0")
	if err != nil {
		t.Fatalf("parse manifest: %v", err)
	}
	if err := m.loadContributions(dir); err != nil {
		t.Fatalf("load contributions: %v", err)
	}
	return m
}

// engineeringSkills are the process skills plus the seat and playbook skills
// the pack ships (issue #1473).
var engineeringSkills = []string{
	"plan", "goal-planner", "verify", "code-review", "diagnosing-bugs", "writing-for-agents",
	"retro", "reflect", "show-me-your-work", "correct", "wizard",
	"supervisor", "lead-brief", "lead", "comment-pass",
}

var engineeringCommands = []string{
	"brief", "sentinel-tick", "resume-held", "release-check",
	"bug", "feature", "visual", "checklist", "comment-pass",
}

// packSkill returns the loaded SKILL.md text of one skill.
func packSkill(t *testing.T, m *Manifest, name string) string {
	t.Helper()
	for _, s := range m.skills {
		if s.Name == name {
			return string(s.Files["SKILL.md"])
		}
	}
	t.Fatalf("skill %q is not loaded", name)
	return ""
}

// allowedTools parses a command prompt's "Allowed tools:" declaration.
func allowedTools(t *testing.T, prompt string) []string {
	t.Helper()
	for _, line := range strings.Split(prompt, "\n") {
		rest, ok := strings.CutPrefix(line, "Allowed tools: ")
		if !ok {
			continue
		}
		var out []string
		for _, part := range strings.Split(rest, ";") {
			out = append(out, strings.TrimSuffix(strings.TrimSpace(part), "."))
		}
		return out
	}
	t.Fatalf("the prompt has no \"Allowed tools:\" line")
	return nil
}

// TestEngineering_ReleaseCheck_NoMergeTool: /release-check reads and
// reports; it allows no merge tool and names no command that merges, pushes,
// tags or releases, and its one write is the report.
func TestEngineering_ReleaseCheck_NoMergeTool(t *testing.T) {
	m := loadEngineeringPack(t)
	prompt, ok := m.prompts["release-check"]
	if !ok {
		t.Fatal("release-check prompt did not load")
	}
	for _, bad := range []string{"gh pr merge", "git merge", "task_merge", "merge_queue", "merge queue", "gh release", "git tag", "git push", "--auto"} {
		if strings.Contains(prompt, bad) {
			t.Errorf("release-check names %q; it is read-only and never merges", bad)
		}
	}
	sends := 0
	for _, tool := range allowedTools(t, prompt) {
		if strings.Contains(strings.ToLower(tool), "merge") {
			t.Errorf("release-check allows the merge tool %q", tool)
		}
		if tool == "task_send" {
			sends++
		}
	}
	if sends != 1 {
		t.Errorf("release-check allows %d task_send tools, want exactly 1 (the report)", sends)
	}
	for _, want := range []string{"gh issue list", "gh pr list", "gh pr checks"} {
		if !strings.Contains(prompt, want) {
			t.Errorf("release-check does not read with %q", want)
		}
	}
}
