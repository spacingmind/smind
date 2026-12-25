package store

import (
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

// UpsertRunUsage writes u's row, replacing any earlier row for the same
// run (one row per run; a later turn or the run's finish overwrites it).
// WorkspaceID is always resolved from the run's task, ignoring whatever u
// carries, and UpdatedAt is stamped here.
func (s *Store) UpsertRunUsage(u RunUsage) error {
	var workspaceID sql.NullInt64
	err := s.db.QueryRow(`SELECT workspace_id FROM tasks WHERE id = ?`, u.TaskID).Scan(&workspaceID)
	if err != nil && err != sql.ErrNoRows {
		return fmt.Errorf("upsert run usage %q: lookup task: %w", u.RunID, err)
	}
	_, err = s.db.Exec(
		`INSERT INTO run_usage (
			run_id, workspace_id, task_id, chat_id, provider, model,
			input_tokens, cached_input_tokens, cache_write_tokens, output_tokens, reasoning_tokens,
			cost_usd, context_used, context_size, session_snapshot, source, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(run_id) DO UPDATE SET
			workspace_id = excluded.workspace_id, task_id = excluded.task_id, chat_id = excluded.chat_id,
			provider = excluded.provider, model = excluded.model,
			input_tokens = excluded.input_tokens, cached_input_tokens = excluded.cached_input_tokens,
			cache_write_tokens = excluded.cache_write_tokens, output_tokens = excluded.output_tokens,
			reasoning_tokens = excluded.reasoning_tokens, cost_usd = excluded.cost_usd,
			context_used = excluded.context_used, context_size = excluded.context_size,
			session_snapshot = excluded.session_snapshot, source = excluded.source,
			updated_at = excluded.updated_at`,
		u.RunID, workspaceID, u.TaskID, u.ChatID, u.Provider, u.Model,
		u.InputTokens, u.CachedInputTokens, u.CacheWriteTokens, u.OutputTokens, u.ReasoningTokens,
		u.CostUSD, u.ContextUsed, u.ContextSize, u.SessionSnapshot, u.Source, time.Now().UTC(),
	)
	if err != nil {
		return fmt.Errorf("upsert run usage %q: %w", u.RunID, err)
	}
	return nil
}

const runUsageColumns = `run_id, workspace_id, task_id, chat_id, provider, model,
	input_tokens, cached_input_tokens, cache_write_tokens, output_tokens, reasoning_tokens,
	cost_usd, context_used, context_size, session_snapshot, source, updated_at`

func scanRunUsage(sc interface{ Scan(...any) error }) (RunUsage, error) {
	var u RunUsage
	err := sc.Scan(&u.RunID, &u.WorkspaceID, &u.TaskID, &u.ChatID, &u.Provider, &u.Model,
		&u.InputTokens, &u.CachedInputTokens, &u.CacheWriteTokens, &u.OutputTokens, &u.ReasoningTokens,
		&u.CostUSD, &u.ContextUsed, &u.ContextSize, &u.SessionSnapshot, &u.Source, &u.UpdatedAt)
	return u, err
}

// GetRunUsage returns runID's usage row, or sql.ErrNoRows (wrapped) when the
// run never reported any.
func (s *Store) GetRunUsage(runID string) (RunUsage, error) {
	u, err := scanRunUsage(s.db.QueryRow(`SELECT `+runUsageColumns+` FROM run_usage WHERE run_id = ?`, runID))
	if err != nil {
		return RunUsage{}, fmt.Errorf("get run usage %q: %w", runID, err)
	}
	return u, nil
}

// ChatMeterUsage is one chat's reported resource facts for the wake meter
// (internal/runs/wakemeter.go): the latest usage row any of its user runs
// reported, the latest reported context (from any run: context is session
// state, so a turn that reported none does not erase it), the reported
// cumulative cost, how many finished runs reported none (the cost is then a
// lower bound), and when the chat's first run started (its age). Every
// numeric field is nil or absent when nothing was reported -- never 0
// (ADR-0020).
type ChatMeterUsage struct {
	Latest         RunUsage
	HasLatest      bool
	ContextUsed    *int64
	ContextSize    *int64
	CostUSD        *float64
	UnreportedRuns int
	FirstRunAt     *time.Time
}

// ChatMeterUsage aggregates chatID's user runs for the wake meter. It reads
// no provider and starts nothing: four store queries (latest reported
// usage, latest reported context, cost summary, first run).
func (s *Store) ChatMeterUsage(chatID int64) (ChatMeterUsage, error) {
	var out ChatMeterUsage
	u, err := scanRunUsage(s.db.QueryRow(
		`SELECT `+runUsageColumns+` FROM run_usage
		 WHERE run_id IN (SELECT id FROM runs WHERE chat_id = ? AND purpose = 'user')
		 ORDER BY updated_at DESC, run_id DESC LIMIT 1`, chatID))
	switch {
	case err == nil:
		out.Latest, out.HasLatest = u, true
	case !errors.Is(err, sql.ErrNoRows):
		return ChatMeterUsage{}, fmt.Errorf("chat meter usage for chat %d: %w", chatID, err)
	}
	var used, size sql.NullInt64
	err = s.db.QueryRow(
		`SELECT context_used, context_size FROM run_usage
		 WHERE run_id IN (SELECT id FROM runs WHERE chat_id = ? AND purpose = 'user')
		   AND context_used IS NOT NULL
		 ORDER BY updated_at DESC, run_id DESC LIMIT 1`, chatID).Scan(&used, &size)
	switch {
	case err == nil:
		out.ContextUsed = &used.Int64
		if size.Valid {
			out.ContextSize = &size.Int64
		}
	case !errors.Is(err, sql.ErrNoRows):
		return ChatMeterUsage{}, fmt.Errorf("chat meter context for chat %d: %w", chatID, err)
	}
	var cost sql.NullFloat64
	var unreported sql.NullInt64
	if err := s.db.QueryRow(
		`SELECT SUM(u.cost_usd),
		        SUM(CASE WHEN r.status <> 'running' AND (u.run_id IS NULL OR u.cost_usd IS NULL) THEN 1 ELSE 0 END)
		 FROM runs r LEFT JOIN run_usage u ON u.run_id = r.id
		 WHERE r.chat_id = ? AND r.purpose = 'user'`, chatID).Scan(&cost, &unreported); err != nil {
		return ChatMeterUsage{}, fmt.Errorf("chat meter cost for chat %d: %w", chatID, err)
	}
	if cost.Valid {
		out.CostUSD = &cost.Float64
	}
	out.UnreportedRuns = int(unreported.Int64)
	var first sql.NullTime
	if err := s.db.QueryRow(`SELECT started_at FROM runs WHERE chat_id = ? AND purpose = 'user' ORDER BY started_at, id LIMIT 1`, chatID).Scan(&first); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return ChatMeterUsage{}, fmt.Errorf("chat meter first run for chat %d: %w", chatID, err)
	}
	if first.Valid {
		out.FirstRunAt = &first.Time
	}
	return out, nil
}

