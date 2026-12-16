package runs

import (
	"context"
	"database/sql"
	"errors"
	"log"

	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/workspace"
)

// workspaceContextSeed is the workspace agent context (#1170) put ahead of a
// chat's first user run: the Human's company profile (#1573) when there is
// one, the workspace snapshot when the workspace switched it on, the Human's agent notes when there are any, then the scoped memory
// of the task and its workspace (#1293). "" for a system
// run, a later run of the chat, a seeded fork or compacted chat (they carry
// their own context), and a workspace with nothing to add. It is never an
// error: a snapshot that cannot be taken is left out and the run goes on.
//
// Like the handoff seed, delivery is once per chat: a first run that fails
// is not retried with it.
func (reg *Registry) workspaceContextSeed(ctx context.Context, r *run) string {
	if r.chatID == 0 || r.purpose != "" {
		return ""
	}
	first, err := reg.chatFirstUserRun(r)
	if err != nil {
		log.Printf("runs: run %s: workspace context: %v", r.id, err)
		return ""
	}
	if !first {
		return ""
	}
	task, err := reg.st.GetTask(r.taskID)
	if err != nil {
		log.Printf("runs: run %s: workspace context: %v", r.id, err)
		return ""
	}
	// The company profile (#1573) comes first; the scoped memory (#1293)
	// follows the workspace context.
	return reg.companyProfileSeed(r) + reg.workspaceAgentContext(ctx, r, task) + reg.memorySeed(r, task)
}

// companyProfileSeed is the company profile part of the seed (#1573), cut at
// store.CompanyProfilePromptCap. "" when the Human never wrote one.
func (reg *Registry) companyProfileSeed(r *run) string {
	p, _, err := reg.st.GetCompanyProfile()
	if err != nil {
		log.Printf("runs: run %s: company profile: %v", r.id, err)
		return ""
	}
	return workspace.CompanyProfileSeed(p, store.CompanyProfilePromptCap)
}

// workspaceAgentContext is the snapshot and notes part of the seed.
func (reg *Registry) workspaceAgentContext(ctx context.Context, r *run, task store.Task) string {
	c, err := reg.st.GetWorkspaceAgentContext(task.WorkspaceID)
	if err != nil {
		log.Printf("runs: run %s: workspace context: %v", r.id, err)
		return ""
	}
	if !c.Snapshot && c.Notes == "" {
		return ""
	}
	ws, err := reg.st.GetWorkspace(task.WorkspaceID)
	if err != nil {
		log.Printf("runs: run %s: workspace context: %v", r.id, err)
		return ""
	}
	dir := ws.Path
	if task.WorktreePath != nil && *task.WorktreePath != "" {
		dir = *task.WorktreePath
	}
	gitless := task.IsGitless() || ws.Vcs == store.VcsNone
	return workspace.AgentContextSeed(ctx, dir, gitless, c)
}

// chatFirstUserRun reports whether r is the first user run of a new chat:
// no earlier user run, and neither a seeded fork nor a compacted chat.
func (reg *Registry) chatFirstUserRun(r *run) (bool, error) {
	if _, err := reg.st.GetChatFork(r.chatID); err == nil {
		return false, nil
	} else if !errors.Is(err, sql.ErrNoRows) {
		return false, err
	}
	if _, err := reg.st.ActiveChatCompaction(r.chatID); err == nil {
		return false, nil
	} else if !errors.Is(err, sql.ErrNoRows) {
		return false, err
	}
	runs, err := reg.st.ListUserRunsByChat(r.chatID)
	if err != nil {
		return false, err
	}
	for _, previous := range runs {
		if previous.ID != r.id {
			return false, nil
		}
	}
	return true, nil
}
