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
		conds = append(conds, sqlUTC("started_at")+" >= ?")
		args = append(args, sqlTimeParam(*f.Since))
	}
	if f.Until != nil {
		conds = append(conds, sqlUTC("started_at")+" < ?")
		args = append(args, sqlTimeParam(*f.Until))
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
