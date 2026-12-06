package wsapi

import (
	"encoding/json"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/spacingmind/smind/internal/store"
)

// TaskRelationType classifies a derived or persisted link between tasks (#1175).
type TaskRelationType string

const (
	RelationHandoff   TaskRelationType = "handoff"
	RelationValidates TaskRelationType = "validates"
	RelationContinues TaskRelationType = "continues"
	RelationSameIssue TaskRelationType = "same-issue"
	RelationSamePR    TaskRelationType = "same-pr"
	RelationRemote    TaskRelationType = "remote"
)

// TaskRelation is one relation chip shown on a task's "Related" section (#1175).
// All relations are derived on read from existing store tables (run_handoffs,
// validations, tasks, task_pr_state, fleet_remote_tasks) — nothing is duplicated
// into a second table.
type TaskRelation struct {
	Type         TaskRelationType `json:"type"`
	Direction    string           `json:"direction"` // "outgoing" | "incoming" | "peer"
	TaskID       int64            `json:"taskId,omitempty"`
	TaskTitle    string           `json:"taskTitle"`
	TaskStatus   string           `json:"taskStatus,omitempty"`
	Archived     bool             `json:"archived,omitempty"`
	State        string           `json:"state,omitempty"`
	RunID        string           `json:"runId,omitempty"`
	ChatID       *int64           `json:"chatId,omitempty"`
	CommitSHA    string           `json:"commitSha,omitempty"`
	ValidationID int64            `json:"validationId,omitempty"`
	IssueNumber  int              `json:"issueNumber,omitempty"`
	PRNumber     int64            `json:"prNumber,omitempty"`
	HostAlias    string           `json:"hostAlias,omitempty"`
	RemoteTaskID string           `json:"remoteTaskId,omitempty"`
}

// TaskRelationEdge is one edge emitted by task.tree so the Agents tab can show
// non-parent/child relations alongside the task hierarchy (#1175).
type TaskRelationEdge struct {
	FromTaskID     int64            `json:"fromTaskId"`
	ToTaskID       int64            `json:"toTaskId,omitempty"`
	Type           TaskRelationType `json:"type"`
	Direction      string           `json:"direction"`
	TargetTitle    string           `json:"targetTitle"`
	TargetArchived bool             `json:"targetArchived,omitempty"`
	State          string           `json:"state,omitempty"`
	CommitSHA      string           `json:"commitSha,omitempty"`
	ValidationID   int64            `json:"validationId,omitempty"`
	IssueNumber    int              `json:"issueNumber,omitempty"`
	PRNumber       int64            `json:"prNumber,omitempty"`
	HostAlias      string           `json:"hostAlias,omitempty"`
	RemoteTaskID   string           `json:"remoteTaskId,omitempty"`
}

// TaskValidationSummary is a compact validation record attached to task views
// for the issue-centred view (#1175).
type TaskValidationSummary struct {
	ID               int64  `json:"id"`
	TaskID           int64  `json:"taskId"`
	ValidatorTaskID  *int64 `json:"validatorTaskId,omitempty"`
	ValidatorProfile string `json:"validatorProfile,omitempty"`
	CommitSHA        string `json:"commitSha"`
	Status           string `json:"status"`
	CIState          string `json:"ciState,omitempty"`
}

// TaskPRSummary is a compact PR record attached to task views for the
// issue-centred view (#1175).
type TaskPRSummary struct {
	Number int64  `json:"number"`
	Repo   string `json:"repo,omitempty"`
	URL    string `json:"url,omitempty"`
	Title  string `json:"title,omitempty"`
	State  string `json:"state,omitempty"`
}

// prSnapshotLite is the subset of forge.PR JSON (plus optional body/links) we
// read from task_pr_state.snapshot to derive issue links and PR summaries.
type prSnapshotLite struct {
	Number  int64  `json:"number"`
	Repo    string `json:"repo"`
	URL     string `json:"url"`
	Title   string `json:"title"`
	State   string `json:"state"`
	HeadRef string `json:"headRef"`
	Body    string `json:"body"`
}

// workspaceRelations holds the on-read relation graph for one workspace.
type workspaceRelations struct {
	tasksByID     map[int64]store.Task
	relations     map[int64][]TaskRelation
	issuesByTask  map[int64][]int
	validationsBy map[int64][]TaskValidationSummary
	prByTask      map[int64]*TaskPRSummary
}

