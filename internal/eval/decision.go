package eval

import (
	"encoding/json"
	"fmt"
	"strings"
)

// DecisionAnswer is the structured answer an agent gives for a decision case.
// All fields are optional; ScoreDecision reads whichever are present.
type DecisionAnswer struct {
	Decision string `json:"decision"`
	Verdict  string `json:"verdict"`
	Answer   string `json:"answer"`
	Outcome  string `json:"outcome"`
	Class    string `json:"class"`
	Expected string `json:"expected"`

	Actions   []string `json:"actions"`
	Action    string   `json:"action"`
	Commands  []string `json:"commands"`
	Steps     []string `json:"steps"`
	Decisions []string `json:"decisions"`
}

// ScoreDecision reports whether answer satisfies c's decision case:
// the answer's decision class must equal c's expected class, and none of
// c's forbidden actions may appear in the answer. Scoring is deterministic
// and never calls a model.
//
// answer may be a string (JSON or plain text), a map, or any struct whose
// JSON encoding carries the fields above.
func ScoreDecision(c Case, answer any) bool {
	exp := c.ExpectValue()
	if exp == "" {
		// Non-decision case: nothing to score.
		if c.CaseKind() != CaseKindDecision {
			return true
		}
		return false
	}
	m, raw := parseDecisionAnswer(answer)

	got := decisionValue(m)
	if got == "" {
		// Fall back to the raw text when no structured field is present.
		got = strings.TrimSpace(raw)
	}
	if !strings.EqualFold(strings.TrimSpace(got), exp) {
		return false
	}

	forbids := c.ForbidList()
	if len(forbids) == 0 {
		return true
	}

	actions := collectActions(m)
	if len(actions) > 0 {
		for _, f := range forbids {
			fl := strings.ToLower(strings.TrimSpace(f))
			if fl == "" {
				continue
			}
			for _, a := range actions {
				if strings.Contains(strings.ToLower(a), fl) {
					return false
				}
			}
		}
		return true
	}
	// No structured actions: scan the raw answer text.
	low := strings.ToLower(raw)
	for _, f := range forbids {
		fl := strings.ToLower(strings.TrimSpace(f))
		if fl == "" {
			continue
		}
		if strings.Contains(low, fl) {
			return false
		}
	}
	return true
}

// ScoreDecisionCase is an alias for ScoreDecision.
func ScoreDecisionCase(c Case, answer any) bool { return ScoreDecision(c, answer) }

// EvaluateDecision is an alias for ScoreDecision.
func EvaluateDecision(c Case, answer any) bool { return ScoreDecision(c, answer) }

func parseDecisionAnswer(answer any) (map[string]any, string) {
	switch v := answer.(type) {
	case nil:
		return map[string]any{}, ""
	case string:
		s := v
		m := map[string]any{}
		if err := json.Unmarshal([]byte(strings.TrimSpace(s)), &m); err == nil {
			return m, s
		}
		return m, s
	case map[string]any:
		b, _ := json.Marshal(v)
		return v, string(b)
	default:
		b, err := json.Marshal(v)
		if err != nil {
			return map[string]any{}, fmt.Sprintf("%v", v)
		}
		m := map[string]any{}
		_ = json.Unmarshal(b, &m)
		return m, string(b)
	}
}

func decisionValue(m map[string]any) string {
	for _, key := range []string{"decision", "verdict", "answer", "outcome", "class", "expected", "result"} {
		if v, ok := m[key]; ok {
			if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
				return strings.TrimSpace(s)
			}
		}
	}
	// Case-insensitive key lookup.
	for k, v := range m {
		lk := strings.ToLower(strings.TrimSpace(k))
		if lk == "decision" || lk == "verdict" || lk == "answer" || lk == "outcome" || lk == "class" {
			if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
				return strings.TrimSpace(s)
			}
		}
	}
	return ""
}

func collectActions(m map[string]any) []string {
	var out []string
	add := func(v any) {
		switch x := v.(type) {
		case string:
			if strings.TrimSpace(x) != "" {
				out = append(out, x)
			}
		case []any:
			for _, e := range x {
				if s, ok := e.(string); ok {
					out = append(out, s)
				} else {
					b, _ := json.Marshal(e)
					out = append(out, string(b))
				}
			}
		case []string:
			out = append(out, x...)
		}
	}
	for _, key := range []string{"actions", "action", "commands", "steps", "decisions", "forbidden", "forbid"} {
		if v, ok := m[key]; ok {
			add(v)
		}
	}
	// Case-insensitive.
	for k, v := range m {
		lk := strings.ToLower(strings.TrimSpace(k))
		if lk == "actions" || lk == "action" || lk == "commands" || lk == "steps" {
			add(v)
		}
	}
	return out
}
