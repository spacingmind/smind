package store

import (
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/spacingmind/smind/internal/events"
)

// Scoped agent memory (#1293, Discussion #1148): typed entries that outlive a
// chat, scoped to a workspace or to one task. An entry records who wrote it
// and from which task and run, keeps every earlier version, and is written
// with compare-and-set so a stale write is refused instead of silently
// overwriting a newer one. Entries reach a new chat's first prompt as fenced,
// untrusted data (internal/runs/memory_seed.go); nothing is extracted from
// runs automatically.

// Memory entry kinds.
const (
	MemoryKindFact         = "fact"
	MemoryKindPreference   = "preference"
	MemoryKindDecision     = "decision"
	MemoryKindOpenQuestion = "open_question"
)

// MemoryKinds lists the entry kinds, in display order.
var MemoryKinds = []string{MemoryKindFact, MemoryKindPreference, MemoryKindDecision, MemoryKindOpenQuestion}

// Memory scopes.
const (
	MemoryScopeWorkspace = "workspace"
	MemoryScopeTask      = "task"
)

// Memory entry statuses. A pending entry waits for the Human's approval and
// is never put in a prompt.
const (
	MemoryStatusActive  = "active"
	MemoryStatusPending = "pending"
)

// Memory limits.
const (
	// MemoryBodyMaxBytes caps one entry's text.
	MemoryBodyMaxBytes = 2000
	// MemoryMaxEntriesPerScope caps the entries (active and pending) one
	// scope may hold: a full scope refuses new entries until the Human
	// deletes some, so the cap stays visible instead of evicting silently.
	MemoryMaxEntriesPerScope = 200
	// MemoryAuthorHuman is the author of a write made by the Human.
	MemoryAuthorHuman = "human"
)

var (
	// ErrMemoryNotFound is returned for an unknown entry id.
	ErrMemoryNotFound = errors.New("memory entry not found")
	// ErrMemoryStale is returned when a write names a version that is no
	// longer the entry's current one.
	ErrMemoryStale = errors.New("memory entry changed since it was read")
	// ErrMemoryScopeFull is returned when a scope holds MemoryMaxEntriesPerScope entries.
	ErrMemoryScopeFull = errors.New("memory scope is full")
	// ErrMemoryInvalid wraps a refused kind or body.
	ErrMemoryInvalid = errors.New("invalid memory entry")
)

// MemoryAgentAuthor is the author string of a write made by the agent of a task.
func MemoryAgentAuthor(taskID int64) string { return fmt.Sprintf("agent:task:%d", taskID) }

// MemoryEntry is one memory entry at its current version.
type MemoryEntry struct {
	ID          int64 `json:"id"`
	WorkspaceID int64 `json:"workspaceId"`
	// TaskID is the scope's task; nil for a workspace-scoped entry.
	TaskID  *int64 `json:"taskId,omitempty"`
	Scope   string `json:"scope"`
	Kind    string `json:"kind"`
	Body    string `json:"body"`
	Status  string `json:"status"`
	Version int    `json:"version"`
	// Author wrote the current version: "human" or "agent:task:<id>".
	Author       string    `json:"author"`
	SourceTaskID *int64    `json:"sourceTaskId,omitempty"`
	SourceRunID  string    `json:"sourceRunId,omitempty"`
	CreatedAt    time.Time `json:"createdAt"`
	UpdatedAt    time.Time `json:"updatedAt"`
}

// MemoryRevision is one earlier or current version of an entry.
type MemoryRevision struct {
	EntryID      int64     `json:"entryId"`
	Version      int       `json:"version"`
	Kind         string    `json:"kind"`
	Body         string    `json:"body"`
	Status       string    `json:"status"`
	Author       string    `json:"author"`
	SourceTaskID *int64    `json:"sourceTaskId,omitempty"`
	SourceRunID  string    `json:"sourceRunId,omitempty"`
	At           time.Time `json:"at"`
}

// MemoryWrite is the content of one create or update.
type MemoryWrite struct {
	Kind         string
	Body         string
	Author       string
	SourceTaskID int64
	SourceRunID  string
	// Pending stores the version as waiting for the Human's approval.
	Pending bool
}

// MemoryFilter selects entries for ListMemory. Zero fields do not filter.
type MemoryFilter struct {
	WorkspaceID int64
	// Scope with TaskID: MemoryScopeTask lists that task's entries,
	// MemoryScopeWorkspace the workspace-scoped ones; "" lists both.
	Scope  string
	TaskID int64
	Kind   string
	Status string
	// Query keeps entries whose text holds every word (case-insensitive).
	Query string
	Limit int
}

