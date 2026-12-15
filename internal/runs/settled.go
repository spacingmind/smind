package runs

import (
	"encoding/json"
	"strings"

	"github.com/spacingmind/smind/internal/store"
)

// hasJSONHandoff reports whether text contains a fenced ```json block whose
// JSON object carries a handoff status of "done", "blocked", or "failed"
// (#1207, WORKSPACE_PROTOCOL.md).
func hasJSONHandoff(text string) bool {
	_, _, ok := ParseJSONHandoff(text)
	return ok
}

// ParseJSONHandoff returns the status (done, blocked or failed, lower case)
// and summary of the first fenced ```json block in text that carries one.
func ParseJSONHandoff(text string) (status, summary string, ok bool) {
	const openFence, closeFence = "```json", "```"
	from := 0
	for {
		i := strings.Index(text[from:], openFence)
		if i < 0 {
			return "", "", false
		}
		i += from
		bodyStart := i + len(openFence)
		nl := strings.IndexByte(text[bodyStart:], '\n')
		if nl < 0 || strings.TrimSpace(text[bodyStart:bodyStart+nl]) != "" {
			from = bodyStart
			continue
		}
		bodyStart += nl + 1
		j := strings.Index(text[bodyStart:], closeFence)
		if j < 0 {
			return "", "", false
		}
		body := text[bodyStart : bodyStart+j]
		var payload struct {
			Status  string `json:"status"`
			Summary string `json:"summary"`
		}
		if json.Unmarshal([]byte(body), &payload) == nil {
			switch st := strings.ToLower(strings.TrimSpace(payload.Status)); st {
			case "done", "blocked", "failed":
				return st, payload.Summary, true
			}
		}
		from = bodyStart + j + len(closeFence)
	}
}

// requiresHandoff reports whether run belongs to a seat-contract role (lead,
// peer, or validator) that must settle with a json handoff or validation
// verdict (#1207).
func (reg *Registry) requiresHandoff(r store.Run) bool {
	if r.ProfileID != 0 {
		if prof, err := reg.st.GetAgentProfile(r.ProfileID); err == nil && profileHasContract(prof) {
			return true
		}
	}
	if isVal, err := reg.st.IsValidatorTask(r.TaskID); err == nil && isVal {
		return true
	}
	return false
}

// isRunSettled reports whether run ended with a valid settlement artifact:
// a fenced json handoff (done/blocked/failed), a structured run_handoffs row,
// or a recorded validation verdict (#1207).
func (reg *Registry) isRunSettled(r store.Run, lastText string) bool {
	if hasJSONHandoff(lastText) {
		return true
	}
	if ok, err := reg.st.RunHandoffExists(r.ID); err == nil && ok {
		return true
	}
	if ok, err := reg.st.HasValidationVerdict(r.ID, r.TaskID); err == nil && ok {
		return true
	}
	return false
}
