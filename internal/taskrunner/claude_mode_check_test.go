package taskrunner

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	claudecode "github.com/spacingmind/claude-agent-sdk-go"
	"github.com/spacingmind/smind/internal/taskrunner/fakeclaude"
)

func initFrame(field string) json.RawMessage {
	return json.RawMessage(`{"type":"system","subtype":"init","session_id":"s"` + field + `}`)
}

func TestClaudeModeMismatchNote(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name      string
		requested string
		raw       json.RawMessage
		want      []string // substrings; nil = no note
		notWant   []string
	}{
		{"auto honoured is silent", "auto", initFrame(`,"permissionMode":"auto"`), nil, nil},
		{"missing field (older CLI) is silent", "auto", initFrame(``), nil, nil},
		{"number is silent", "auto", initFrame(`,"permissionMode":7`), nil, nil},
		{"null is silent", "auto", initFrame(`,"permissionMode":null`), nil, nil},
		{"empty string is silent", "auto", initFrame(`,"permissionMode":""`), nil, nil},
		{"not JSON is silent", "auto", json.RawMessage(`not json`), nil, nil},
		{"empty request is silent", "", initFrame(`,"permissionMode":"default"`), nil, nil},
		{"auto downgraded to default", "auto", initFrame(`,"permissionMode":"default"`), []string{"Manual", "Auto mode", "permissions.disableAutoMode", "The mode shown for this run is the one requested"}, nil},
		{"bypass downgraded to default", "bypassPermissions", initFrame(`,"permissionMode":"default"`), []string{"permissions.disableBypassPermissionsMode"}, nil},
		{"acceptEdits downgraded to default", "acceptEdits", initFrame(`,"permissionMode":"default"`), []string{"Manual", "Accept file edits"}, nil},
		{"more permissive than requested warns", "default", initFrame(`,"permissionMode":"bypassPermissions"`), []string{"Warning:", "Bypass", "smind did not change the mode"}, nil},
		{"unknown mode is reported, never echoed, never as more permissive", "auto", initFrame(`,"permissionMode":"futureMode"`), []string{"does not know"}, []string{"futureMode", "Warning:"}},
		{"a hostile mode string is not echoed", "auto", initFrame(`,"permissionMode":"\u001b[31mEVIL\n` + strings.Repeat("x", 5000) + `"`), []string{"does not know"}, []string{"EVIL", "\u001b", "xxxxxxxx"}},
	}
	for _, c := range cases {
		c := c
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			got := claudeModeMismatchNote(c.requested, c.raw)
			if c.want == nil {
				if got != "" {
					t.Fatalf("note = %q, want none", got)
				}
				return
			}
			for _, w := range c.want {
				if !strings.Contains(got, w) {
					t.Fatalf("note %q lacks %q", got, w)
				}
			}
			for _, w := range c.notWant {
				if strings.Contains(got, w) {
					t.Fatalf("note %q must not contain %q", got, w)
				}
			}
		})
	}
}

func TestClaudeModeNoteNamesNoPathOrContent(t *testing.T) {
	t.Parallel()
	raw := json.RawMessage(`{"type":"system","subtype":"init","permissionMode":"default","cwd":"/home/secret/project","settings":"SUPERSECRET"}`)
	got := claudeModeMismatchNote("auto", raw)
	if got == "" || strings.Contains(got, "/home/secret") || strings.Contains(got, "SUPERSECRET") {
		t.Fatalf("note = %q: want a note without the init frame's other fields", got)
	}
}

// runModeInit runs one claude-native turn against the fake CLI's "mode-init"
// scenario and returns every event and the (unchanged) requested settings.
func runModeInit(t *testing.T, reported, requested string) []Event {
	t.Helper()
	if reported != "" {
		t.Setenv(fakeclaude.ReportedModeEnv, reported)
	}
	_, wm, _ := newTestStoreAndManager(t)
	task := newTestTaskUnder(t, wm)
	if err := os.WriteFile(filepath.Join(*task.WorktreePath, "scenario"), []byte("mode-init"), 0o644); err != nil {
		t.Fatalf("write scenario: %v", err)
	}
	r := claudeNativeRunner(t, wm)
	events := make(chan Event)
	errCh := make(chan error, 1)
	go func() {
		errCh <- r.RunPrompt(context.Background(), task.ID, task.ID, ProviderClaudeNative, "hi", denyAllDecider{}, PermissionSettings{Mode: requested}, "", testClaudeModel, events)
	}()
	got := drainEvents(events)
	if err := <-errCh; err != nil {
		t.Fatalf("RunPrompt() error = %v", err)
	}
	return got
}