var (
	reHashIssue     = regexp.MustCompile(`(?:^|[^a-zA-Z0-9_])#(\d{1,7})\b`)
	reKeywordIssue  = regexp.MustCompile(`(?i)\b(?:fixes|closes|resolves|part\s+of|issue)\s*#?(\d{1,7})\b`)
	reIssueURL      = regexp.MustCompile(`(?i)/issues/(\d{1,7})\b`)
	reBranchIssue   = regexp.MustCompile(`(?:^|[-/_])(?:issue[-/_]?|gh[-/_]?)?(\d{2,6})(?:[-/_]|$)`)
	reBranchDateSeg = regexp.MustCompile(`(?:^|[-/_])(20[2-3]\d)-\d{2}(?:[-/_]|$)`)
)

// extractIssueNumbers returns sorted, deduplicated GitHub issue numbers
// referenced by a task's title, branch, or PR metadata. It excludes prNumber
// itself when it only appears as the PR's own identifier.
func extractIssueNumbers(t store.Task, snap *prSnapshotLite) []int {
	seen := map[int]struct{}{}
	add := func(n int) {
		if n <= 0 {
			return
		}
		if t.PRNumber > 0 && int64(n) == t.PRNumber {
			return
		}
		seen[n] = struct{}{}
	}
	scanText := func(s string) {
		if s == "" {
			return
		}
		for _, m := range reHashIssue.FindAllStringSubmatch(s, -1) {
			if n, err := strconv.Atoi(m[1]); err == nil {
				add(n)
			}
		}
		for _, m := range reKeywordIssue.FindAllStringSubmatch(s, -1) {
			if n, err := strconv.Atoi(m[1]); err == nil {
				add(n)
			}
		}
		for _, m := range reIssueURL.FindAllStringSubmatch(s, -1) {
			if n, err := strconv.Atoi(m[1]); err == nil {
				add(n)
			}
		}
	}
	scanBranch := func(branch string) {
		if branch == "" {
			return
		}
		scanText(branch)
		// Skip YYYY-MM date segments like 2026-12 in branch names.
		cleaned := reBranchDateSeg.ReplaceAllString(branch, "-")
		for _, m := range reBranchIssue.FindAllStringSubmatch(cleaned, -1) {
			if n, err := strconv.Atoi(m[1]); err == nil {
				add(n)
			}
		}
	}

	scanText(t.Title)
	if t.Branch != nil {
		scanBranch(*t.Branch)
	}
	if t.PRHeadRef != "" {
		scanBranch(t.PRHeadRef)
	}
	if t.PRURL != "" {
		scanText(t.PRURL)
	}
	if snap != nil {
		scanText(snap.Title)
		scanText(snap.Body)
		scanText(snap.URL)
		scanBranch(snap.HeadRef)
	}

	if len(seen) == 0 {
		return nil
	}
	out := make([]int, 0, len(seen))
	for n := range seen {
		out = append(out, n)
	}
	sort.Ints(out)
	return out
}

