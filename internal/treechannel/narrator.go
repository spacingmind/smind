package treechannel

import (
	"context"
	"sync"
	"time"

	"github.com/spacingmind/smind/internal/events"
	"github.com/spacingmind/smind/internal/store"
)

// Overview is the narrator's board view of one root task tree.
type Overview struct {
	RootTaskID  int64        `json:"rootTaskId"`
	Total       int          `json:"total"`
	Done        int          `json:"done"`
	Running     int          `json:"running"`
	Blocked     int          `json:"blocked"`
	Failed      int          `json:"failed"`
	Workstreams []Workstream `json:"workstreams"`
	Recent      []Post       `json:"recent,omitempty"`
	UpdatedAt   time.Time    `json:"updatedAt"`
}

// Workstream is one active line of work reported in the tree channel.
type Workstream struct {
	AuthorTaskID int64  `json:"authorTaskId"`
	AuthorTitle  string `json:"authorTitle,omitempty"`
	LastBody     string `json:"lastBody,omitempty"`
	LastSeq      int64  `json:"lastSeq"`
}

// Narrator consumes tree channel and task/run events to keep a per-root overview.
type Narrator struct {
	st *store.Store

	mu    sync.Mutex
	roots map[int64]*Overview
}

const NarratorName = "tree-narrator"

func NewNarrator(st *store.Store) *Narrator {
	return &Narrator{st: st, roots: map[int64]*Overview{}}
}

func (n *Narrator) Name() string { return NarratorName }

func (n *Narrator) Process(_ context.Context, batch []events.Event) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	for _, e := range batch {
		switch e.Kind {
		case events.KindTreePost, events.KindTreeMention:
			n.applyPostLocked(e)
		case events.KindRunSettled, events.KindTaskStatus, events.KindTaskCreated, events.KindTaskArchived, events.KindTaskDeleted:
			// Refresh counts for the affected root when we can resolve it.
			if e.TaskID != 0 {
				if root, err := RootOf(n.st, e.TaskID); err == nil {
					n.refreshCountsLocked(root)
				}
			}
		}
	}
	return nil
}

func (n *Narrator) applyPostLocked(e events.Event) {
	p, ok := eventToPost(e)
	if !ok {
		return
	}
	root := p.RootTaskID
	ov := n.ensureLocked(root)
	// update workstream for author
	if p.AuthorTask != 0 {
		found := false
		for i := range ov.Workstreams {
			if ov.Workstreams[i].AuthorTaskID == p.AuthorTask {
				ov.Workstreams[i].LastBody = p.Body
				ov.Workstreams[i].LastSeq = p.Seq
				found = true
				break
			}
		}
		if !found {
			title := n.taskTitle(p.AuthorTask)
			ov.Workstreams = append(ov.Workstreams, Workstream{AuthorTaskID: p.AuthorTask, AuthorTitle: title, LastBody: p.Body, LastSeq: p.Seq})
		}
	}
	// keep recent posts (last 20)
	ov.Recent = append(ov.Recent, p)
	if len(ov.Recent) > 20 {
		ov.Recent = ov.Recent[len(ov.Recent)-20:]
	}
	ov.UpdatedAt = e.CreatedAt
	n.refreshCountsLocked(root)
}

func (n *Narrator) ensureLocked(root int64) *Overview {
	ov := n.roots[root]
	if ov == nil {
		ov = &Overview{RootTaskID: root}
		n.roots[root] = ov
	}
	return ov
}

func (n *Narrator) taskTitle(id int64) string {
	t, err := n.st.GetTask(id)
	if err != nil {
		return ""
	}
	return t.Title
}

