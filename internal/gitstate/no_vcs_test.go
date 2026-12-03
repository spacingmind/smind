package gitstate

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/spacingmind/smind/internal/forge"
	"github.com/spacingmind/smind/internal/store"
)

type gitlessSource struct {
	*fakeSource
	vcs string
}

func (s gitlessSource) GetWorkspace(id int64) (store.Workspace, error) {
	w, e := s.fakeSource.GetWorkspace(id)
	w.Vcs = s.vcs
	return w, e
}

func Test_in_place_task_is_not_tracked_and_the_poller_spawns_no_git(t *testing.T) {
	for _, kind := range []string{"in_place", "workspace_none", "worktree_none"} {
		inplace := kind == "in_place"
		t.Run(kind, func(t *testing.T) {
			dir, branch := t.TempDir(), "main"
			ts := store.Task{ID: 1, WorkspaceID: 1, Status: "created", InPlace: inplace, WorktreePath: &dir, Branch: &branch}
			vcs := store.VcsNone
			if inplace {
				vcs = store.VcsGit
			} // Task flag still wins after git init.
			if kind == "worktree_none" {
				ts.WorktreeMode = "none"
				vcs = store.VcsGit
			}
			src := gitlessSource{newFakeSource(ts), vcs}
			ledger, err := store.Open(filepath.Join(t.TempDir(), "ledger.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer ledger.Close()
			runner := &countRunner{}
			interest := &fakeInterest{watched: true, focused: []int64{1}}
			svc := New(Options{Source: src, Runner: runner.run, Interest: interest})
			defer svc.Stop()
			if _, e := svc.Get(1); !errors.Is(e, ErrNotTracked) {
				t.Errorf("Get: %v", e)
			}
			if _, _, _, e := svc.compute(1); !errors.Is(e, ErrNotTracked) {
				t.Errorf("compute: %v", e)
			}
			if _, e := svc.List(1); !errors.Is(e, ErrNotTracked) {
				t.Errorf("List: %v", e)
			}
			fg := newFakeForge()
			poller := NewPoller(PollerOptions{Provider: func() forge.Provider { return fg }, Source: src, Runner: runner.run, Interest: interest, Ledger: ledger, Tasks: func() []int64 { return []int64{1} }})
			defer poller.Stop()
			if got := poller.collect(1); len(got) != 0 {
				t.Errorf("collect: %+v", got)
			}
			if _, _, err := poller.detailsTask(1); !errors.Is(err, ErrNotTracked) {
				t.Errorf("PR details: %v", err)
			}
			if poller.LookupByHead(1) {
				t.Error("adopted a PR for a gitless task")
			}
			if n := fg.total(); n != 0 {
				t.Errorf("forge ran %d times", n)
			}
			poller.Tick()
			svc.Tick()
			svc.Wait()
			if n := runner.total(); n != 0 {
				t.Errorf("git ran %d times", n)
			}
		})
	}
}
