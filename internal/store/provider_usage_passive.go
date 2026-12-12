package store

import (
	"fmt"
	"time"
)

// ProviderUsagePassive is the latest passive plan-usage report for one
// provider instance (e.g. claude-native, or a custom claude instance).
type ProviderUsagePassive struct {
	InstanceID string
	ReportJSON string
	UpdatedAt  time.Time
}

// SaveProviderUsagePassive upserts the passive plan-usage snapshot for one
// provider instance.
func (s *Store) SaveProviderUsagePassive(p ProviderUsagePassive) error {
	if _, err := s.db.Exec(
		`INSERT INTO provider_usage_passive (instance_id, report_json, updated_at)
		 VALUES (?, ?, ?)
		 ON CONFLICT(instance_id) DO UPDATE SET
		   report_json = excluded.report_json,
		   updated_at = excluded.updated_at`,
		p.InstanceID, p.ReportJSON, p.UpdatedAt.UTC(),
	); err != nil {
		return fmt.Errorf("save provider usage passive %q: %w", p.InstanceID, err)
	}
	return nil
}

// ListProviderUsagePassive returns all passive plan-usage snapshots.
func (s *Store) ListProviderUsagePassive() ([]ProviderUsagePassive, error) {
	rows, err := s.db.Query(`SELECT instance_id, report_json, updated_at FROM provider_usage_passive ORDER BY instance_id`)
	if err != nil {
		return nil, fmt.Errorf("list provider usage passive: %w", err)
	}
	defer rows.Close()

	var out []ProviderUsagePassive
	for rows.Next() {
		var p ProviderUsagePassive
		if err := rows.Scan(&p.InstanceID, &p.ReportJSON, &p.UpdatedAt); err != nil {
			return nil, fmt.Errorf("scan provider usage passive: %w", err)
		}
		out = append(out, p)
	}
	return out, rows.Err()
}