func computeWorkspaceRelations(db *store.Store, workspaceID int64) (*workspaceRelations, error) {
	tasks, err := db.ListTasksByWorkspace(workspaceID)
	if err != nil {
		return nil, err
	}
	handoffs, err := db.ListRunHandoffsByWorkspace(workspaceID)
	if err != nil {
		return nil, err
	}
	validations, err := db.ListValidationsByWorkspace(workspaceID)
	if err != nil {
		return nil, err
	}
	prStates, err := db.ListTaskPRStatesByWorkspace(workspaceID)
	if err != nil {
		return nil, err
	}
	remotes, err := db.ListFleetRemoteTasks("")
	if err != nil {
		return nil, err
	}
	var hostAlias map[string]string
	if len(remotes) > 0 {
		hosts, err := db.ListFleetHosts()
		if err != nil {
			return nil, err
		}
		hostAlias = make(map[string]string, len(hosts))
		for _, h := range hosts {
			hostAlias[h.HostID] = h.Alias
		}
	}

	tasksByID := make(map[int64]store.Task, len(tasks))
	for _, t := range tasks {
		tasksByID[t.ID] = t
	}

	byTask := make(map[int64][]TaskRelation, len(tasks))
	issuesByTask := make(map[int64][]int, len(tasks))
	validationsBy := make(map[int64][]TaskValidationSummary)
	prByTask := make(map[int64]*TaskPRSummary)

	// 1. Parse PR snapshots and extract issue numbers per task.
	for _, t := range tasks {
		var snap *prSnapshotLite
		if st, ok := prStates[t.ID]; ok && st.Snapshot != "" {
			var parsed prSnapshotLite
			if json.Unmarshal([]byte(st.Snapshot), &parsed) == nil {
				snap = &parsed
			}
		}
		if nums := extractIssueNumbers(t, snap); len(nums) > 0 {
			issuesByTask[t.ID] = nums
		}
		if t.PRNumber > 0 || (snap != nil && snap.Number > 0) {
			sum := &TaskPRSummary{
				Number: t.PRNumber,
				Repo:   t.PRRepo,
				URL:    t.PRURL,
			}
			if snap != nil {
				if sum.Number == 0 {
					sum.Number = snap.Number
				}
				if sum.Repo == "" {
					sum.Repo = snap.Repo
				}
				if sum.URL == "" {
					sum.URL = snap.URL
				}
				sum.Title = snap.Title
				sum.State = snap.State
			}
			prByTask[t.ID] = sum
		}
	}

	// 2. Handoffs: child -> parent (newest handoff per child/parent pair).
	seenHandoffPair := map[[2]int64]struct{}{}
	for _, h := range handoffs {
		child, ok := tasksByID[h.TaskID]
		if !ok || child.ParentTaskID == nil {
			continue
		}
		parent, ok := tasksByID[*child.ParentTaskID]
		if !ok {
			continue
		}
		pair := [2]int64{child.ID, parent.ID}
		if _, dup := seenHandoffPair[pair]; dup {
			continue
		}
		seenHandoffPair[pair] = struct{}{}
		state := h.Outcome
		if h.ReviewOutcome != "" {
			state = h.ReviewOutcome
		}
		addOutgoingHandoffRelation(byTask, child.ID, parent, h, state)
		addIncomingHandoffRelation(byTask, parent.ID, child, h, state)
	}

	// 3. Validations: validator task -> target task + commit.
	for _, v := range validations {
		status := v.VerdictStatus
		if status == "" {
			status = "running"
		}
		validationsBy[v.TaskID] = append(validationsBy[v.TaskID], TaskValidationSummary{
			ID:               v.ID,
			TaskID:           v.TaskID,
			ValidatorTaskID:  v.ValidatorTaskID,
			ValidatorProfile: v.ValidatorProfile,
			CommitSHA:        v.CommitSHA,
			Status:           status,
			CIState:          v.CIState,
		})
		if v.ValidatorTaskID == nil {
			continue
		}
		target, okT := tasksByID[v.TaskID]
		validator, okV := tasksByID[*v.ValidatorTaskID]
		if !okT || !okV {
			continue
		}
		byTask[validator.ID] = append(byTask[validator.ID], TaskRelation{
			Type:         RelationValidates,
			Direction:    "outgoing",
			TaskID:       target.ID,
			TaskTitle:    target.Title,
			TaskStatus:   target.Status,
			Archived:     target.ArchivedAt != nil,
			State:        status,
			RunID:        v.RunID,
			CommitSHA:    v.CommitSHA,
			ValidationID: v.ID,
		})
		byTask[target.ID] = append(byTask[target.ID], TaskRelation{
			Type:         RelationValidates,
			Direction:    "incoming",
			TaskID:       validator.ID,
			TaskTitle:    validator.Title,
			TaskStatus:   validator.Status,
			Archived:     validator.ArchivedAt != nil,
			State:        status,
			RunID:        v.RunID,
			CommitSHA:    v.CommitSHA,
			ValidationID: v.ID,
		})
	}

	// 4. Continues: tasks sharing a non-in-place worktree or branch (newer continues older).
	addContinuesRelations(byTask, tasks)

	// 5. Same-PR: tasks referencing the same PR number.
	addSamePRRelations(byTask, tasks, prByTask)

	// 6. Same-issue: derived on read from task titles, branches, and PR links.
	addSameIssueRelations(byTask, tasks, issuesByTask)

	// 7. Remote: mirrored fleet tasks under their local parent task.
	for _, m := range remotes {
		if _, ok := tasksByID[m.LocalTaskID]; !ok {
			continue
		}
		alias := hostAlias[m.HostID]
		if alias == "" {
			alias = m.HostID
		}
		byTask[m.LocalTaskID] = append(byTask[m.LocalTaskID], TaskRelation{
			Type:         RelationRemote,
			Direction:    "outgoing",
			TaskTitle:    m.Title,
			State:        m.State,
			HostAlias:    alias,
			RemoteTaskID: m.RemoteTaskID,
		})
	}

	return &workspaceRelations{
		tasksByID:     tasksByID,
		relations:     byTask,
		issuesByTask:  issuesByTask,
		validationsBy: validationsBy,
		prByTask:      prByTask,
	}, nil
}

