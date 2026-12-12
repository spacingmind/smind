package store

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"
)

// RunRoute is the structured routing decision a seat records when it
// launches a child (#1280): which profile it picked, why, and how sure it
// was. It is stored on the run (runs.route, JSON) and shown in the task
// tree, so a wrong route is visible and can be evaluated.
type RunRoute struct {
	// Profile is the profile the sender chose (its name as profile_list shows it).
	Profile string `json:"profile"`
	// Reason is one short sentence of why.
	Reason string `json:"reason,omitempty"`
	// Confidence is the sender's confidence in the route, 0 to 1.
	Confidence float64 `json:"confidence"`
}

// Caps on a route's free text, so a route stays a label and not a brief.
const (
	maxRouteProfileRunes = 120
	maxRouteReasonRunes  = 500
)

// Validate checks a route a caller supplied.
func (r RunRoute) Validate() error {
	if strings.TrimSpace(r.Profile) == "" {
		return fmt.Errorf("route.profile is required")
	}
	if utf8.RuneCountInString(r.Profile) > maxRouteProfileRunes {
		return fmt.Errorf("route.profile is over %d characters", maxRouteProfileRunes)
	}
	if utf8.RuneCountInString(r.Reason) > maxRouteReasonRunes {
		return fmt.Errorf("route.reason is over %d characters", maxRouteReasonRunes)
	}
	// NaN fails both comparisons, so it is rejected too.
	if !(r.Confidence >= 0 && r.Confidence <= 1) {
		return fmt.Errorf("route.confidence must be between 0 and 1, got %v", r.Confidence)
	}
	return nil
}

// EncodeRunRoute is the runs.route column text for a route.
func EncodeRunRoute(r RunRoute) string {
	b, err := json.Marshal(r)
	if err != nil {
		return ""
	}
	return string(b)
}

// DecodeRunRoute reads a runs.route column; ok is false for "" or a value
// that is not a route.
func DecodeRunRoute(s string) (RunRoute, bool) {
	if s == "" {
		return RunRoute{}, false
	}
	var r RunRoute
	if err := json.Unmarshal([]byte(s), &r); err != nil || r.Profile == "" {
		return RunRoute{}, false
	}
	return r, true
}
