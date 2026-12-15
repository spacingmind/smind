package wsapi

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/spacingmind/smind/internal/linereport"
	"github.com/spacingmind/smind/internal/store"
)

// handleLineReport computes read-only development-line metrics from stored
// rows only (issue #1433, AC1). Never calls any provider or forge.
func handleLineReport(db *store.Store) handlerFunc {
	return func(_ context.Context, _ *requestContext, raw json.RawMessage) (any, error) {
		if db == nil {
			return nil, fmt.Errorf("line.report: store is unavailable")
		}
		var p struct {
			WorkspaceID *int64 `json:"workspaceId"`
			Since       string `json:"since"`
			Until       string `json:"until"`
		}
		if len(raw) > 0 {
			if err := json.Unmarshal(raw, &p); err != nil {
				return nil, fmt.Errorf("line.report: invalid params: %w", err)
			}
		}
		if p.WorkspaceID != nil && *p.WorkspaceID <= 0 {
			return nil, &rpcCodeError{code: codeInvalid, msg: "line.report: workspaceId must be positive"}
		}

		now := time.Now().UTC()
		since, err := parseLineReportTime("since", p.Since, now)
		if err != nil {
			return nil, err
		}
		until, err := parseLineReportTime("until", p.Until, now)
		if err != nil {
			return nil, err
		}

		rep, err := linereport.Compute(db, store.LineReportFilter{
			WorkspaceID: p.WorkspaceID,
			Since:       since,
			Until:       until,
		}, now)
		if err != nil {
			return nil, fmt.Errorf("line.report: %w", err)
		}
		return rep, nil
	}
}

// parseLineReportTime accepts RFC3339 timestamps or relative durations such as
// "7d", "24h", "30m" (defaulting to relative lookback from now).
func parseLineReportTime(field, raw string, now time.Time) (*time.Time, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		u := t.UTC()
		return &u, nil
	}
	if d, ok := parseRelativeLookback(raw); ok {
		t := now.Add(-d).UTC()
		return &t, nil
	}
	return nil, &rpcCodeError{code: codeInvalid, msg: fmt.Sprintf("line.report: invalid %s %q (want RFC3339 or duration like 7d, 24h)", field, raw)}
}

func parseRelativeLookback(s string) (time.Duration, bool) {
	if strings.HasSuffix(s, "d") {
		n, err := strconv.Atoi(strings.TrimSuffix(s, "d"))
		if err == nil && n > 0 {
			return time.Duration(n) * 24 * time.Hour, true
		}
		return 0, false
	}
	if d, err := time.ParseDuration(s); err == nil && d > 0 {
		return d, true
	}
	return 0, false
}