func (n *Narrator) refreshCountsLocked(root int64) {
	ov := n.ensureLocked(root)
	tasks, err := n.st.ListTasksByWorkspace(n.st.WorkspaceOfTask(root))
	if err != nil {
		return
	}
	// Count tasks in this tree (root + descendants).
	// Build parent map.
	parent := map[int64]int64{}
	status := map[int64]string{}
	for _, t := range tasks {
		if t.ParentTaskID != nil {
			parent[t.ID] = *t.ParentTaskID
		}
		status[t.ID] = t.Status
	}
	inTree := map[int64]bool{root: true}
	// multi-pass to include descendants (tree is small).
	for i := 0; i < len(tasks)+2; i++ {
		changed := false
		for _, t := range tasks {
			if inTree[t.ID] || t.ParentTaskID == nil {
				continue
			}
			if inTree[*t.ParentTaskID] {
				inTree[t.ID] = true
				changed = true
			}
		}
		if !changed {
			break
		}
	}
	var total, done, running, blocked, failed int
	for _, t := range tasks {
		if !inTree[t.ID] || t.ArchivedAt != nil {
			continue
		}
		total++
		s := t.Status
		switch s {
		case "done", "completed":
			done++
		case "running", "in_progress":
			running++
		case "blocked":
			blocked++
		case "error", "failed":
			failed++
		}
		_ = parent
		_ = status
	}
	ov.Total = total
	ov.Done = done
	ov.Running = running
	ov.Blocked = blocked
	ov.Failed = failed
	ov.UpdatedAt = time.Now().UTC()
}

// Overview returns the narrator's overview for a root task.
func (n *Narrator) Overview(rootTaskID int64) Overview {
	n.mu.Lock()
	defer n.mu.Unlock()
	ov := n.roots[rootTaskID]
	if ov == nil {
		// build on demand
		n.refreshCountsLocked(rootTaskID)
		ov = n.roots[rootTaskID]
		if ov == nil {
			return Overview{RootTaskID: rootTaskID}
		}
	}
	// return a copy
	out := *ov
	out.Workstreams = append([]Workstream(nil), ov.Workstreams...)
	out.Recent = append([]Post(nil), ov.Recent...)
	return out
}

// ResyncRequired implements events.Resyncer: rebuild overviews from scratch.
func (n *Narrator) ResyncRequired(ctx context.Context, cursor, floor int64) error {
	n.mu.Lock()
	n.roots = map[int64]*Overview{}
	n.mu.Unlock()
	return n.rebuild(ctx, floor)
}

func (n *Narrator) rebuild(ctx context.Context, from int64) error {
	rows, err := n.st.DB().QueryContext(ctx,
		`SELECT seq, id, kind, v, workspace_id, task_id, run_id, chat_id, correlation, causation, wake, payload, created_at
		 FROM events WHERE seq > ? AND kind IN (?, ?) ORDER BY seq LIMIT ?`, from, events.KindTreePost, events.KindTreeMention, 5000)
	if err != nil {
		return err
	}
	defer rows.Close()
	var batchEv []events.Event
	for rows.Next() {
		var e events.Event
		var wake, payload string
		if err := rows.Scan(&e.Seq, &e.ID, &e.Kind, &e.V, &e.WorkspaceID, &e.TaskID, &e.RunID, &e.ChatID, &e.Correlation, &e.Causation, &wake, &payload, &e.CreatedAt); err != nil {
			return err
		}
		e.Wake, e.Payload = events.Wake(wake), []byte(payload)
		batchEv = append(batchEv, e)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	// apply without waking mentions again: on resync we must not re-wake.
	n.mu.Lock()
	for _, e := range batchEv {
		p, ok := eventToPost(e)
		if !ok {
			continue
		}
		root := p.RootTaskID
		ov := n.ensureLocked(root)
		if p.AuthorTask != 0 {
			found := false
			for i := range ov.Workstreams {
				if ov.Workstreams[i].AuthorTaskID == p.AuthorTask {
					ov.Workstreams[i].LastBody = p.Body
					ov.Workstreams[i].LastSeq = p.Seq
					found = true
					break
				}
			}
			if !found {
				ov.Workstreams = append(ov.Workstreams, Workstream{AuthorTaskID: p.AuthorTask, AuthorTitle: n.taskTitle(p.AuthorTask), LastBody: p.Body, LastSeq: p.Seq})
			}
		}
		ov.Recent = append(ov.Recent, p)
		if len(ov.Recent) > 20 {
			ov.Recent = ov.Recent[len(ov.Recent)-20:]
		}
		ov.UpdatedAt = e.CreatedAt
	}
	roots := make([]int64, 0, len(n.roots))
	for r := range n.roots {
		roots = append(roots, r)
	}
	for _, r := range roots {
		n.refreshCountsLocked(r)
	}
	n.mu.Unlock()
	return nil
}
