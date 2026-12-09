package store

import (
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func TestLineStop_SurvivesRestart(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	dbPath := filepath.Join(dir, "smind.db")
	s, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	ws, err := s.CreateWorkspace(Workspace{Path: "/tmp/repo", Title: "ws", RoutingPolicy: "fixed"})
	if err != nil {
		t.Fatalf("CreateWorkspace: %v", err)
	}
	now := time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC)
	ls, created, err := s.PullLineStop(ws.ID, "agent:task:1", "overriding human", now)
	if err != nil {
		t.Fatalf("PullLineStop: %v", err)
	}
	if !created {
		t.Fatalf("created=false, want true")
	}
	if ls.PulledBy != "agent:task:1" || ls.Reason != "overriding human" {
		t.Fatalf("ls=%+v", ls)
	}
	if err := s.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	s2, err := Open(dbPath)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer s2.Close()
	got, ok, err := s2.GetLineStop(ws.ID)
	if err != nil {
		t.Fatalf("GetLineStop: %v", err)
	}
	if !ok {
		t.Fatalf("stop not found after restart")
	}
	if got.PulledBy != "agent:task:1" || got.Reason != "overriding human" {
		t.Fatalf("got=%+v", got)
	}
	if !got.PulledAt.Equal(now) {
		t.Fatalf("pulledAt=%v want %v", got.PulledAt, now)
	}
}

func TestLineStop_RateLimitPerActorPerHour(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ws, err := s.CreateWorkspace(Workspace{Path: "/tmp/repo", Title: "ws", RoutingPolicy: "fixed"})
	if err != nil {
		t.Fatalf("CreateWorkspace: %v", err)
	}
	now := time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC)
	if _, _, err := s.PullLineStop(ws.ID, "agent:task:1", "first", now); err != nil {
		t.Fatalf("first pull: %v", err)
	}
	// release so we can test rate limit on next pull attempt
	if err := s.ReleaseLineStop(ws.ID); err != nil {
		t.Fatalf("release: %v", err)
	}
	_, _, err = s.PullLineStop(ws.ID, "agent:task:1", "second", now.Add(30*time.Minute))
	if !errors.Is(err, ErrLineStopRateLimited) {
		t.Fatalf("err=%v want rate limited", err)
	}
	// different actor is allowed
	_, created, err := s.PullLineStop(ws.ID, "agent:task:2", "other", now.Add(30*time.Minute))
	if err != nil {
		t.Fatalf("other actor: %v", err)
	}
	if !created {
		t.Fatalf("expected created")
	}
}
