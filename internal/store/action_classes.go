package store

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/spacingmind/smind/internal/goal"
)

// Action classes and the outbound action log (#1583). The class table is the
// Human's: a row names one tool or a whole server and its class. The log
// keeps every MCP call above read that an agent of a goal asked to make.

// ActionClassRow is one row of the class table.
type ActionClassRow struct {
	Tool      string           `json:"tool"`
	Class     goal.ActionClass `json:"class"`
	Actor     string           `json:"actor,omitempty"`
	UpdatedAt time.Time        `json:"updatedAt"`
}

// ActionClassSource says where a resolved class came from.
type ActionClassSource string

const (
	// ActionClassFromTool: the table's row for this exact tool.
	ActionClassFromTool ActionClassSource = "tool"
	// ActionClassFromServer: the table's row for the tool's whole server.
	ActionClassFromServer ActionClassSource = "server"
	// ActionClassFromDefault: the built-in default (goal.DefaultActionClass).
	ActionClassFromDefault ActionClassSource = "default"
)

// ValidActionTool checks a class table key: a tool name, or mcp__<server>__*
// for a whole server, with no spaces or control characters.
func ValidActionTool(tool string) error {
	if tool == "" || len(tool) > goal.MaxActionToolBytes || !utf8.ValidString(tool) {
		return fmt.Errorf("action class tool %q: want 1 to %d bytes", tool, goal.MaxActionToolBytes)
	}
	for _, r := range tool {
		if r <= ' ' || r == 0x7f {
			return fmt.Errorf("action class tool %q: no spaces or control characters", tool)
		}
	}
	if strings.Contains(tool, "*") {
		server, rest, ok := strings.Cut(strings.TrimPrefix(tool, "mcp__"), "__")
		if !strings.HasPrefix(tool, "mcp__") || !ok || server == "" || rest != "*" || strings.Contains(server, "*") {
			return fmt.Errorf("action class tool %q: a * only covers a whole server, as mcp__<server>__*", tool)
		}
	}
	return nil
}

// SetActionClass writes the class of tool (or of a whole server), replacing
// any earlier row.
func (s *Store) SetActionClass(tool string, class goal.ActionClass, actor string) (ActionClassRow, error) {
	if err := ValidActionTool(tool); err != nil {
		return ActionClassRow{}, err
	}
	if !class.Valid() {
		return ActionClassRow{}, fmt.Errorf("action class %q is not a class", class)
	}
	now := time.Now().UTC()
	if _, err := s.db.Exec(`INSERT INTO action_classes (tool, class, actor, updated_at) VALUES (?, ?, ?, ?)
		ON CONFLICT(tool) DO UPDATE SET class = excluded.class, actor = excluded.actor, updated_at = excluded.updated_at`,
		tool, string(class), actor, now); err != nil {
		return ActionClassRow{}, fmt.Errorf("set action class %q: %w", tool, err)
	}
	return ActionClassRow{Tool: tool, Class: class, Actor: actor, UpdatedAt: now}, nil
}