// ListRunUsage returns the usage rows of runIDs keyed by run id, in one
// query per batch; runs without a row are simply absent.
func (s *Store) ListRunUsage(runIDs []string) (map[string]RunUsage, error) {
	out := make(map[string]RunUsage, len(runIDs))
	// Stay well under SQLite's bound-variable limit.
	const batch = 500
	for start := 0; start < len(runIDs); start += batch {
		end := min(start+batch, len(runIDs))
		ids := runIDs[start:end]
		args := make([]any, len(ids))
		for i, id := range ids {
			args[i] = id
		}
		rows, err := s.db.Query(`SELECT `+runUsageColumns+` FROM run_usage WHERE run_id IN (`+
			strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")+`)`, args...)
		if err != nil {
			return nil, fmt.Errorf("list run usage: %w", err)
		}
		for rows.Next() {
			u, err := scanRunUsage(rows)
			if err != nil {
				rows.Close()
				return nil, fmt.Errorf("scan run usage: %w", err)
			}
			out[u.RunID] = u
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return nil, fmt.Errorf("list run usage: %w", err)
		}
	}
	return out, nil
}

// runUsageGroupColumns maps usage.summary's runs-scope groupBy values to
// the SQL expression producing the group key (over run_usage u joined to runs r).
var runUsageGroupColumns = map[string]string{
	"workspace": "COALESCE(CAST(u.workspace_id AS TEXT), '')",
	"task":      "CAST(u.task_id AS TEXT)",
	"chat":      "COALESCE(CAST(u.chat_id AS TEXT), '')",
	"run":       "u.run_id",
	"provider":  "u.provider",
	"model":     "COALESCE(NULLIF(u.model, ''), NULLIF(r.model, ''), '')",
}

// IsRunUsageGroupBy reports whether groupBy is a valid runs-scope grouping.
func IsRunUsageGroupBy(groupBy string) bool {
	_, ok := runUsageGroupColumns[groupBy]
	return ok
}

// SummarizeRunUsage aggregates run_usage rows into one RunUsageSummary per
// distinct value of groupBy ("workspace", "task", "chat", "run", "provider",
// or "model"). Runs are filtered on runs.started_at, Since inclusive and
// Until exclusive like SummarizeRequestLogs. Sums skip NULLs; Count is the
// number of runs with a usage row.
func (s *Store) SummarizeRunUsage(since, until *time.Time, groupBy string) ([]RunUsageSummary, error) {
	col, ok := runUsageGroupColumns[groupBy]
	if !ok {
		return nil, fmt.Errorf("summarize run usage: invalid groupBy %q", groupBy)
	}

	var conds []string
	var args []any
	if since != nil {
		conds = append(conds, sqlUTC("r.started_at")+" >= ?")
		args = append(args, sqlTimeParam(*since))
	}
	if until != nil {
		conds = append(conds, sqlUTC("r.started_at")+" < ?")
		args = append(args, sqlTimeParam(*until))
	}
	conds = append(conds, "r.purpose = 'user'")
	where := ""
	if len(conds) > 0 {
		where = " WHERE " + strings.Join(conds, " AND ")
	}
	query := fmt.Sprintf(`SELECT %s AS grp, COUNT(*),
		COALESCE(SUM(u.input_tokens), 0), COALESCE(SUM(u.output_tokens), 0),
		COALESCE(SUM(u.cached_input_tokens), 0), COALESCE(SUM(u.cache_write_tokens), 0),
		COALESCE(SUM(u.reasoning_tokens), 0), SUM(u.cost_usd),
		COUNT(u.input_tokens), COUNT(u.output_tokens), COUNT(u.cached_input_tokens),
		COUNT(u.cache_write_tokens), COUNT(u.reasoning_tokens),
		GROUP_CONCAT(DISTINCT u.provider)
		FROM run_usage u JOIN runs r ON r.id = u.run_id%s GROUP BY grp ORDER BY grp`, col, where)

	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("summarize run usage: %w", err)
	}
	defer rows.Close()

	var out []RunUsageSummary
	for rows.Next() {
		var u RunUsageSummary
		var cost sql.NullFloat64
		var inCount, outCount, cacheReadCount, cacheWriteCount, reasoningCount int64
		var providers sql.NullString
		if err := rows.Scan(&u.Key, &u.Count, &u.InputTokens, &u.OutputTokens,
			&u.CacheReadTokens, &u.CacheWriteTokens, &u.ReasoningTokens, &cost,
			&inCount, &outCount, &cacheReadCount, &cacheWriteCount, &reasoningCount, &providers); err != nil {
			return nil, fmt.Errorf("scan run usage summary: %w", err)
		}
		if cost.Valid {
			u.CostUSD = &cost.Float64
		}
		u.Unreported = unreportedTokenFields(inCount, outCount, cacheReadCount, cacheWriteCount, reasoningCount)
		if providers.Valid {
			// Provider ids never contain commas, so GROUP_CONCAT's default separator is safe.
			for _, id := range strings.Split(providers.String, ",") {
				if id != "" {
					u.Providers = append(u.Providers, id)
				}
			}
			sort.Strings(u.Providers)
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// SummarizeLearningUsage totals run_usage of learning runs (the Learning
// bucket: reflect and curate runs; probe runs are their own bucket,
// ADR-0037 §5) started at or after since; SummarizeRunUsage excludes them.
func (s *Store) SummarizeLearningUsage(since time.Time) (runs int, inputTokens, outputTokens int64, costUSD float64, err error) {
	return s.SummarizeLearningUsageWindow(&since, nil)
}

// SummarizeLearningUsageWindow is SummarizeLearningUsage over usage.summary's
// window: since inclusive, until exclusive, either nil for open.
func (s *Store) SummarizeLearningUsageWindow(since, until *time.Time) (runs int, inputTokens, outputTokens int64, costUSD float64, err error) {
	query := `SELECT COUNT(*), COALESCE(SUM(u.input_tokens), 0), COALESCE(SUM(u.output_tokens), 0), COALESCE(SUM(u.cost_usd), 0)
		FROM run_usage u JOIN runs r ON r.id = u.run_id
		WHERE r.purpose IN ('reflect', 'curate')`
	var args []any
	if since != nil {
		query += ` AND ` + sqlUTC("r.started_at") + ` >= ?`
		args = append(args, sqlTimeParam(*since))
	}
	if until != nil {
		query += ` AND ` + sqlUTC("r.started_at") + ` < ?`
		args = append(args, sqlTimeParam(*until))
	}
	if err = s.db.QueryRow(query, args...).Scan(&runs, &inputTokens, &outputTokens, &costUSD); err != nil {
		err = fmt.Errorf("summarize learning usage: %w", err)
	}
	return
}

// SummarizeProbeUsageWindow is the probe counterpart of
// SummarizeLearningUsageWindow: purpose='probe' runs only.
func (s *Store) SummarizeProbeUsageWindow(since, until *time.Time) (runs int, inputTokens, outputTokens int64, costUSD float64, err error) {
	query := `SELECT COUNT(*), COALESCE(SUM(u.input_tokens), 0), COALESCE(SUM(u.output_tokens), 0), COALESCE(SUM(u.cost_usd), 0)
		FROM run_usage u JOIN runs r ON r.id = u.run_id
		WHERE r.purpose = 'probe'`
	var args []any
	if since != nil {
		query += ` AND ` + sqlUTC("r.started_at") + ` >= ?`
		args = append(args, sqlTimeParam(*since))
	}
	if until != nil {
		query += ` AND ` + sqlUTC("r.started_at") + ` < ?`
		args = append(args, sqlTimeParam(*until))
	}
	if err = s.db.QueryRow(query, args...).Scan(&runs, &inputTokens, &outputTokens, &costUSD); err != nil {
		err = fmt.Errorf("summarize probe usage: %w", err)
	}
	return
}

// unreportedTokenFields names the token fields (in fixed wire order) whose
// per-field COUNT of non-NULL rows is 0 -- i.e. no row in the group
// reported that field. Nil when every field was reported at least once.
func unreportedTokenFields(input, output, cacheRead, cacheWrite, reasoning int64) []string {
	var fields []string
	for _, f := range []struct {
		name  string
		count int64
	}{
		{"inputTokens", input},
		{"outputTokens", output},
		{"cacheReadTokens", cacheRead},
		{"cacheWriteTokens", cacheWrite},
		{"reasoningTokens", reasoning},
	} {
		if f.count == 0 {
			fields = append(fields, f.name)
		}
	}
	return fields
}
