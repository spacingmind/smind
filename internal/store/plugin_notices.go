package store

import (
	"fmt"
	"time"
)

// Plugin notices (#1426): a line a plugin with the ui.notify capability puts
// in the Human's Inbox. A notice is text only: it carries no action, so a
// plugin can tell the Human something (a PR merged, a step is theirs) but can
// never make smind do anything by it.

// PluginNotice is one stored notice.
type PluginNotice struct {
	ID        int64     `json:"id"`
	PluginID  string    `json:"pluginId"`
	Key       string    `json:"key"`
	Title     string    `json:"title"`
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"createdAt"`
}

// MaxPluginNoticesPerPlugin is how many notices one plugin keeps; adding one
// past it drops that plugin's oldest.
const MaxPluginNoticesPerPlugin = 50

const pluginNoticeColumns = `id, plugin_id, key, title, body, created_at`

func scanPluginNotice(r rowScanner) (PluginNotice, error) {
	var n PluginNotice
	err := r.Scan(&n.ID, &n.PluginID, &n.Key, &n.Title, &n.Body, &n.CreatedAt)
	return n, err
}

// AddPluginNotice stores a notice. A plugin that sends the same key again
// gets the stored notice back with added false, unchanged, so a poller that
// repeats itself raises one Inbox item.
func (s *Store) AddPluginNotice(pluginID, key, title, body string, at time.Time) (n PluginNotice, added bool, err error) {
	res, err := s.db.Exec(`INSERT INTO plugin_notices (plugin_id, key, title, body, created_at) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (plugin_id, key) DO NOTHING`, pluginID, key, title, body, at.UTC())
	if err != nil {
		return PluginNotice{}, false, fmt.Errorf("add plugin notice: %w", err)
	}
	affected, _ := res.RowsAffected()
	n, err = scanPluginNotice(s.db.QueryRow(`SELECT `+pluginNoticeColumns+` FROM plugin_notices WHERE plugin_id = ? AND key = ?`, pluginID, key))
	if err != nil {
		return PluginNotice{}, false, fmt.Errorf("add plugin notice: %w", err)
	}
	if affected > 0 {
		if _, err := s.db.Exec(`DELETE FROM plugin_notices WHERE plugin_id = ? AND id NOT IN
			(SELECT id FROM plugin_notices WHERE plugin_id = ? ORDER BY id DESC LIMIT ?)`, pluginID, pluginID, MaxPluginNoticesPerPlugin); err != nil {
			return PluginNotice{}, false, fmt.Errorf("prune plugin notices: %w", err)
		}
	}
	return n, affected > 0, nil
}

// ListPluginNotices lists every stored notice, oldest first.
func (s *Store) ListPluginNotices() ([]PluginNotice, error) {
	rows, err := s.db.Query(`SELECT ` + pluginNoticeColumns + ` FROM plugin_notices ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("list plugin notices: %w", err)
	}
	defer rows.Close()
	var out []PluginNotice
	for rows.Next() {
		n, err := scanPluginNotice(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

// DeletePluginNotices removes a plugin's notices (when it is removed).
func (s *Store) DeletePluginNotices(pluginID string) error {
	if _, err := s.db.Exec(`DELETE FROM plugin_notices WHERE plugin_id = ?`, pluginID); err != nil {
		return fmt.Errorf("delete plugin notices: %w", err)
	}
	return nil
}
