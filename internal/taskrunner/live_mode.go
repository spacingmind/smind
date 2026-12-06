package taskrunner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"sync"

	"github.com/spacingmind/smind/internal/acp"
	"github.com/spacingmind/smind/internal/providers"
)

// claudeAllowBypassFlag is Claude Code's --allow-dangerously-skip-permissions
// (sent via claudecode.WithExtraArgs, which adds the leading dashes): it
// lets a session later switch into bypassPermissions mid-run. Paseo always
// launches with it (allowDangerouslySkipPermissions: true) for the same
// reason; on its own it changes nothing about what the session may do.
const claudeAllowBypassFlag = "allow-dangerously-skip-permissions"

// claudeReplayUserMessagesFlag is Claude Code's --replay-user-messages.
// The CLI then echoes the user line, which anchors a mid-turn steer
// (ADR-0021 amendment). It shares the WithExtraArgs map with the bypass
// flag, because WithExtraArgs replaces the map.
const claudeReplayUserMessagesFlag = "replay-user-messages"

// ErrModeSwitchNotSupported is returned (wrapped) by SetPermissionMode for
// a provider whose permission mode only applies when its session starts
// -- Codex, whose approvalPolicy/sandbox ride on thread/start.
var ErrModeSwitchNotSupported = errors.New("switching permission mode mid-run is not supported for this provider")

// claudeSessionState pairs a live Claude Code client with its run's event
// channel so mid-turn control calls (SetPermissionMode) can emit session notes
// without racing against RunPrompt closing events at turn end.
type claudeSessionState struct {
	client claudeBackend

	// ctlMu serialises writes to the CLI's stdin (steer Query, set_permission_mode, set_model); one control line at a time.
	ctlMu  sync.Mutex
	sendMu sync.Mutex
	closed bool
	events chan<- Event
	runCtx context.Context
}

func (s *claudeSessionState) close() {
	s.sendMu.Lock()
	s.closed = true
	s.sendMu.Unlock()
}

func (s *claudeSessionState) sendNote(ctx context.Context, note string) {
	log.Printf("taskrunner: %s", note)
	s.sendMu.Lock()
	defer s.sendMu.Unlock()
	if s.closed || s.events == nil {
		return
	}
	select {
	case s.events <- Event{Type: EventTypeSessionNote, Text: note}:
	case <-s.runCtx.Done():
	case <-ctx.Done():
	}
}

// trackClaudeSession records chatID's live Claude Code client and event stream
// so SetPermissionMode can reach it mid-turn and emit mismatch notes.
func (r *Runner) trackClaudeSession(chatID int64, runCtx context.Context, client claudeBackend, events chan<- Event) {
	if runCtx == nil {
		runCtx = context.Background()
	}
	r.sessionMu.Lock()
	defer r.sessionMu.Unlock()
	r.claudeClients[chatID] = &claudeSessionState{
		client: client,
		events: events,
		runCtx: runCtx,
	}
}

// trackClaudeClient records chatID's live Claude Code client without an event
// stream (used by unit tests that exercise SetPermissionMode / SetModel without
// a full RunPrompt).
func (r *Runner) trackClaudeClient(chatID int64, client claudeBackend) {
	r.trackClaudeSession(chatID, context.Background(), client, nil)
}

// RunPID returns the tracked provider process id for chatID, or 0 if none.
func (r *Runner) RunPID(chatID int64) int {
	r.sessionMu.Lock()
	defer r.sessionMu.Unlock()
	if s := r.claudeClients[chatID]; s != nil && s.client != nil {
		type pidder interface{ PID() int }
		if p, ok := s.client.(pidder); ok {
			return p.PID()
		}
	}
	return 0
}

func (r *Runner) untrackClaudeClient(chatID int64) {
	r.sessionMu.Lock()
	s := r.claudeClients[chatID]
	delete(r.claudeClients, chatID)
	delete(r.claudeModels, chatID)
	r.sessionMu.Unlock()
	if s != nil {
		s.close()
	}
}