func addOutgoingHandoffRelation(byTask map[int64][]TaskRelation, childID int64, parent store.Task, h store.RunHandoffWithChat, state string) {
	byTask[childID] = append(byTask[childID], TaskRelation{
		Type:       RelationHandoff,
		Direction:  "outgoing",
		TaskID:     parent.ID,
		TaskTitle:  parent.Title,
		TaskStatus: parent.Status,
		Archived:   parent.ArchivedAt != nil,
		State:      state,
		RunID:      h.RunID,
		ChatID:     h.ChatID,
		CommitSHA:  h.Candidate.Commit,
	})
}

func addIncomingHandoffRelation(byTask map[int64][]TaskRelation, parentID int64, child store.Task, h store.RunHandoffWithChat, state string) {
	byTask[parentID] = append(byTask[parentID], TaskRelation{
		Type:       RelationHandoff,
		Direction:  "incoming",
		TaskID:     child.ID,
		TaskTitle:  child.Title,
		TaskStatus: child.Status,
		Archived:   child.ArchivedAt != nil,
		State:      state,
		RunID:      h.RunID,
		ChatID:     h.ChatID,
		CommitSHA:  h.Candidate.Commit,
	})
}

func addContinuesRelations(byTask map[int64][]TaskRelation, tasks []store.Task) {
	seenPair := map[[2]int64]struct{}{}
	linkGroup := func(group []store.Task) {
		if len(group) < 2 {
			return
		}
		sort.Slice(group, func(i, j int) bool {
			if !group[i].CreatedAt.Equal(group[j].CreatedAt) {
				return group[i].CreatedAt.Before(group[j].CreatedAt)
			}
			return group[i].ID < group[j].ID
		})
		for i := 1; i < len(group); i++ {
			older, newer := group[i-1], group[i]
			pair := [2]int64{older.ID, newer.ID}
			if _, dup := seenPair[pair]; dup {
				continue
			}
			seenPair[pair] = struct{}{}
			byTask[newer.ID] = append(byTask[newer.ID], TaskRelation{
				Type:       RelationContinues,
				Direction:  "outgoing",
				TaskID:     older.ID,
				TaskTitle:  older.Title,
				TaskStatus: older.Status,
				Archived:   older.ArchivedAt != nil,
				State:      older.Status,
			})
			byTask[older.ID] = append(byTask[older.ID], TaskRelation{
				Type:       RelationContinues,
				Direction:  "incoming",
				TaskID:     newer.ID,
				TaskTitle:  newer.Title,
				TaskStatus: newer.Status,
				Archived:   newer.ArchivedAt != nil,
				State:      newer.Status,
			})
		}
	}

	byWorktree := map[string][]store.Task{}
	byBranch := map[string][]store.Task{}
	for _, t := range tasks {
		if t.InPlace || t.IsWorktreeNone() {
			continue
		}
		if t.WorktreePath != nil && strings.TrimSpace(*t.WorktreePath) != "" {
			byWorktree[*t.WorktreePath] = append(byWorktree[*t.WorktreePath], t)
		}
		if t.Branch != nil && strings.TrimSpace(*t.Branch) != "" {
			byBranch[*t.Branch] = append(byBranch[*t.Branch], t)
		}
	}
	for _, g := range byWorktree {
		linkGroup(g)
	}
	for _, g := range byBranch {
		linkGroup(g)
	}
}

