package native

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func projectFixture(t *testing.T, root, harness, name, cwd string, ts time.Time) string {
	t.Helper()
	rel := filepath.Join("projects", "project", name+".jsonl")
	var rec any = map[string]any{"cwd": cwd, "message": map[string]any{"content": "PROMPT_SENTINEL", "text": "ASSISTANT_SENTINEL", "tool": "TOOL_SENTINEL"}}
	if harness == HarnessCodex {
		rel = filepath.Join("sessions", "2026", "11", "30", "rollout-"+name+".jsonl")
		rec = map[string]any{"type": "session_meta", "payload": map[string]any{"cwd": cwd, "prompt": "PROMPT_SENTINEL", "content": "ASSISTANT_SENTINEL", "tool": "TOOL_SENTINEL"}}
	}
	path := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(rec)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, append(b, '\n'), 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.Chtimes(path, ts, ts); err != nil {
		t.Fatal(err)
	}
	return path
}
func discoverFixture(t *testing.T, sources []ProjectSource, now time.Time) []DiscoveredProject {
	t.Helper()
	got, complete, err := DiscoverProjects(context.Background(), DiscoverConfig{Sources: sources, Now: func() time.Time { return now }})
	if err != nil || !complete {
		t.Fatalf("complete=%v err=%v", complete, err)
	}
	return got
}
func TestDiscoverProjects_NoContentLeak(t *testing.T) {
	root := t.TempDir()
	cwd := t.TempDir()
	now := time.Now().UTC().Truncate(time.Second)
	sources := []ProjectSource{{"claude", HarnessClaudeCode, root}, {"codex", HarnessCodex, root}}
	for i, s := range sources {
		projectFixture(t, root, s.Harness, fmt.Sprint(i), cwd, now)
	}
	got := discoverFixture(t, sources, now)
	if len(got) != 1 || got[0].Sessions != 2 || len(got[0].Providers) != 2 || !got[0].LastUsedAt.Equal(now) {
		t.Fatalf("%+v", got)
	}
	b, _ := json.Marshal(got)
	for _, s := range []string{"PROMPT_SENTINEL", "ASSISTANT_SENTINEL", "TOOL_SENTINEL", "message", "content", "thinking"} {
		if strings.Contains(string(b), s) {
			t.Fatalf("leaked %s", s)
		}
	}
	var rows []map[string]any
	_ = json.Unmarshal(b, &rows)
	if len(rows[0]) != 5 {
		t.Fatalf("unexpected fields %s", b)
	}
}
func TestDiscoverProjects_NormalizeDedupAndMissing(t *testing.T) {
	root := t.TempDir()
	cwd := t.TempDir()
	alias := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(cwd, alias); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	sources := []ProjectSource{{"z", HarnessClaudeCode, root}, {"a", HarnessCodex, root}, {"acp", HarnessACP, root}}
	projectFixture(t, root, HarnessClaudeCode, "one", alias, now.Add(-time.Hour))
	projectFixture(t, root, HarnessCodex, "two", cwd, now)
	missing := filepath.Join(root, "missing")
	projectFixture(t, root, HarnessClaudeCode, "missing", missing, now)
	for i, v := range []string{"", "relative", "/nul\x00bad", "/control\nbad"} {
		projectFixture(t, root, HarnessClaudeCode, fmt.Sprint(i), v, now)
	}
	outside := projectFixture(t, t.TempDir(), HarnessClaudeCode, "escape", t.TempDir(), now)
	if err := os.Symlink(outside, filepath.Join(root, "projects", "project", "escape.jsonl")); err != nil {
		t.Fatal(err)
	}
	got := discoverFixture(t, sources, now)
	if len(got) != 2 || !got[0].Exists || got[0].Sessions != 2 || strings.Join(got[0].Providers, ",") != "a,z" || !got[0].LastUsedAt.Equal(now.UTC()) || got[1].Exists || got[1].Path != missing {
		t.Fatalf("%+v", got)
	}
}
func TestDiscoverProjects_Ranking(t *testing.T) {
	root := t.TempDir()
	base := t.TempDir()
	now := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
	names := []string{"frequent", "recent", "old", "tie-a", "tie-b"}
	for _, n := range names {
		if err := os.Mkdir(filepath.Join(base, n), 0700); err != nil {
			t.Fatal(err)
		}
	}
	add := func(n string, count int, age time.Duration) {
		for i := 0; i < count; i++ {
			projectFixture(t, root, HarnessClaudeCode, fmt.Sprintf("%s-%d", n, i), filepath.Join(base, n), now.Add(-age))
		}
	}
	add("frequent", 4, 24*time.Hour)
	add("recent", 1, 0)
	add("tie-b", 1, 7*24*time.Hour)
	add("tie-a", 1, 7*24*time.Hour)
	add("old", 1, 100*24*time.Hour)
	add("missing", 10, 0)
	got := discoverFixture(t, []ProjectSource{{"claude", HarnessClaudeCode, root}}, now)
	want := []string{"frequent", "recent", "tie-a", "tie-b", "old", "missing"}
	if len(got) != len(want) {
		t.Fatalf("%+v", got)
	}
	for i, n := range want {
		if filepath.Base(got[i].Path) != n {
			t.Fatalf("rank %d: %+v", i, got)
		}
	}
}