// SetPermissionMode switches chatID's live session to mode, using the
// provider's own mechanism (ADR-0019): Claude Code's set_permission_mode
// control request, or an ACP agent's session/set_mode (or its mode config
// option). Codex fails with ErrModeSwitchNotSupported. A chat with no live
// session fails rather than silently no-opping.
func (r *Runner) SetPermissionMode(ctx context.Context, chatID int64, provider Provider, mode string) error {
	switch {
	case r.isClaude(provider):
		r.sessionMu.Lock()
		s := r.claudeClients[chatID]
		r.sessionMu.Unlock()
		if s == nil {
			return fmt.Errorf("taskrunner: set permission mode: no live claude-native session for chat %d", chatID)
		}
		// Same stdin lock as a steer Query: the CLI reads one control line at a time.
		s.ctlMu.Lock()
		effective, err := s.client.SetPermissionModeEffective(ctx, mode)
		s.ctlMu.Unlock()
		if err != nil {
			return fmt.Errorf("taskrunner: set permission mode on chat %d: %w", chatID, err)
		}
		if note := claudeModeSwitchMismatchNote(mode, effective); note != "" {
			s.sendNote(ctx, note)
		}
		return nil
	case r.isACP(provider):
		r.sessionMu.Lock()
		s, ok := r.acpSessions[chatID]
		var (
			client    acpBackend
			sessionID string
			options   []acp.ConfigOption
		)
		if ok {
			client, sessionID, options = s.client, s.sessionID, s.options
		}
		r.sessionMu.Unlock()
		if client == nil {
			return fmt.Errorf("taskrunner: set permission mode: no live ACP session for chat %d", chatID)
		}
		spec, haveSpec := r.providerRegistry().Get(string(provider))
		wireMode, synthetic := resolveACPAutoAcceptMode(spec, haveSpec, mode)
		updated, err := applyACPMode(ctx, client, sessionID, options, wireMode)
		if err != nil {
			return fmt.Errorf("taskrunner: set permission mode on chat %d: %w", chatID, err)
		}
		r.updateACPSessionOptions(chatID, sessionID, updated)
		if synthetic {
			r.setACPSessionSyntheticMode(chatID, sessionID, spec.ACPOptions.AutoAcceptMode.Mode.ID)
		} else {
			r.setACPSessionSyntheticMode(chatID, sessionID, "")
		}
		return nil
	default:
		return fmt.Errorf("taskrunner: set permission mode: %s: %w", provider, ErrModeSwitchNotSupported)
	}
}

// applyACPMode puts sessionID into mode, using whichever mechanism the
// agent advertised: session/set_mode for SessionModeState modes (whose
// current mode the acp.Client keeps up to date, including the agent's own
// current_mode_update notifications), or session/set_config_option for a
// category-"mode" config option. An empty mode, or the mode the session is
// already in, sends nothing. An agent advertising no modes at all accepts
// only ACPModeDefault (the "leave it as it starts" fallback) and fails for
// anything else.
//
// It returns options as they stand after the call -- merged with the
// agent's set_config_option response when that path was taken -- so the
// caller can keep its tracked copy current; otherwise the next switch
// would compare against the currentValue captured at session start.
func applyACPMode(ctx context.Context, client acpBackend, sessionID string, options []acp.ConfigOption, mode string) ([]acp.ConfigOption, error) {
	if mode == "" {
		return options, nil
	}
	if m, ok := client.SessionModes(sessionID); ok && len(m.AvailableModes) > 0 {
		if m.CurrentModeID == mode || (mode == ACPModeDefault && !hasSessionMode(m, mode)) {
			return options, nil
		}
		return options, client.SetSessionMode(ctx, sessionID, mode)
	}
	if c, ok := deriveACPModes(nil, options); ok {
		if c.defaultMode == mode || (mode == ACPModeDefault && !hasCatalogMode(c, mode)) {
			return options, nil
		}
		returned, err := client.SetSessionConfigOption(ctx, sessionID, c.configID, mode)
		if err != nil {
			return options, err
		}
		return mergeConfigOptions(options, returned), nil
	}
	if mode == ACPModeDefault {
		return options, nil
	}
	return options, fmt.Errorf("agent advertises no permission modes")
}

// hasSessionMode / hasCatalogMode report whether the agent actually
// advertises a mode with id -- ACPModeDefault is only ever *sent* to an
// agent that has a mode by that name; for any other agent it is smind's
// "leave the agent in its own start mode" fallback (the id a run gets
// before the agent's own modes are discovered).
func hasSessionMode(m acp.SessionModeState, id string) bool {
	for _, am := range m.AvailableModes {
		if am.ID == id {
			return true
		}
	}
	return false
}

func hasCatalogMode(c acpModeCatalog, id string) bool {
	for _, cm := range c.modes {
		if cm.ID == id {
			return true
		}
	}
	return false
}

// currentACPMode reports the mode sessionID is actually in, from the
// agent's SessionModeState or its mode config option; ok is false for an
// agent that advertises no modes at all.
func currentACPMode(client acpBackend, sessionID string, options []acp.ConfigOption) (string, bool) {
	if m, ok := client.SessionModes(sessionID); ok && len(m.AvailableModes) > 0 {
		return m.CurrentModeID, m.CurrentModeID != ""
	}
	if c, ok := deriveACPModes(nil, options); ok {
		return c.defaultMode, c.defaultMode != ""
	}
	return "", false
}

