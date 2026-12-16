package plugins

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	pluginexamples "github.com/spacingmind/smind/plugin-examples"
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

// TestEngineering_ManifestValidates: the shipped pack parses with the same
// checks an install runs, every path it declares exists, every skill,
// profile and command it lists is loaded, the embedded copy is byte-equal to
// the repository folder, the NOTICE keeps the vendored skills' MIT license
// text, and the pack installs and enables through the real manager.
func TestEngineering_ManifestValidates(t *testing.T) {
	dir := engineeringPackDir(t)
	m := loadEngineeringPack(t)
	if m.ID != engineeringPackID {
		t.Fatalf("id = %q, want %q", m.ID, engineeringPackID)
	}
	for _, p := range m.DeclaredPaths() {
		if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(p))); err != nil {
			t.Errorf("declared path %q: %v", p, err)
		}
	}

	skills := map[string]bool{}
	for _, s := range m.skills {
		skills[s.Name] = true
		if s.Description == "" {
			t.Errorf("skill %q has no description in its front matter", s.Name)
		}
	}
	for _, want := range engineeringSkills {
		if !skills[want] {
			t.Errorf("skill %q is not loaded (loaded: %v)", want, skills)
		}
	}

	profs := map[string]ProfileSpec{}
	for _, p := range m.profiles {
		profs[p.Name] = p
	}
	for _, want := range []string{"supervisor", "lead", "validator"} {
		if _, ok := profs[want]; !ok {
			t.Errorf("profile %q is not loaded (loaded: %v)", want, profs)
		}
	}

	for _, want := range engineeringCommands {
		if _, ok := m.prompts[want]; !ok {
			t.Errorf("command %q has no loaded prompt", want)
		}
	}

	// The supervisor skill is the operating manual: one section per rule,
	// and each of the orchestration tools named somewhere.
	sup := packSkill(t, m, "supervisor")
	for _, rule := range []string{"Merge rule", "Validation", "Wake-ups", "Run-time watch", "After a daemon restart", "Dispatch", "Reports", "Human-only"} {
		if !strings.Contains(sup, "## "+rule) {
			t.Errorf("the supervisor skill has no %q rule", rule)
		}
	}
	for _, tool := range []string{"run_health", "task_follow", "validation_request", "task_send"} {
		if !strings.Contains(sup, "`"+tool+"`") {
			t.Errorf("the supervisor skill never names the %s tool", tool)
		}
	}

	// The pack ships a NOTICE that keeps the vendored skills' MIT text.
	notice, err := os.ReadFile(filepath.Join(dir, "NOTICE"))
	if err != nil {
		t.Fatalf("read NOTICE: %v", err)
	}
	for _, want := range []string{"MIT License", "Copyright (c) 2026 Matt Pocock", "Copyright (c) 2026 Lauren Tan"} {
		if !strings.Contains(string(notice), want) {
			t.Errorf("NOTICE lacks %q", want)
		}
	}

	// The embedded copy is what a builtin install stages: it must be
	// byte-equal to the repository folder, or the binary ships a pack the
	// tests never validated.
	root, err := pluginexamples.Sub(engineeringPackID)
	if err != nil {
		t.Fatalf("embedded pack: %v", err)
	}
	err = fs.WalkDir(root, ".", func(p string, d fs.DirEntry, werr error) error {
		if werr != nil {
			return werr
		}
		if d.IsDir() {
			return nil
		}
		emb, err := fs.ReadFile(root, p)
		if err != nil {
			return err
		}
		disk, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(p)))
		if err != nil {
			t.Errorf("embedded file %q is missing from the repo folder: %v", p, err)
			return nil
		}
		if string(emb) != string(disk) {
			t.Errorf("embedded file %q differs from the repository folder: recompile/rebuild to re-embed", p)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	// It installs and enables through the same manager path a user's install
	// uses, and every contribution becomes visible.
	e := newEnv(t)
	in := mustInstall(t, e, dir)
	if in.ID != engineeringPackID {
		t.Fatalf("installed id = %q", in.ID)
	}
	if _, err := e.m.Enable(engineeringPackID, in.Consent.Fingerprint); err != nil {
		t.Fatalf("enable: %v", err)
	}
	if got := len(e.m.OwnedProfiles()); got != 3 {
		t.Errorf("enabled profiles = %d, want 3", got)
	}
	if got := len(e.m.Skills()); got != len(engineeringSkills) {
		t.Errorf("enabled skills = %d, want %d", got, len(engineeringSkills))
	}
	if got := len(e.m.Commands()); got != len(engineeringCommands) {
		t.Errorf("enabled commands = %d, want %d", got, len(engineeringCommands))
	}
}

