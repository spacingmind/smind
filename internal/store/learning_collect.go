package store

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// AddChatLearnPending adds n tool calls to the chat's learn_pending counter
// and returns the new value (ADR-0026 cadence).
func (s *Store) AddChatLearnPending(chatID, n int64) (int64, error) {
	var pending int64
	err := s.db.QueryRow(
		`UPDATE chats SET learn_pending = learn_pending + ? WHERE id = ? RETURNING learn_pending`, n, chatID,
	).Scan(&pending)
	if err != nil {
		return 0, fmt.Errorf("add learn pending to chat %d: %w", chatID, err)
	}
	return pending, nil
}

// SetChatLearnState records a terminal learning job's outcome on the chat:
// learn_pending becomes pending and learn_watermark becomes watermark, but
// the watermark never moves backwards.
func (s *Store) SetChatLearnState(chatID, watermark, pending int64) error {
	res, err := s.db.Exec(
		`UPDATE chats SET learn_watermark = MAX(learn_watermark, ?), learn_pending = ? WHERE id = ?`,
		watermark, pending, chatID,
	)
	if err != nil {
		return fmt.Errorf("set learn state of chat %d: %w", chatID, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("set learn state of chat %d: %w", chatID, sql.ErrNoRows)
	}
	return nil
}

// ChatWindowRun is one run of a chat that has events after a watermark.
// Events holds ONLY the events with id > the watermark, ordered by seq.
// PromptInWindow is true when the run's first event is itself after the
// watermark, i.e. its prompt has not been reflected yet; otherwise the
// prompt belongs to an earlier window and is background only.
type ChatWindowRun struct {
	Run            Run
	Events         []RunEvent
	PromptInWindow bool
}

// extraScanner appends extra scan destinations after scanRun's own.
type extraScanner struct {
	row   rowScanner
	extra []any
}

func (e extraScanner) Scan(dest ...any) error { return e.row.Scan(append(dest, e.extra...)...) }

const windowRunScope = `FROM runs r JOIN tasks t ON t.id = r.task_id
	WHERE r.chat_id = ? AND r.purpose = 'user' AND t.kind != 'system' AND r.history_pruned_at IS NULL`

// ListChatRunsWithEventsAfter returns the chat's user runs that have at
// least one event with id > afterEventID, ordered by started_at, each with
// only those events. System-task runs and other chats never appear.
func (s *Store) ListChatRunsWithEventsAfter(chatID, afterEventID int64) ([]ChatWindowRun, error) {
	rows, err := s.db.Query(
		`SELECT `+runColumnsAs("r")+`,
			NOT EXISTS (SELECT 1 FROM run_events b WHERE b.run_id = r.id AND b.id <= ?)
		`+windowRunScope+`
			AND EXISTS (SELECT 1 FROM run_events e WHERE e.run_id = r.id AND e.id > ?)
		ORDER BY `+sqlUTC("r.started_at")+`, r.id`, afterEventID, chatID, afterEventID)
	if err != nil {
		return nil, fmt.Errorf("list runs of chat %d after event %d: %w", chatID, afterEventID, err)
	}
	var out []ChatWindowRun
	idx := map[string]int{}
	for rows.Next() {
		var inWindow bool
		r, err := scanRun(extraScanner{row: rows, extra: []any{&inWindow}})
		if err != nil {
			rows.Close()
			return nil, fmt.Errorf("scan run of chat %d: %w", chatID, err)
		}
		idx[r.ID] = len(out)
		out = append(out, ChatWindowRun{Run: r, PromptInWindow: inWindow})
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	if len(out) == 0 {
		return out, nil
	}

	evRows, err := s.db.Query(
		`SELECT e.id, e.run_id, e.seq, e.event_data, e.created_at FROM run_events e JOIN runs r ON r.id = e.run_id JOIN tasks t ON t.id = r.task_id
		 WHERE r.chat_id = ? AND r.purpose = 'user' AND t.kind != 'system' AND r.history_pruned_at IS NULL AND e.id > ?
		 ORDER BY e.run_id, e.seq`, chatID, afterEventID)
	if err != nil {
		return nil, fmt.Errorf("list events of chat %d after event %d: %w", chatID, afterEventID, err)
	}
	defer evRows.Close()
	for evRows.Next() {
		var e RunEvent
		if err := evRows.Scan(&e.ID, &e.RunID, &e.Seq, &e.EventData, &e.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan event of chat %d: %w", chatID, err)
		}
		if e, err = s.rehydrate(e); err != nil {
			return nil, err
		}
		if i, ok := idx[e.RunID]; ok {
			out[i].Events = append(out[i].Events, e)
		}
	}
	return out, evRows.Err()
}

// TailCandidate is one chat the tail flush may reflect on: the chat, the
// profile of its latest user run (its seat) and the evidence that ranks it
// (failed runs, interrupted "correction" runs and how many user runs it
// took).
type TailCandidate struct {
	Chat
	SeatProfile string
	FailedRuns  int
	Corrections int
	UserRuns    int
}

// ListTailCandidates returns chats that should get a tail flush: in a
// learning_mode='propose' workspace, on a non-system task, with
// learn_pending >= minPending, and either archived or idle -- no run
// running and the latest user run finished at or before idleBefore. Times
// are compared in UTC (sqlUTC), so a local-time stored run is judged in
// real time. Order is by chat id; the caller ranks the rows.
func (s *Store) ListTailCandidates(minPending int64, idleBefore time.Time) ([]TailCandidate, error) {
	rows, err := s.db.Query(
		`SELECT c.id, c.task_id, c.title, c.provider, c.agent_session, c.created_at, c.archived_at, c.learn_watermark, c.learn_pending,
		   COALESCE((SELECT p.name FROM runs r LEFT JOIN agent_profiles p ON p.id = r.profile_id
		             WHERE r.chat_id = c.id AND r.purpose = 'user' ORDER BY r.rowid DESC LIMIT 1), ''),
		   (SELECT COUNT(*) FROM runs r WHERE r.chat_id = c.id AND r.purpose = 'user' AND r.status NOT IN ('done', 'running')),
		   (SELECT COUNT(*) FROM runs r WHERE r.chat_id = c.id AND r.purpose = 'user' AND r.interrupt = 1),
		   (SELECT COUNT(*) FROM runs r WHERE r.chat_id = c.id AND r.purpose = 'user')
		 FROM chats c JOIN tasks t ON t.id = c.task_id JOIN workspaces w ON w.id = t.workspace_id
		 WHERE w.learning_mode = 'propose' AND t.kind != 'system' AND c.learn_pending >= ?
		   AND (c.archived_at IS NOT NULL OR (
		     NOT EXISTS (SELECT 1 FROM runs r WHERE r.chat_id = c.id AND r.status = 'running')
		     AND `+sqlUTC("(SELECT COALESCE(r.finished_at, r.started_at) FROM runs r WHERE r.chat_id = c.id AND r.purpose = 'user' ORDER BY r.rowid DESC LIMIT 1)")+` <= ?))
		 ORDER BY c.id`, minPending, sqlTimeParam(idleBefore))
	if err != nil {
		return nil, fmt.Errorf("list tail candidates: %w", err)
	}
	defer rows.Close()
	var out []TailCandidate
	for rows.Next() {
		var c TailCandidate
		if err := rows.Scan(&c.ID, &c.TaskID, &c.Title, &c.Provider, &c.AgentSession, &c.CreatedAt, &c.ArchivedAt, &c.LearnWatermark, &c.LearnPending,
			&c.SeatProfile, &c.FailedRuns, &c.Corrections, &c.UserRuns); err != nil {
			return nil, fmt.Errorf("scan tail candidate: %w", err)
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// LearningCacheReadWeightPercent is how much of a cache-read token counts
// toward the token budget: a cache read costs roughly a tenth of fresh input
// (a cache write costs at least as much, so it keeps full weight).
const LearningCacheReadWeightPercent = 10

// SumLearningUsageForWorkspace totals the workspace's learning runs (the
// Learning bucket: reflect and curate runs; probe runs are their own
// bucket, ADR-0037 §5) started at or after since, whatever their final
// status (a failed run still spent money). The window compares parsed times
// in UTC, so a run stored in local time is neither counted twice nor
// dropped (sqlUTC). costUSD and tokens sum only what runs reported; tokens
// are input + output + cache-write at full weight and cache reads at
// LearningCacheReadWeightPercent, because a cache read is real model work
// but costs a fraction of fresh input. unreportedRuns counts runs the
// budget cannot see a cost or token figure for: no usage row, or a NULL
// cost, or both token counts NULL -- callers should price those
// pessimistically.
func (s *Store) SumLearningUsageForWorkspace(workspaceID int64, since time.Time) (costUSD float64, tokens int64, unreportedRuns int, err error) {
	err = s.db.QueryRow(
		`SELECT COALESCE(SUM(u.cost_usd), 0),
			COALESCE(SUM(COALESCE(u.input_tokens, 0) + COALESCE(u.output_tokens, 0) +
				COALESCE(u.cached_input_tokens, 0) * ? / 100 + COALESCE(u.cache_write_tokens, 0)), 0),
			COALESCE(SUM(CASE WHEN u.run_id IS NULL OR u.cost_usd IS NULL OR (u.input_tokens IS NULL AND u.output_tokens IS NULL) THEN 1 ELSE 0 END), 0)
		 FROM runs r JOIN tasks t ON t.id = r.task_id LEFT JOIN run_usage u ON u.run_id = r.id
		 WHERE t.workspace_id = ? AND r.purpose IN ('reflect', 'curate') AND `+sqlUTC("r.started_at")+` >= ?`,
		LearningCacheReadWeightPercent, workspaceID, sqlTimeParam(since),
	).Scan(&costUSD, &tokens, &unreportedRuns)
	if err != nil {
		err = fmt.Errorf("sum learning usage for workspace %d: %w", workspaceID, err)
	}
	return
}

// LastLearningJobAt returns when the workspace's latest non-explicit job of
// kind ("reflect" or "curate") was created, in any status; ok is false when
// there is none. Explicit jobs are excluded so they never start a cool-down.
// It orders by id, not by the created_at text, which mixes offsets.
func (s *Store) LastLearningJobAt(workspaceID int64, kind string) (time.Time, bool, error) {
	var at time.Time
	err := s.db.QueryRow(
		`SELECT created_at FROM learning_jobs WHERE workspace_id = ? AND kind = ? AND trigger_kind != 'explicit'
		 ORDER BY id DESC LIMIT 1`, workspaceID, kind,
	).Scan(&at)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, false, nil
	}
	if err != nil {
		return time.Time{}, false, fmt.Errorf("last learning job of workspace %d: %w", workspaceID, err)
	}
	return at, true, nil
}

// LastLearningSkip returns the reason and creation time of the workspace's
// most recent skipped learning job; ok is false when none was ever skipped.
// The status view shows it so a silent workspace explains itself.
func (s *Store) LastLearningSkip(workspaceID int64) (reason string, at time.Time, ok bool, err error) {
	err = s.db.QueryRow(
		`SELECT skip_reason, created_at FROM learning_jobs WHERE workspace_id = ? AND status = 'skipped'
		 ORDER BY id DESC LIMIT 1`, workspaceID,
	).Scan(&reason, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return "", time.Time{}, false, nil
	}
	if err != nil {
		return "", time.Time{}, false, fmt.Errorf("last learning skip of workspace %d: %w", workspaceID, err)
	}
	return reason, at, true, nil
}

// FailInterruptedLearningJobs marks every queued or running job failed with
// error=reason and a finish time; called once at daemon start, when no job
// can still be running. Chat watermarks are not touched, so the same window
// is retried. Returns the number of jobs changed.
func (s *Store) FailInterruptedLearningJobs(reason string) (int, error) {
	res, err := s.db.Exec(
		`UPDATE learning_jobs SET status = 'failed', error = ?, finished_at = ? WHERE status IN ('queued', 'running')`,
		reason, time.Now().UTC())
	if err != nil {
		return 0, fmt.Errorf("fail interrupted learning jobs: %w", err)
	}
	n, err := res.RowsAffected()
	return int(n), err
}

// ChatWorkspace is a chat's place in the hierarchy, as the learning
// collector needs it.
type ChatWorkspace struct {
	ChatID        int64
	Provider      string // chats.provider, "" = unbound
	TaskID        int64
	TaskKind      string
	WorkspaceID   int64
	WorkspacePath string
	LearningMode  string
	// SeatProfile is the agent profile of the chat's latest user run
	// ("" = none): the seat convention derives the role from its name.
	SeatProfile string
}

// GetWorkspaceByChat resolves chat -> task -> workspace.
func (s *Store) GetWorkspaceByChat(chatID int64) (ChatWorkspace, error) {
	var cw ChatWorkspace
	err := s.db.QueryRow(
		`SELECT c.id, COALESCE(c.provider, ''), t.id, t.kind, w.id, w.path, w.learning_mode,
		   COALESCE((SELECT p.name FROM runs r LEFT JOIN agent_profiles p ON p.id = r.profile_id
		             WHERE r.chat_id = c.id AND r.purpose = 'user' ORDER BY r.rowid DESC LIMIT 1), '')
		 FROM chats c JOIN tasks t ON t.id = c.task_id JOIN workspaces w ON w.id = t.workspace_id
		 WHERE c.id = ?`, chatID,
	).Scan(&cw.ChatID, &cw.Provider, &cw.TaskID, &cw.TaskKind, &cw.WorkspaceID, &cw.WorkspacePath, &cw.LearningMode, &cw.SeatProfile)
	if err != nil {
		return ChatWorkspace{}, fmt.Errorf("get workspace of chat %d: %w", chatID, err)
	}
	cw.TaskKind = strings.TrimSpace(cw.TaskKind)
	return cw, nil
}

// ListChatPriorHumanPrompts returns up to limit prompts, oldest first, of the
// chat's human-origin user runs whose prompt was already reflected: the run
// has an event at or before afterEventID. They are background context for
// the next window, never evidence.
func (s *Store) ListChatPriorHumanPrompts(chatID, afterEventID int64, limit int) ([]string, error) {
	rows, err := s.db.Query(
		`SELECT r.prompt `+windowRunScope+` AND r.origin = 'human'
		   AND EXISTS (SELECT 1 FROM run_events e WHERE e.run_id = r.id AND e.id <= ?)
		 ORDER BY `+sqlUTC("r.started_at")+` DESC, r.id DESC LIMIT ?`, chatID, afterEventID, limit)
	if err != nil {
		return nil, fmt.Errorf("list prior prompts of chat %d: %w", chatID, err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out, nil
}
