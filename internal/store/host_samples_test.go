package store

import (
	"database/sql"
	"errors"
	"testing"
	"time"
)

func TestHostSamples_BoundedRetention(t *testing.T) {
	st := newTestStore(t)
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	// 3 days at 30s resolution = 8640 rows.
	for at := now.Add(-72 * time.Hour); !at.After(now); at = at.Add(30 * time.Second) {
		if err := st.InsertHostSample(HostSampleRow{TakenAt: at, Load1: 1}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := st.PruneHostSamples(now, HostSampleWindow, HostSampleBucket, HostSampleMaxRows); err != nil {
		t.Fatal(err)
	}
	n, _ := st.CountHostSamples()
	if n > HostSampleMaxRows {
		t.Fatalf("rows = %d, want <= %d", n, HostSampleMaxRows)
	}
	var recent int
	if err := st.db.QueryRow(`SELECT COUNT(*) FROM host_samples WHERE taken_at >= ?`, now.Add(-HostSampleWindow).Unix()).Scan(&recent); err != nil {
		t.Fatal(err)
	}
	if recent != 2880+1 {
		t.Fatalf("native rows in window = %d, want 2881", recent)
	}
	var old int
	_ = st.db.QueryRow(`SELECT COUNT(*) FROM host_samples WHERE taken_at < ?`, now.Add(-HostSampleWindow).Unix()).Scan(&old)
	if old == 0 || old > 48*12+1 {
		t.Fatalf("downsampled old rows = %d, want 1..577", old)
	}
	// A tiny cap evicts the oldest rows and keeps the newest.
	if _, err := st.PruneHostSamples(now, HostSampleWindow, HostSampleBucket, 10); err != nil {
		t.Fatal(err)
	}
	if n, _ := st.CountHostSamples(); n != 10 {
		t.Fatalf("rows after cap = %d, want 10", n)
	}
	last, err := st.LatestHostSample()
	if err != nil || !last.TakenAt.Equal(now) {
		t.Fatalf("latest = %v (%v), want %v", last.TakenAt, err, now)
	}
}

func TestLatestHostSample_NoneIsNotFound(t *testing.T) {
	st := newTestStore(t)
	if _, err := st.LatestHostSample(); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("err = %v, want sql.ErrNoRows", err)
	}
}
