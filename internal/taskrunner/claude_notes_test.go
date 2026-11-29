package taskrunner

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	claudecode "github.com/spacingmind/claude-agent-sdk-go"
)

func sysMsg(subtype, raw string) claudecode.SystemMessage {
	return claudecode.SystemMessage{Subtype: subtype, Raw: json.RawMessage(raw)}
}

func Test_claudeSystemNotes_informational_levels(t *testing.T) {
	t.Parallel()
	n := newClaudeNotes()
	for _, level := range []string{"notice", "info", ""} {
		if got := n.notes(sysMsg("informational", `{"type":"system","subtype":"informational","content":"hello","level":"`+level+`"}`)); len(got) != 0 {
			t.Errorf("level %q gave %v, want none", level, got)
		}
	}
	for _, level := range []string{"warning", "error"} {
		got := n.notes(sysMsg("informational", `{"subtype":"informational","content":"Git Bash wasn't found","level":"`+level+`"}`+"\n"))
		if len(got) != 1 || !strings.Contains(got[0], "Git Bash wasn't found") || !strings.Contains(got[0], "claude-native") {
			t.Errorf("level %q gave %v", level, got)
		}
		n = newClaudeNotes()
	}
}

func Test_claudeSystemNotes_dedupes_repeats(t *testing.T) {
	t.Parallel()
	n := newClaudeNotes()
	m := sysMsg("informational", `{"subtype":"informational","content":"a hook failed","level":"warning"}`)
	if len(n.notes(m)) != 1 || len(n.notes(m)) != 0 {
		t.Fatal("the same text must yield one note")
	}
}

func Test_claudeSystemNotes_plugin_errors_hide_paths(t *testing.T) {
	t.Parallel()
	n := newClaudeNotes()
	got := n.notes(sysMsg("init", `{"subtype":"init","plugin_errors":[{"plugin":"acme","type":"load","message":"manifest invalid","path":"/Users/x/secret-dir"}],"plugin_warnings":[{"plugin":"beta","type":"x","message":"deprecated"}]}`))
	if len(got) != 2 || !strings.Contains(got[0], "acme") || !strings.Contains(got[0], "manifest invalid") || !strings.Contains(got[1], "beta") {
		t.Fatalf("notes = %v", got)
	}
	for _, g := range got {
		if strings.Contains(g, "secret-dir") {
			t.Fatalf("note leaks a path: %q", g)
		}
	}
	var many strings.Builder
	many.WriteString(`{"subtype":"init","plugin_errors":[`)
	for i := 0; i < 8; i++ {
		if i > 0 {
			many.WriteString(",")
		}
		many.WriteString(`{"plugin":"p` + string(rune('a'+i)) + `","type":"t","message":"m"}`)
	}
	many.WriteString(`]}`)
	got = newClaudeNotes().notes(sysMsg("init", many.String()))
	if len(got) != 6 || !strings.Contains(got[5], "3 more") {
		t.Fatalf("capped notes = %v", got)
	}
}

type fakeClock struct{ now time.Time }

func (c *fakeClock) Now() time.Time { return c.now }

func hookMsg(subtype string) claudecode.Message {
	if subtype == "hook_progress" {
		return sysMsg("hook_progress", `{"subtype":"hook_progress","hook_event":"PreToolUse","hook_name":"slow"}`)
	}
	return claudecode.HookEventMessage{Subtype: subtype, HookEventName: "PreToolUse"}
}

func Test_hookWatch_notes_a_silent_hook_once_and_rearms(t *testing.T) {
	t.Parallel()
	c := &fakeClock{now: time.Unix(1000, 0)}
	w := newHookWatch(c.Now)
	w.observe(hookMsg("hook_started"))
	c.now = c.now.Add(60 * time.Second)
	if got := w.check(); got != "" {
		t.Fatalf("at 60s got %q", got)
	}
	w.observe(hookMsg("hook_progress"))
	c.now = c.now.Add(89 * time.Second)
	if got := w.check(); got != "" {
		t.Fatalf("89s after a beat got %q", got)
	}
	c.now = c.now.Add(2 * time.Second)
	got := w.check()
	if got == "" || !strings.Contains(got, "PreToolUse") {
		t.Fatalf("at 91s got %q, want a stall note", got)
	}
	if again := w.check(); again != "" {
		t.Fatalf("second check = %q, want one note per silence", again)
	}
	w.observe(hookMsg("hook_progress"))
	c.now = c.now.Add(100 * time.Second)
	if w.check() == "" {
		t.Fatal("a returning beat must re-arm the note")
	}
}