// DeleteActionClass removes tool's row, so the tool falls back to its
// server's row or the built-in default. It reports whether a row was there.
func (s *Store) DeleteActionClass(tool string) (bool, error) {
	res, err := s.db.Exec(`DELETE FROM action_classes WHERE tool = ?`, tool)
	if err != nil {
		return false, fmt.Errorf("delete action class %q: %w", tool, err)
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// ListActionClasses lists the class table by tool.
func (s *Store) ListActionClasses() ([]ActionClassRow, error) {
	rows, err := s.db.Query(`SELECT tool, class, actor, updated_at FROM action_classes ORDER BY tool`)
	if err != nil {
		return nil, fmt.Errorf("list action classes: %w", err)
	}
	defer rows.Close()
	out := []ActionClassRow{}
	for rows.Next() {
		var (
			r     ActionClassRow
			class string
		)
		if err := rows.Scan(&r.Tool, &class, &r.Actor, &r.UpdatedAt); err != nil {
			return nil, err
		}
		r.Class, r.UpdatedAt = goal.ActionClass(class), r.UpdatedAt.UTC()
		out = append(out, r)
	}
	return out, rows.Err()
}

// ResolveActionClass returns the class of the MCP tool name: the table's row
// for the tool, then its server's row, then the built-in default. A row whose
// class is not one (written by an older or a newer smind) counts as legal.
func (s *Store) ResolveActionClass(name string) (goal.ActionClass, ActionClassSource, error) {
	keys := []string{name}
	if server, _ := goal.SplitMCPTool(name); server != "" {
		keys = append(keys, goal.ActionServerKey(server))
	}
	for i, k := range keys {
		var class string
		err := s.db.QueryRow(`SELECT class FROM action_classes WHERE tool = ?`, k).Scan(&class)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return goal.ClassLegal, ActionClassFromDefault, fmt.Errorf("resolve action class %q: %w", name, err)
		}
		c := goal.ActionClass(class)
		if !c.Valid() {
			c = goal.ClassLegal
		}
		if i == 0 {
			return c, ActionClassFromTool, nil
		}
		return c, ActionClassFromServer, nil
	}
	return goal.DefaultActionClass(name), ActionClassFromDefault, nil
}

// OutboundOutcome is what became of an outbound call when it was logged.
type OutboundOutcome string

const (
	// OutboundRefused: the daemon refused the call (a money or legal call, or
	// a connection the goal is not granted).
	OutboundRefused OutboundOutcome = "refused"
	// OutboundAsked: the call went on to the usual permission path.
	OutboundAsked OutboundOutcome = "asked"
	// OutboundDrafted: the call was above the goal's grant for its connection
	// (#1584), so it did not run and waits as a draft decision in the Inbox.
	OutboundDrafted OutboundOutcome = "drafted"
	// OutboundRan: a standing rule held the call and it ran when its cancel
	// window ended, or the Human let it run sooner (#1588).
	OutboundRan OutboundOutcome = "ran"
	// OutboundCancelled: a standing rule held the call and the Human cancelled
	// it in its window, or its run went away first (#1588).
	OutboundCancelled OutboundOutcome = "cancelled"
)

// OutboundAction is one row of the outbound action log.
type OutboundAction struct {
	ID      int64            `json:"id"`
	GoalID  int64            `json:"goalId"`
	RunID   string           `json:"runId,omitempty"`
	Seat    string           `json:"seat,omitempty"`
	Tool    string           `json:"tool"`
	Class   goal.ActionClass `json:"class"`
	Target  string           `json:"target,omitempty"`
	Summary string           `json:"summary,omitempty"`
	Outcome OutboundOutcome  `json:"outcome"`
	At      time.Time        `json:"at"`
}

// outboundSummaryMax caps the summary a log row keeps.
const outboundSummaryMax = 300

const outboundColumns = `id, goal_id, run_id, seat, tool, class, target, summary, outcome, created_at`

// RecordOutboundAction appends one row to the log.
func (s *Store) RecordOutboundAction(a OutboundAction) (OutboundAction, error) {
	if a.At.IsZero() {
		a.At = time.Now()
	}
	a.Summary = capUTF8(a.Summary, outboundSummaryMax)
	a.Tool = capUTF8(a.Tool, goal.MaxActionToolBytes)
	a.Target = capUTF8(a.Target, goal.MaxActionToolBytes)
	res, err := s.db.Exec(`INSERT INTO goal_outbound_actions (goal_id, run_id, seat, tool, class, target, summary, outcome, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		a.GoalID, a.RunID, a.Seat, a.Tool, string(a.Class), a.Target, a.Summary, string(a.Outcome), a.At.UTC())
	if err != nil {
		return OutboundAction{}, fmt.Errorf("record outbound action: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return OutboundAction{}, err
	}
	return scanOutbound(s.db.QueryRow(`SELECT `+outboundColumns+` FROM goal_outbound_actions WHERE id = ?`, id))
}

// ListOutboundActions lists goalID's newest logged calls first, at most limit
// (1 to 200; 0 means 20).
func (s *Store) ListOutboundActions(goalID int64, limit int) ([]OutboundAction, error) {
	if limit <= 0 {
		limit = 20
	}
	if limit > 200 {
		limit = 200
	}
	rows, err := s.db.Query(`SELECT `+outboundColumns+` FROM goal_outbound_actions WHERE goal_id = ? ORDER BY id DESC LIMIT ?`, goalID, limit)
	if err != nil {
		return nil, fmt.Errorf("list outbound actions: %w", err)
	}
	defer rows.Close()
	out := []OutboundAction{}
	for rows.Next() {
		a, err := scanOutbound(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func scanOutbound(r rowScanner) (OutboundAction, error) {
	var (
		a              OutboundAction
		class, outcome string
	)
	if err := r.Scan(&a.ID, &a.GoalID, &a.RunID, &a.Seat, &a.Tool, &class, &a.Target, &a.Summary, &outcome, &a.At); err != nil {
		return OutboundAction{}, err
	}
	a.Class, a.Outcome, a.At = goal.ActionClass(class), OutboundOutcome(outcome), a.At.UTC()
	return a, nil
}