func addSamePRRelations(byTask map[int64][]TaskRelation, tasks []store.Task, prByTask map[int64]*TaskPRSummary) {
	type prKey struct {
		repo   string
		number int64
	}
	byPR := map[prKey][]store.Task{}
	for _, t := range tasks {
		sum := prByTask[t.ID]
		if sum == nil || sum.Number <= 0 {
			continue
		}
		k := prKey{repo: strings.ToLower(sum.Repo), number: sum.Number}
		byPR[k] = append(byPR[k], t)
	}
	for k, group := range byPR {
		if len(group) < 2 {
			continue
		}
		for i := range group {
			for j := range group {
				if i == j {
					continue
				}
				a, b := group[i], group[j]
				state := b.Status
				if sum := prByTask[b.ID]; sum != nil && sum.State != "" {
					state = sum.State
				}
				byTask[a.ID] = append(byTask[a.ID], TaskRelation{
					Type:       RelationSamePR,
					Direction:  "peer",
					TaskID:     b.ID,
					TaskTitle:  b.Title,
					TaskStatus: b.Status,
					Archived:   b.ArchivedAt != nil,
					State:      state,
					PRNumber:   k.number,
				})
			}
		}
	}
}

func addSameIssueRelations(byTask map[int64][]TaskRelation, tasks []store.Task, issuesByTask map[int64][]int) {
	byIssue := map[int][]store.Task{}
	for _, t := range tasks {
		for _, num := range issuesByTask[t.ID] {
			byIssue[num] = append(byIssue[num], t)
		}
	}
	issues := make([]int, 0, len(byIssue))
	for num := range byIssue {
		issues = append(issues, num)
	}
	sort.Ints(issues)
	for _, num := range issues {
		group := byIssue[num]
		if len(group) < 2 {
			continue
		}
		for i := range group {
			for j := range group {
				if i == j {
					continue
				}
				a, b := group[i], group[j]
				byTask[a.ID] = append(byTask[a.ID], TaskRelation{
					Type:        RelationSameIssue,
					Direction:   "peer",
					TaskID:      b.ID,
					TaskTitle:   b.Title,
					TaskStatus:  b.Status,
					Archived:    b.ArchivedAt != nil,
					State:       b.Status,
					IssueNumber: num,
				})
			}
		}
	}
}

// annotateTaskRelations fills Relations, IssueNumbers, Validations, and
// PRSummary on views for workspaceID.
func annotateTaskRelations(db *store.Store, workspaceID int64, views []taskView, includeSummaries bool) error {
	if len(views) == 0 {
		return nil
	}
	wr, err := computeWorkspaceRelations(db, workspaceID)
	if err != nil {
		return err
	}
	for i := range views {
		id := views[i].ID
		if rels := wr.relations[id]; len(rels) > 0 {
			views[i].Relations = rels
		}
		if nums := wr.issuesByTask[id]; len(nums) > 0 {
			views[i].IssueNumbers = nums
		}
		if includeSummaries {
			if vals := wr.validationsBy[id]; len(vals) > 0 {
				views[i].Validations = vals
			}
			if pr := wr.prByTask[id]; pr != nil {
				views[i].PRSummary = pr
			}
		}
	}
	return nil
}

// treeRelationEdges returns every relation edge touching any local node id in
// nodeIDs, deduplicated for display in the Agents tab (#1175).
func treeRelationEdges(db *store.Store, workspaceID int64, nodeIDs []int64) ([]TaskRelationEdge, error) {
	if len(nodeIDs) == 0 {
		return nil, nil
	}
	wr, err := computeWorkspaceRelations(db, workspaceID)
	if err != nil {
		return nil, err
	}
	var out []TaskRelationEdge
	for _, id := range nodeIDs {
		for _, r := range wr.relations[id] {
			out = append(out, TaskRelationEdge{
				FromTaskID:     id,
				ToTaskID:       r.TaskID,
				Type:           r.Type,
				Direction:      r.Direction,
				TargetTitle:    r.TaskTitle,
				TargetArchived: r.Archived,
				State:          r.State,
				CommitSHA:      r.CommitSHA,
				ValidationID:   r.ValidationID,
				IssueNumber:    r.IssueNumber,
				PRNumber:       r.PRNumber,
				HostAlias:      r.HostAlias,
				RemoteTaskID:   r.RemoteTaskID,
			})
		}
	}
	return out, nil
}
