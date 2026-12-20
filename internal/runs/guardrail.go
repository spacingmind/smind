package runs

import (
	"fmt"
	"log"
	"strings"

	"github.com/spacingmind/smind/internal/guardrail"
	"github.com/spacingmind/smind/internal/store"
)

// Content guardrails on runs (#1155). A run resolves its workspace's (or
// profile's) guardrail config once at launch. With prompts on, the prompt is
// checked before it is stored or sent: redact replaces each finding with a
// marker and records a timeline note, block refuses the start. The config is
// kept on the run so wsapi can check the run's smind tool results with it.
// System runs (a purpose set: compaction, steward, probes) are not checked:
// smind composes their prompts.

// GuardrailBlockedError is a start a guardrail refused. HitIDs are the
// recorded findings; a Human allows one with `smind guardrail allow <id>`.
type GuardrailBlockedError struct {
	Direction string
	Findings  []guardrail.Finding
	HitIDs    []int64
}

func (e *GuardrailBlockedError) Error() string {
	what := "the prompt"
	if e.Direction == store.GuardrailDirectionToolResult {
		what = "this tool result"
	}
	msg := "guardrail blocked " + what + ": " + guardrail.Summary(e.Findings)
	if len(e.HitIDs) > 0 {
		ids := make([]string, len(e.HitIDs))
		for i, id := range e.HitIDs {
			ids[i] = fmt.Sprint(id)
		}
		msg += "; hit " + strings.Join(ids, ", ") + "; a Human can allow a false positive with: smind guardrail allow <hitID>"
	}
	return msg
}

// GuardrailNote is the timeline marker for redacted content.
func GuardrailNote(direction, source string, fs []guardrail.Finding, hitIDs []int64) string {
	what := "the prompt"
	if direction == store.GuardrailDirectionToolResult {
		what = "the result of " + source
	}
	ids := make([]string, len(hitIDs))
	for i, id := range hitIDs {
		ids[i] = fmt.Sprint(id)
	}
	n := "finding"
	if len(fs) != 1 {
		n = "findings"
	}
	note := fmt.Sprintf("guardrail redacted %d %s in %s: %s", len(fs), n, what, guardrail.Summary(fs))
	if len(ids) > 0 {
		note += " (hit " + strings.Join(ids, ", ") + ")"
	}
	return note
}

// applyPromptGuardrail resolves r's guardrail and checks r.prompt with it.
// It returns a *GuardrailBlockedError when the prompt is blocked.
func (reg *Registry) applyPromptGuardrail(r *run) error {
	if r.purpose != "" || r.probe != nil || r.isolation != nil {
		return nil
	}
	t, err := reg.st.GetTask(r.taskID)
	if err != nil {
		// No task row: nothing to scope a setting to (the start fails later).
		return nil
	}
	cfg, err := reg.st.EffectiveGuardrail(t.WorkspaceID, r.profileID)
	if err != nil {
		return fmt.Errorf("runs: start: guardrail: %w", err)
	}
	r.mu.Lock()
	r.guard, r.guardWorkspaceID = cfg, t.WorkspaceID
	prompt := r.prompt
	r.mu.Unlock()
	if !cfg.PromptsOn() {
		return nil
	}
	excepted, err := reg.st.GuardrailExcepted(t.WorkspaceID)
	if err != nil {
		return fmt.Errorf("runs: start: guardrail: %w", err)
	}
	fs, redacted := guardrail.CheckText(prompt, cfg.Detectors, excepted)
	if len(fs) == 0 {
		return nil
	}
	base := store.GuardrailHit{WorkspaceID: t.WorkspaceID, TaskID: r.taskID, Direction: store.GuardrailDirectionPrompt, Source: r.origin}
	if cfg.Prompts == guardrail.ModeBlock {
		base.Action = store.GuardrailActionBlocked
		ids, herr := reg.st.RecordGuardrailHits(base, fs)
		if herr != nil {
			log.Printf("runs: guardrail: %v", herr)
		}
		return &GuardrailBlockedError{Direction: store.GuardrailDirectionPrompt, Findings: fs, HitIDs: ids}
	}
	base.Action, base.RunID = store.GuardrailActionRedacted, r.id
	ids, herr := reg.st.RecordGuardrailHits(base, fs)
	if herr != nil {
		log.Printf("runs: guardrail: %v", herr)
	}
	r.mu.Lock()
	r.prompt = redacted
	if r.deliveredPrompt != "" {
		r.deliveredPrompt = redacted
	}
	r.guardNote = GuardrailNote(store.GuardrailDirectionPrompt, "", fs, ids)
	r.mu.Unlock()
	return nil
}

// RunGuardrail is the guardrail a live run's tool results are checked with,
// with the run's task and workspace. ok is false for an unknown run.
func (reg *Registry) RunGuardrail(runID string) (cfg guardrail.Config, taskID, workspaceID int64, ok bool) {
	r, err := reg.get(runID)
	if err != nil {
		return guardrail.Config{}, 0, 0, false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.guard, r.taskID, r.guardWorkspaceID, true
}
