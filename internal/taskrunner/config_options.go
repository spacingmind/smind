package taskrunner

import (
	"context"
	"errors"
	"fmt"

	"github.com/spacingmind/smind/internal/acp"
	"github.com/spacingmind/smind/internal/providers"
)

// ErrConfigOptionsNotSupported is returned (wrapped) by
// SetSessionConfigOption for providers whose agent protocol isn't ACP and
// therefore has no session config options at all -- Claude Code native and
// Codex native. Callers use errors.Is to distinguish "this provider can
// never do this" from "this ACP session isn't live right now".
var ErrConfigOptionsNotSupported = errors.New("config options are not supported for this provider")

// acpSessionState is Runner's bookkeeping for one chat's ACP session.
// options is populated at session creation, refreshed whenever the agent
// confirms a change (a config option, or a mode applied as one -- see
// updateACPSessionOptions), and retained after the turn ends (ConfigOptions keeps reporting what the agent
// advertised); client is the live session's connection and is set to nil
// the moment the turn's subprocess exits, since SetSessionConfigOption can
// only ever apply to a session that's still alive.
type acpSessionState struct {
	sessionID     string
	client        acpBackend
	options       []acp.ConfigOption
	syntheticMode string
}

// trackACPSession records (under Runner's own lock) the session runACP
// just created, replacing any prior state for the chat -- a chat's turns
// are strictly one-session-at-a-time from the Registry's perspective (see
// docs/decisions/0016-multiple-chats-per-task.md §4: Registry.Start
// rejects a second concurrent run on the same chat), and the newest
// session is the only one a config-option call could ever reach.
func (r *Runner) trackACPSession(chatID int64, sessionID string, client acpBackend, options []acp.ConfigOption) {
	r.sessionMu.Lock()
	defer r.sessionMu.Unlock()
	r.acpSessions[chatID] = &acpSessionState{sessionID: sessionID, client: client, options: options}
	pruneIdleACPSessions(r.acpSessions, maxIdleACPSessions)
}

// maxIdleACPSessions bounds how many chats' finished (client == nil) session
// state stays tracked; without it the map gains an entry per chat ever run and
// never shrinks (#1376). An evicted chat re-tracks on its next run.
const maxIdleACPSessions = 256

// pruneIdleACPSessions deletes idle entries until at most limit remain. Live
// sessions (client != nil) are never touched. Map order is arbitrary, which is
// fine: any idle entry is equally cheap to lose.
func pruneIdleACPSessions(m map[int64]*acpSessionState, limit int) {
	idle := 0
	for _, s := range m {
		if s.client == nil {
			idle++
		}
	}
	for id, s := range m {
		if idle <= limit {
			return
		}
		if s.client == nil {
			delete(m, id)
			idle--
		}
	}
}

// updateACPSessionOptions replaces chatID's tracked option list after a
// change the agent confirmed -- only if sessionID is still the tracked
// session (a newer turn's session must not be clobbered by a late reply
// for an old one).
func (r *Runner) updateACPSessionOptions(chatID int64, sessionID string, options []acp.ConfigOption) {
	r.sessionMu.Lock()
	defer r.sessionMu.Unlock()
	if s, ok := r.acpSessions[chatID]; ok && s.sessionID == sessionID {
		s.options = options
	}
}

func (r *Runner) setACPSessionSyntheticMode(chatID int64, sessionID, mode string) {
	r.sessionMu.Lock()
	defer r.sessionMu.Unlock()
	if s, ok := r.acpSessions[chatID]; ok && s.sessionID == sessionID {
		s.syntheticMode = mode
	}
}

func (r *Runner) acpSessionSyntheticMode(chatID int64, sessionID string) string {
	r.sessionMu.Lock()
	defer r.sessionMu.Unlock()
	if s, ok := r.acpSessions[chatID]; ok && s.sessionID == sessionID {
		return s.syntheticMode
	}
	return ""
}

// endACPTurn marks the chat's tracked session as no longer live, keeping
// the discovered options. Called from runACP's teardown, before the client
// is closed.
func (r *Runner) endACPTurn(chatID int64) {
	r.sessionMu.Lock()
	defer r.sessionMu.Unlock()
	if s, ok := r.acpSessions[chatID]; ok {
		s.client = nil
	}
}

// ConfigOptions returns the config options the agent advertised for
// chatID's ACP session, discovered once at session creation. A provider
// that doesn't speak ACP (claude-native, codex-native), or a chat whose
// ACP session hasn't been created yet, reports an empty list.
func (r *Runner) ConfigOptions(chatID int64, provider Provider) []acp.ConfigOption {
	if r.isClaude(provider) {
		return r.claudeConfigOptions(chatID)
	}
	if !r.isACP(provider) {
		return nil
	}
	r.sessionMu.Lock()
	defer r.sessionMu.Unlock()
	if s, ok := r.acpSessions[chatID]; ok {
		return append([]acp.ConfigOption(nil), s.options...)
	}
	return nil
}

// SetSessionConfigOption sets one config option on chatID's live ACP
// session (acp.Client.SetSessionConfigOption), returning the session's
// full option list with current values as the agent reports them after
// the change. For a provider that doesn't speak ACP it always fails with
// an error wrapping ErrConfigOptionsNotSupported; for an ACP provider
// whose session isn't currently live (turn not running, or finished), it
// fails rather than silently no-opping.
func (r *Runner) SetSessionConfigOption(ctx context.Context, chatID int64, provider Provider, configID, value string) ([]acp.ConfigOption, error) {
	if r.isClaude(provider) {
		return r.setClaudeConfigOption(ctx, chatID, configID, value)
	}
	if r.runnerOf(provider) == providers.RunnerCodex && configID == acpModelConfigCategory {
		return nil, ErrCodexModelNextRun
	}
	if !r.isACP(provider) {
		return nil, fmt.Errorf("taskrunner: set config option: %s: %w", provider, ErrConfigOptionsNotSupported)
	}

	r.sessionMu.Lock()
	s, ok := r.acpSessions[chatID]
	var client acpBackend
	var sessionID string
	if ok {
		client, sessionID = s.client, s.sessionID
	}
	r.sessionMu.Unlock()

	if client == nil {
		return nil, fmt.Errorf("taskrunner: set config option: no live ACP session for chat %d", chatID)
	}

	opts, err := client.SetSessionConfigOption(ctx, sessionID, configID, value)
	if err != nil {
		return nil, fmt.Errorf("taskrunner: set config option on chat %d: %w", chatID, err)
	}
	// Keep the tracked copy current too: ConfigOptions and a later
	// permission-mode switch (a mode may itself be a config option) read
	// it.
	r.sessionMu.Lock()
	if s, ok := r.acpSessions[chatID]; ok && s.sessionID == sessionID {
		s.options = mergeConfigOptions(s.options, opts)
	}
	r.sessionMu.Unlock()
	return opts, nil
}
