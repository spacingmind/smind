package store

import (
	"fmt"
	"strings"
	"time"
)

// CompletedRunsFilter narrows ListCompletedRuns. Since is inclusive and Until
// is exclusive (matching usage.summary). A zero Limit uses defaultEfficiencyRunLimit.
type CompletedRunsFilter struct {
	Since     *time.Time
	Until     *time.Time
	ProfileID *int64 // nil = any; &0 = runs with no profile; &>0 = specific profile
	Provider  string
	Limit     int
}

const (
	defaultEfficiencyRunLimit = 200
	maxEfficiencyRunLimit     = 1000
)

// ListCompletedRuns returns completed user runs (status != 'running' and
// purpose = 'user') matching f, most recently started first. truncated is true
// when more matching rows exist beyond the effective limit.
func (s *Store) ListCompletedRuns(f CompletedRunsFilter) ([]Run, bool, error) {
	limit := f.Limit
	if limit <= 0 {
		limit = defaultEfficiencyRunLimit
	}
	if limit > maxEfficiencyRunLimit {
		limit = maxEfficiencyRunLimit
	}

	conds := []string{"status != 'running'", "purpose = 'user'"}
	var args []any
	if f.Since != nil {
		conds = append(conds, "started_at >= ?")
		args = append(args, f.Since.UTC())
	}
	if f.Until != nil {
		conds = append(conds, "started_at < ?")
		args = append(args, f.Until.UTC())
	}
	if f.ProfileID != nil {
		if *f.ProfileID == 0 {
			conds = append(conds, "profile_id IS NULL")
		} else {
			conds = append(conds, "profile_id = ?")
			args = append(args, *f.ProfileID)
		}
	}
	if f.Provider != "" {
		conds = append(conds, "provider = ?")
		args = append(args, f.Provider)
	}

	query := `SELECT ` + runColumns + ` FROM runs WHERE ` + strings.Join(conds, " AND ") +
		` ORDER BY started_at DESC, id DESC LIMIT ?`
	args = append(args, limit+1)

	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, false, fmt.Errorf("list completed runs: %w", err)
	}
	defer rows.Close()

	var runs []Run
	for rows.Next() {
		r, err := scanRun(rows)
		if err != nil {
			return nil, false, fmt.Errorf("scan completed run: %w", err)
		}
		runs = append(runs, r)
	}
	if err := rows.Err(); err != nil {
		return nil, false, fmt.Errorf("list completed runs: %w", err)
	}
	truncated := len(runs) > limit
	if truncated {
		runs = runs[:limit]
	}
	return runs, truncated, nil
}

// ListRequestLogTTFBBySession returns recorded router ttfb_ms values for
// sessionKey in chronological order. Returns nil when no router rows exist
// (e.g. CLI-native runs that do not traverse the router).
func (s *Store) ListRequestLogTTFBBySession(sessionKey string) ([]int64, error) {
	if sessionKey == "" {
		return nil, nil
	}
	rows, err := s.db.Query(
		`SELECT ttfb_ms FROM request_log WHERE session_key = ? AND ttfb_ms IS NOT NULL ORDER BY started_at ASC, id ASC`,
		sessionKey,
	)
	if err != nil {
		return nil, fmt.Errorf("list request log ttfb for %q: %w", sessionKey, err)
	}
	defer rows.Close()

	var out []int64
	for rows.Next() {
		var ms int64
		if err := rows.Scan(&ms); err != nil {
			return nil, fmt.Errorf("scan request log ttfb: %w", err)
		}
		out = append(out, ms)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list request log ttfb: %w", err)
	}
	return out, nil
}