// mapReportedACPMode translates a wire mode reported by the agent back to the
// active synthetic auto-accept mode when the wire mode still matches the
// synthetic mode's NativeMode, preventing a current_mode_update from
// desynchronizing the UI from the live auto-approve policy. If the agent
// switched to a different wire mode (e.g. "plan"), keepSynthetic is false so
// both UI and policy follow the agent's new mode.
func mapReportedACPMode(spec providers.Spec, haveSpec bool, syntheticMode, wireMode string) (reported string, keepSynthetic bool) {
	if syntheticMode != "" && haveSpec && spec.ACPOptions.AutoAcceptMode != nil && wireMode == spec.ACPOptions.AutoAcceptMode.NativeMode {
		return syntheticMode, true
	}
	return wireMode, false
}

// reportedModeFromUpdate extracts currentModeId directly from a
// current_mode_update frame so back-to-back updates are forwarded in order
// without racing against Client.SessionModes, falling back to currentACPMode
// if u.Raw is absent.
func reportedModeFromUpdate(u acp.SessionUpdate, client acpBackend, sessionID string) (string, bool) {
	if len(u.Raw) > 0 {
		var payload struct {
			CurrentModeID string `json:"currentModeId"`
		}
		if err := json.Unmarshal(u.Raw, &payload); err == nil && payload.CurrentModeID != "" {
			return payload.CurrentModeID, true
		}
	}
	return currentACPMode(client, sessionID, nil)
}

// mergeConfigOptions overlays an agent's set_config_option response onto
// the tracked option list. ACP says the response is the full list, but
// agents in the wild echo only the changed option, sometimes without its
// category/type/choices -- so a returned option replaces its tracked twin
// field by field, keeping whatever the response left empty, and a
// returned option the list didn't have is appended.
func mergeConfigOptions(existing, returned []acp.ConfigOption) []acp.ConfigOption {
	out := append([]acp.ConfigOption(nil), existing...)
	for _, r := range returned {
		i := -1
		for j := range out {
			if out[j].ConfigID == r.ConfigID {
				i = j
				break
			}
		}
		if i < 0 {
			out = append(out, r)
			continue
		}
		old := out[i]
		if r.Name == "" {
			r.Name = old.Name
		}
		if r.Description == "" {
			r.Description = old.Description
		}
		if r.Category == "" {
			r.Category = old.Category
		}
		if r.Type == "" {
			r.Type = old.Type
		}
		if len(r.CurrentValue) == 0 {
			r.CurrentValue = old.CurrentValue
		}
		if len(r.Options) == 0 {
			r.Options = old.Options
		}
		out[i] = r
	}
	return out
}

// applyACPModel makes the agent's model option the requested model before
// the first prompt (ADR-0025): nothing when model is empty, the agent
// advertises no model option (the agent is the only judge then, so a model
// it can't set is an error), or the option already holds that value.
// Returns the options as the agent reports them after the change, like
// applyACPMode. An agent-side rejection is returned as-is, failing the
// run start with the agent's own error.
func applyACPModel(ctx context.Context, client acpBackend, sessionID string, options []acp.ConfigOption, model string) ([]acp.ConfigOption, error) {
	if model == "" {
		return options, nil
	}
	c, ok := deriveACPModels(options)
	if !ok {
		return options, fmt.Errorf("agent advertises no model option")
	}
	if c.current == model {
		return options, nil
	}
	returned, err := client.SetSessionConfigOption(ctx, sessionID, c.configID, model)
	if err != nil {
		return options, err
	}
	return mergeConfigOptions(options, returned), nil
}

// applyACPThinkingLevel sets the session's thought_level config option when
// level is non-empty and the current session's own thought_level options list
// includes level. If the current session advertises no thought_level option or
// does not list level, it sends nothing and returns a human-readable drop note
// so an inherited level never fails a run.
func applyACPThinkingLevel(ctx context.Context, client acpBackend, sessionID string, options []acp.ConfigOption, level ThinkingLevel) ([]acp.ConfigOption, string, error) {
	if level == "" {
		return options, "", nil
	}
	configID, efforts, current, ok := deriveACPThinkingOptions(options)
	if !ok {
		return options, fmt.Sprintf("reasoning level %q is not supported by this session; using the provider default", level), nil
	}
	supported := false
	for _, e := range efforts {
		if e.ID == string(level) {
			supported = true
			break
		}
	}
	if !supported {
		return options, fmt.Sprintf("reasoning level %q is not supported by this session; using the provider default", level), nil
	}
	if current == string(level) {
		return options, "", nil
	}
	returned, err := client.SetSessionConfigOption(ctx, sessionID, configID, string(level))
	if err != nil {
		return options, "", err
	}
	return mergeConfigOptions(options, returned), "", nil
}
