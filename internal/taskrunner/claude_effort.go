package taskrunner

import (
	"encoding/json"
	"fmt"

	claudecode "github.com/spacingmind/claude-agent-sdk-go"
)

// claudeEffortToSend is the --effort value for level on this catalog model,
// or ok false when the model does not list it. An unlisted model sends no
// effort (#1061 AC10): a gateway or a replaced instance model must not be
// handed an id it did not advertise. off/standard/extended are not efforts.
func claudeEffortToSend(catalog ProviderInfo, model string, level ThinkingLevel) (string, bool) {
	if !IsClaudeEffort(level) {
		return "", false
	}
	for _, id := range claudeModelEffortIDs(catalog, model) {
		if id == string(level) {
			return id, true
		}
	}
	return "", false
}

// claudeEffortOption is the SDK option for an applied Claude effort, or nil
// when level is not an effort this model lists. Callers leave thinking at
// the SDK default: an effort is not also a thinking budget (#1061 AC8).
func claudeEffortOption(catalog ProviderInfo, model string, level ThinkingLevel) claudecode.Option {
	sent, ok := claudeEffortToSend(catalog, model, level)
	if !ok {
		return nil
	}
	return claudecode.WithEffort(sent)
}

// claudeInitEffort reads system/init.effort from the CLI's raw init message
// (D6: no SDK change). present is false when the field is missing, empty,
// or not a JSON string — the same tolerance as claudeModeMismatchNote.
func claudeInitEffort(initRaw json.RawMessage) (applied string, present bool) {
	var w struct {
		Effort json.RawMessage `json:"effort"`
	}
	if json.Unmarshal(initRaw, &w) != nil || len(w.Effort) == 0 {
		return "", false
	}
	var reported string
	if json.Unmarshal(w.Effort, &reported) != nil || reported == "" {
		return "", false
	}
	return reported, true
}

// claudeEffortReadback is what the run header shows for a requested effort,
// plus the session note when the CLI's applied effort differs or is absent.
// display is empty when the run did not request an effort. requestedOnly is
// D6: the CLI reported none (or a value this build does not know, which is
// never echoed), so the header shows the requested level as "requested".
// A downgrade note names both known ids (#1061 AC11, D5).
func claudeEffortReadback(requested ThinkingLevel, initRaw json.RawMessage) (display string, requestedOnly bool, note string) {
	if !IsClaudeEffort(requested) {
		return "", false, ""
	}
	applied, present := claudeInitEffort(initRaw)
	if !present || !IsClaudeEffort(ThinkingLevel(applied)) {
		return string(requested), true, fmt.Sprintf("Claude did not report an applied effort; the requested effort %q is shown as requested.", requested)
	}
	if applied != string(requested) {
		return applied, false, fmt.Sprintf("Claude applied effort %q instead of the requested %q.", applied, requested)
	}
	return applied, false, ""
}
