package store

import (
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// ClientViewState is one client's stored view (#1143): an opaque JSON object
// the client wrote, keyed by the client id wsapi derives from the connection.
type ClientViewState struct {
	ClientID  string
	State     string
	UpdatedAt time.Time
}

// GetClientViewState returns the client's row; ok is false when it has none.
func (s *Store) GetClientViewState(clientID string) (ClientViewState, bool, error) {
	v := ClientViewState{ClientID: clientID}
	err := s.db.QueryRow(`SELECT state, updated_at FROM client_view_state WHERE client_id = ?`, clientID).Scan(&v.State, &v.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return ClientViewState{}, false, nil
	}
	if err != nil {
		return ClientViewState{}, false, fmt.Errorf("get client view state: %w", err)
	}
	return v, true, nil
}

// PutClientViewState upserts the client's row and then keeps at most maxRows
// rows, dropping the least recently updated others (never the row just
// written). A zero UpdatedAt is stamped with the current time; maxRows <= 0
// keeps every row.
func (s *Store) PutClientViewState(v ClientViewState, maxRows int) error {
	if v.UpdatedAt.IsZero() {
		v.UpdatedAt = time.Now().UTC()
	}
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("put client view state: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.Exec(`INSERT INTO client_view_state (client_id, state, updated_at) VALUES (?, ?, ?)
		ON CONFLICT(client_id) DO UPDATE SET state = excluded.state, updated_at = excluded.updated_at`,
		v.ClientID, v.State, v.UpdatedAt.UTC()); err != nil {
		return fmt.Errorf("put client view state: %w", err)
	}
	if maxRows > 0 {
		if _, err := tx.Exec(`DELETE FROM client_view_state WHERE client_id IN (
			SELECT client_id FROM client_view_state WHERE client_id <> ?
			ORDER BY updated_at DESC, client_id LIMIT -1 OFFSET ?)`, v.ClientID, maxRows-1); err != nil {
			return fmt.Errorf("put client view state: bound rows: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("put client view state: %w", err)
	}
	return nil
}

// DeleteClientViewStates removes every row whose client id starts with
// prefix (a device's rows, one per window, on revoke) and reports how many
// went. An empty prefix deletes nothing.
func (s *Store) DeleteClientViewStates(prefix string) (int64, error) {
	if prefix == "" {
		return 0, nil
	}
	res, err := s.db.Exec(`DELETE FROM client_view_state WHERE substr(client_id, 1, ?) = ?`, len(prefix), prefix)
	if err != nil {
		return 0, fmt.Errorf("delete client view states: %w", err)
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// ListClientViewIDs returns every stored client id, oldest update first.
func (s *Store) ListClientViewIDs() ([]string, error) {
	rows, err := s.db.Query(`SELECT client_id FROM client_view_state ORDER BY updated_at, client_id`)
	if err != nil {
		return nil, fmt.Errorf("list client view states: %w", err)
	}
	defer rows.Close()
	ids := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("list client view states: %w", err)
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}