// NormalizeMemoryBody trims an entry's text and unifies line endings.
func NormalizeMemoryBody(s string) string {
	return strings.TrimSpace(strings.ReplaceAll(s, "\r\n", "\n"))
}

// ValidateMemoryWrite checks a normalized write.
func ValidateMemoryWrite(w MemoryWrite) error {
	if !slices.Contains(MemoryKinds, w.Kind) {
		return fmt.Errorf("%w: kind must be one of %s, got %q", ErrMemoryInvalid, strings.Join(MemoryKinds, ", "), w.Kind)
	}
	if w.Body == "" {
		return fmt.Errorf("%w: body is required", ErrMemoryInvalid)
	}
	if len(w.Body) > MemoryBodyMaxBytes {
		return fmt.Errorf("%w: body is %d bytes, the cap is %d", ErrMemoryInvalid, len(w.Body), MemoryBodyMaxBytes)
	}
	if !utf8.ValidString(w.Body) {
		return fmt.Errorf("%w: body is not valid UTF-8", ErrMemoryInvalid)
	}
	if w.Author == "" {
		return fmt.Errorf("%w: author is required", ErrMemoryInvalid)
	}
	return nil
}

const memoryCols = `id, workspace_id, task_id, kind, body, status, version, author, source_task_id, source_run_id, created_at, updated_at`

func scanMemoryEntry(row rowScanner) (MemoryEntry, error) {
	var e MemoryEntry
	var taskID, sourceTask sql.NullInt64
	if err := row.Scan(&e.ID, &e.WorkspaceID, &taskID, &e.Kind, &e.Body, &e.Status, &e.Version, &e.Author, &sourceTask, &e.SourceRunID, &e.CreatedAt, &e.UpdatedAt); err != nil {
		return MemoryEntry{}, err
	}
	e.Scope = MemoryScopeWorkspace
	if taskID.Valid {
		v := taskID.Int64
		e.TaskID = &v
		e.Scope = MemoryScopeTask
	}
	if sourceTask.Valid {
		v := sourceTask.Int64
		e.SourceTaskID = &v
	}
	return e, nil
}

func memoryStatus(pending bool) string {
	if pending {
		return MemoryStatusPending
	}
	return MemoryStatusActive
}

// memoryEventTx is the memory.changed journal event of one entry: ids and
// enums only, never the entry's text.
func memoryEventTx(e MemoryEntry, op string) events.Event {
	var taskID int64
	if e.TaskID != nil {
		taskID = *e.TaskID
	}
	payload := map[string]any{"id": e.ID, "op": op, "version": e.Version, "status": e.Status, "kind": e.Kind, "scope": e.Scope}
	return withIDs(jev(events.KindMemoryChanged, payload), e.WorkspaceID, taskID, e.SourceRunID, 0)
}

func insertMemoryRevisionTx(tx *sql.Tx, e MemoryEntry) error {
	var src int64
	if e.SourceTaskID != nil {
		src = *e.SourceTaskID
	}
	_, err := tx.Exec(`INSERT INTO memory_revisions (entry_id, version, kind, body, status, author, source_task_id, source_run_id, at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`, e.ID, e.Version, e.Kind, e.Body, e.Status, e.Author, nullID(src), e.SourceRunID, e.UpdatedAt)
	return err
}