// TestEngineering_PackHasNoRepoPaths: a hygiene scan of every file in the
// pack (and of the embedded copy, which the manifest test proves equal): no
// smind-repo paths or `task` targets, nothing that depends on this
// repository's layout, no local-only research or dogfood locations, and no
// personal paths, so the pack reads the same on any account and works from
// an installed copy with no checkout.
func TestEngineering_PackHasNoRepoPaths(t *testing.T) {
	dir := engineeringPackDir(t)
	patterns := []*regexp.Regexp{
		// smind's own build commands and repo layout: the pack describes
		// the step, the project's own commands fill in.
		regexp.MustCompile(`\btask (build|test|lint|verify)\b`),
		regexp.MustCompile(`scripts/verify\.sh`),
		regexp.MustCompile(`docs/research/local`),
		regexp.MustCompile(`~/\.smind`),
		regexp.MustCompile(`\.claude/skills`),
		regexp.MustCompile(`\.agents/skills`),
		regexp.MustCompile(`plugin-examples/`),
		regexp.MustCompile(`docs/(decisions|plans)/`),
		regexp.MustCompile(`\bcmd/smind\b`),
		// personal paths, on any account.
		regexp.MustCompile(`(?:^|[^A-Za-z0-9._-])/(?:Users|home|Volumes)/[A-Za-z0-9._-]+`),
		regexp.MustCompile(`[A-Za-z]:\\Users\\[A-Za-z0-9._-]+`),
	}
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		for _, re := range patterns {
			if loc := re.FindIndex(b); loc != nil {
				t.Errorf("%s depends on the smind repo: %q", rel, b[loc[0]:loc[1]])
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// TestEngineering_SupervisorProfile_HasOrchestrationTools: the supervisor
// may launch children from a child allowlist of this pack's seats, the other
// two seats may not launch anyone, and no profile pins a model.
func TestEngineering_SupervisorProfile_HasOrchestrationTools(t *testing.T) {
	m := loadEngineeringPack(t)
	byName := map[string]ProfileSpec{}
	for _, p := range m.profiles {
		byName[p.Name] = p
	}
	sup, ok := byName["supervisor"]
	if !ok {
		t.Fatal("no supervisor profile")
	}
	if sup.OrchestrationTools == nil {
		t.Fatal("supervisor orchestrationTools is unset, want true")
	}
	if !*sup.OrchestrationTools {
		t.Fatal("supervisor orchestrationTools = false, want true")
	}
	if sup.ChildPolicy != "profiles" {
		t.Fatalf("supervisor childPolicy = %q, want profiles", sup.ChildPolicy)
	}
	if len(sup.ChildProfiles) == 0 {
		t.Fatal("supervisor childProfiles is empty: the allowlist must name seats")
	}
	for _, c := range sup.ChildProfiles {
		if _, ok := byName[c]; !ok {
			t.Errorf("supervisor childProfiles names %q, which is not a profile of this pack", c)
		}
	}
	for _, name := range []string{"lead", "validator"} {
		p := byName[name]
		if p.OrchestrationTools != nil && *p.OrchestrationTools {
			t.Errorf("%s has orchestration tools; only the supervisor launches children", name)
		}
		if p.ChildPolicy != "none" {
			t.Errorf("%s childPolicy = %q, want none", name, p.ChildPolicy)
		}
	}
	for _, p := range m.profiles {
		if p.Model != "" {
			t.Errorf("profile %q pins model %q; the pack is provider-neutral", p.Name, p.Model)
		}
	}
}

// TestEngineering_CommandsListed: the manifest lists the nine prompt
// commands and each one loads; the read-only commands declare their tool
// set, allow exactly one send, and allow nothing that changes state.
func TestEngineering_CommandsListed(t *testing.T) {
	m := loadEngineeringPack(t)
	listed := map[string]bool{}
	for _, c := range m.Contributes.Commands {
		if c.Prompt == "" || c.RPC != "" {
			t.Errorf("command %q must be a prompt command", c.Name)
		}
		listed[c.Name] = true
		if _, ok := m.prompts[c.Name]; !ok {
			t.Errorf("command %q is listed but its prompt did not load", c.Name)
		}
	}
	for _, want := range engineeringCommands {
		if !listed[want] {
			t.Errorf("the manifest does not list %q", want)
		}
	}
	if len(listed) != len(engineeringCommands) {
		t.Errorf("the manifest lists %d commands, want %d: %v", len(listed), len(engineeringCommands), listed)
	}

	for _, name := range []string{"sentinel-tick", "release-check"} {
		prompt := m.prompts[name]
		sends := 0
		for _, tool := range allowedTools(t, prompt) {
			if tool == "task_send" {
				sends++
			}
			for _, bad := range []string{"merge", "task_stop", "task_archive", "task_new", "validation_request", "chat_new"} {
				if strings.Contains(tool, bad) {
					t.Errorf("%s allows %q, but it is read-only except one task_send", name, tool)
				}
			}
		}
		if sends != 1 {
			t.Errorf("%s allows %d task_send tools, want 1", name, sends)
		}
		if strings.Count(prompt, "task_send") != 1 {
			t.Errorf("%s names task_send more than once: only the allowed-tools line may", name)
		}
		if !strings.Contains(prompt, "Task sends allowed: 1") {
			t.Errorf("%s does not state its one-send limit", name)
		}
	}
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
