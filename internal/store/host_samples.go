package store

import (
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// Host sample retention (#1459): native resolution inside HostSampleWindow,
// one sample per HostSampleBucket beyond it, and never more than
// HostSampleMaxRows rows, so the table stays small without manual care.
const (
	HostSampleWindow  = 24 * time.Hour
	HostSampleBucket  = 5 * time.Minute
	HostSampleMaxRows = 4000
)

// HostSampleRow is one persisted host sample. FreeJSON is opaque to the store.
type HostSampleRow struct {
	TakenAt    time.Time
	Load1      float64
	Load15     float64
	LogicalCPU int
	DiskTPS    float64
	FreeJSON   string
}

// InsertHostSample stores one sample (replacing one taken the same second).
func (s *Store) InsertHostSample(r HostSampleRow) error {
	if r.TakenAt.IsZero() {
		return fmt.Errorf("insert host sample: takenAt is required")
	}
	free := r.FreeJSON
	if free == "" {
		free = "[]"
	}
	_, err := s.db.Exec(
		`INSERT OR REPLACE INTO host_samples (taken_at, load1, load15, logical_cpu, disk_tps, free_json) VALUES (?, ?, ?, ?, ?, ?)`,
		r.TakenAt.Unix(), r.Load1, r.Load15, r.LogicalCPU, r.DiskTPS, free)
	if err != nil {
		return fmt.Errorf("insert host sample: %w", err)
	}
	return nil
}

// LatestHostSample returns the newest sample, or sql.ErrNoRows when none exists.
func (s *Store) LatestHostSample() (HostSampleRow, error) {
	var r HostSampleRow
	var at int64
	err := s.db.QueryRow(
		`SELECT taken_at, load1, load15, logical_cpu, disk_tps, free_json FROM host_samples ORDER BY taken_at DESC LIMIT 1`,
	).Scan(&at, &r.Load1, &r.Load15, &r.LogicalCPU, &r.DiskTPS, &r.FreeJSON)
	if errors.Is(err, sql.ErrNoRows) {
		return HostSampleRow{}, sql.ErrNoRows
	}
	if err != nil {
		return HostSampleRow{}, fmt.Errorf("latest host sample: %w", err)
	}
	r.TakenAt = time.Unix(at, 0).UTC()
	return r, nil
}

// CountHostSamples returns the number of stored samples.
func (s *Store) CountHostSamples() (int, error) {
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM host_samples`).Scan(&n); err != nil {
		return 0, fmt.Errorf("count host samples: %w", err)
	}
	return n, nil
}

// PruneHostSamples applies the retention policy as of now: samples older than
// window keep only the first of each bucket, then the oldest rows beyond
// maxRows are evicted. It returns the number of rows deleted.
func (s *Store) PruneHostSamples(now time.Time, window, bucket time.Duration, maxRows int) (int64, error) {
	if bucket < time.Second || window < 0 || maxRows < 1 {
		return 0, fmt.Errorf("prune host samples: invalid retention")
	}
	cutoff := now.Add(-window).Unix()
	b := int64(bucket / time.Second)
	res, err := s.db.Exec(
		`DELETE FROM host_samples WHERE taken_at < ? AND taken_at NOT IN (
			SELECT MIN(taken_at) FROM host_samples WHERE taken_at < ? GROUP BY taken_at / ?)`,
		cutoff, cutoff, b)
	if err != nil {
		return 0, fmt.Errorf("prune host samples: downsample: %w", err)
	}
	n, _ := res.RowsAffected()
	res, err = s.db.Exec(
		`DELETE FROM host_samples WHERE taken_at NOT IN (SELECT taken_at FROM host_samples ORDER BY taken_at DESC LIMIT ?)`,
		maxRows)
	if err != nil {
		return n, fmt.Errorf("prune host samples: cap: %w", err)
	}
	m, _ := res.RowsAffected()
	return n + m, nil
}