func getMemoryTx(q interface {
	QueryRow(string, ...any) *sql.Row
}, id int64) (MemoryEntry, error) {
	e, err := scanMemoryEntry(q.QueryRow(`SELECT `+memoryCols+` FROM memory_entries WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return MemoryEntry{}, fmt.Errorf("memory entry %d: %w", id, ErrMemoryNotFound)
	}
	return e, err
}

// CreateMemory stores a new entry in workspaceID, scoped to taskID (0 for the
// workspace scope). A task scope must name a task of the workspace.
func (s *Store) CreateMemory(workspaceID, taskID int64, w MemoryWrite) (MemoryEntry, error) {
	w.Body = NormalizeMemoryBody(w.Body)
	if err := ValidateMemoryWrite(w); err != nil {
		return MemoryEntry{}, err
	}
	if workspaceID <= 0 {
		return MemoryEntry{}, fmt.Errorf("%w: workspace is required", ErrMemoryInvalid)
	}
	var out MemoryEntry
	err := s.writeJournaled(func(tx *sql.Tx) ([]events.Event, error) {
		if taskID > 0 {
			var ws int64
			if err := tx.QueryRow(`SELECT workspace_id FROM tasks WHERE id = ?`, taskID).Scan(&ws); err != nil {
				return nil, fmt.Errorf("%w: unknown task %d", ErrMemoryInvalid, taskID)
			}
			if ws != workspaceID {
				return nil, fmt.Errorf("%w: task %d is not in workspace %d", ErrMemoryInvalid, taskID, workspaceID)
			}
		}
		var n int
		if err := tx.QueryRow(`SELECT count(*) FROM memory_entries WHERE workspace_id = ? AND task_id IS ?`, workspaceID, nullID(taskID)).Scan(&n); err != nil {
			return nil, err
		}
		if n >= MemoryMaxEntriesPerScope {
			return nil, fmt.Errorf("%w: it holds %d entries; delete some first", ErrMemoryScopeFull, n)
		}
		now := time.Now().UTC()
		res, err := tx.Exec(`INSERT INTO memory_entries (workspace_id, task_id, kind, body, status, version, author, source_task_id, source_run_id, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, 1, ?, ?, ?, ?, ?)`, workspaceID, nullID(taskID), w.Kind, w.Body, memoryStatus(w.Pending), w.Author, nullID(w.SourceTaskID), w.SourceRunID, now, now)
		if err != nil {
			return nil, err
		}
		id, err := res.LastInsertId()
		if err != nil {
			return nil, err
		}
		if out, err = getMemoryTx(tx, id); err != nil {
			return nil, err
		}
		if err := insertMemoryRevisionTx(tx, out); err != nil {
			return nil, err
		}
		return []events.Event{memoryEventTx(out, "created")}, nil
	})
	if err != nil {
		return MemoryEntry{}, fmt.Errorf("create memory: %w", err)
	}
	return out, nil
}

// UpdateMemory replaces entry id's kind and text when its current version is
// expectVersion; otherwise it returns ErrMemoryStale and changes nothing.
func (s *Store) UpdateMemory(id int64, expectVersion int, w MemoryWrite) (MemoryEntry, error) {
	w.Body = NormalizeMemoryBody(w.Body)
	if err := ValidateMemoryWrite(w); err != nil {
		return MemoryEntry{}, err
	}
	var out MemoryEntry
	err := s.writeJournaled(func(tx *sql.Tx) ([]events.Event, error) {
		now := time.Now().UTC()
		res, err := tx.Exec(`UPDATE memory_entries SET kind = ?, body = ?, status = ?, version = version + 1, author = ?, source_task_id = ?, source_run_id = ?, updated_at = ?
			WHERE id = ? AND version = ?`, w.Kind, w.Body, memoryStatus(w.Pending), w.Author, nullID(w.SourceTaskID), w.SourceRunID, now, id, expectVersion)
		if err != nil {
			return nil, err
		}
		if err := casResult(tx, res, id, expectVersion); err != nil {
			return nil, err
		}
		if out, err = getMemoryTx(tx, id); err != nil {
			return nil, err
		}
		if err := insertMemoryRevisionTx(tx, out); err != nil {
			return nil, err
		}
		return []events.Event{memoryEventTx(out, "updated")}, nil
	})
	if err != nil {
		return MemoryEntry{}, fmt.Errorf("update memory: %w", err)
	}
	return out, nil
}

// casResult turns a compare-and-set UPDATE that matched no row into
// ErrMemoryNotFound or ErrMemoryStale.
func casResult(tx *sql.Tx, res sql.Result, id int64, expectVersion int) error {
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 1 {
		return nil
	}
	cur, err := getMemoryTx(tx, id)
	if err != nil {
		return err
	}
	return fmt.Errorf("%w: entry %d is at version %d, the write named version %d", ErrMemoryStale, id, cur.Version, expectVersion)
}

// ApproveMemory makes a pending entry active (a new version authored by the
// Human). An entry that is already active is returned unchanged.
func (s *Store) ApproveMemory(id int64, expectVersion int) (MemoryEntry, error) {
	var out MemoryEntry
	err := s.writeJournaled(func(tx *sql.Tx) ([]events.Event, error) {
		cur, err := getMemoryTx(tx, id)
		if err != nil {
			return nil, err
		}
		if cur.Version != expectVersion {
			return nil, fmt.Errorf("%w: entry %d is at version %d, the approval named version %d", ErrMemoryStale, id, cur.Version, expectVersion)
		}
		if cur.Status == MemoryStatusActive {
			out = cur
			return nil, nil
		}
		now := time.Now().UTC()
		res, err := tx.Exec(`UPDATE memory_entries SET status = ?, version = version + 1, updated_at = ? WHERE id = ? AND version = ?`, MemoryStatusActive, now, id, expectVersion)
		if err != nil {
			return nil, err
		}
		if err := casResult(tx, res, id, expectVersion); err != nil {
			return nil, err
		}
		if out, err = getMemoryTx(tx, id); err != nil {
			return nil, err
		}
		// The approved version keeps the proposer as its author; the
		// revision row records that the Human approved it.
		rev := out
		rev.Author = MemoryAuthorHuman
		if err := insertMemoryRevisionTx(tx, rev); err != nil {
			return nil, err
		}
		return []events.Event{memoryEventTx(out, "approved")}, nil
	})
	if err != nil {
		return MemoryEntry{}, fmt.Errorf("approve memory: %w", err)
	}
	return out, nil
}

// DeleteMemory removes entry id and its history for good. It returns the
// entry as it was.
func (s *Store) DeleteMemory(id int64) (MemoryEntry, error) {
	var out MemoryEntry
	err := s.writeJournaled(func(tx *sql.Tx) ([]events.Event, error) {
		var err error
		if out, err = getMemoryTx(tx, id); err != nil {
			return nil, err
		}
		if _, err := tx.Exec(`DELETE FROM memory_revisions WHERE entry_id = ?`, id); err != nil {
			return nil, err
		}
		if _, err := tx.Exec(`DELETE FROM memory_entries WHERE id = ?`, id); err != nil {
			return nil, err
		}
		return []events.Event{memoryEventTx(out, "deleted")}, nil
	})
	if err != nil {
		return MemoryEntry{}, fmt.Errorf("delete memory: %w", err)
	}
	return out, nil
}

// GetMemory returns entry id at its current version.
func (s *Store) GetMemory(id int64) (MemoryEntry, error) {
	return getMemoryTx(s.db, id)
}

// MemoryHistory returns every version of entry id, oldest first.
func (s *Store) MemoryHistory(id int64) ([]MemoryRevision, error) {
	rows, err := s.db.Query(`SELECT entry_id, version, kind, body, status, author, source_task_id, source_run_id, at
		FROM memory_revisions WHERE entry_id = ? ORDER BY id`, id)
	if err != nil {
		return nil, fmt.Errorf("memory history %d: %w", id, err)
	}
	defer rows.Close()
	var out []MemoryRevision
	for rows.Next() {
		var r MemoryRevision
		var src sql.NullInt64
		if err := rows.Scan(&r.EntryID, &r.Version, &r.Kind, &r.Body, &r.Status, &r.Author, &src, &r.SourceRunID, &r.At); err != nil {
			return nil, err
		}
		if src.Valid {
			v := src.Int64
			r.SourceTaskID = &v
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// ListMemory returns the entries f selects: task-scoped entries before
// workspace-scoped ones, each most recently updated first.
func (s *Store) ListMemory(f MemoryFilter) ([]MemoryEntry, error) {
	var where []string
	var args []any
	if f.WorkspaceID > 0 {
		where = append(where, "workspace_id = ?")
		args = append(args, f.WorkspaceID)
	}
	switch f.Scope {
	case MemoryScopeWorkspace:
		where = append(where, "task_id IS NULL")
	case MemoryScopeTask:
		if f.TaskID > 0 {
			where = append(where, "task_id = ?")
			args = append(args, f.TaskID)
		} else {
			where = append(where, "task_id IS NOT NULL")
		}
	case "":
		if f.TaskID > 0 {
			where = append(where, "(task_id IS NULL OR task_id = ?)")
			args = append(args, f.TaskID)
		}
	default:
		return nil, fmt.Errorf("%w: scope must be %s or %s, got %q", ErrMemoryInvalid, MemoryScopeWorkspace, MemoryScopeTask, f.Scope)
	}
	if f.Kind != "" {
		where = append(where, "kind = ?")
		args = append(args, f.Kind)
	}
	if f.Status != "" {
		where = append(where, "status = ?")
		args = append(args, f.Status)
	}
	for _, word := range strings.Fields(strings.ToLower(f.Query)) {
		where = append(where, "instr(lower(body), ?) > 0")
		args = append(args, word)
	}
	q := `SELECT ` + memoryCols + ` FROM memory_entries`
	if len(where) > 0 {
		q += " WHERE " + strings.Join(where, " AND ")
	}
	q += " ORDER BY (task_id IS NULL), updated_at DESC, id DESC"
	if f.Limit > 0 {
		q += fmt.Sprintf(" LIMIT %d", f.Limit)
	}
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, fmt.Errorf("list memory: %w", err)
	}
	defer rows.Close()
	var out []MemoryEntry
	for rows.Next() {
		e, err := scanMemoryEntry(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// MemoryForRun returns the active entries a run of taskID reads at start:
// the task's own entries, then its workspace's, each most recent first.
func (s *Store) MemoryForRun(workspaceID, taskID int64) ([]MemoryEntry, error) {
	return s.ListMemory(MemoryFilter{WorkspaceID: workspaceID, TaskID: taskID, Status: MemoryStatusActive})
}
