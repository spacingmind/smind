package workspace

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/spacingmind/smind/internal/store"
)

func exerciseNoGitGates(t *testing.T, m *Manager, ws store.Workspace, task store.Task) {
	t.Helper()
	id := task.ID
	ctx := context.Background()
	m.TaskFiles(id)
	m.TaskFileDiff(id, "keep.txt")
	m.TaskStage(id, "keep.txt", true)
	m.TaskStageAs(ctx, id, "keep.txt", true)
	m.CommitTask(id, "commit", "human", "")
	m.CommitTaskAs(ctx, id, "commit", "human", "")
	m.Diff(id) // task.diff's Manager entry point is named Diff.
	m.TaskDiffStat(id)
	m.TaskSearchIndex(id)
	m.Branches(ws.ID, "", 10)
	m.DefaultBase(ws.ID)
	m.SetDefaultBase(ws.ID, "main")
	m.SetTaskBase(id, "main")
	m.PRPreview(ctx, id, "")
	m.PushForPR(ctx, id, "")
	m.PushUpdate(ctx, id, "main")
	m.Push(ctx, id)
	m.UpdateFromBase(ctx, id, "")
	m.ArchivePreview(id)
	m.LookupMergedPR(id)
	m.BackfillTaskBases()
	m.PushTarget(ctx, task, ws)
	m.ArchiveTaskWith(id, ArchiveOptions{DeleteBranch: true, Force: true, LookupPR: true})
	m.RestoreTask(id)
	m.ArchiveTask(id)
	m.RestoreTask(id)
}

func Test_vcs_none_runs_no_git_process(t *testing.T) {
	for _, parentRepo := range []bool{false, true} {
		t.Run(fmt.Sprint(parentRepo), func(t *testing.T) {
			m, ws := inPlaceWorkspace(t)
			if parentRepo {
				repo := newTestRepo(t) // Real git before the recording fake is installed.
				dir := filepath.Join(repo, "folder")
				if err := os.Mkdir(dir, 0755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, "own.txt"), []byte("own"), 0644); err != nil {
					t.Fatal(err)
				}
				var err error
				ws, err = m.store.CreateWorkspaceWithVcs(dir, "nested", "", store.VcsNone)
				if err != nil {
					t.Fatal(err)
				}
			}
			// The recording fake is installed BEFORE the task is created: creating the task must not run git either.
			forbidInPlaceGit(t)
			task, err := m.CreateTask(ws.ID, nil, "folder")
			if err != nil {
				t.Fatal(err)
			}
			if parentRepo {
				files, _ := m.TaskFiles(task.ID)
				if len(files) != 0 {
					t.Fatalf("reported parent changes: %+v", files)
				}
				diff, _ := m.Diff(task.ID)
				if diff != "" {
					t.Fatalf("reported parent diff: %s", diff)
				}
				paths, _ := m.TaskSearchIndex(task.ID)
				for _, p := range paths {
					if p != "own.txt" {
						t.Errorf("parent path: %s", p)
					}
				}
			}
			// Also prove the archive lookup callback cannot be reached.
			m.SetPRLookup(func(int64) { t.Error("gitless archive looked up PR") })
			exerciseNoGitGates(t, m, ws, task)
		})
	}
}

func Test_gated_calls_return_not_tracked(t *testing.T) {
	m, ws := inPlaceWorkspace(t)
	task, err := m.CreateTask(ws.ID, nil, "folder")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	checks := map[string]func() error{
		"files":      func() error { _, e := m.TaskFiles(task.ID); return e },
		"fileDiff":   func() error { _, e := m.TaskFileDiff(task.ID, "keep.txt"); return e },
		"stage":      func() error { return m.TaskStage(task.ID, "keep.txt", true) },
		"stageAs":    func() error { return m.TaskStageAs(ctx, task.ID, "keep.txt", true) },
		"commit":     func() error { _, e := m.CommitTask(task.ID, "msg", "human", ""); return e },
		"commitAs":   func() error { _, e := m.CommitTaskAs(ctx, task.ID, "msg", "human", ""); return e },
		"diff":       func() error { _, e := m.Diff(task.ID); return e },
		"stat":       func() error { _, _, _, e := m.TaskDiffStat(task.ID); return e },
		"preview":    func() error { _, e := m.PRPreview(ctx, task.ID, ""); return e },
		"pushPR":     func() error { _, e := m.PushForPR(ctx, task.ID, ""); return e },
		"pushUpdate": func() error { return m.PushUpdate(ctx, task.ID, "main") },
		"push":       func() error { _, e := m.Push(ctx, task.ID); return e },
		"update":     func() error { _, e := m.UpdateFromBase(ctx, task.ID, ""); return e },
		"base":       func() error { _, e := m.SetTaskBase(task.ID, "main"); return e },
		"default":    func() error { _, _, e := m.DefaultBase(ws.ID); return e },
		"setDefault": func() error { _, e := m.SetDefaultBase(ws.ID, "main"); return e },
	}
	for name, call := range checks {
		if e := call(); !errors.Is(e, ErrNoVCS) {
			t.Errorf("%s: %v", name, e)
		}
	}
	if b, e := m.Branches(ws.ID, "", 10); e != nil || len(b.Branches) != 0 {
		t.Errorf("branches: %+v %v", b, e)
	}
	if p, e := m.ArchivePreview(task.ID); e != nil || p.CanDeleteBranch || p.IgnoredFilesLost || p.Risks != (PreviewRisks{}) {
		t.Errorf("archive: %+v %v", p, e)
	}
}

func Test_search_index_in_place_walks_the_folder_with_limits(t *testing.T) {
	m, ws := inPlaceWorkspace(t)
	task, err := m.CreateTask(ws.ID, nil, "folder")
	if err != nil {
		t.Fatal(err)
	}
	forbidInPlaceGit(t)
	os.Mkdir(filepath.Join(ws.Path, ".git"), 0755)
	os.WriteFile(filepath.Join(ws.Path, ".git", "hidden"), nil, 0644)
	os.Symlink(filepath.Join(ws.Path, "keep.txt"), filepath.Join(ws.Path, "link"))
	deep := filepath.Join(ws.Path, strings.Repeat("d/", 33))
	os.MkdirAll(deep, 0755)
	os.WriteFile(filepath.Join(deep, "too-deep"), nil, 0644)
	got, err := m.TaskSearchIndex(task.ID)
	want := []string{"keep.txt", "sub/inner.txt", "untracked.txt"}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("index: %v %v", got, err)
	}
	old := searchIndexFileLimit
	searchIndexFileLimit = 2
	t.Cleanup(func() { searchIndexFileLimit = old })
	got, err = m.TaskSearchIndex(task.ID)
	if err != nil || !reflect.DeepEqual(got, want[:2]) {
		t.Fatalf("capped: %v %v", got, err)
	}
}
