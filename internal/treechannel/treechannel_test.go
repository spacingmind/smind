package treechannel

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/store"
)

func openTestStore(t *testing.T) *store.Store {
	t.Helper()
	s, err := store.Open(filepath.Join(t.TempDir(), "smind.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func seedTree(t *testing.T, s *store.Store) (root store.Task, childA store.Task, childB store.Task) {
	t.Helper()
	ws, err := s.CreateWorkspace(store.Workspace{Path: "/repo", Title: "repo", RoutingPolicy: "hard"})
	if err != nil {
		t.Fatal(err)
	}
	root, err = s.CreateTask(store.Task{WorkspaceID: ws.ID, Title: "root", Status: "created"})
	if err != nil {
		t.Fatal(err)
	}
	pid := root.ID
	childA, err = s.CreateTask(store.Task{WorkspaceID: ws.ID, Title: "child-a", Status: "created", ParentTaskID: &pid})
	if err != nil {
		t.Fatal(err)
	}
	childB, err = s.CreateTask(store.Task{WorkspaceID: ws.ID, Title: "child-b", Status: "created", ParentTaskID: &pid})
	if err != nil {
		t.Fatal(err)
	}
	return root, childA, childB
}

func TestTreeChannel_DeadMentionRejected(t *testing.T) {
	s := openTestStore(t)
	root, childA, _ := seedTree(t, s)
	ws2, err := s.CreateWorkspace(store.Workspace{Path: "/other", Title: "other", RoutingPolicy: "hard"})
	if err != nil {
		t.Fatal(err)
	}
	outsider, err := s.CreateTask(store.Task{WorkspaceID: ws2.ID, Title: "outsider", Status: "created"})
	if err != nil {
		t.Fatal(err)
	}

	_, err = PostMessage(context.Background(), s, NewLimiter(), PostInput{
		RootTaskID:   root.ID,
		AuthorTaskID: childA.ID,
		Body:         "hello @outsider",
		MentionTask:  outsider.ID,
	}, time.Now())
	if err == nil {
		t.Fatal("expected dead mention to be rejected")
	}
	if !errors.Is(err, ErrDeadMention) {
		t.Fatalf("err = %v, want ErrDeadMention", err)
	}
}

func TestTreeChannel_RateCapPerTree(t *testing.T) {
	s := openTestStore(t)
	root, childA, _ := seedTree(t, s)
	lim := NewLimiter()
	now := time.Now()
	for i := 0; i < RateLimitPerMinute; i++ {
		if _, err := PostMessage(context.Background(), s, lim, PostInput{
			RootTaskID: root.ID, AuthorTaskID: childA.ID, Body: "x",
		}, now); err != nil {
			t.Fatalf("post %d: %v", i, err)
		}
	}
	_, err := PostMessage(context.Background(), s, lim, PostInput{
		RootTaskID: root.ID, AuthorTaskID: childA.ID, Body: "x",
	}, now)
	if !errors.Is(err, ErrRateLimited) {
		t.Fatalf("err = %v, want ErrRateLimited", err)
	}
}

func TestTreeChannel_ReadCursorNeverSkipsTrimmed(t *testing.T) {
	s := openTestStore(t)
	root, childA, _ := seedTree(t, s)
	lim := NewLimiter()
	ctx := context.Background()

	for i := 0; i < 3; i++ {
		if _, err := PostMessage(ctx, s, lim, PostInput{RootTaskID: root.ID, AuthorTaskID: childA.ID, Body: "msg"}, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	page1, err := Read(ctx, s.DB(), root.ID, 0, ReadPageBytes)
	if err != nil {
		t.Fatal(err)
	}
	if len(page1.Posts) < 3 {
		t.Fatalf("got %d posts, want >= 3", len(page1.Posts))
	}
	// Remember a cursor that pointed at the first post.
	firstSeq := page1.Posts[0].Seq
	secondSeq := page1.Posts[1].Seq
	oldCursor := firstSeq - 1

	// Simulate retention pruning: delete the oldest events through secondSeq so the
	// global floor advances past oldCursor.
	if _, err := s.DB().Exec(`DELETE FROM events WHERE seq <= ?`, secondSeq); err != nil {
		t.Fatal(err)
	}

	// Cursor below the retention floor must NOT skip; it must return an explicit resync.
	res, err := Read(ctx, s.DB(), root.ID, oldCursor, ReadPageBytes)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Resync {
		t.Fatalf("expected resync when cursor is below retention floor, got resync=%v posts=%d next=%d", res.Resync, len(res.Posts), res.NextCursor)
	}
	if res.NextCursor < secondSeq {
		t.Fatalf("nextCursor=%d want >= %d (floor)", res.NextCursor, secondSeq)
	}

	// After resync, reading from the returned cursor yields the remaining post (no skip).
	page2, err := Read(ctx, s.DB(), root.ID, res.NextCursor, ReadPageBytes)
	if err != nil {
		t.Fatal(err)
	}
	if len(page2.Posts) != 1 {
		t.Fatalf("after resync got %d posts, want 1 remaining post", len(page2.Posts))
	}
	if page2.Posts[0].Seq != page1.Posts[2].Seq {
		t.Fatalf("remaining seq=%d want %d", page2.Posts[0].Seq, page1.Posts[2].Seq)
	}
}

func TestTreeChannel_NarratorOverviewMatchesTree(t *testing.T) {
	s := openTestStore(t)
	root, childA, childB := seedTree(t, s)
	ctx := context.Background()
	lim := NewLimiter()

	if _, err := PostMessage(ctx, s, lim, PostInput{RootTaskID: root.ID, AuthorTaskID: childA.ID, Body: "working on API"}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := PostMessage(ctx, s, lim, PostInput{RootTaskID: root.ID, AuthorTaskID: childB.ID, Body: "working on UI"}, time.Now()); err != nil {
		t.Fatal(err)
	}

	n := NewNarrator(s)
	evs, err := s.ReadJournalEventsAfter(0, 1000)
	if err != nil {
		t.Fatal(err)
	}
	if err := n.Process(context.Background(), evs); err != nil {
		t.Fatal(err)
	}
	ov := n.Overview(root.ID)
	if ov.Total != 3 || ov.Done != 0 {
		t.Fatalf("overview = %+v, want total=3 done=0", ov)
	}
	if ov.Blocked != 0 {
		t.Fatalf("blocked = %d, want 0", ov.Blocked)
	}
	if len(ov.Workstreams) != 2 {
		t.Fatalf("workstreams = %d, want 2 (%+v)", len(ov.Workstreams), ov.Workstreams)
	}

	// Mark one child done and one blocked; narrator refresh should reflect it.
	if _, err := s.UpdateTaskStatus(childA.ID, "done"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpdateTaskStatus(childB.ID, "blocked"); err != nil {
		t.Fatal(err)
	}
	n.mu.Lock()
	n.refreshCountsLocked(root.ID)
	n.mu.Unlock()
	ov2 := n.Overview(root.ID)
	if ov2.Total != 3 {
		t.Fatalf("total=%d want 3", ov2.Total)
	}
	if ov2.Done != 1 {
		t.Fatalf("done=%d want 1", ov2.Done)
	}
	if ov2.Blocked != 1 {
		t.Fatalf("blocked=%d want 1", ov2.Blocked)
	}
}