func Test_hookWatch_quiet_without_a_hook_in_flight(t *testing.T) {
	t.Parallel()
	c := &fakeClock{now: time.Unix(1000, 0)}
	w := newHookWatch(c.Now)
	c.now = c.now.Add(time.Hour)
	if got := w.check(); got != "" {
		t.Fatalf("got %q with no hook in flight", got)
	}
}

func Test_hookWatch_quiet_after_the_hook_responds(t *testing.T) {
	t.Parallel()
	c := &fakeClock{now: time.Unix(1000, 0)}
	w := newHookWatch(c.Now)
	w.observe(hookMsg("hook_started"))
	w.observe(hookMsg("hook_response"))
	c.now = c.now.Add(time.Hour)
	if got := w.check(); got != "" {
		t.Fatalf("got %q after the hook answered", got)
	}
}

// TestRunner_RunPrompt_ClaudeNativeSystemNotes: the CLI's plugin errors and
// warning-level informational frames reach the run as session notes (once
// each, no plugin path), and a notice-level frame stays silent.
func TestRunner_RunPrompt_ClaudeNativeSystemNotes(t *testing.T) {
	_, wm, _ := newTestStoreAndManager(t)
	task := newTestTaskUnder(t, wm)
	if err := os.WriteFile(filepath.Join(*task.WorktreePath, "scenario"), []byte("system-notes"), 0o644); err != nil {
		t.Fatalf("write scenario: %v", err)
	}
	r := claudeNativeRunner(t, wm)
	events := make(chan Event)
	errCh := make(chan error, 1)
	go func() {
		errCh <- r.RunPrompt(context.Background(), task.ID, task.ID, ProviderClaudeNative, "hi", denyAllDecider{}, PermissionSettings{}, "", testClaudeModel, events)
	}()
	got := drainEvents(events)
	if err := <-errCh; err != nil {
		t.Fatalf("RunPrompt() error = %v", err)
	}
	var notes []string
	for _, e := range got {
		if e.Type == EventTypeSessionNote {
			notes = append(notes, e.Text)
		}
	}
	joined := strings.Join(notes, "\n")
	if len(notes) != 2 || !strings.Contains(joined, "acme") || !strings.Contains(joined, "a hook callback failed") ||
		strings.Contains(joined, "just so you know") || strings.Contains(joined, "private/plugin-dir") {
		t.Fatalf("session notes = %v", notes)
	}
}

func Test_claudeSystemNotes_hide_paths_urls_and_secrets_inside_the_message(t *testing.T) {
	t.Parallel()
	n := newClaudeNotes("tok-SECRET123")
	got := n.notes(sysMsg("init", `{"subtype":"init","plugin_errors":[{"plugin":"acme","type":"load","message":"Failed to load /Users/x/.claude/plugins/foo/plugin.json from https://u:tok-SECRET123@m.example/p (C:\\Users\\x\\p)"}]}`))
	got = append(got, n.notes(sysMsg("informational", `{"subtype":"informational","content":"cannot read ~/.ssh/config","level":"warning"}`))...)
	joined := strings.Join(got, "\n")
	for _, bad := range []string{"/Users", ".claude", "https://", "SECRET123", "~/.ssh", `C:\`} {
		if strings.Contains(joined, bad) {
			t.Errorf("notes leak %q: %v", bad, got)
		}
	}
	if len(got) != 2 || !strings.Contains(joined, "Failed to load") {
		t.Errorf("notes = %v", got)
	}
}

func Test_hook_frames_do_not_move_the_last_event_or_flush_text(t *testing.T) {
	t.Parallel()
	p := &claudeStreamProbe{}
	p.observe(claudecode.AssistantMessage{})
	p.observe(hookMsg("hook_progress"))
	p.observe(hookMsg("hook_started"))
	if p.lastType != "assistant" {
		t.Errorf("lastType = %q, want assistant", p.lastType)
	}
	if !isHookFrame(hookMsg("hook_response")) || isHookFrame(sysMsg("init", `{}`)) {
		t.Error("isHookFrame misclassifies")
	}
}

func Test_claudeSystemNotes_hide_a_path_glued_to_a_key(t *testing.T) {
	t.Parallel()
	got := newClaudeNotes().notes(sysMsg("informational", `{"subtype":"informational","content":"bad config dir=/home/x/.claude and file:///Users/y/z plus opt=~/secret/p, ok","level":"warning"}`))
	if len(got) != 1 {
		t.Fatalf("notes = %v", got)
	}
	for _, bad := range []string{"/home", "/Users", "~/secret", "file://", ".claude"} {
		if strings.Contains(got[0], bad) {
			t.Errorf("note leaks %q: %q", bad, got[0])
		}
	}
	if !strings.Contains(got[0], "bad config") || !strings.Contains(got[0], "ok") {
		t.Errorf("note lost its words: %q", got[0])
	}
}