func modeNotes(events []Event) []string {
	var notes []string
	for _, e := range events {
		if e.Type == EventTypeSessionNote && strings.Contains(e.Text, "Claude started in") {
			notes = append(notes, e.Text)
		}
	}
	return notes
}

func TestInitFrameModeMismatchNotesOnce(t *testing.T) {
	events := runModeInit(t, "default", ClaudeModeAuto)
	notes := modeNotes(events)
	if len(notes) != 1 || !strings.Contains(notes[0], "permissions.disableAutoMode") {
		t.Fatalf("mode notes = %v, want exactly one naming the auto-mode setting", notes)
	}
	for _, e := range events {
		// The run's stored mode is never rewritten: no permission_mode_changed from a mismatch.
		if e.Type == EventTypePermissionModeChanged {
			t.Fatalf("a mode mismatch must not emit %v (registry persists it and retries would re-send it)", e)
		}
	}
}

func TestInitFrameModeTwoInitFramesNoteOnce(t *testing.T) {
	t.Setenv(fakeclaude.RepeatInitEnv, "1")
	if notes := modeNotes(runModeInit(t, "default", ClaudeModeAuto)); len(notes) != 1 {
		t.Fatalf("mode notes = %v, want exactly one for two init frames in one spawn", notes)
	}
}

func TestInitFrameModeMatchIsSilent(t *testing.T) {
	if notes := modeNotes(runModeInit(t, "", ClaudeModeAuto)); len(notes) != 0 {
		t.Fatalf("matching mode produced notes %v", notes)
	}
}

func TestInitFrameModeMissingOrMalformedIsSilent(t *testing.T) {
	for _, reported := range []string{"-", "#"} {
		if notes := modeNotes(runModeInit(t, reported, ClaudeModeAuto)); len(notes) != 0 {
			t.Fatalf("reported %q produced notes %v, want none and the run to complete", reported, notes)
		}
	}
}

func TestInitFrameMorePermissiveWarns(t *testing.T) {
	notes := modeNotes(runModeInit(t, ClaudeModeBypass, ClaudeModeDefault))
	if len(notes) != 1 || !strings.HasPrefix(notes[0], "Warning:") {
		t.Fatalf("mode notes = %v, want one warning", notes)
	}
}

func TestInitFrameModeCheckDefaultsToAcceptEdits(t *testing.T) {
	// No mode requested: the run asks the CLI for acceptEdits, so a CLI that reports default is a mismatch against it.
	notes := modeNotes(runModeInit(t, ClaudeModeDefault, ""))
	if len(notes) != 1 || !strings.Contains(notes[0], "Accept file edits") {
		t.Fatalf("mode notes = %v, want one against acceptEdits", notes)
	}
}

func TestSetPermissionMode_EffectiveMismatch(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name      string
		requested string
		effective string
		want      []string // substrings in session note; nil = no note
		notWant   []string
	}{
		{
			name:      "downgraded auto to default emits mismatch note",
			requested: ClaudeModeAuto,
			effective: ClaudeModeDefault,
			want:      []string{"Claude is in", "Manual", "Auto mode", "permissions.disableAutoMode", "The mode shown for this run is the one requested"},
		},
		{
			name:      "more permissive effective mode warns",
			requested: ClaudeModeDefault,
			effective: ClaudeModeBypass,
			want:      []string{"Warning:", "Claude is in", "Bypass", "smind did not change the mode"},
		},
		{
			name:      "unknown effective mode is reported without echoing raw value",
			requested: ClaudeModeAuto,
			effective: "futureMode\x1b[31mEVIL",
			want:      []string{"does not know"},
			notWant:   []string{"futureMode", "EVIL", "Warning:"},
		},
		{
			name:      "matching effective mode is silent",
			requested: ClaudeModeAuto,
			effective: ClaudeModeAuto,
		},
		{
			name:      "empty effective mode (older CLI) is silent",
			requested: ClaudeModeAuto,
			effective: "",
		},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := New(nil)
			fake := &fakeClaudeModeClient{effectiveMode: tc.effective}
			events := make(chan Event, 4)
			r.trackClaudeSession(7, context.Background(), fake, events)

			if err := r.SetPermissionMode(context.Background(), 7, ProviderClaudeNative, tc.requested); err != nil {
				r.untrackClaudeClient(7)
				t.Fatalf("SetPermissionMode() error = %v", err)
			}
			r.untrackClaudeClient(7)
			if fake.mode != tc.requested {
				t.Fatalf("requested mode = %q, want %q", fake.mode, tc.requested)
			}
			close(events)
			var notes []string
			for e := range events {
				if e.Type == EventTypePermissionModeChanged {
					t.Fatalf("effective mode mismatch must not emit %v", e)
				}
				if e.Type == EventTypeSessionNote {
					notes = append(notes, e.Text)
				}
			}
			if tc.want == nil {
				if len(notes) != 0 {
					t.Fatalf("session notes = %v, want none", notes)
				}
				return
			}
			if len(notes) != 1 {
				t.Fatalf("session notes = %v, want exactly one", notes)
			}
			for _, w := range tc.want {
				if !strings.Contains(notes[0], w) {
					t.Fatalf("note %q lacks %q", notes[0], w)
				}
			}
			for _, nw := range tc.notWant {
				if strings.Contains(notes[0], nw) {
					t.Fatalf("note %q must not contain %q", notes[0], nw)
				}
			}
		})
	}

	t.Run("backend error returns error and emits no note", func(t *testing.T) {
		t.Parallel()
		r := New(nil)
		wantErr := errors.New("control request failed")
		fake := &fakeClaudeModeClient{modeErr: wantErr}
		events := make(chan Event, 4)
		r.trackClaudeSession(9, context.Background(), fake, events)

		err := r.SetPermissionMode(context.Background(), 9, ProviderClaudeNative, ClaudeModeAuto)
		r.untrackClaudeClient(9)
		if !errors.Is(err, wantErr) {
			t.Fatalf("SetPermissionMode() error = %v, want %v", err, wantErr)
		}
		close(events)
		for e := range events {
			t.Fatalf("unexpected event on error: %+v", e)
		}
	})
}

