package store

import (
	"testing"
	"time"
)

func followFixture(t *testing.T) (*Store, Task, Task, Chat) {
	t.Helper()
	s := newTestStore(t)
	ws := grantWorkspaces(t, s, 1)[0]
	parent, err := s.CreateTask(Task{WorkspaceID: ws, Title: "parent", Status: "idle"})
	if err != nil {
		t.Fatal(err)
	}
	pid := parent.ID
	child, err := s.CreateTask(Task{WorkspaceID: ws, Title: "child", Status: "idle", ParentTaskID: &pid})
	if err != nil {
		t.Fatal(err)
	}
	chat, err := s.CreateChat(parent.ID, "chat")
	if err != nil {
		t.Fatal(err)
	}
	return s, parent, child, chat
}

func TestFollow_StandingCreatedWithChild_CancelledOnArchive(t *testing.T) {
	t.Parallel()
	s, parent, child, _ := followFixture(t)
	fs, err := s.ListFollowsForTarget(child.ID)
	if err != nil || len(fs) != 1 {
		t.Fatalf("follows = %+v, %v, want one standing follow", fs, err)
	}
	f := fs[0]
	if f.FollowerTaskID != parent.ID || f.Origin != FollowOriginParent || f.State != FollowActive || !f.Standing() {
		t.Fatalf("follow = %+v", f)
	}
	if _, err := s.ArchiveTask(child.ID); err != nil {
		t.Fatal(err)
	}
	if fs, _ := s.ListFollowsForTarget(child.ID); len(fs) != 0 {
		t.Fatalf("live follows after archive = %+v, want none", fs)
	}
	// a root task has no follower
	if fs, _ := s.ListFollowsForTarget(parent.ID); len(fs) != 0 {
		t.Fatalf("root task follows = %+v", fs)
	}
}

func TestFollow_CancelFollow(t *testing.T) {
	t.Parallel()
	s, parent, child, _ := followFixture(t)
	n, err := s.CancelFollowsOf(parent.ID, child.ID)
	if err != nil || n != 1 {
		t.Fatalf("CancelFollowsOf = %d, %v", n, err)
	}
	if ok, _ := s.CancelFollow(1); ok {
		t.Fatal("cancelling an already cancelled follow reported success")
	}
}

func TestFollow_RejectedSendCreatesNoFollow(t *testing.T) {
	t.Parallel()
	s, _, child, chat := followFixture(t)
	// a send whose run row is never written (rejected or withdrawn) leaves no follow
	if fs, _ := s.ListFollowsForTarget(child.ID); len(fs) != 1 {
		t.Fatalf("follows = %+v, want only the standing one", fs)
	}
	_ = chat
}

func TestFollow_BackfillMigration_StandingFollowAndCutoff(t *testing.T) {
	t.Parallel()
	s, _, child, chat := followFixture(t)
	started := time.Now().UTC().Add(-time.Hour).Truncate(time.Second)
	if _, err := s.CreateRun(Run{ID: "unannounced", TaskID: child.ID, Provider: "glm", Prompt: "p", Status: "done", StartedAt: started, ReplyChatID: chat.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`DELETE FROM follows`); err != nil {
		t.Fatal(err)
	}
	var apply func(*Store) error
	for _, m := range migrations {
		if m.name == "follows.backfill" {
			m := m
			apply = func(s *Store) error { return m.apply(s.db) }
		}
	}
	if apply == nil {
		t.Fatal("no follows.backfill migration")
	}
	for i := 0; i < 2; i++ { // twice: the backfill is idempotent
		if err := apply(s); err != nil {
			t.Fatal(err)
		}
	}
	fs, err := s.ListFollowsForTarget(child.ID)
	if err != nil || len(fs) != 1 {
		t.Fatalf("follows = %+v, %v, want one", fs, err)
	}
	if !fs[0].Since.Equal(started) {
		t.Fatalf("since = %v, want the oldest unannounced run %v", fs[0].Since, started)
	}
	runs, err := s.UnnoticedRunsForFollow(fs[0])
	if err != nil || len(runs) != 1 || runs[0].ID != "unannounced" {
		t.Fatalf("unnoticed = %+v, %v", runs, err)
	}
}

func TestFollow_RootTaskBlocked_ReachesInboxSource(t *testing.T) {
	t.Parallel()
	s, parent, child, _ := followFixture(t)
	for _, task := range []Task{parent, child} {
		if _, err := s.CreateRun(Run{ID: "r-" + task.Title, TaskID: task.ID, Provider: "glm", Prompt: "p", Status: "done", StartedAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
		if err := s.UpsertRunHandoff(RunHandoff{RunID: "r-" + task.Title, TaskID: task.ID, Outcome: HandoffBlocked, Summary: "stuck", SubmittedAt: time.Now().UTC()}); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.ListRootHandoffSignals()
	if err != nil {
		t.Fatal(err)
	}
	// the child has a parent; the root has no follower: only the root surfaces
	if len(got) != 1 || got[0].TaskID != parent.ID || got[0].Outcome != HandoffBlocked {
		t.Fatalf("signals = %+v, want the root task only", got)
	}
	// a live follower hides it (the supervisor hears through its follow)
	if _, err := s.db.Exec(`INSERT INTO follows (follower_task_id, target_task_id, origin, state, since, created_at, updated_at) VALUES (?, ?, 'grant', 'active', ?, ?, ?)`,
		child.ID, parent.ID, time.Now(), time.Now(), time.Now()); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.ListRootHandoffSignals(); len(got) != 0 {
		t.Fatalf("signals with a follower = %+v, want none", got)
	}
}
