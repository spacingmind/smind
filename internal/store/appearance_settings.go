package store

import (
	"fmt"
	"time"
)

// AppearanceGroup is one synced appearance setting group (#1300).
type AppearanceGroup struct {
	Name      string
	Value     string // compact JSON object owned by the client
	UpdatedAt time.Time
}

// ListAppearanceGroups returns every synced group. No rows means nothing is
// synced yet (appearance stays per-device).
func (s *Store) ListAppearanceGroups() ([]AppearanceGroup, error) {
	rows, err := s.db.Query(`SELECT group_name, value, updated_at FROM appearance_settings ORDER BY group_name`)
	if err != nil {
		return nil, fmt.Errorf("list appearance groups: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []AppearanceGroup
	for rows.Next() {
		var g AppearanceGroup
		if err := rows.Scan(&g.Name, &g.Value, &g.UpdatedAt); err != nil {
			return nil, fmt.Errorf("list appearance groups: %w", err)
		}
		out = append(out, g)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list appearance groups: %w", err)
	}
	return out, nil
}

// PutAppearanceGroup upserts one group. A zero UpdatedAt is stamped now.
func (s *Store) PutAppearanceGroup(g AppearanceGroup) error {
	if g.UpdatedAt.IsZero() {
		g.UpdatedAt = time.Now().UTC()
	}
	if _, err := s.db.Exec(`INSERT INTO appearance_settings (group_name, value, updated_at) VALUES (?, ?, ?)
		ON CONFLICT(group_name) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`,
		g.Name, g.Value, g.UpdatedAt.UTC()); err != nil {
		return fmt.Errorf("put appearance group %q: %w", g.Name, err)
	}
	return nil
}