type blockingClaudeModeClient struct {
	entered   chan struct{}
	release   chan struct{}
	effective string
}

func (b *blockingClaudeModeClient) Prompt(context.Context, string, chan<- claudecode.Message) (claudecode.ResultMessage, error) {
	return claudecode.ResultMessage{}, nil
}
func (b *blockingClaudeModeClient) PromptBlocks(context.Context, []claudecode.PromptBlock, chan<- claudecode.Message) (claudecode.ResultMessage, error) {
	return claudecode.ResultMessage{}, nil
}
func (b *blockingClaudeModeClient) SetPermissionModeEffective(_ context.Context, _ string) (string, error) {
	if b.entered != nil {
		close(b.entered)
	}
	if b.release != nil {
		<-b.release
	}
	return b.effective, nil
}
func (b *blockingClaudeModeClient) SetModel(context.Context, *string) error { return nil }
func (b *blockingClaudeModeClient) Close() error                            { return nil }

func TestSetPermissionMode_EffectiveMismatch_ConcurrentTeardown(t *testing.T) {
	t.Parallel()

	t.Run("late_response_after_untrack_and_close_does_not_panic", func(t *testing.T) {
		t.Parallel()
		r := New(nil)
		client := &blockingClaudeModeClient{
			entered:   make(chan struct{}),
			release:   make(chan struct{}),
			effective: ClaudeModeDefault,
		}
		events := make(chan Event, 1)
		r.trackClaudeSession(11, context.Background(), client, events)

		errCh := make(chan error, 1)
		go func() {
			errCh <- r.SetPermissionMode(context.Background(), 11, ProviderClaudeNative, ClaudeModeAuto)
		}()

		<-client.entered
		r.untrackClaudeClient(11)
		close(events)
		close(client.release)

		select {
		case err := <-errCh:
			if err != nil {
				t.Fatalf("SetPermissionMode() error = %v, want nil", err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("SetPermissionMode() blocked after teardown")
		}
	})

	t.Run("blocked_send_unblocked_by_run_cancel_and_untrack", func(t *testing.T) {
		t.Parallel()
		r := New(nil)
		client := &blockingClaudeModeClient{
			entered:   make(chan struct{}),
			effective: ClaudeModeDefault,
		}
		runCtx, cancelRun := context.WithCancel(context.Background())
		// Unbuffered channel with no reader forces sendNote to block until
		// runCtx is cancelled; untrackClaudeClient runs concurrently and waits
		// for sendMu before closing events.
		events := make(chan Event)
		r.trackClaudeSession(12, runCtx, client, events)

		errCh := make(chan error, 1)
		go func() {
			errCh <- r.SetPermissionMode(context.Background(), 12, ProviderClaudeNative, ClaudeModeAuto)
		}()

		<-client.entered
		untracked := make(chan struct{})
		go func() {
			defer close(untracked)
			r.untrackClaudeClient(12)
			close(events)
		}()
		cancelRun()

		select {
		case err := <-errCh:
			if err != nil {
				t.Fatalf("SetPermissionMode() error = %v, want nil", err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("SetPermissionMode() deadlocked during teardown")
		}
		select {
		case <-untracked:
		case <-time.After(5 * time.Second):
			t.Fatal("untrackClaudeClient() deadlocked while sendNote was blocked")
		}
	})
}
