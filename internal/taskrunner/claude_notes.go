package taskrunner

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"

	claudecode "github.com/spacingmind/claude-agent-sdk-go"
)

const (
	noteMaxChars       = 300
	maxPluginNotes     = 5
	hookSilenceLimit   = 90 * time.Second // three missed 30 s heartbeats
	hookWatchTickEvery = 15 * time.Second
)

// claudeNotes turns the CLI's system frames that the runner used to drop into
// session notes: informational warnings/errors and plugins that did not load.
// One per run (it de-duplicates); the forwarder goroutine is its only caller.
type claudeNotes struct {
	seen map[string]bool
	// secrets are provider secret values to blank out of any note text.
	secrets []string
}

func newClaudeNotes(secrets ...string) *claudeNotes {
	return &claudeNotes{seen: map[string]bool{}, secrets: secrets}
}

// isHookFrame says a message is a hook lifecycle or heartbeat frame: liveness
// for hookWatch, nothing for the timeline, the stream coalescer or the
// "last event" text of a CLI exit.
func isHookFrame(msg claudecode.Message) bool {
	switch m := msg.(type) {
	case claudecode.HookEventMessage:
		return true
	case claudecode.SystemMessage:
		return m.Subtype == "hook_progress"
	}
	return false
}

// hidePathsAndURLs hides what a CLI message may carry that must not reach the timeline,
// the relay or the log: an absolute or home path, a URL.
func hidePathsAndURLs(s string) string {
	fields := strings.Fields(s)
	for i, f := range fields {
		bare := strings.Trim(f, "\"'`()[]<>,;:")
		switch {
		case strings.Contains(bare, "://"):
			fields[i] = "<url>"
		case strings.HasPrefix(bare, "/"), strings.HasPrefix(bare, "~/"), len(bare) > 2 && bare[1] == ':' && (bare[2] == '\\' || bare[2] == '/'):
			fields[i] = "<path>"
		}
	}
	out := strings.Join(fields, " ")
	// A path or URL glued to other text (key=/home/x, (file:///y)).
	out = embeddedURL.ReplaceAllString(out, "<url>")
	return embeddedPath.ReplaceAllString(out, "$1<path>")
}

var (
	embeddedURL  = regexp.MustCompile(`[A-Za-z][A-Za-z0-9+.-]*://[^\s"'<>)]*`)
	embeddedPath = regexp.MustCompile(`([=:(\[,])(?:~|/)[^\s"'<>)\]]*`)
)

// oneLine collapses whitespace, hides paths/URLs and caps the text.
func oneLine(s string) string {
	s = hidePathsAndURLs(s)
	if r := []rune(s); len(r) > noteMaxChars {
		s = string(r[:noteMaxChars]) + "…"
	}
	return s
}

// notes returns the session notes for one CLI message ("" frames give none).
func (n *claudeNotes) notes(msg claudecode.Message) []string {
	sys, ok := msg.(claudecode.SystemMessage)
	if !ok {
		return nil
	}
	var out []string
	add := func(s string) {
		s = scrubSecrets(s, n.secrets)
		if s != "" && !n.seen[s] {
			n.seen[s] = true
			out = append(out, s)
		}
	}
	switch sys.Subtype {
	case "informational":
		var w struct {
			Content string `json:"content"`
			Level   string `json:"level"`
		}
		if json.Unmarshal(sys.Raw, &w) != nil || strings.TrimSpace(w.Content) == "" {
			return nil
		}
		if w.Level == "warning" || w.Level == "error" {
			add(fmt.Sprintf("claude-native %s: %s", w.Level, oneLine(w.Content)))
		}
	case "init":
		var w struct {
			Errors   []pluginProblem `json:"plugin_errors"`
			Warnings []pluginProblem `json:"plugin_warnings"`
		}
		if json.Unmarshal(sys.Raw, &w) != nil {
			return nil
		}
		all := make([]string, 0, len(w.Errors)+len(w.Warnings))
		for _, p := range w.Errors {
			all = append(all, p.text("did not load"))
		}
		for _, p := range w.Warnings {
			all = append(all, p.text("warning"))
		}
		for i, s := range all {
			if i == maxPluginNotes {
				add(fmt.Sprintf("claude-native: %d more plugin problems", len(all)-maxPluginNotes))
				break
			}
			add(s)
		}
	}
	return out
}

// pluginProblem is one plugin_errors / plugin_warnings row; its path (a local
// directory or URL) is deliberately never shown.
type pluginProblem struct {
	Plugin  string `json:"plugin"`
	Message string `json:"message"`
}

func (p pluginProblem) text(what string) string {
	name := oneLine(p.Plugin)
	if name == "" {
		name = "a plugin"
	}
	s := fmt.Sprintf("claude-native plugin %s: %s", name, what)
	if m := oneLine(p.Message); m != "" {
		s += ": " + m
	}
	return s
}

// hookWatch tracks the CLI's hook frames (hook_started, hook_progress = the
// 30 s heartbeat, hook_response). It only says a hook went quiet; it never
// stops a run, and silence with no hook in flight is not a stall signal (a
// long tool call or a long think is legitimate).
type hookWatch struct {
	mu       sync.Mutex
	now      func() time.Time
	inFlight int
	name     string
	last     time.Time
	noted    bool
}

func newHookWatch(now func() time.Time) *hookWatch { return &hookWatch{now: now} }

func (w *hookWatch) observe(msg claudecode.Message) {
	w.mu.Lock()
	defer w.mu.Unlock()
	switch m := msg.(type) {
	case claudecode.HookEventMessage:
		switch m.Subtype {
		case "hook_started":
			w.inFlight++
			w.name = m.HookEventName
		case "hook_response":
			if w.inFlight > 0 {
				w.inFlight--
			}
		default:
			return
		}
	case claudecode.SystemMessage:
		if m.Subtype != "hook_progress" {
			return
		}
		var h struct {
			Event string `json:"hook_event"`
		}
		if json.Unmarshal(m.Raw, &h) == nil && h.Event != "" {
			w.name = h.Event
		}
	default:
		return
	}
	w.last = w.now()
	w.noted = false
}

// check returns the stall note when a hook is in flight and its heartbeat has
// been silent for hookSilenceLimit; once per silence (a beat re-arms it).
func (w *hookWatch) check() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.inFlight == 0 || w.noted || w.now().Sub(w.last) < hookSilenceLimit {
		return ""
	}
	w.noted = true
	return fmt.Sprintf("claude-native: a %s hook has not reported for %d s (it may be stuck)", oneLine(w.name), int(hookSilenceLimit/time.Second))
}

// run polls check until ctx ends, sending each note as a session note.
func (w *hookWatch) run(ctx context.Context, send func(string)) {
	t := time.NewTicker(hookWatchTickEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if s := w.check(); s != "" {
				send(s)
			}
		}
	}
}
