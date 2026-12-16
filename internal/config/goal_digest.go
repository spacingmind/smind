package config

import (
	"fmt"
	"strings"
	"time"
)

// DefaultGoalDigestTime is when the daily goal digest is written (#1582).
const DefaultGoalDigestTime = "09:00"

// DigestTime is a parsed orchestration.goalDigestTime: On is false for
// "off".
type DigestTime struct {
	Hour, Minute int
	On           bool
}

// ParseDigestTime parses "HH:MM" (24-hour, local time) or "off". Empty means
// the default.
func ParseDigestTime(s string) (DigestTime, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		s = DefaultGoalDigestTime
	}
	if strings.EqualFold(s, "off") {
		return DigestTime{}, nil
	}
	t, err := time.Parse("15:04", s)
	if err != nil {
		return DigestTime{}, fmt.Errorf("want HH:MM (24-hour) or off, got %q", s)
	}
	return DigestTime{Hour: t.Hour(), Minute: t.Minute(), On: true}, nil
}
