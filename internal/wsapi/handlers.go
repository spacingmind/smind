package wsapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"sort"
	"strings"
	"time"

	"github.com/spacingmind/smind/internal/accounts"
	"github.com/spacingmind/smind/internal/acp"
	"github.com/spacingmind/smind/internal/attach"
	"github.com/spacingmind/smind/internal/crash"
	"github.com/spacingmind/smind/internal/forge"
	"github.com/spacingmind/smind/internal/gate"
	"github.com/spacingmind/smind/internal/history/native"
	"github.com/spacingmind/smind/internal/mcpservers"
	"github.com/spacingmind/smind/internal/plugins"
	"github.com/spacingmind/smind/internal/profiles"
	"github.com/spacingmind/smind/internal/providers"
	"github.com/spacingmind/smind/internal/runs"
	"github.com/spacingmind/smind/internal/runs/failure"
	"github.com/spacingmind/smind/internal/sshtarget"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner"
	"github.com/spacingmind/smind/internal/terminal"
	"github.com/spacingmind/smind/internal/toolsets"
	"github.com/spacingmind/smind/internal/treechannel"
	"github.com/spacingmind/smind/internal/workspace"
)

// methodHandlers returns the full set of RPC methods this package serves,
// bound to wm, runner, reg, treg, profReg, mcpReg, and db.
func methodHandlers(wm *workspace.Manager, acctReg *accounts.Registry, runner *taskrunner.Runner, reg *runs.Registry, treg *terminal.Registry, profReg *profiles.Registry, mcpReg *mcpservers.Registry, db *store.Store, gh *githubHolder, treeLim *treechannel.Limiter, treeNarrator *treechannel.Narrator, pf *preflightDeps) map[string]handlerFunc {
	return map[string]handlerFunc{
		"account.add":              handleAccountAdd(acctReg),
		"model.suggest":            handleModelSuggest(pf),
		"provider.list":            handleProviderList(runner, reg, nil, nil),
		"provider.test":            handleProviderTest(acctReg, runner),
		"account.list":             handleAccountList(acctReg),
		"account.rename":           handleAccountRename(acctReg),
		"account.updateCredential": handleAccountUpdateCredential(acctReg),
		"account.updateModels":     handleAccountUpdateModels(acctReg),
		"account.remove":           handleAccountRemove(acctReg),
		"workspace.create":         handleWorkspaceCreate(wm),
		"workspace.rename":         handleWorkspaceRename(db),
		"agentPermission.respond":  handleAgentPermissionRespond(reg, db),
		"agentWorkspace.create":    handleAgentWorkspaceCreate(wm),
		"agentWorkspace.rename":    handleAgentWorkspaceChange(wm, reg, db, false),
		"agentWorkspace.remove":    handleAgentWorkspaceChange(wm, reg, db, true),
		"workspace.list":           handleWorkspaceList(wm),
		"workspace.get":            handleWorkspaceGet(wm),
		"workspace.setScripts":     handleWorkspaceSetScripts(wm),
		"workspace.readiness":      handleWorkspaceReadiness(wm),
		"workspace.delete":         handleWorkspaceDelete(wm),
		"space.create":             handleSpaceCreate(wm),
		"space.list":               handleSpaceList(wm),
		"space.get":                handleSpaceGet(wm),
		"space.delete":             handleSpaceDelete(wm),
		"task.create":              handleTaskCreate(wm, db, reg, pf),
		"task.list":                handleTaskList(wm, db),
		"task.get":                 handleTaskGet(wm, db),
		"task.setBudget":           handleTaskSetBudget(db, reg),
		"task.setKeep":             handleTaskSetKeep(db),
		"debug.memory":             handleDebugMemory(reg),
		"task.archive":             handleTaskArchive(wm, reg),
		"task.follow":              handleTaskFollow(db),
		"task.unfollow":            handleTaskUnfollow(db),
		"tree.post":                handleTreePost(db, treeLim),
		"tree.read":                handleTreeRead(db),
		"tree.overview":            handleTreeOverview(db, treeNarrator),
		"task.archivePreview":      handleTaskArchivePreview(wm),
		"task.restore":             handleTaskRestore(wm),
		"task.tree":                handleTaskTree(db, reg, nil),
		"task.archiveFinished":     handleTaskArchiveFinished(wm, db, reg),
		"task.stopTree":            handleTaskStopTree(db, reg),
		"task.move":                handleTaskMove(wm),
		"task.retrySetup":          handleTaskRetrySetup(wm),
		"task.diff":                handleTaskDiff(wm),
		"task.files":               handleTaskFiles(wm),
		"task.fileDiff":            handleTaskFileDiff(wm),
		"task.searchIndex":         handleTaskSearchIndex(wm),
		"task.stage":               handleTaskStage(wm),
		"task.commit":              handleTaskCommit(wm),
		"task.setBase":             handleTaskSetBase(wm),
		"workspace.branches":       handleWorkspaceBranches(wm),
		"workspace.defaultBase":    handleWorkspaceDefaultBase(wm),
		"workspace.setDefaultBase": handleWorkspaceSetDefaultBase(wm),
		"workspace.policy.get":     handleWorkspacePolicyGet(wm),
		"workspace.policy.set":     handleWorkspacePolicySet(wm),
		"chat.create":              handleChatCreate(wm),
		"chat.list":                handleChatList(wm, db),
		"chat.get":                 handleChatGet(wm, db),
		"chat.fork":                handleChatFork(wm, reg, db),
		"chat.forkSeed":            handleChatForkSeed(db),
		"run.carriedSummary":       handleRunCarriedSummary(db),
		"chat.compact":             handleChatCompact(reg),
		"chat.compactions":         handleChatCompactions(db),
		"chat.compactRestore":      handleChatCompactRestore(reg, db),
		"chat.boundaries":          handleChatBoundaries(db),
		"chat.rewind":              handleChatRewind(reg, db),
		"turn.undo":                handleTurnUndo(reg),
		"chat.rename":              handleChatRename(wm),
		"chat.archive":             handleChatArchive(wm, reg),
		"chat.queueList":           handleChatQueueList(reg),
		"chat.queueCancel":         handleChatQueueCancel(reg),
		"chat.queueGet":            handleChatQueueGet(reg),
		"chat.sendGrant.create":    handleChatSendGrantCreate(db),
		"chat.sendGrant.revoke":    handleChatSendGrantRevoke(db),
		"chat.sendGrant.list":      handleChatSendGrantList(db),
		"task.prompt":              handleTaskPrompt(wm, runner, reg, gh),
		"run.start":                handleRunStart(wm, runner, reg, profReg, gh, pf),
		"run.list":                 handleRunList(reg, db),
		"run.attach":               handleRunAttach(reg),
		"run.logs":                 handleRunLogs(reg),
		"run.stop":                 handleRunStop(reg),
		"run.respondPermission":    handleRunRespondPermission(reg),
		"run.answerQuestion":       handleRunAnswerQuestion(reg),
		"run.answerPermission":     handleRunAnswerPermission(reg),
		"permission.grants.list":   handlePermissionGrantsList(db, reg),
		"permission.grants.revoke": handlePermissionGrantsRevoke(db),
		"run.pendingQuestions":     handleRunPendingQuestions(reg),
		"run.setPermissionMode":    handleRunSetPermissionMode(reg),
		"run.listConfigOptions":    handleRunListConfigOptions(reg),
		"run.setConfigOption":      handleRunSetConfigOption(reg),
		"terminal.create":          handleTerminalCreate(wm, treg),
		"terminal.attach":          handleTerminalAttach(treg),
		"terminal.write":           handleTerminalWrite(treg),
		"terminal.resize":          handleTerminalResize(treg),
		"terminal.close":           handleTerminalClose(treg),
		"terminal.list":            handleTerminalList(treg),
		"file.list":                handleFileList(wm),
		"file.read":                handleFileRead(wm),
		"file.stat":                handleFileStat(wm),
		"file.readRange":           handleFileReadRange(wm),
		"file.write":               handleFileWrite(wm),
		"fs.listDir":               handleFsListDir(),
		"profile.create":           handleProfileCreate(profReg),
		"profile.list":             handleProfileList(profReg, db),
		"profile.get":              handleProfileGet(profReg),
		"profile.update":           handleProfileUpdate(profReg),
		"profile.rolePack.check":   handleProfileRolePackCheck(profReg),
		"profile.rolePack.apply":   handleProfileRolePackApply(profReg),
		"profile.delete":           handleProfileDelete(profReg),
		"usage.summary":            handleUsageSummary(db),
		"runs.efficiency":          handleRunsEfficiency(db),
		"mcp.create":               handleMcpCreate(mcpReg),
		"mcp.list":                 handleMcpList(mcpReg),
		"mcp.get":                  handleMcpGet(mcpReg),
		"mcp.update":               handleMcpUpdate(mcpReg),
		"mcp.delete":               handleMcpDelete(mcpReg),
		"mcp.setEnabled":           handleMcpSetEnabled(mcpReg),
	}
}

// accountResult is the deliberately credential-free account shape exposed by
// the WebSocket API. Account metadata is useful to clients; credential
// material must stay in the registry/store and never be returned over RPC.
type accountResult struct {
	ID             int64    `json:"id"`
	Provider       string   `json:"provider"`
	Label          string   `json:"label"`
	CredentialType string   `json:"credentialType"`
	Models         []string `json:"models"`
	CreatedAt      string   `json:"createdAt"`
	UpdatedAt      string   `json:"updatedAt"`
}

func accountResultFrom(a accounts.Account) accountResult {
	models := a.Models
	if models == nil {
		models = []string{}
	}
	return accountResult{
		ID: a.ID, Provider: a.Provider, Label: a.Label, CredentialType: a.CredentialType, Models: models,
		CreatedAt: a.CreatedAt.Format(time.RFC3339), UpdatedAt: a.UpdatedAt.Format(time.RFC3339),
	}
}

func handleAccountAdd(registry *accounts.Registry) handlerFunc {
	return func(_ context.Context, _ *requestContext, raw json.RawMessage) (any, error) {
		if registry == nil {
			return nil, fmt.Errorf("account.add: accounts registry is unavailable")
		}
		var p struct {
			Provider   string `json:"provider"`
			Label      string `json:"label"`
			Credential string `json:"credential"`
			BaseURL    string `json:"baseUrl,omitempty"`
			// Models are path.Match globs for model-aware routing
			// (ADR-0020 §5); empty = no list.
			Models []string `json:"models,omitempty"`
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, fmt.Errorf("account.add: invalid params: %w", err)
		}
		if p.Provider == "" || p.Label == "" || p.Credential == "" {
			return nil, fmt.Errorf("account.add: provider, label, and credential are required")
		}

		created, err := registry.AddWithCredentialModels(p.Provider, p.Label, p.Credential, p.BaseURL, p.Models)
		if err != nil {
			return nil, fmt.Errorf("account.add: %w", err)
		}
		account, err := registry.Get(created.ID)
		if err != nil {
			return nil, fmt.Errorf("account.add: %w", err)
		}
		return accountResultFrom(account), nil
	}
}

// handleAccountRename relabels an account (ADR-0015). An empty label is
// rejected and an unknown id surfaces as the registry's not-found error --
// the same conventions as UpdateAgentProfile's path.
func handleAccountRename(registry *accounts.Registry) handlerFunc {
	return func(_ context.Context, _ *requestContext, raw json.RawMessage) (any, error) {
		if registry == nil {
			return nil, fmt.Errorf("account.rename: accounts registry is unavailable")
		}
		var p struct {
			ID    int64  `json:"id"`
			Label string `json:"label"`
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, fmt.Errorf("account.rename: invalid params: %w", err)
		}
		if p.Label == "" {
			return nil, fmt.Errorf("account.rename: label is required")
		}
		updated, err := registry.Rename(p.ID, p.Label)
		if err != nil {
			return nil, fmt.Errorf("account.rename: %w", err)
		}
		account, err := registry.Get(updated.ID)
		if err != nil {
			return nil, fmt.Errorf("account.rename: %w", err)
		}
		return accountResultFrom(account), nil
	}
}

// handleAccountUpdateModels replaces an account's model globs
// (ADR-0020 §5). Each glob is validated with path.Match syntax; an empty
// (or absent) array clears the list.
func handleAccountUpdateModels(registry *accounts.Registry) handlerFunc {
	return func(_ context.Context, _ *requestContext, raw json.RawMessage) (any, error) {
		if registry == nil {
			return nil, fmt.Errorf("account.updateModels: accounts registry is unavailable")
		}
		var p struct {
			ID     int64    `json:"id"`
			Models []string `json:"models"`
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, fmt.Errorf("account.updateModels: invalid params: %w", err)
		}
		updated, err := registry.SetModels(p.ID, p.Models)
		if err != nil {
			return nil, fmt.Errorf("account.updateModels: %w", err)
		}
		account, err := registry.Get(updated.ID)
		if err != nil {
			return nil, fmt.Errorf("account.updateModels: %w", err)
		}
		return accountResultFrom(account), nil
	}
}

// handleAccountUpdateCredential swaps an account's credential in place
// (ADR-0015). The credential is parsed exactly the way account.add parses
// it (accounts.Registry.ParseCredential -- one shared parser); a swap may
// change credential_type, replacing both credential_data and
// credential_type. The credential is write-only: the result is the same
// credential-free accountResult account.add/account.list return.
func handleAccountUpdateCredential(registry *accounts.Registry) handlerFunc {
	return func(_ context.Context, _ *requestContext, raw json.RawMessage) (any, error) {
		if registry == nil {
			return nil, fmt.Errorf("account.updateCredential: accounts registry is unavailable")
		}
		var p struct {
			ID         int64  `json:"id"`
			Credential string `json:"credential"`
			BaseURL    string `json:"baseUrl,omitempty"`
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, fmt.Errorf("account.updateCredential: invalid params: %w", err)
		}
		if p.Credential == "" {
			return nil, fmt.Errorf("account.updateCredential: credential is required")
		}
		updated, err := registry.ReplaceCredential(p.ID, p.Credential, p.BaseURL)
		if err != nil {
			return nil, fmt.Errorf("account.updateCredential: %w", err)
		}
		account, err := registry.Get(updated.ID)
		if err != nil {
			return nil, fmt.Errorf("account.updateCredential: %w", err)
		}
		return accountResultFrom(account), nil
	}
}

// handleAccountRemove hard-deletes an account and its cascade (routing
// decisions including session affinity, quota snapshots, workspace links
// -- see store.DeleteAccount, ADR-0015). No deleteSummaryResult-shaped
// body: the cascaded child counts aren't user-meaningful.
func handleAccountRemove(registry *accounts.Registry) handlerFunc {
	return func(_ context.Context, _ *requestContext, raw json.RawMessage) (any, error) {
		if registry == nil {
			return nil, fmt.Errorf("account.remove: accounts registry is unavailable")
		}
		var p struct {
			ID int64 `json:"id"`
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, fmt.Errorf("account.remove: invalid params: %w", err)
		}
		if err := registry.Delete(p.ID); err != nil {
			return nil, fmt.Errorf("account.remove: %w", err)
		}
		return struct{}{}, nil
	}
}

func handleAccountList(registry *accounts.Registry) handlerFunc {
	return func(_ context.Context, _ *requestContext, _ json.RawMessage) (any, error) {
		if registry == nil {
			return nil, fmt.Errorf("account.list: accounts registry is unavailable")
		}
		stored, err := registry.List()
		if err != nil {
			return nil, fmt.Errorf("account.list: %w", err)
		}
		result := make([]accountResult, len(stored))
		for i, account := range stored {
			result[i] = accountResultFrom(account)
		}
		return result, nil
	}
}

func handleWorkspaceCreate(wm *workspace.Manager) handlerFunc {
	return func(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
		var p struct {
			Path          string               `json:"path"`
			NewFolder     *workspace.NewFolder `json:"newFolder"`
			Title         string               `json:"title"`
			RoutingPolicy string               `json:"routingPolicy"`
			AccountIDs    []int64              `json:"accountIds"`
			// ClientID labels the workspace with the browser that added it (#1142).
			ClientID string `json:"clientId"`
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, fmt.Errorf("workspace.create: invalid params: %w", err)
		}
		if strings.TrimSpace(p.Path) != "" && p.NewFolder != nil {
			return nil, fmt.Errorf("specify either path or newFolder, not both")
		}
		var (
			w   store.Workspace
			err error
		)
		if p.NewFolder != nil {
			w, err = wm.CreateWorkspaceWithNewFolder(*p.NewFolder, p.Title, p.RoutingPolicy, p.AccountIDs)
		} else {
			w, err = wm.CreateWorkspace(p.Path, p.Title, p.RoutingPolicy, p.AccountIDs)
		}
		if err != nil {
			return w, err
		}
		return labelWorkspaceClient(wm.SetCreatedByClient, w, clientPrincipal(rc, p.ClientID)), nil
	}
}

// labelWorkspaceClient records which client added w (#1142). The label only
// drives a display filter, so a failure to store it is logged, not returned:
// the workspace exists either way.
func labelWorkspaceClient(set func(int64, string) error, w store.Workspace, principal string) store.Workspace {
	if principal == "" || w.ID == 0 {
		return w
	}
	if err := set(w.ID, principal); err != nil {
		log.Printf("wsapi: %v", err)
		return w
	}
	w.CreatedByClient = principal
	return w
}

func handleWorkspaceList(wm *workspace.Manager) handlerFunc {
	return func(_ context.Context, _ *requestContext, _ json.RawMessage) (any, error) {
		return wm.ListWorkspaces()
	}
}

func handleWorkspaceGet(wm *workspace.Manager) handlerFunc {
	return func(_ context.Context, _ *requestContext, raw json.RawMessage) (any, error) {
		var p struct {
			ID int64 `json:"id"`
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, fmt.Errorf("workspace.get: invalid params: %w", err)
		}
		ws, err := wm.GetWorkspace(p.ID)
		if err != nil {
			return nil, err
		}
		// The only wire method that returns the script text (ADR-0024),
		// for the human-facing CLI `workspace setup show` and the web
		// settings editor.
		return workspaceGetResult{Workspace: ws, SetupScript: ws.SetupScript, TeardownScript: ws.TeardownScript, DevScripts: ws.DevScripts}, nil
	}
}

// workspaceGetResult is workspace.get's result: the workspace plus its
// setup/teardown script text, which store.Workspace never serialises.
type workspaceGetResult struct {
	store.Workspace
	SetupScript    string
	TeardownScript string
	DevScripts     []store.DevScript
}

// handleWorkspaceSetScripts edits a workspace's setup/teardown scripts.
// Omitted or null keeps the stored script, an empty string clears it
// (ADR-0024). The result carries only the Has* flags, never the text.
func handleWorkspaceSetScripts(wm *workspace.Manager) handlerFunc {
	return func(_ context.Context, _ *requestContext, raw json.RawMessage) (any, error) {
		var p struct {
			WorkspaceID    int64   `json:"workspaceId"`
			SetupScript    *string `json:"setupScript"`
			TeardownScript *string `json:"teardownScript"`
			// DevScripts replaces the list; omitted or null keeps it.
			DevScripts *[]store.DevScript `json:"devScripts"`
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, fmt.Errorf("workspace.setScripts: invalid params: %w", err)
		}
		if p.DevScripts != nil {
			if err := store.ValidateDevScripts(*p.DevScripts); err != nil {
				return nil, fmt.Errorf("workspace.setScripts: %w", err)
			}
		}
		ws, err := wm.SetWorkspaceScripts(p.WorkspaceID, p.SetupScript, p.TeardownScript)
		if err != nil {
			return nil, fmt.Errorf("workspace.setScripts: %w", err)
		}
		if p.DevScripts != nil {
			if ws, err = wm.SetWorkspaceDevScripts(p.WorkspaceID, *p.DevScripts); err != nil {
				return nil, fmt.Errorf("workspace.setScripts: %w", err)
			}
		}
		return ws, nil
	}
}

// deleteSummaryResult is the shared result shape of workspace.delete and
// space.delete: how many tasks/spaces were actually removed, mirroring
// workspace.DeleteSummary field-for-field, so the client can show an
// accurate "removed N tasks, M spaces" confirmation without a second round
// trip.
type deleteSummaryResult struct {
	TasksRemoved  int `json:"tasksRemoved"`
	SpacesRemoved int `json:"spacesRemoved"`
}

// handleWorkspaceDelete permanently removes a workspace and everything
// under it (every space and its tasks, every ungrouped task) from smind's
// own tracking -- see workspace.Manager.DeleteWorkspace for the
// checkpoint-then-remove-worktree-then-DB-delete ordering that makes this
// safe. It never touches the workspace's real directory on disk.
func handleWorkspaceDelete(wm *workspace.Manager) handlerFunc {
	return func(_ context.Context, _ *requestContext, raw json.RawMessage) (any, error) {
		var p struct {
			ID int64 `json:"id"`
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, fmt.Errorf("workspace.delete: invalid params: %w", err)
		}
		summary, err := wm.DeleteWorkspace(p.ID)
		if err != nil {
			return nil, fmt.Errorf("workspace.delete: %w", err)
		}
		return deleteSummaryResult(summary), nil
	}
}

func handleSpaceCreate(wm *workspace.Manager) handlerFunc {
	return func(_ context.Context, _ *requestContext, raw json.RawMessage) (any, error) {
		var p struct {
			WorkspaceID int64  `json:"workspaceId"`
			Title       string `json:"title"`
			EnvData     string `json:"envData"`
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, fmt.Errorf("space.create: invalid params: %w", err)
		}
		return wm.CreateSpace(p.WorkspaceID, p.Title, p.EnvData)
	}
}

func handleSpaceList(wm *workspace.Manager) handlerFunc {
	return func(_ context.Context, _ *requestContext, raw json.RawMessage) (any, error) {
		var p struct {
			WorkspaceID int64 `json:"workspaceId"`
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, fmt.Errorf("space.list: invalid params: %w", err)
		}
		return wm.ListSpaces(p.WorkspaceID)
	}
}

func handleSpaceGet(wm *workspace.Manager) handlerFunc {
	return func(_ context.Context, _ *requestContext, raw json.RawMessage) (any, error) {
		var p struct {
			ID int64 `json:"id"`
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, fmt.Errorf("space.get: invalid params: %w", err)
		}
		return wm.GetSpace(p.ID)
	}
}

// handleSpaceDelete permanently removes a space and every task within it
// from smind's own tracking -- see workspace.Manager.DeleteSpace. It never
// touches anything on disk outside smind's own worktree directories.
func handleSpaceDelete(wm *workspace.Manager) handlerFunc {
	return func(_ context.Context, _ *requestContext, raw json.RawMessage) (any, error) {
		var p struct {
			ID int64 `json:"id"`
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, fmt.Errorf("space.delete: invalid params: %w", err)
		}
		summary, err := wm.DeleteSpace(p.ID)
		if err != nil {
			return nil, fmt.Errorf("space.delete: %w", err)
		}
		return deleteSummaryResult(summary), nil
	}
}

func handleTaskCreate(wm *workspace.Manager, db *store.Store, reg *runs.Registry, pf *preflightDeps) handlerFunc {
	return func(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
		var p struct {
			WorkspaceID  int64  `json:"workspaceId"`
			SpaceID      *int64 `json:"spaceId"`
			ParentTaskID *int64 `json:"parentTaskId"`
			Title        string `json:"title"`
			// BaseRef/Branch/PRNumber pick the task's starting point
			// (exactly one of the three; all omitted = off HEAD) --
			// validated again inside workspace.CreateTask.
			BaseRef   string `json:"baseRef"`
			Branch    string `json:"branch"`
			PRNum     *int64 `json:"prNumber"`
			Worktree  string `json:"worktree"`
			ProfileID int64  `json:"profileId"`
			// Profile ("auto") + SeatClass ("lead"|"peer"|"validator") pick the
			// eligible child profile with the most headroom (#1430).
			Profile   string `json:"profile"`
			SeatClass string `json:"seatClass"`
			// BudgetUSD is the opt-in tree budget (ADR-0041 A5): human only,
			// root tasks only.
			BudgetUSD json.RawMessage `json:"budgetUsd"`
			// Size (#1068, ADR-0027 R8) is the item's optional complexity
			// points (0-10, the protocol's five axes). Advisory only:
			// nothing ever gates a run on it. nil/absent = unscored.
			Size *int64 `json:"size"`
			// SSHTarget (#1297) binds this task to an explicit SSH target
			// ("[user@]host:/path" or "ssh://[user@]host[:port]/path"). Human-
			// only and direct-local-only: agents cannot direct tasks to
			// arbitrary remote hosts.
			SSHTarget string `json:"sshTarget"`
			SSHClaude string `json:"sshClaude"`
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, fmt.Errorf("task.create: invalid params: %w", err)
		}
		var budget *float64
		if len(p.BudgetUSD) > 0 && string(p.BudgetUSD) != "null" {
			if err := refuseRunScoped("task.create budgetUsd", rc); err != nil {
				return nil, err
			}
			if p.ParentTaskID != nil {
				return nil, budgetInvalid("task.create", errors.New("budgetUsd can only be set on a root task (no parentTaskId)"))
			}
			var err error
			if budget, err = parseBudget(p.BudgetUSD); err != nil {
				return nil, budgetInvalid("task.create", err)
			}
		}
		if p.SSHTarget != "" {
			if err := workspaceModeHumanLocal("task.create sshTarget", rc); err != nil {
				return nil, err
			}
		}
		if rc != nil && rc.runScoped {
			// A seat creating a task is an agent launch: refused once its
			// tree reached the budget (ADR-0041 A5).
			own := rc.ident.taskID
			if err := reg.CheckTreeBudget(own, store.ChatQueueSourceAgent); err != nil {
				return nil, err
			}
			ownTask, err := db.GetTask(own)
			if err != nil {
				return nil, fmt.Errorf("task.create: %w", err)
			}
			elsewhere := ownTask.WorkspaceID != p.WorkspaceID
			// ADR-0041 S2b: a new task is a child of the caller's own task
			// unless the call names another parent (0 = none). A parent cannot
			// be in another workspace, so with any-workspace the default there
			// is none.
			if p.ParentTaskID == nil {
				p.ParentTaskID = &own
				if elsewhere && reg.ToolOn(toolsets.AnyWorkspace) {
					p.ParentTaskID = new(int64)
				}
			}
			if *p.ParentTaskID != own {
				if reg.ToolOn(toolsets.SeatRules) {
					return nil, fmt.Errorf("task.create: parentTaskId must be your own task #%d", own)
				}
				if elsewhere && !reg.ToolOn(toolsets.AnyWorkspace) {
					return nil, fmt.Errorf("task.create: an agent may create tasks only in its own workspace #%d", ownTask.WorkspaceID)
				}
				if escapes, err := reg.SpendEscapes(own, *p.ParentTaskID); err != nil {
					return nil, err
				} else if escapes {
					return nil, fmt.Errorf("task.create: your task has a budget or a goal, so a new task must stay under it (parentTaskId %d)", own)
				}
				if *p.ParentTaskID == 0 {
					p.ParentTaskID = nil
				} else if err := reg.CheckTreeBudget(*p.ParentTaskID, store.ChatQueueSourceAgent); err != nil {
					return nil, err
				}
			}
		}
		refModes := 0
		if p.BaseRef != "" {
			refModes++
		}
		if p.Branch != "" {
			refModes++
		}
		if p.PRNum != nil {
			if *p.PRNum <= 0 {
				return nil, fmt.Errorf("task.create: prNumber must be > 0")
			}
			refModes++
		}
		if refModes > 1 {
			return nil, fmt.Errorf("task.create: pass at most one of baseRef, branch, prNumber")
		}
		disp, err := prepareTaskCreateDispatch(rc, reg, db, pf, p.WorkspaceID, p.ProfileID, p.Profile, p.SeatClass)
		if err != nil {
			return nil, err
		}
		if p.Worktree == "" && disp.DefaultWorktree != "" {
			p.Worktree = disp.DefaultWorktree
		}
		var sshTarget *sshtarget.Target
		if p.SSHTarget != "" {
			parsed, err := sshtarget.Parse(p.SSHTarget)
			if err != nil {
				return nil, fmt.Errorf("task.create: %w", err)
			}
			parsed.Claude = p.SSHClaude
			if err := parsed.Validate(); err != nil {
				return nil, fmt.Errorf("task.create: %w", err)
			}
			sshTarget = &parsed
		}
		var opts []workspace.CreateTaskOption
		if sshTarget != nil {
			opts = append(opts, workspace.WithSSHTarget(*sshTarget))
		}
		if p.Worktree != "" {
			opts = append(opts, workspace.WithWorktreeMode(p.Worktree))
		}
		if p.ParentTaskID != nil {
			opts = append(opts, workspace.WithParentTask(*p.ParentTaskID))
		}
		wsHasSSH := sshTarget != nil
		if !wsHasSSH {
			_, wsHasSSH, _ = wm.SSHTarget(p.WorkspaceID)
		}
		if p.BaseRef != "" {
			opts = append(opts, workspace.WithBaseRef(p.BaseRef))
		} else if !wsHasSSH && p.Worktree != "none" && refModes == 0 && p.ParentTaskID != nil && (rc == nil || !rc.runScoped) {
			// A human-created sub-task stacks on its parent's branch (G18);
			// agents keep the workspace default base.
			if b, ok := wm.ParentStackBase(*p.ParentTaskID); ok {
				opts = append(opts, workspace.WithBaseRef(b))
			}
		}
		if p.Branch != "" {
			opts = append(opts, workspace.WithExistingBranch(p.Branch))
		}
		if p.PRNum != nil {
			opts = append(opts, workspace.WithPullRequest(int(*p.PRNum)))
		}
		task, err := wm.CreateTask(p.WorkspaceID, p.SpaceID, p.Title, opts...)
		if err != nil {
			return task, err
		}
		// #1068 (R8): the optional complexity score rides the task row; it
		// never gates anything, so an out-of-range value is refused only as
		// data (the task itself already exists).
		if p.Size != nil {
			if *p.Size < 0 || *p.Size > 10 {
				return nil, fmt.Errorf("task.create: size must be between 0 and 10 (the protocol's five axes), got %d", *p.Size)
			}
			if err := db.SetTaskSize(task.ID, p.Size); err != nil {
				return nil, fmt.Errorf("task.create: task %d created but its size was not saved: %w", task.ID, err)
			}
			task.Size = p.Size
		}
		if err := recordTaskCreateAudit(db, task.ID, disp); err != nil {
			return nil, fmt.Errorf("task.create: task %d created but auto-pick audit was not saved: %w", task.ID, err)
		}
		attachDispatch := func(v taskView) taskView {
			v.Headroom = disp.Headroom
			v.Warnings = disp.Warnings
			if disp.AutoPicked {
				v.ProfileID = disp.ProfileID
				v.ProfileName = disp.ProfileName
				v.AutoPickReason = disp.AutoPickReason
			}
			return v
		}
		if budget == nil {
			v, err := viewTask(db, task)
			if err != nil {
				return taskView{}, err
			}
			return attachDispatch(v), nil
		}
		if err := db.SetTaskBudget(task.ID, budget); err != nil {
			return nil, fmt.Errorf("task.create: task %d created but its budget was not saved: %w", task.ID, err)
		}
		task.BudgetUSD = budget
		v, err := viewTask(db, task)
		if err != nil {
			return taskView{}, err
		}
		return attachDispatch(v), nil
	}
}

func handleTaskList(wm *workspace.Manager, db *store.Store) handlerFunc {
	return func(_ context.Context, _ *requestContext, raw json.RawMessage) (any, error) {
		var p struct {
			WorkspaceID  int64  `json:"workspaceId"`
			ParentTaskID *int64 `json:"parentTaskId"`
			Archived     bool   `json:"archived"`
			// WithLatestRun (additive) fills latestRunProfileId/Name on every row.
			WithLatestRun bool `json:"withLatestRun"`
			// WithRelations (additive, #1175) fills relations/issueNumbers/validations/prSummary.
			WithRelations bool `json:"withRelations"`
			// IssueNumber (additive, #1175) returns every task (active and archived)
			// linked to that issue number, with relations, validations and PR summaries.
			IssueNumber int `json:"issueNumber"`
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, fmt.Errorf("task.list: invalid params: %w", err)
		}
		if p.IssueNumber > 0 {
			allTasks, err := db.ListTasksByWorkspace(p.WorkspaceID)
			if err != nil {
				return nil, fmt.Errorf("task.list: %w", err)
			}
			wr, err := computeWorkspaceRelations(db, p.WorkspaceID)
			if err != nil {
				return nil, fmt.Errorf("task.list: %w", err)
			}
			matched := make([]store.Task, 0)
			for _, t := range allTasks {
				has := t.PRNumber == int64(p.IssueNumber)
				if !has {
					for _, n := range wr.issuesByTask[t.ID] {
						if n == p.IssueNumber {
							has = true
							break
						}
					}
				}
				if has {
					matched = append(matched, t)
				}
			}
			out, err := viewTasks(db, matched)
			if err != nil {
				return nil, err
			}
			if p.WithLatestRun && len(matched) > 0 {
				if err := annotateLatestRun(db, p.WorkspaceID, out); err != nil {
					return nil, err
				}
			}
			for i := range out {
				id := out[i].ID
				if rels := wr.relations[id]; len(rels) > 0 {
					out[i].Relations = rels
				}
				if nums := wr.issuesByTask[id]; len(nums) > 0 {
					out[i].IssueNumbers = nums
				}
				if vals := wr.validationsBy[id]; len(vals) > 0 {
					out[i].Validations = vals
				}
				if pr := wr.prByTask[id]; pr != nil {
					out[i].PRSummary = pr
				}
			}
			return out, nil
		}
		view := func(tasks []store.Task) ([]taskView, error) {
			out, err := viewTasks(db, tasks)
			if err != nil {
				return out, err
			}
			if p.WithLatestRun && len(tasks) > 0 {
				if err := annotateLatestRun(db, p.WorkspaceID, out); err != nil {
					return nil, err
				}
			}
			if p.WithRelations && len(tasks) > 0 {
				if err := annotateTaskRelations(db, p.WorkspaceID, out, true); err != nil {
					return nil, err
				}
			}
			return out, nil
		}
		if p.Archived {
			// The Archived view (ADR-0039 section 9): archived tasks only,
			// newest archive first, narrowed to one parent's children on request.
			tasks, err := wm.ListArchivedTasks(p.WorkspaceID)
			if err != nil {
				return nil, fmt.Errorf("task.list: %w", err)
			}
			if p.ParentTaskID != nil {
				kept := tasks[:0]
				for _, t := range tasks {
					if t.ParentTaskID != nil && *t.ParentTaskID == *p.ParentTaskID {
						kept = append(kept, t)
					}
				}
				tasks = kept
			}
			return view(tasks)
		}
		var opts []workspace.ListTasksOption
		if p.ParentTaskID != nil {
			opts = append(opts, workspace.WithParentFilter(*p.ParentTaskID))
		}
		tasks, err := wm.ListTasks(p.WorkspaceID, opts...)
		if err != nil {
			return nil, err
		}
		return view(tasks)
	}
}

func handleTaskGet(wm *workspace.Manager, db *store.Store) handlerFunc {
	return func(_ context.Context, _ *requestContext, raw json.RawMessage) (any, error) {
		var p struct {
			ID int64 `json:"id"`
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, fmt.Errorf("task.get: invalid params: %w", err)
		}
		t, err := wm.GetTask(p.ID)
		if err != nil {
			return nil, err
		}
		v, err := viewTask(db, t)
		if err != nil {
			return nil, err
		}
		views := []taskView{v}
		if err := annotateTaskRelations(db, t.WorkspaceID, views, true); err != nil {
			return nil, err
		}
		return views[0], nil
	}
}

// handleTaskMove reassigns a task to a different space within the same
// workspace, or ungroups it (spaceId omitted/null) -- the sidebar's "Move
// to space" action. spaceId belonging to a different workspace than the
// task's own is rejected by workspace.Manager.MoveTask, not here.
func handleTaskMove(wm *workspace.Manager) handlerFunc {
	return func(_ context.Context, _ *requestContext, raw json.RawMessage) (any, error) {
		var p struct {
			ID      int64  `json:"id"`
			SpaceID *int64 `json:"spaceId"`
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, fmt.Errorf("task.move: invalid params: %w", err)
		}
		return wm.MoveTask(p.ID, p.SpaceID)
	}
}

// handleTaskArchive archives a task, refusing while any of its chats has
// a running run or a queued prompt (see Registry.ActiveRunForTask): the
// run's subprocess sits inside the task's worktree, so archiving under it
// would destroy the directory a live agent is working in. The caller must
// run.stop (and cancel queued items) first. The guard lives here, in the
// daemon layer that holds both the workspace manager and the runs
// registry, so the web UI gets it too. Past the guard, ArchiveTask's
// checkpoint-first ordering is unchanged.
//
// The task is {id} (the original shape, still what task_archive sends) or
// {taskId}. {deleteBranch, force} is the single-task dialog's explicit
// choice (ADR-0039 section 9): the daemon decides eligibility itself and a
// refusal is a typed error with nothing archived. It is refused to
// run-scoped (agent) callers, so agents and bulk actions never delete a
// branch; without deleteBranch this is the plain archive.
func handleTaskArchive(wm *workspace.Manager, reg *runs.Registry) handlerFunc {
	return func(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
		var p struct {
			ID           int64 `json:"id"`
			TaskID       int64 `json:"taskId"`
			DeleteBranch bool  `json:"deleteBranch"`
			Force        bool  `json:"force"`
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, fmt.Errorf("task.archive: invalid params: %w", err)
		}
		if p.ID == 0 {
			p.ID = p.TaskID
		}
		if p.DeleteBranch {
			if err := refuseRunScoped("task.archive with deleteBranch", rc); err != nil {
				return nil, err
			}
		}
		if p.Force {
			if err := refuseRunScoped("task.archive with --force", rc); err != nil {
				return nil, err
			}
		}
		guardReason, gerr := wm.ArchiveGuard(p.ID)
		if gerr != nil {
			return nil, fmt.Errorf("task.archive: task %d: %w", p.ID, gerr)
		}
		if guardReason != "" && !p.Force {
			return nil, fmt.Errorf("task.archive: %s", guardReason)
		}
		if guardReason != "" && p.Force {
			// Human-only (refused above for run-scoped). Audited override.
			log.Printf("audit: task.archive: human force-archive task %d overriding guard: %s", p.ID, guardReason)
		}
		release, err := reg.TryBeginArchive(p.ID)
		if err != nil {
			// Fail closed, naming what is in the way: an unreadable store
			// refuses the archive, never answers "no active runs" on a
			// broken read, and a running/queued run is named outright.
			return nil, fmt.Errorf("task.archive: task %d: %w", p.ID, err)
		}
		defer release()
		t, err := wm.ArchiveTaskWith(p.ID, workspace.ArchiveOptions{DeleteBranch: p.DeleteBranch, Force: p.Force, LookupPR: true}) // deleteBranch is human-only (refused above)
		if err != nil {
			var pe *forge.PRError
			if errors.As(err, &pe) {
				return nil, pe // the typed refusal's own sentence, not a prefixed one
			}
			return nil, fmt.Errorf("task.archive: %w", err)
		}
		return t, nil
	}
}

// handleTaskArchivePreview is task.archivePreview: what archiving the task
// puts at risk and whether its branch could be deleted. Local git and cached
// state; the one forge call it may make is the bounded lookup of the PR of a
// task with no stored PR, and only for a human caller (ADR-0039 O6).
func handleTaskArchivePreview(wm *workspace.Manager) handlerFunc {
	return func(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
		var p struct {
			ID     int64 `json:"id"`
			TaskID int64 `json:"taskId"`
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, fmt.Errorf("task.archivePreview: invalid params: %w", err)
		}
		if p.ID == 0 {
			p.ID = p.TaskID
		}
		if rc == nil || !rc.runScoped {
			wm.LookupMergedPR(p.ID)
		}
		res, err := wm.ArchivePreview(p.ID)
		if err != nil {
			return nil, fmt.Errorf("task.archivePreview: %w", err)
		}
		return res, nil
	}
}

// handleTaskRestore is task.restore: bring an archived task back from its kept
// branch (ADR-0039 section 9). It re-runs the workspace setup script, so like
// task.retrySetup it is the user's call, not an agent's.
func handleTaskRestore(wm *workspace.Manager) handlerFunc {
	return func(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
		if err := refuseRunScoped("task.restore", rc); err != nil {
			return nil, err
		}
		var p struct {
			ID     int64 `json:"id"`
			TaskID int64 `json:"taskId"`
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, fmt.Errorf("task.restore: invalid params: %w", err)
		}
		if p.ID == 0 {
			p.ID = p.TaskID
		}
		t, err := wm.RestoreTask(p.ID)
		if err != nil {
			var pe *forge.PRError
			if errors.As(err, &pe) {
				return nil, pe
			}
			return nil, fmt.Errorf("task.restore: %w", err)
		}
		return t, nil
	}
}

// handleTaskRetrySetup re-runs the workspace's setup script on a
// non-running task (ADR-0024 §3).
//
// Starting the script also clears the task's untrusted_source flag
// (ADR-0039 section 7), so only the user may call it: a run-scoped (agent)
// caller is refused, otherwise a fork's prompt-injected agent could un-gate
// its own setup.
func handleTaskRetrySetup(wm *workspace.Manager) handlerFunc {
	return func(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
		if rc != nil && rc.runScoped {
			return nil, &rpcCodeError{code: codeForbidden, msg: "task.retrySetup is not available to agents"}
		}
		var p struct {
			ID int64 `json:"id"`
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, fmt.Errorf("task.retrySetup: invalid params: %w", err)
		}
		return wm.RetrySetup(p.ID)
	}
}

// taskDiffResult is the result of task.diff: id's full unified diff text
// (see workspace.Manager.Diff), or an empty string for a task with no
// changes.
type taskDiffResult struct {
	Diff string `json:"diff"`
	// Truncated is true when Diff was cut at ResponseCapBytes (#1374).
	Truncated bool `json:"truncated,omitempty"`
}

// handleTaskDiff returns the task's full unified diff -- everything
// changed in its git worktree relative to the commit its branch was
// created from, both committed-but-not-on-base commits and any current
// uncommitted changes. See workspace.Manager.Diff / git.go's taskDiff for
// the exact git invocation.
func handleTaskDiff(wm *workspace.Manager) handlerFunc {
	return func(ctx context.Context, _ *requestContext, raw json.RawMessage) (any, error) {
		var p struct {
			TaskID int64 `json:"taskId"`
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, fmt.Errorf("task.diff: invalid params: %w", err)
		}
		diff, err := wm.DiffCtx(ctx, p.TaskID)
		if err != nil {
			return nil, fmt.Errorf("task.diff: %w", err)
		}
		var cut bool
		diff, cut = capText(diff, ResponseCapBytes)
		return taskDiffResult{Diff: diff, Truncated: cut}, nil
	}
}

// taskFilesResult is the result of task.files: the task's changed files,
// one entry per path in the same base→worktree diff task.diff computes,
// each with its change kind and current staged state (see
// workspace.TaskFile).
type taskFilesResult struct {
	Files []workspace.TaskFile `json:"files"`
}

// handleTaskFiles returns the task's changed files -- the per-file input
// for the review-and-commit UI. A task with no changes returns an empty
// list, not an error.
func handleTaskFiles(wm *workspace.Manager) handlerFunc {
	return func(ctx context.Context, _ *requestContext, raw json.RawMessage) (any, error) {
		var p struct {
			TaskID int64 `json:"taskId"`
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, fmt.Errorf("task.files: invalid params: %w", err)
		}
		files, err := wm.TaskFilesCtx(ctx, p.TaskID)
		if err != nil {
			return nil, fmt.Errorf("task.files: %w", err)
		}
		return taskFilesResult{Files: files}, nil
	}
}

// taskFileDiffResult is the result of task.fileDiff: the unified diff for
// exactly one file of the task's base→worktree diff, or an empty string
// for a path with no changes.
type taskFileDiffResult struct {
	Diff string `json:"diff"`
	// Truncated is true when Diff was cut at ResponseCapBytes (#1374).
	Truncated bool `json:"truncated,omitempty"`
}

// handleTaskFileDiff returns one file's slice of the task's diff -- the
// same snapshot-index computation task.diff runs, restricted to path.
func handleTaskFileDiff(wm *workspace.Manager) handlerFunc {
	return func(ctx context.Context, _ *requestContext, raw json.RawMessage) (any, error) {
		var p struct {
			TaskID int64  `json:"taskId"`
			Path   string `json:"path"`
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, fmt.Errorf("task.fileDiff: invalid params: %w", err)
		}
		if p.Path == "" {
			return nil, fmt.Errorf("task.fileDiff: path is required")
		}
		diff, err := wm.TaskFileDiffCtx(ctx, p.TaskID, p.Path)
		if err != nil {
			return nil, fmt.Errorf("task.fileDiff: %w", err)
		}
		var cut bool
		diff, cut = capText(diff, ResponseCapBytes)
		return taskFileDiffResult{Diff: diff, Truncated: cut}, nil
	}
}

// taskSearchIndexResult is the result of task.searchIndex: every path in
// the task's worktree eligible for the web UI's quick-open (Item 18),
// git's own notion of the worktree's contents (tracked plus
// untracked-but-not-ignored) rather than a client-side directory walk.
type taskSearchIndexResult struct {
	Paths []string `json:"paths"`
}

// handleTaskSearchIndex returns the whole-worktree path list quick-open
// fuzzy-matches against client-side; see workspace.Manager.TaskSearchIndex
// for why this is one RPC rather than a client-side file.list walk.
func handleTaskSearchIndex(wm *workspace.Manager) handlerFunc {
	return func(ctx context.Context, _ *requestContext, raw json.RawMessage) (any, error) {
		var p struct {
			TaskID int64 `json:"taskId"`
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, fmt.Errorf("task.searchIndex: invalid params: %w", err)
		}
		paths, err := wm.TaskSearchIndexCtx(ctx, p.TaskID)
		if err != nil {
			return nil, fmt.Errorf("task.searchIndex: %w", err)
		}
		return taskSearchIndexResult{Paths: paths}, nil
	}
}

// handleTaskStage stages or unstages a single file in the task worktree's
// real index -- unlike task.diff's throwaway snapshot index, a real
// mutation, which is the point (see ADR 0006 decision 1).
func handleTaskStage(wm *workspace.Manager) handlerFunc {
	return func(ctx context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
		ctx = humanContext(ctx, rc)
		var p struct {
			TaskID int64  `json:"taskId"`
			Path   string `json:"path"`
			Staged bool   `json:"staged"`
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, fmt.Errorf("task.stage: invalid params: %w", err)
		}
		if p.Path == "" {
			return nil, fmt.Errorf("task.stage: path is required")
		}
		if err := wm.TaskStageAs(ctx, p.TaskID, p.Path, p.Staged); err != nil {
			return nil, fmt.Errorf("task.stage: %w", err)
		}
		return struct{}{}, nil
	}
}

// taskCommitResult is the result of task.commit: the new commit's full
// SHA, its subject line, and how many staged files it recorded.
type taskCommitResult struct {
	Commit  string `json:"commit"`
	Subject string `json:"subject"`
	Files   int    `json:"files"`
}

// handleTaskCommit commits exactly what is currently staged in the task
// worktree. author is "human" or "agent"; agent commits gain
// Smind-Agent/Smind-Task trailers (ADR 0006 decision 3) and require a
// non-empty agent (provider) name. Nothing staged surfaces as the clean
// "nothing staged to commit" error rather than a git stderr leak.
func handleTaskCommit(wm *workspace.Manager) handlerFunc {
	return func(ctx context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
		ctx = humanContext(ctx, rc)
		var p struct {
			TaskID  int64  `json:"taskId"`
			Message string `json:"message"`
			Author  string `json:"author"`
			Agent   string `json:"agent"`
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, fmt.Errorf("task.commit: invalid params: %w", err)
		}
		result, err := wm.CommitTaskAs(ctx, p.TaskID, p.Message, p.Author, p.Agent)
		if err != nil {
			return nil, fmt.Errorf("task.commit: %w", err)
		}
		return taskCommitResult(result), nil
	}
}

// handleChatCreate creates a new chat under taskId (ADR-0016 P1.2). title
// is optional; an omitted title is stored as "" (a genuinely untitled
// chat), never defaulted to "Chat" -- that name is reserved for a task's
// automatically created first chat (see workspace.Manager.CreateTask).
func handleChatCreate(wm *workspace.Manager) handlerFunc {
	return func(_ context.Context, _ *requestContext, raw json.RawMessage) (any, error) {
		var p struct {
			TaskID int64  `json:"taskId"`
			Title  string `json:"title"`
			NoSeed bool   `json:"noSeed"`
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, fmt.Errorf("chat.create: invalid params: %w", err)
		}
		c, err := wm.CreateChatWithSeed(p.TaskID, p.Title, p.NoSeed)
		if err != nil {
			return nil, fmt.Errorf("chat.create: %w", err)
		}
		return c, nil
	}
}

// handleChatList returns taskId's chats, ordered by id (its default chat
// first). includeArchived is optional, defaulting to false (the active
// working set, matching task.list's own archived-tasks-excluded default).
func handleChatList(wm *workspace.Manager, db *store.Store) handlerFunc {
	return func(_ context.Context, _ *requestContext, raw json.RawMessage) (any, error) {
		var p struct {
			TaskID          int64 `json:"taskId"`
			IncludeArchived bool  `json:"includeArchived"`
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, fmt.Errorf("chat.list: invalid params: %w", err)
		}
		chats, err := wm.ListChats(p.TaskID, p.IncludeArchived)
		if err != nil {
			return nil, fmt.Errorf("chat.list: %w", err)
		}
		views, err := chatViewsOf(db, p.TaskID, chats)
		if err != nil {
			return nil, fmt.Errorf("chat.list: %w", err)
		}
		return views, nil
	}
}

// handleChatGet returns the chat with the given id.
func handleChatGet(wm *workspace.Manager, db *store.Store) handlerFunc {
	return func(_ context.Context, _ *requestContext, raw json.RawMessage) (any, error) {
		var p struct {
			ID int64 `json:"id"`
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, fmt.Errorf("chat.get: invalid params: %w", err)
		}
		c, err := wm.GetChat(p.ID)
		if err != nil {
			return nil, fmt.Errorf("chat.get: %w", err)
		}
		return chatViewOf(db, c), nil
	}
}

// handleChatRename sets a chat's title (a tab rename, in the web UI).
func handleChatRename(wm *workspace.Manager) handlerFunc {
	return func(_ context.Context, _ *requestContext, raw json.RawMessage) (any, error) {
		var p struct {
			ID    int64  `json:"id"`
			Title string `json:"title"`
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, fmt.Errorf("chat.rename: invalid params: %w", err)
		}
		c, err := wm.RenameChat(p.ID, p.Title)
		if err != nil {
			return nil, fmt.Errorf("chat.rename: %w", err)
		}
		return c, nil
	}
}

// handleChatArchive archives a chat, refusing while it has a running run
// (ADR-0016 P1.2) -- checked here, against reg, rather than in
// workspace.Manager.ArchiveChat itself: internal/workspace doesn't import
// internal/runs (the reverse dependency already exists: runs imports
// workspace), so this is the one layer that holds both.
func handleChatArchive(wm *workspace.Manager, reg *runs.Registry) handlerFunc {
	return func(_ context.Context, _ *requestContext, raw json.RawMessage) (any, error) {
		var p struct {
			ID int64 `json:"id"`
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, fmt.Errorf("chat.archive: invalid params: %w", err)
		}
		for _, run := range reg.List(p.ID) {
			if run.Status == runs.StatusRunning {
				return nil, fmt.Errorf("chat.archive: chat %d has a running run (%s)", p.ID, run.ID)
			}
		}
		c, err := wm.ArchiveChat(p.ID)
		if err != nil {
			return nil, fmt.Errorf("chat.archive: %w", err)
		}
		return c, nil
	}
}

// handleChatQueueList returns chatID's queue items, all statuses, oldest
// first (ADR-0021 §8).
func handleChatQueueList(reg *runs.Registry) handlerFunc {
	return func(_ context.Context, _ *requestContext, raw json.RawMessage) (any, error) {
		var p struct {
			ChatID int64 `json:"chatId"`
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, fmt.Errorf("chat.queueList: invalid params: %w", err)
		}
		if p.ChatID <= 0 {
			return nil, fmt.Errorf("chat.queueList: chatId is required")
		}
		items, err := reg.ListChatQueue(p.ChatID)
		if err != nil {
			return nil, fmt.Errorf("chat.queueList: %w", err)
		}
		return chatQueueListResult{Items: toChatQueueItemParams(items)}, nil
	}
}

// chatQueueItemParams is the wire shape of one chat.queueList item and of
// the chat.queueUpdated event's snapshot entries -- store.ChatQueueItem's
// fields under their Go names as JSON keys (the same convention store.Chat
// itself uses over this API), with RunConfig and the nullable columns
// explicit so a client can splice the snapshot straight into a list.
type chatQueueItemParams struct {
	WaitingFor   *store.QueueWaitingFor `json:"waitingFor,omitempty"`
	HeldFor      *store.QueueHeldFor    `json:"heldFor,omitempty"`
	ID           int64                  `json:"ID"`
	ChatID       int64                  `json:"ChatID"`
	Prompt       string                 `json:"Prompt"`
	RunConfig    string                 `json:"RunConfig"`
	Source       string                 `json:"Source"`
	FromTaskID   *int64                 `json:"FromTaskID"`
	FromChatID   *int64                 `json:"FromChatID"`
	Priority     int                    `json:"Priority"`
	Status       string                 `json:"Status"`
	RunID        *string                `json:"RunID"`
	CancelReason string                 `json:"CancelReason"`
	CancelKind   string                 `json:"CancelKind"`
	CreatedAt    time.Time              `json:"CreatedAt"`
	UpdatedAt    time.Time              `json:"UpdatedAt"`
	NotBefore    *time.Time             `json:"NotBefore"`
	// Attachments is the public metadata of the prompt's attachments
	// (ADR-0038); never bytes. Lowercase key, absent when none.
	Attachments []attach.Item `json:"attachments,omitempty"`
}

func toChatQueueItemParams(items []store.ChatQueueItem) []chatQueueItemParams {
	out := make([]chatQueueItemParams, len(items))
	for i, item := range items {
		out[i] = chatQueueItemParams{
			WaitingFor: item.WaitingFor, HeldFor: item.HeldFor,
			ID: item.ID, ChatID: item.ChatID, Prompt: item.Prompt, RunConfig: item.RunConfig,
			Source: item.Source, FromTaskID: item.FromTaskID, FromChatID: item.FromChatID,
			Priority: item.Priority, Status: item.Status, RunID: item.RunID,
			CancelReason: item.CancelReason, CancelKind: item.CancelKind,
			CreatedAt: item.CreatedAt, UpdatedAt: item.UpdatedAt, NotBefore: item.NotBefore,
			Attachments: publicAttachments(item.Attachments),
		}
	}
	return out
}

// chatQueueListResult is the terminal result of chat.queueList.
type chatQueueListResult struct {
	Items []chatQueueItemParams `json:"items"`
}

// chatQueueGetResult is the terminal result of chat.queueGet.
type chatQueueGetResult struct {
	Item chatQueueItemParams `json:"item"`
}

// handleChatQueueGet returns one queue item by id (any status), so a caller
// holding only the id of a queued prompt can see when it was delivered and
// which run it became (RunID) or why it was cancelled.
func handleChatQueueGet(reg *runs.Registry) handlerFunc {
	return func(_ context.Context, _ *requestContext, raw json.RawMessage) (any, error) {
		var p struct {
			ItemID int64 `json:"itemId"`
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, fmt.Errorf("chat.queueGet: invalid params: %w", err)
		}
		if p.ItemID <= 0 {
			return nil, fmt.Errorf("chat.queueGet: itemId is required")
		}
		item, err := reg.GetChatQueueItem(p.ItemID)
		if err != nil {
			return nil, fmt.Errorf("chat.queueGet: %w", err)
		}
		return chatQueueGetResult{Item: toChatQueueItemParams([]store.ChatQueueItem{item})[0]}, nil
	}
}

// handleChatQueueCancel cancels a queued item; anything not queued
// (delivered, cancelled, unknown) is an error (ADR-0021 §8).
func handleChatQueueCancel(reg *runs.Registry) handlerFunc {
	return func(_ context.Context, _ *requestContext, raw json.RawMessage) (any, error) {
		var p struct {
			ItemID int64 `json:"itemId"`
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, fmt.Errorf("chat.queueCancel: invalid params: %w", err)
		}
		if p.ItemID <= 0 {
			return nil, fmt.Errorf("chat.queueCancel: itemId is required")
		}
		if err := reg.CancelQueuedItem(p.ItemID); err != nil {
			return nil, fmt.Errorf("chat.queueCancel: %w", err)
		}
		return struct{}{}, nil
	}
}

func handleChatSendGrantCreate(db *store.Store) handlerFunc {
	return func(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
		if err := refuseRunScoped("chat.sendGrant.create", rc); err != nil {
			return nil, err
		}
		var p struct {
			SupervisorTaskID    int64 `json:"supervisorTaskId"`
			SupervisorProfileID int64 `json:"supervisorProfileId"`
			TargetTaskID        int64 `json:"targetTaskId"`
			TargetChatID        int64 `json:"targetChatId"`
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, fmt.Errorf("chat.sendGrant.create: invalid params: %w", err)
		}
		if p.SupervisorTaskID <= 0 || p.SupervisorProfileID <= 0 || p.TargetTaskID <= 0 || p.TargetChatID <= 0 {
			return nil, fmt.Errorf("chat.sendGrant.create: supervisorTaskId, supervisorProfileId, targetTaskId and targetChatId are required")
		}
		g, err := db.CreateChatSendGrant(p.SupervisorTaskID, p.SupervisorProfileID, p.TargetTaskID, p.TargetChatID)
		if err != nil {
			return nil, fmt.Errorf("chat.sendGrant.create: %w", err)
		}
		return g, nil
	}
}

func handleChatSendGrantRevoke(db *store.Store) handlerFunc {
	return func(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
		if err := refuseRunScoped("chat.sendGrant.revoke", rc); err != nil {
			return nil, err
		}
		var p struct {
			ID int64 `json:"id"`
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, fmt.Errorf("chat.sendGrant.revoke: invalid params: %w", err)
		}
		if p.ID <= 0 {
			return nil, fmt.Errorf("chat.sendGrant.revoke: id is required")
		}
		g, err := db.RevokeChatSendGrant(p.ID)
		if err != nil {
			return nil, fmt.Errorf("chat.sendGrant.revoke: %w", err)
		}
		return g, nil
	}
}

func handleChatSendGrantList(db *store.Store) handlerFunc {
	return func(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
		if err := refuseRunScoped("chat.sendGrant.list", rc); err != nil {
			return nil, err
		}
		var p struct {
			TargetChatID int64 `json:"targetChatId"`
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, fmt.Errorf("chat.sendGrant.list: invalid params: %w", err)
		}
		if p.TargetChatID <= 0 {
			return nil, fmt.Errorf("chat.sendGrant.list: targetChatId is required")
		}
		gs, err := db.ListChatSendGrants(p.TargetChatID)
		if err != nil {
			return nil, fmt.Errorf("chat.sendGrant.list: %w", err)
		}
		return gs, nil
	}
}

// runQueuedResult is the terminal result of task.prompt/run.start when the
// chat was busy and whenBusy was queue/interrupt (ADR-0021 §2), or when
// whenBusy steer could not inject and fell back to the queue. Only
// reachable by explicitly passing whenBusy, so old clients never see it.
// A fallback has no runId: clients treat any result that carries runId as
// a new run unless steered is set.
type runQueuedResult struct {
	Queued      bool  `json:"queued"`
	QueueItemID int64 `json:"queueItemId"`
	// Model is the model the queued item will launch with, resolved.
	Model string `json:"model,omitempty"`
	// SteerFallback is "queue" when a steer degraded to the queue.
	// SteerFallbackReason says why. SteerID is that steer's id.
	SteerFallback       string   `json:"steerFallback,omitempty"`
	SteerFallbackReason string   `json:"steerFallbackReason,omitempty"`
	SteerID             string   `json:"steerId,omitempty"`
	Warnings            []string `json:"warnings,omitempty"`
	Headroom            string   `json:"headroom,omitempty"`
}

// runSteeredResult is the terminal result when whenBusy steer injected the
// text into the running turn. The same run continues; nothing is attached.
type runSteeredResult struct {
	Steered  bool     `json:"steered"`
	RunID    string   `json:"runId"`
	SteerID  string   `json:"steerId"`
	Warnings []string `json:"warnings,omitempty"`
	Headroom string   `json:"headroom,omitempty"`
}

// startBusyResult returns the steered or queued result when the start did
// not open a new run the caller should stream. ok is false for a normal start.
func startBusyResult(out runs.StartOutcome) (any, bool) {
	return startBusyResultWithHeadroom(out, "", nil)
}

func startBusyResultWithHeadroom(out runs.StartOutcome, headroom string, warnings []string) (any, bool) {
	if out.Steered {
		return runSteeredResult{Steered: true, RunID: out.RunID, SteerID: out.SteerID, Warnings: warnings, Headroom: headroom}, true
	}
	if out.Queued {
		return runQueuedResult{
			Queued: true, QueueItemID: out.QueueItemID, Model: out.Model,
			SteerFallback: out.SteerFallback, SteerFallbackReason: out.SteerFallbackReason, SteerID: out.SteerID,
			Warnings: warnings, Headroom: headroom,
		}, true
	}
	return nil, false
}

// taskPromptResult is the terminal result of a successful task.prompt (or
// run.attach/run.start reaching StatusDone).
type taskPromptResult struct {
	historyFields
	RunID       string `json:"runId"`
	StopReason  string `json:"stopReason"`
	Disposition string `json:"disposition,omitempty"`
}

// taskChunkParams is the params payload of every "chunk", "user_message",
// and "thinking" event task.prompt and run.attach emit -- all three are
// just "a chunk of text from some role", differing only in the event name,
// per (removed 2026-12-09, see git history)
type taskChunkParams struct {
	Text string `json:"text"`
}

// userSteerParams is the params payload of a "user_steer" event. The text
// is the injected line; state is sent, echoed, queued, or failed.
type userSteerParams struct {
	Text        string `json:"text,omitempty"`
	SteerID     string `json:"steerId,omitempty"`
	SteerState  string `json:"steerState,omitempty"`
	SteerSource string `json:"steerSource,omitempty"`
}

// runToolCallParams is the params payload of every "tool_call" event
// task.prompt/run.attach emit for taskrunner.EventTypeToolCall, and (via
// toRunLogEvent) the shape of a "tool_call" run.logs entry. A later event
// with the same ToolCallID updates the same card in place (see
// taskrunner.EventTypeToolCall's doc comment) -- Title/Input may be empty
// on such an update, meaning "unchanged", not "cleared".
type runToolCallParams struct {
	ToolCallID string          `json:"toolCallId"`
	ToolName   string          `json:"toolName,omitempty"`
	Title      string          `json:"title,omitempty"`
	Status     string          `json:"status,omitempty"`
	Input      json.RawMessage `json:"input,omitempty"`
	Result     json.RawMessage `json:"result,omitempty"`
	// Heredocs lists the heredoc bodies elided from Input and Title.
	Heredocs []taskrunner.HeredocRef `json:"heredocs,omitempty"`
}

// toRunToolCallParams is the one place a tool call reaches a client (live
// events, run.logs, and everything built on them: relay frames, the web and
// mobile timelines, MCP task_logs). A command's heredoc bodies are elided
// here; the raw call stays on the daemon.
func toRunToolCallParams(el *taskrunner.ToolCallElider, e taskrunner.Event) runToolCallParams {
	input, title, result, refs := el.Elide(e.ToolCallID, e.ToolInput, e.ToolTitle, e.ToolResult)
	return runToolCallParams{
		ToolCallID: e.ToolCallID,
		ToolName:   e.ToolName,
		Title:      title,
		Status:     e.ToolStatus,
		Input:      input,
		Result:     result,
		Heredocs:   refs,
	}
}

// runRawParams is the params payload of a "raw" event task.prompt/
// run.attach emit for taskrunner.EventTypeRaw, and (via toRunLogEvent) the
// shape of a "raw" run.logs entry -- an ACP session-update kind the
// normalizer doesn't otherwise recognize, forwarded instead of dropped.
// See (removed 2026-12-09, see git history)
type runRawParams struct {
	Kind    string          `json:"kind"`
	Payload json.RawMessage `json:"payload,omitempty"`
}

func toRunRawParams(e taskrunner.Event) runRawParams {
	return runRawParams{Kind: e.RawKind, Payload: e.RawPayload}
}

// permissionOptionParams is one choice offered by a "permission_request"
// event or a run.logs "permission_request" entry -- the wire shape of
// taskrunner.PermissionOption.
type permissionOptionParams struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Kind  string `json:"kind"`
}

func toPermissionOptionParams(opts []taskrunner.PermissionOption) []permissionOptionParams {
	out := make([]permissionOptionParams, len(opts))
	for i, o := range opts {
		out[i] = permissionOptionParams{ID: o.ID, Label: o.Label, Kind: o.Kind}
	}
	return out
}

// permissionRequestParams is the params payload of a "permission_request"
// event task.prompt/run.attach emit for taskrunner.EventTypePermissionRequest.
type permissionRequestParams struct {
	RequestID string                   `json:"requestId"`
	Summary   string                   `json:"summary"`
	Options   []permissionOptionParams `json:"options"`
	// Detail says what an edit/execute request will do (ACP only); omitted
	// when the provider supplied none.
	Detail *taskrunner.PermissionDetail `json:"detail,omitempty"`
}

// permissionResolvedParams is the params payload of a "permission_resolved"
// event task.prompt/run.attach emit for taskrunner.EventTypePermissionResolved.
// Reason is the wire form of taskrunner.PermissionResolution ("human" | "agent" |
// "auto_safe" | "auto_accept" | "timeout" | "provider_cancellation" |
// "policy_allow" | "policy_deny") -- what lets a caller (the web UI, or a log
// reader) distinguish a real person clicking a button from either kind of
// auto-resolution, per task-permission-ux.md Item 2, and a policy decision
// (ADR-0047 §2) from both. RuleID is set for the policy reasons only: the
// rule or floor id that decided.
type permissionResolvedParams struct {
	RequestID string `json:"requestId"`
	OptionID  string `json:"optionId"`
	Reason    string `json:"reason"`
	RuleID    string `json:"ruleId,omitempty"`
	Actor     string `json:"actor,omitempty"`
}

// handleTaskPrompt starts a Run and then behaves like an implicit
// run.attach on it, for backward compatibility with task.prompt's existing
// (PR #18) behavior: a single connection driving a run start-to-finish
// looks the same as before -- same "chunk" events, same terminal result --
// even though the run itself now lives in reg, independent of this
// connection.
//
// The one place task.prompt's behavior deliberately still differs from
// run.attach's: this request's own context going Done (via task.cancel on
// this request's id, or the connection closing) stops the run it started,
// matching task.prompt's pre-Registry behavior where the run's context
// *was* this request's context. run.attach's context going Done, by
// contrast, only detaches -- see handleRunAttach.
func handleTaskPrompt(wm *workspace.Manager, runner *taskrunner.Runner, reg *runs.Registry, gh *githubHolder) handlerFunc {
	return func(ctx context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
		var p struct {
			TaskID int64 `json:"taskId"`
			// ChatID is optional (ADR-0016 P1.3): omitted or 0 resolves to
			// the task's default chat, so a client that has never heard of
			// chats (old CLI, mobile) keeps working unchanged.
			ChatID   int64               `json:"chatId"`
			Provider taskrunner.Provider `json:"provider"`
			Prompt   string              `json:"prompt"`
			// PermissionMode/AutoAccept are the run's provider-native
			// permission settings (ADR-0019); both optional -- an empty
			// mode is the provider's DefaultMode. LegacyApprovalPolicy
			// only exists to reject the removed field loudly.
			PermissionMode       string          `json:"permissionMode"`
			AutoAccept           bool            `json:"autoAccept"`
			LegacyApprovalPolicy json.RawMessage `json:"approvalPolicy"`
			// ThinkingLevel is provider-scoped (see taskrunner.ThinkingLevel and
			// ResolveLevel): claude-native off/standard/extended, codex-native
			// the model's own reasoning effort. Optional -- an omitted field
			// is taskrunner.ThinkingLevelUnspecified, the provider default.
			ThinkingLevel taskrunner.ThinkingLevel `json:"thinkingLevel"`
			// WhenBusy is ADR-0021 §2's busy-chat delivery mode. Optional;
			// omitted or "reject" keeps today's behavior exactly, so old
			// clients are unchanged.
			WhenBusy runs.WhenBusy `json:"whenBusy"`
			// Model (ADR-0025) is the model the run is asked to use; omitted or
			// empty means the provider's default. Validated against the
			// provider's catalog by the runs registry before any spawn.
			Model string `json:"model"`
			// Attachments (ADR-0038) are the prompt's images, files, file
			// references and GitHub context; omitted = today's behaviour.
			Attachments []attach.Request `json:"attachments"`
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, fmt.Errorf("task.prompt: invalid params: %w", err)
		}
		if err := rejectLegacyApprovalPolicy(p.LegacyApprovalPolicy); err != nil {
			return nil, fmt.Errorf("task.prompt: %w", err)
		}
		if !p.ThinkingLevel.IsValid() {
			return nil, fmt.Errorf("task.prompt: invalid thinkingLevel %q", p.ThinkingLevel)
		}

		set, err := acceptAttachments(ctx, wm, reg, gh, p.TaskID, p.Attachments)
		if err != nil {
			return nil, fmt.Errorf("task.prompt: %w", err)
		}
		out, err := reg.StartWhenBusy(context.Background(), wm, runner, p.TaskID, p.ChatID, p.Provider, p.Prompt, taskrunner.PermissionSettings{Mode: p.PermissionMode, AutoAccept: p.AutoAccept}, p.ThinkingLevel, p.WhenBusy, store.ChatQueueSourceHuman, 0, 0, startOptions(p.Model, set, reg)...)
		if err != nil {
			reg.DiscardAttachments(set)
			return nil, fmt.Errorf("task.prompt: %w", err)
		}
		if res, ok := startBusyResult(out); ok {
			return res, nil
		}

		return attachAndStream(ctx, rc, reg, out.RunID, true)
	}
}

// runStartResult is the terminal result of a successful run.start: just the
// new run's ID, returned as soon as the run is registered -- unlike
// task.prompt/run.attach, run.start never streams and never blocks waiting
// for the run to progress or finish.
type runStartResult struct {
	RunID string `json:"runId"`
	// Model is the model the run launches with, after the daemon resolved it
	// (requested, profile, configured default); "" for a provider that keeps
	// its own. The CLI prints it instead of guessing.
	Model string `json:"model,omitempty"`
	// Warnings (#1068, R8) are advisory notes about the started run (the
	// write-scope overlap warning); empty when there is nothing to say.
	Warnings []string `json:"warnings,omitempty"`
	// Headroom (#1430) is the cached-only quota headroom block for Supervisor
	// callers; omitted for other callers.
	Headroom string `json:"headroom,omitempty"`
}

// handleRunStart is task.prompt's first half on its own: it starts a Run
// (via reg.Start) and returns its ID immediately, without the implicit
// run.attach that makes task.prompt stream and block until the run
// finishes. This is what lets a caller decouple "start a run" from
// "watch a run": the request that starts the run terminates right away, so
// it is never in flight by the time anything might want to cancel a
// separate, later run.attach watching the same run -- see run.attach's own
// doc comment, and the CLI's task-send command, for why that decoupling
// matters (Ctrl+C during a foreground `task send` must detach the watch,
// not stop the run, which task.prompt's own request-scoped stop-on-detach
// behavior cannot support).
func handleRunStart(wm *workspace.Manager, runner *taskrunner.Runner, reg *runs.Registry, profReg *profiles.Registry, gh *githubHolder, pf *preflightDeps) handlerFunc {
	return func(ctx context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
		var p struct {
			TaskID int64 `json:"taskId"`
			// ChatID is optional (ADR-0016 P1.3): omitted or 0 resolves to
			// the task's default chat.
			ChatID   int64               `json:"chatId"`
			Provider taskrunner.Provider `json:"provider"`
			Prompt   string              `json:"prompt"`
			// PermissionMode/AutoAccept are the run's provider-native
			// permission settings (ADR-0019); both optional -- an empty
			// mode is the provider's DefaultMode. LegacyApprovalPolicy
			// only exists to reject the removed field loudly.
			PermissionMode       string          `json:"permissionMode"`
			AutoAccept           bool            `json:"autoAccept"`
			LegacyApprovalPolicy json.RawMessage `json:"approvalPolicy"`
			// ThinkingLevel is provider-scoped (see taskrunner.ThinkingLevel and
			// ResolveLevel): claude-native off/standard/extended, codex-native
			// the model's own reasoning effort. Optional -- an omitted field
			// is taskrunner.ThinkingLevelUnspecified, the provider default. This is the RPC the
			// composer actually calls (see use-run-timeline.ts's
			// submitPrompt), so this is where its thinking-level selector's
			// choice lands on the wire.
			ThinkingLevel taskrunner.ThinkingLevel `json:"thinkingLevel"`
			// WhenBusy is ADR-0021 §2's busy-chat delivery mode. Optional;
			// omitted or "reject" keeps today's behavior exactly.
			WhenBusy runs.WhenBusy `json:"whenBusy"`
			// Model (ADR-0025) is the model the run is asked to use; omitted or
			// empty means the provider's default. Validated against the
			// provider's catalog by the runs registry before any spawn.
			Model string `json:"model"`
			// Source/FromTaskID/FromChatID are ADR-0021 §4's provenance:
			// the wsapi default is a human caller; the MCP layer passes
			// orchestrator, or agent plus its own task/chat ids for the
			// [message from task #T, chat #C] delivery header.
			Source     string `json:"source"`
			FromTaskID int64  `json:"fromTaskId"`
			FromChatID int64  `json:"fromChatId"`
			// Attachments (ADR-0038): see task.prompt.
			Attachments []attach.Request `json:"attachments"`
			// NotifyOnFinish (ADR-0041 B3): false opts a child run out of the
			// parent-chat notification; omitted = true.
			NotifyOnFinish *bool `json:"notifyOnFinish"`
			// ProfileID (ADR-0041 F2) is the profile the client resolved its
			// settings from; recorded on the run, nothing else changes.
			// Absent/null = inherit the chat's last run's profile (sticky
			// seats); 0 = explicit no profile.
			ProfileID *int64 `json:"profileId"`
			// NotBefore is human-only: an RFC 3339 instant that makes the
			// prompt always queue, held until then (the web "Wait until"
			// action on a rate-limited run).
			NotBefore *string `json:"notBefore"`
			// WriteScope (#1068, R8) is the run's declared write scope
			// (directories or files, relative, no ".."). Advisory only: a
			// later start in the same tree with an overlapping scope gets
			// a warning in this result, never a rejection.
			WriteScope []string `json:"writeScope"`
			// SwitchProvider (#1146) stages a provider/model switch for this
			// chat's next turn and applies it atomically on this send. Human
			// only; run-scoped and agent callers are refused like chat.fork.
			SwitchProvider bool `json:"switchProvider"`
			// Route (#1280) is the sender's structured routing decision:
			// recorded on the run and shown in the task tree. Below the
			// daemon's confidence floor the child is held, not started.
			Route *store.RunRoute `json:"route"`
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, fmt.Errorf("run.start: invalid params: %w", err)
		}
		if p.SwitchProvider {
			if err := refuseAgent("run.start", rc); err != nil {
				return nil, err
			}
		}
		if err := rejectLegacyApprovalPolicy(p.LegacyApprovalPolicy); err != nil {
			return nil, fmt.Errorf("run.start: %w", err)
		}
		if !p.ThinkingLevel.IsValid() {
			return nil, fmt.Errorf("run.start: invalid thinkingLevel %q", p.ThinkingLevel)
		}
		var notBefore *time.Time
		if p.NotBefore != nil {
			if rc != nil && rc.runScoped {
				return nil, fmt.Errorf("run.start: notBefore is not available to agent callers")
			}
			t, err := time.Parse(time.RFC3339, *p.NotBefore)
			if err != nil {
				return nil, fmt.Errorf("run.start: invalid notBefore")
			}
			now := time.Now()
			if !t.After(now) {
				return nil, fmt.Errorf("run.start: notBefore must be in the future")
			}
			if t.After(now.Add(7 * 24 * time.Hour)) {
				return nil, fmt.Errorf("run.start: notBefore is more than 7 days ahead")
			}
			notBefore = &t
		}
		if rc != nil && rc.runScoped {
			// ADR-0041 S2b: an identified caller IS an agent; the sender ids
			// are its own (daemon-known), never whatever the params claim.
			id := rc.ident
			if (p.FromTaskID != 0 && p.FromTaskID != id.taskID) || (p.FromChatID != 0 && p.FromChatID != id.chatID) {
				return nil, fmt.Errorf("run.start: fromTaskId/fromChatId must be your own (task #%d, chat #%d)", id.taskID, id.chatID)
			}
			p.FromTaskID, p.FromChatID = id.taskID, id.chatID
			// Whatever the source: a profile send rides as human. A send grant
			// is a Human's own exception.
			if p.TaskID > 0 && rc.sendGrantID == 0 {
				if escapes, err := reg.SpendEscapes(id.taskID, p.TaskID); err != nil {
					return nil, fmt.Errorf("run.start: %w", err)
				} else if escapes {
					return nil, fmt.Errorf("run.start: your task has a budget or a goal, and task #%d is outside it; ask the human to start that work", p.TaskID)
				}
			}
			if p.Source == store.ChatQueueSourceOrchestrator {
				p.Source = store.ChatQueueSourceAgent
			}
		}
		if p.Source == "" {
			p.Source = store.ChatQueueSourceHuman
		}
		switch p.Source {
		case store.ChatQueueSourceHuman, store.ChatQueueSourceOrchestrator, store.ChatQueueSourceAgent:
		default:
			return nil, fmt.Errorf("run.start: invalid source %q", p.Source)
		}
		if p.FromTaskID < 0 || p.FromChatID < 0 {
			return nil, fmt.Errorf("run.start: fromTaskId and fromChatId must not be negative")
		}
		if p.Source == store.ChatQueueSourceAgent && (p.FromTaskID == 0 || p.FromChatID == 0) {
			return nil, fmt.Errorf("run.start: source %q requires fromTaskId and fromChatId", p.Source)
		}

		exchangeDelivered := false
		// An identified agent caller counts whatever source it claimed: a
		// profile-based task_send rides as source=human (#1282).
		if p.Source == store.ChatQueueSourceAgent || (rc != nil && rc.runScoped) {
			refund, err := reg.ChargeExchange(p.FromTaskID, p.TaskID)
			if err != nil {
				return nil, fmt.Errorf("run.start: %w", err)
			}
			// Only a send that reached the chat counts: any refusal or hold
			// after this point gives the exchange back.
			defer func() {
				if !exchangeDelivered {
					refund()
				}
			}()
		}

		if p.ProfileID != nil {
			if *p.ProfileID < 0 {
				return nil, fmt.Errorf("run.start: profile %d not found", *p.ProfileID)
			}
			if *p.ProfileID != 0 {
				if _, err := profReg.Get(*p.ProfileID); err != nil {
					return nil, fmt.Errorf("run.start: profile %d not found", *p.ProfileID)
				}
			}
		}

		if p.Route != nil {
			if err := p.Route.Validate(); err != nil {
				return nil, fmt.Errorf("run.start: %w", err)
			}
			if floor := reg.RouteConfidenceFloor(); floor > 0 && p.Route.Confidence < floor {
				return holdRoute(rc, pf, p.TaskID, *p.Route, floor), nil
			}
		}

		if rc != nil && rc.sendGrantID != 0 {
			// Grant-authorized follow-up (Issue #1203): caller must not pick
			// settings. Resolve from the chat's inherited human-authored profile,
			// or fall back to the most recent run's settings.
			chatID := p.ChatID
			profID := reg.InheritedProfile(chatID)
			if profID > 0 {
				prof, err := profReg.Get(profID)
				if err != nil {
					return nil, fmt.Errorf("run.start: grant follow-up: inherited profile %d: %w", profID, err)
				}
				p.Provider = taskrunner.Provider(prof.Provider)
				p.PermissionMode = prof.PermissionMode
				p.AutoAccept = prof.AutoAccept
				p.Model = prof.Model
				p.ThinkingLevel = taskrunner.ThinkingLevel(prof.ThinkingLevel)
				pid := profID
				p.ProfileID = &pid
			} else {
				last, ok, err := reg.LatestChatRun(chatID)
				if err != nil || !ok {
					return nil, fmt.Errorf("run.start: grant follow-up: target chat has no inherited profile or prior run settings")
				}
				p.Provider = taskrunner.Provider(last.Provider)
				p.PermissionMode = last.PermissionMode
				p.AutoAccept = last.AutoAccept
				p.Model = last.Model
				if last.ProfileID > 0 {
					pid := last.ProfileID
					p.ProfileID = &pid
				} else {
					p.ProfileID = nil
				}
			}
		}
		// A send that names no settings uses the chat's sticky profile (#1231):
		// a mode named on an earlier send was a one-off and does not stick.
		if p.ProfileID == nil && p.PermissionMode == "" && !p.AutoAccept && p.ChatID > 0 && (rc == nil || rc.sendGrantID == 0) {
			if profID := reg.InheritedProfile(p.ChatID); profID > 0 {
				if prof, err := profReg.Get(profID); err == nil && (p.Provider == "" || string(p.Provider) == prof.Provider) {
					p.PermissionMode, p.AutoAccept = prof.PermissionMode, prof.AutoAccept
				}
			}
		}
		briefWarnings, err := checkSendBrief(wm, reg, profReg, isAgentSend(rc, p.Source, p.FromTaskID), p.TaskID, p.ProfileID, p.ChatID, p.Prompt)
		if err != nil {
			return nil, fmt.Errorf("run.start: %w", err)
		}
		set, err := acceptAttachments(ctx, wm, reg, gh, p.TaskID, p.Attachments)
		if err != nil {
			return nil, fmt.Errorf("run.start: %w", err)
		}
		startOpts := runStartOptions(p.Model, set, reg, p.NotifyOnFinish)
		if p.ProfileID != nil {
			startOpts = append(startOpts, runs.WithProfile(*p.ProfileID))
		}
		if notBefore != nil {
			startOpts = append(startOpts, runs.WithNotBefore(*notBefore))
		}
		if len(p.WriteScope) > 0 {
			if err := validateWriteScope(p.WriteScope); err != nil {
				return nil, fmt.Errorf("run.start: %w", err)
			}
			startOpts = append(startOpts, runs.WithWriteScope(p.WriteScope))
		}
		if p.SwitchProvider {
			startOpts = append(startOpts, runs.WithSwitchProvider())
		}
		if p.Route != nil {
			startOpts = append(startOpts, runs.WithRoute(*p.Route))
		}
		if rc != nil && rc.runScoped {
			// #1068 (ADR-0027 R5): a run-scoped caller's own profile may
			// cap the running runs in its task subtree. The caller's task
			// is daemon-known (rc.ident), never the params'. A caller
			// whose profile sets no cap gets no check.
			if seat, ok := callerSeatLimits(reg, profReg, rc); ok {
				startOpts = append(startOpts, runs.WithCallerSubtree(rc.ident.taskID, seat))
			}
			if rc.sendGrantID != 0 {
				startOpts = append(startOpts, runs.WithSendGrant(rc.sendGrantID))
			}
		}
		var getProfile func(int64) (store.AgentProfile, error)
		if profReg != nil {
			getProfile = profReg.Get
		}
		var targetProf *store.AgentProfile
		if getProfile != nil {
			if p.ProfileID != nil && *p.ProfileID > 0 {
				if prof, err := getProfile(*p.ProfileID); err == nil {
					targetProf = &prof
				}
			} else if p.ProfileID == nil && p.ChatID > 0 {
				if inheritedID := reg.InheritedProfile(p.ChatID); inheritedID > 0 {
					if prof, err := getProfile(inheritedID); err == nil {
						targetProf = &prof
					}
				}
			}
		}
		disp, err := prepareRunStartDispatch(rc, reg, getProfile, pf, preflightInput{
			TaskID:         p.TaskID,
			ChatID:         p.ChatID,
			Profile:        targetProf,
			Provider:       string(p.Provider),
			Model:          p.Model,
			ThinkingLevel:  p.ThinkingLevel,
			SwitchProvider: p.SwitchProvider,
		})
		if err != nil {
			reg.DiscardAttachments(set)
			return nil, fmt.Errorf("run.start: %w", err)
		}
		out, err := reg.StartWhenBusy(context.Background(), wm, runner, p.TaskID, p.ChatID, p.Provider, p.Prompt, taskrunner.PermissionSettings{Mode: p.PermissionMode, AutoAccept: p.AutoAccept}, p.ThinkingLevel, p.WhenBusy, p.Source, p.FromTaskID, p.FromChatID, startOpts...)
		if err != nil {
			reg.DiscardAttachments(set)
			return nil, fmt.Errorf("run.start: %w", err)
		}
		exchangeDelivered = true
		// The brief warnings ride every result shape: a queued or steered first brief
		// without a stop condition still draws its warning.
		warnings := mergeStartWarnings(disp.Warnings, out.Warnings, briefWarnings)
		if res, ok := startBusyResultWithHeadroom(out, disp.Headroom, warnings); ok {
			return res, nil
		}
		return runStartResult{RunID: out.RunID, Model: out.Model, Warnings: warnings, Headroom: disp.Headroom}, nil
	}
}

// mergeStartWarnings joins the dispatch, start and brief warnings into one fresh slice.
func mergeStartWarnings(lists ...[]string) []string {
	var out []string
	for _, l := range lists {
		out = append(out, l...)
	}
	return out
}

// checkSendBrief is the #1281 brief check: a prompt another agent sends to a seat whose
// profile sets brief: required must follow the brief template. Only an agent-sent prompt
// that starts the chat (no earlier run) is checked: a human's message and a follow-up to
// a running peer are free text. It returns the advisory warnings, or a refusal naming the
// missing sections.
func checkSendBrief(wm *workspace.Manager, reg *runs.Registry, profReg *profiles.Registry, agentSend bool, taskID int64, profileID *int64, chatID int64, prompt string) ([]string, error) {
	if !agentSend || profReg == nil || !reg.ToolOn(toolsets.SeatRules) {
		return nil, nil
	}
	// An omitted chatId means the task's default chat: resolve it first, so the sticky
	// profile and the "already ran" test look at the chat the send will land in.
	if chatID == 0 {
		if c, err := wm.DefaultChat(taskID); err == nil {
			chatID = c.ID
		}
	}
	profID := reg.SendProfile(taskID, chatID, profileID)
	if profID <= 0 {
		return nil, nil
	}
	prof, err := profReg.Get(profID)
	if err != nil || prof.Brief != profiles.BriefRequired {
		return nil, nil
	}
	if chatID > 0 && chatAlreadyBriefed(reg, chatID) {
		return nil, nil
	}
	c := profiles.CheckBrief(prompt)
	if err := c.Err(); err != nil {
		return nil, err
	}
	return c.Warnings, nil
}

// chatAlreadyBriefed says whether the chat already took its first prompt: it has a run,
// or an agent's first prompt still waits in its queue (a send held behind worktree setup
// or a busy tree), so the next message is a follow-up, not a second brief. A cancelled
// item does not count: the peer never got it.
func chatAlreadyBriefed(reg *runs.Registry, chatID int64) bool {
	if _, ok, err := reg.LatestChatRun(chatID); err == nil && ok {
		return true
	}
	items, err := reg.ListChatQueue(chatID)
	if err != nil {
		return false
	}
	for _, it := range items {
		if it.Status == store.ChatQueueStatusQueued && (it.Source == store.ChatQueueSourceAgent || it.Source == store.ChatQueueSourceOrchestrator || it.Source == store.ChatQueueSourceHuman) {
			return true
		}
	}
	return false
}

// isAgentSend says whether a run.start comes from another agent. It trusts the
// authenticated identity (a run-scoped caller) and the sender ids the MCP layer sends,
// never the claimed source alone: task_send rides a named profile as source=human.
func isAgentSend(rc *requestContext, source string, fromTaskID int64) bool {
	if rc != nil && rc.runScoped {
		return true
	}
	return fromTaskID > 0 || source == store.ChatQueueSourceAgent || source == store.ChatQueueSourceOrchestrator
}

// runListRow is one run.list entry: the run summary plus, additively, the
// name of the profile it ran with (null when it had none or the profile row
// is gone; ProfileID tells those apart) and its task's parent task id.
type runListRow struct {
	runs.RunSummary
	ProfileName  *string `json:"profileName"`
	ParentTaskID *int64  `json:"parentTaskId"`
}

// withRunContext decorates summaries with profileName and parentTaskId, one
// store lookup per distinct profile and task.
func withRunContext(db *store.Store, rows []runs.RunSummary) []runListRow {
	names := map[int64]*string{}
	parents := map[int64]*int64{}
	out := make([]runListRow, len(rows))
	for i, r := range rows {
		row := runListRow{RunSummary: r}
		if r.ProfileID != 0 {
			name, seen := names[r.ProfileID]
			if !seen {
				if p, err := db.GetAgentProfile(r.ProfileID); err == nil {
					n := p.Name
					name = &n
				}
				names[r.ProfileID] = name
			}
			row.ProfileName = name
		}
		parent, seen := parents[r.TaskID]
		if !seen {
			if t, err := db.GetTask(r.TaskID); err == nil && t.ParentTaskID != nil && *t.ParentTaskID != 0 {
				parent = t.ParentTaskID
			}
			parents[r.TaskID] = parent
		}
		row.ParentTaskID = parent
		out[i] = row
	}
	return out
}

// handleRunList returns every run the Registry knows about, or (with
// chatId set) just that chat's runs -- ADR-0016 P1.4's additive filter;
// an omitted/zero chatId preserves today's unfiltered behavior exactly.
// taskId (nonzero) restricts to that task's runs across all of its chats
// (plus its persisted runs the Registry no longer holds, so an archived
// task's history is complete), and status (non-empty) to runs in exactly
// that status ("running", "done", ...) -- both additive filters for the
// discovery path; a call naming neither keeps the exact pre-filter reg.List
// behavior (no cap). Every row also carries profileName and parentTaskId.
// runListTaskIDsCap bounds run.list's taskIds filter (a tree is capped well below this).
const runListTaskIDsCap = 500

func handleRunList(reg *runs.Registry, db *store.Store) handlerFunc {
	return func(_ context.Context, _ *requestContext, raw json.RawMessage) (any, error) {
		var p struct {
			ChatID  int64   `json:"chatId"`
			TaskID  int64   `json:"taskId"`
			TaskIDs []int64 `json:"taskIds"`
			Status  string  `json:"status"`
		}
		if len(raw) > 0 {
			if err := json.Unmarshal(raw, &p); err != nil {
				return nil, fmt.Errorf("run.list: invalid params: %w", err)
			}
		}
		// taskIds: the registry runs of exactly those tasks (a shown tree's view),
		// newest first, so a client never pulls every run to read a few.
		if len(p.TaskIDs) > 0 {
			if p.TaskID != 0 || p.ChatID != 0 {
				return nil, fmt.Errorf("run.list: taskIds cannot be combined with taskId or chatId")
			}
			if len(p.TaskIDs) > runListTaskIDsCap {
				return nil, fmt.Errorf("run.list: at most %d taskIds", runListTaskIDsCap)
			}
			if p.Status != "" && !runs.ValidRunListStatus(runs.Status(p.Status)) {
				return nil, fmt.Errorf("run.list: unknown status %q (valid: running, done, error, stopped, interrupted)", p.Status)
			}
			var out []runs.RunSummary
			seen := make(map[int64]bool, len(p.TaskIDs))
			for _, id := range p.TaskIDs {
				if id == 0 || seen[id] {
					continue
				}
				seen[id] = true
				out = append(out, reg.ListFiltered(id, 0, runs.Status(p.Status))...)
			}
			sort.SliceStable(out, func(i, j int) bool { return out[i].StartedAt.After(out[j].StartedAt) })
			return withRunContext(db, out), nil
		}
		if p.Status != "" && !runs.ValidRunListStatus(runs.Status(p.Status)) {
			return nil, fmt.Errorf("run.list: unknown status %q (valid: running, done, error, stopped, interrupted)", p.Status)
		}
		switch {
		case p.TaskID != 0 && p.Status == "" && p.ChatID == 0:
			return withRunContext(db, reg.ListTaskHistory(p.TaskID)), nil
		case p.TaskID == 0 && p.Status == "":
			return withRunContext(db, reg.List(p.ChatID)), nil
		}
		return withRunContext(db, reg.ListFiltered(p.TaskID, p.ChatID, runs.Status(p.Status))), nil
	}
}

// handleRunAttach streams runID's backfilled-then-live events exactly like
// task.prompt does, terminating once the run reaches a terminal state
// (immediately, if it already has). Unlike task.prompt, this request's own
// context going Done (connection closing, or a task.cancel naming this
// request's id) only detaches -- the run keeps going -- matching the
// "detaching does not stop the run" requirement.
func handleRunAttach(reg *runs.Registry) handlerFunc {
	return func(ctx context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
		var p struct {
			RunID string `json:"runId"`
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, fmt.Errorf("run.attach: invalid params: %w", err)
		}
		res, err := attachAndStream(ctx, rc, reg, p.RunID, false)
		if tpr, ok := res.(taskPromptResult); ok && err == nil {
			// A finished run's skeleton label rides on the terminal result (omitted otherwise).
			tpr.historyFields = historyLabel(reg, p.RunID, "", isHuman(rc))
			return tpr, nil
		}
		return res, err
	}
}

// attachAndStream subscribes to runID and forwards its events as live frames
// (runEventFrame: "chunk", "tool_call", ...) on rc until the run goes terminal, at which point it returns the
// same shape task.prompt always has: a taskPromptResult on success, or an
// error if the run ended in StatusError or StatusStopped.
//
// If stopOnDetach is true and ctx goes Done before the run finishes, the
// run is stopped (via reg.Stop) rather than merely detached from -- see
// handleTaskPrompt's doc comment for why task.prompt needs that and
// run.attach doesn't. Either way, once ctx is Done this stops re-selecting
// on it (cancelCh is set to nil, which blocks forever) so a repeated
// cancel can't call Stop twice or otherwise re-enter that branch; the loop
// then just drains events to their natural close.
func attachAndStream(ctx context.Context, rc *requestContext, reg *runs.Registry, runID string, stopOnDetach bool) (any, error) {
	events, unsubscribe, err := reg.Subscribe(runID)
	if err != nil {
		return nil, fmt.Errorf("run %s: %w", runID, err)
	}
	defer unsubscribe()

	elider := taskrunner.NewToolCallElider()
	cancelCh := ctx.Done()
	for {
		select {
		case e, ok := <-events:
			if !ok {
				return terminalResult(reg, runID)
			}
			if e.Type == runs.EventTypeResync {
				// The subscriber's bounded queue dropped events (#1374): the
				// stream is no longer gapless, so tell the client to refetch.
				rc.Emit("resync", runResyncParams{RunID: runID})
			} else if event, params, ok := runEventFrame(elider, e); ok {
				rc.Emit(event, params)
			}
		case <-cancelCh:
			if !stopOnDetach {
				return nil, ctx.Err()
			}
			_ = reg.Stop(runID)
			cancelCh = nil
		}
	}
}

// runEventFrame is the one place a recorded event becomes a live frame of
// run.attach and task.prompt. It is the streamed twin of toRunLogEvent: both
// must give a client the same row for the same event (#1722), and
// TestRunEventFrameMatchesRunLogEvent fails when a new taskrunner.EventType is
// handled in only one of them. ok is false for an event that has no live frame:
// EventTypeDone (the stream ends with the terminal result instead) and the
// bookkeeping types internal/runs never records.
func runEventFrame(elider *taskrunner.ToolCallElider, e taskrunner.Event) (event string, params any, ok bool) {
	switch e.Type {
	case taskrunner.EventTypeText:
		return "chunk", taskChunkParams{Text: e.Text}, true
	case taskrunner.EventTypeSessionNote:
		return "chunk", taskChunkParams{Text: sessionNoteText(e.Text)}, true
	case taskrunner.EventTypeUserMessage:
		return "user_message", taskChunkParams{Text: e.Text}, true
	case taskrunner.EventTypeUserSteer:
		return "user_steer", userSteerParamsFrom(e), true
	case taskrunner.EventTypeThinking:
		return "thinking", taskChunkParams{Text: e.Text}, true
	case taskrunner.EventTypeToolCall:
		return "tool_call", toRunToolCallParams(elider, e), true
	case taskrunner.EventTypeRaw:
		return "raw", toRunRawParams(e), true
	case taskrunner.EventTypeUsage:
		return "usage", runUsageParams{Usage: runs.UsageFromEvent(e.Usage)}, true
	case taskrunner.EventTypeMcpServers:
		return "mcp_servers", runMcpServersParams{McpServers: e.McpServers}, true
	case taskrunner.EventTypePermissionRequest:
		return "permission_request", permissionRequestParams{
			RequestID: e.PermissionRequestID,
			Summary:   e.PermissionSummary,
			Options:   toPermissionOptionParams(e.PermissionOptions),
			Detail:    e.PermissionDetail,
		}, true
	case taskrunner.EventTypeQuestionRequest:
		if e.Question == nil || e.Question.Request == nil {
			return "", nil, false
		}
		return "question_request", questionRequestParams{RequestID: e.Question.RequestID, Request: *e.Question.Request}, true
	case taskrunner.EventTypeQuestionResolved:
		if e.Question == nil {
			return "", nil, false
		}
		return "question_resolved", questionResolvedParams{RequestID: e.Question.RequestID, Reason: string(e.Question.Resolution), Answer: e.Question.Answer}, true
	case taskrunner.EventTypePermissionResolved:
		return "permission_resolved", permissionResolvedParams{
			RequestID: e.PermissionRequestID,
			OptionID:  e.PermissionOptionID,
			Reason:    string(e.PermissionResolution),
			RuleID:    e.PermissionRuleID,
			Actor:     e.PermissionActor,
		}, true
	}
	return "", nil, false
}

// sessionNoteText is a session note as chat text. Clients concatenate adjacent
// chunks, so the note stays its own blockquote paragraph and the next assistant
// text is not glued onto it. run.attach and run.logs both send it as a chunk.
func sessionNoteText(note string) string {
	return "\n\n> " + note + "\n\n"
}

func terminalResult(reg *runs.Registry, runID string) (any, error) {
	_, status, err := reg.History(runID)
	if err != nil {
		return nil, fmt.Errorf("run %s: %w", runID, err)
	}
	switch status.Status {
	case runs.StatusDone:
		return taskPromptResult{RunID: runID, StopReason: status.StopReason, Disposition: status.Disposition}, nil
	case runs.StatusStopped:
		return nil, fmt.Errorf("run %s: stopped", runID)
	case runs.StatusError:
		return nil, fmt.Errorf("run %s: %s", runID, status.Err)
	default:
		return nil, fmt.Errorf("run %s: not terminal", runID)
	}
}

// runUsageParams is the params of the "usage" event task.prompt/run.attach
// stream when a turn reports its usage (ADR-0020).
type runUsageParams struct {
	Usage *runs.RunUsage `json:"usage"`
}

// runResyncParams is the params of the "resync" event task.prompt/run.attach
// emit when the connection's bounded attach queue dropped events (#1374):
// the client should refetch the run's logs/status, because it can no longer
// assume it saw every event in order.
type runResyncParams struct {
	RunID string `json:"runId"`
}

// runMcpServersParams is the params payload of an "mcp_servers" event
// task.prompt/run.attach emit for taskrunner.EventTypeMcpServers
// (ADR-0018's per-run indicator): each configured server's name,
// transport, and status/reason -- never a command, args, url, env, or
// header value.
type runMcpServersParams struct {
	McpServers []taskrunner.McpServerState `json:"mcpServers"`
}

// questionRequestParams / questionResolvedParams are the params payloads of
// the "question_request" / "question_resolved" events task.prompt and
// run.attach emit (ADR-0055). Answer is present only for a human answer.
type questionRequestParams struct {
	RequestID string                     `json:"requestId"`
	Request   taskrunner.QuestionRequest `json:"request"`
}

type questionResolvedParams struct {
	RequestID string                     `json:"requestId"`
	Reason    string                     `json:"reason"`
	Answer    *taskrunner.QuestionAnswer `json:"answer,omitempty"`
}

// runLogEvent is the wire shape of one event in a run.logs response --
// the same fields task.prompt/run.attach's streamed events and terminal
// results carry, just batched instead of streamed. Type is "chunk",
// "user_message", "thinking", "tool_call", "done", "permission_request",
// or "permission_resolved"; which of the other fields are populated
// depends on it, mirroring taskrunner.Event's own discriminated-by-Type
// shape. The tool-call fields (ToolCallID/ToolName/Title/Status/Input/
// Result) are additive, added by
// (removed 2026-12-09, see git history)
type runLogEvent struct {
	Type string `json:"type"`
	// Question and QuestionAnswer are populated for "question_request" /
	// "question_resolved" entries (ADR-0055).
	Question       *taskrunner.QuestionRequest `json:"question,omitempty"`
	QuestionAnswer *taskrunner.QuestionAnswer  `json:"questionAnswer,omitempty"`
	Text           string                      `json:"text,omitempty"`
	StopReason     string                      `json:"stopReason,omitempty"`
	RequestID      string                      `json:"requestId,omitempty"`
	Summary        string                      `json:"summary,omitempty"`
	Options        []permissionOptionParams    `json:"options,omitempty"`
	// Detail is populated for a "permission_request" entry that has one.
	Detail   *taskrunner.PermissionDetail `json:"detail,omitempty"`
	OptionID string                       `json:"optionId,omitempty"`
	// Reason is the wire form of taskrunner.PermissionResolution, populated
	// for a "permission_resolved" entry -- see permissionResolvedParams.
	Reason string `json:"reason,omitempty"`
	// RuleID is the policy rule or floor id behind a policy_allow/
	// policy_deny reason (ADR-0047 §2), populated for a
	// "permission_resolved" entry -- see permissionResolvedParams.
	RuleID string `json:"ruleId,omitempty"`
	// Actor identifies the authenticated user who answered a permission request
	// when optional users and roles are enabled (Issue #1299).
	Actor string `json:"actor,omitempty"`
	// ToolCallID, ToolName, Title, Status, Input, and Result are populated
	// for a "tool_call" entry -- see runToolCallParams for the shared
	// shape this mirrors.
	ToolCallID string          `json:"toolCallId,omitempty"`
	ToolName   string          `json:"toolName,omitempty"`
	Title      string          `json:"title,omitempty"`
	Status     string          `json:"status,omitempty"`
	Input      json.RawMessage `json:"input,omitempty"`
	Result     json.RawMessage `json:"result,omitempty"`
	// Heredocs lists the heredoc bodies elided from Input and Title.
	Heredocs []taskrunner.HeredocRef `json:"heredocs,omitempty"`
	// Kind and Payload are populated for a "raw" entry -- see
	// runRawParams for the shared shape this mirrors.
	Kind    string          `json:"kind,omitempty"`
	Payload json.RawMessage `json:"payload,omitempty"`
	// Usage is populated for a "usage" entry (ADR-0020).
	Usage *runs.RunUsage `json:"usage,omitempty"`
	// McpServers is populated for an "mcp_servers" entry -- see
	// runMcpServersParams.
	McpServers []taskrunner.McpServerState `json:"mcpServers,omitempty"`
	// SteerID, SteerState, and SteerSource are populated for a "user_steer"
	// entry (ADR-0021 steer). State is sent, echoed, queued, or failed.
	SteerID     string `json:"steerId,omitempty"`
	SteerState  string `json:"steerState,omitempty"`
	SteerSource string `json:"steerSource,omitempty"`
}

// toRunLogEvent translates one taskrunner.Event into its run.logs wire
// shape. Every taskrunner.EventType has its own explicit case here
// (including the two permission event types) rather than falling through a
// default -- a default branch would otherwise silently mis-render a
// permission event as an empty/wrong "chunk" entry instead of dropping or
// erroring, which is worse and easy to miss if untested.
func toRunLogEvent(el *taskrunner.ToolCallElider, e taskrunner.Event) runLogEvent {
	switch e.Type {
	case taskrunner.EventTypeText:
		return runLogEvent{Type: "chunk", Text: e.Text}
	case taskrunner.EventTypeUserMessage:
		return runLogEvent{Type: "user_message", Text: e.Text}
	case taskrunner.EventTypeThinking:
		return runLogEvent{Type: "thinking", Text: e.Text}
	case taskrunner.EventTypeToolCall:
		p := toRunToolCallParams(el, e)
		return runLogEvent{
			Type:       "tool_call",
			ToolCallID: p.ToolCallID,
			ToolName:   p.ToolName,
			Title:      p.Title,
			Status:     p.Status,
			Input:      p.Input,
			Result:     p.Result,
			Heredocs:   p.Heredocs,
		}
	case taskrunner.EventTypeRaw:
		p := toRunRawParams(e)
		return runLogEvent{Type: "raw", Kind: p.Kind, Payload: p.Payload}
	case taskrunner.EventTypeUsage:
		return runLogEvent{Type: "usage", Usage: runs.UsageFromEvent(e.Usage)}
	case taskrunner.EventTypeMcpServers:
		return runLogEvent{Type: "mcp_servers", McpServers: e.McpServers}
	case taskrunner.EventTypeDone:
		return runLogEvent{Type: "done", StopReason: e.StopReason}
	case taskrunner.EventTypeSessionNote:
		return runLogEvent{Type: "chunk", Text: sessionNoteText(e.Text)}
	case taskrunner.EventTypePermissionRequest:
		return runLogEvent{
			Type:      "permission_request",
			RequestID: e.PermissionRequestID,
			Summary:   e.PermissionSummary,
			Options:   toPermissionOptionParams(e.PermissionOptions),
			Detail:    e.PermissionDetail,
		}
	case taskrunner.EventTypeQuestionRequest:
		if e.Question == nil || e.Question.Request == nil {
			return runLogEvent{Type: "chunk"}
		}
		return runLogEvent{Type: "question_request", RequestID: e.Question.RequestID, Question: e.Question.Request}
	case taskrunner.EventTypeQuestionResolved:
		if e.Question == nil {
			return runLogEvent{Type: "chunk"}
		}
		return runLogEvent{Type: "question_resolved", RequestID: e.Question.RequestID, Reason: string(e.Question.Resolution), QuestionAnswer: e.Question.Answer}
	case taskrunner.EventTypePermissionResolved:
		return runLogEvent{
			Type:      "permission_resolved",
			RequestID: e.PermissionRequestID,
			OptionID:  e.PermissionOptionID,
			Reason:    string(e.PermissionResolution),
			RuleID:    e.PermissionRuleID,
			Actor:     e.PermissionActor,
		}
	case taskrunner.EventTypeUserSteer:
		ev := runLogEvent{Type: "user_steer", Text: e.Text}
		if e.Steer != nil {
			ev.SteerID = e.Steer.SteerID
			ev.SteerState = e.Steer.State
			ev.SteerSource = e.Steer.Source
			if ev.Text == "" {
				ev.Text = e.Steer.Text
			}
		}
		return ev
	default:
		return runLogEvent{Type: "chunk", Text: e.Text}
	}
}

// userSteerParamsFrom is the live "user_steer" payload. An empty event text
// falls back to the steer record so the line is not dropped.
func userSteerParamsFrom(e taskrunner.Event) userSteerParams {
	p := userSteerParams{Text: e.Text}
	if e.Steer == nil {
		return p
	}
	p.SteerID = e.Steer.SteerID
	p.SteerState = e.Steer.State
	p.SteerSource = e.Steer.Source
	if p.Text == "" {
		p.Text = e.Steer.Text
	}
	return p
}

// runLogsResult is the terminal result of run.logs.
type runLogsResult struct {
	historyFields
	RunID      string `json:"runId"`
	Status     string `json:"status"`
	StopReason string `json:"stopReason,omitempty"`
	// Disposition is runs.RunStatus.Disposition ("needs-continue" or absent).
	Disposition string `json:"disposition,omitempty"`
	// SideEffects is "some"/"none" for an interrupted run (see store.Run).
	SideEffects string `json:"sideEffects,omitempty"`
	Err         string `json:"err,omitempty"`
	// FailureKind/Window/ResetAt are the typed terminal reason of an error
	// run (ADR-0041 B1), omitted when empty; ResetAt is RFC 3339 UTC.
	FailureKind string `json:"failureKind,omitempty"`
	Window      string `json:"window,omitempty"`
	ResetAt     string `json:"resetAt,omitempty"`
	// ResetInferred: ResetAt was read in an assumed zone (clients show "≈").
	ResetInferred bool `json:"resetInferred,omitempty"`
	// Action is the failure's next step (failure.Action), omitted when none.
	Action *failure.Action `json:"action,omitempty"`
	// BaseSHA/HeadSHA/Dirty are the run's git provenance (O1), omitted
	// while unknown.
	BaseSHA string `json:"baseSha,omitempty"`
	HeadSHA string `json:"headSha,omitempty"`
	Dirty   *bool  `json:"dirty,omitempty"`
	// Attachments is the public metadata of the prompt's attachments
	// (ADR-0038); never bytes.
	Attachments []attach.Item `json:"attachments,omitempty"`
	// ExpiredPermissions counts requests that expired unanswered (#1206);
	// LastPermissionExpiredAt is RFC 3339 UTC. Omitted when none.
	ExpiredPermissions      int    `json:"expiredPermissions,omitempty"`
	LastPermissionExpiredAt string `json:"lastPermissionExpiredAt,omitempty"`
	// ProfileID/FailoverOf: ADR-0041 F2 provenance, omitted when none.
	ProfileID  int64  `json:"profileId,omitempty"`
	FailoverOf string `json:"failoverOf,omitempty"`
	// FallbackProfileID is set only for a rate_limited run whose profile
	// names a fallback: the suggestion to start the work again on it, in a
	// new chat.
	FallbackProfileID int64 `json:"fallbackProfileId,omitempty"`
	// HistoryPruned/HistoryPrunedAt: retention deleted the run's detailed
	// events; Events is then a summary (a note, the final text, done).
	HistoryPruned   bool          `json:"historyPruned,omitempty"`
	HistoryPrunedAt string        `json:"historyPrunedAt,omitempty"`
	Events          []runLogEvent `json:"events"`
	// Truncated is true when the oldest Events were dropped to keep the
	// response under ResponseCapBytes (#1374).
	Truncated bool `json:"truncated,omitempty"`
}

// runLogEvents converts a run's history to its run.logs wire form, last tail
// entries when tail > 0. The whole history is converted in order BEFORE
// tailing: the elider learns a call's heredoc bodies from the event that
// carries its input, and the later event with its result may be inside the
// tail while that one is not.
func runLogEvents(history []taskrunner.Event, tail int) []runLogEvent {
	return runLogEventsPrimed(nil, history, tail)
}

// runLogEventsPrimed is runLogEvents for a history that is only its tail:
// prime holds the earlier events that carry a tail call's input, run through
// the elider first (output dropped) so it elides the tail as it would inside
// the whole history.
func runLogEventsPrimed(prime, history []taskrunner.Event, tail int) []runLogEvent {
	elider := taskrunner.NewToolCallElider()
	for _, e := range prime {
		toRunLogEvent(elider, e)
	}
	events := make([]runLogEvent, len(history))
	for i, e := range history {
		events[i] = toRunLogEvent(elider, e)
	}
	if tail > 0 && len(events) > tail {
		events = events[len(events)-tail:]
	}
	return events
}

// handleRunLogs returns runID's full (or, with Tail set, last Tail)
// recorded events plus its current status as a single response -- it never
// streams and never blocks waiting for the run to progress, unlike
// run.attach.
func handleRunLogs(reg *runs.Registry) handlerFunc {
	return func(ctx context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
		var p struct {
			RunID  string `json:"runId"`
			Tail   int    `json:"tail"`
			Detail string `json:"detail"`
			// ConfirmStart is the human's yes to a load that starts the agent (ACP).
			ConfirmStart bool `json:"confirmStart"`
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, fmt.Errorf("run.logs: invalid params: %w", err)
		}
		if !validDetail(p.Detail) {
			return nil, detailError("run.logs", p.Detail)
		}

		view, err := reg.Tail(p.RunID, p.Tail)
		if err != nil {
			return nil, fmt.Errorf("run.logs: %w", err)
		}
		status := view.Status
		human := isHuman(rc)
		label := historyLabel(reg, p.RunID, p.Detail, human)
		events := runLogEventsPrimed(view.Prime, view.Events, p.Tail)
		// "full" is the human's explicit request; "auto" (a human's open) rebuilds only
		// when that is cheap. Everyone else is served the stored rows (H7).
		if (p.Detail == detailFull || p.Detail == detailAuto) && label.HistorySource == "skeleton" {
			auto := p.Detail == detailAuto
			switch {
			case !human && auto:
				// an agent's "auto" is the same as sending nothing: no label change, no read
			case !human:
				// A rebuild is only ever done for a human; an agent asking for it is told why not.
				label.SkeletonReason = string(native.ReasonHumanOnly)
			default:
				merged, refs, reason, skipped := rebuiltEvents(ctx, reg, p.RunID, auto, p.ConfirmStart)
				switch {
				case skipped:
				case reason == native.ReasonNone:
					events = logEventsClientForm(merged, refs, p.Tail)
					label.HistorySource, label.SkeletonReason = "rebuilt", ""
				case auto && quietOpenRefusal(reason):
				default:
					label.SkeletonReason = string(reason)
				}
			}
		}
		var fallbackID int64
		if failure.IsPlanLimit(status.FailureKind) {
			fallbackID = reg.FallbackProfileFor(status.ProfileID)
		}
		res := runLogsResult{
			ProfileID:         status.ProfileID,
			FailoverOf:        status.FailoverOf,
			FallbackProfileID: fallbackID,
			RunID:             status.ID,
			Status:            string(status.Status),
			StopReason:        status.StopReason,
			Disposition:       status.Disposition,
			SideEffects:       status.SideEffects,
			Err:               status.Err,
			FailureKind:       status.FailureKind,
			Action:            withFallbackAction(status, fallbackID),
			Window:            status.FailureWindow,
			ResetAt:           runs.FailureResetRFC3339(status),
			ResetInferred:     status.FailureResetInferred,
			BaseSHA:           derefStr(status.BaseSHA),
			HeadSHA:           derefStr(status.HeadSHA),
			Dirty:             status.Dirty,
			Attachments:       status.Attachments,
			Events:            events,
			historyFields:     label,
		}
		res.Events, res.Truncated = capLogEvents(res.Events, ResponseCapBytes)
		res.ExpiredPermissions = status.ExpiredPermissions
		if status.LastPermissionExpiredAt != nil {
			res.LastPermissionExpiredAt = status.LastPermissionExpiredAt.UTC().Format(time.RFC3339)
		}
		if status.HistoryPrunedAt != nil {
			res.HistoryPruned, res.HistoryPrunedAt = true, status.HistoryPrunedAt.UTC().Format(time.RFC3339)
		}
		return res, nil
	}
}

// handleRunStop stops a run by ID regardless of which connection started
// it -- unlike task.cancel, which only knows about still-in-flight
// requests on its own connection. It's not an error to stop an
// already-finished run (see Registry.Stop).
func handleRunStop(reg *runs.Registry) handlerFunc {
	return func(_ context.Context, _ *requestContext, raw json.RawMessage) (any, error) {
		var p struct {
			RunID string `json:"runId"`
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, fmt.Errorf("run.stop: invalid params: %w", err)
		}
		if err := reg.Stop(p.RunID); err != nil {
			return nil, fmt.Errorf("run.stop: %w", err)
		}
		return struct{}{}, nil
	}
}

// handleRunRespondPermission answers a pending permission request by ID,
// from any connection regardless of which one (if any) is watching the run
// -- mirroring run.stop's cross-connection reasoning. The blocked provider
// callback (see internal/runs.Registry's runPermissionDecider) unblocks
// with this answer and the turn continues.
func handleRunRespondPermission(reg *runs.Registry) handlerFunc {
	return func(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
		var p struct {
			RunID     string `json:"runId"`
			RequestID string `json:"requestId"`
			OptionID  string `json:"optionId"`
			// Reason is the text a human typed with a Deny (at most
			// runs.MaxDenyReasonRunes); optional, and refused with an option
			// that is not a deny.
			Reason string `json:"reason"`
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, fmt.Errorf("run.respondPermission: invalid params: %w", err)
		}
		actor := approvalActor(rc)
		// A blank reason is no reason: the old path and the old {} result.
		if strings.TrimSpace(p.Reason) == "" {
			if _, err := reg.RespondPermissionAs(p.RunID, p.RequestID, p.OptionID, "", actor); err != nil {
				return nil, fmt.Errorf("run.respondPermission: %w", err)
			}
			return struct{}{}, nil
		}
		delivered, err := reg.RespondPermissionAs(p.RunID, p.RequestID, p.OptionID, p.Reason, actor)
		if err != nil {
			return nil, fmt.Errorf("run.respondPermission: %w", err)
		}
		// reasonDelivered is false when the provider cannot pass the text to
		// the agent: the Deny itself was still sent.
		return struct {
			ReasonDelivered bool `json:"reasonDelivered"`
		}{delivered}, nil
	}
}

// handleRunAnswerQuestion answers a pending agent question (ADR-0055): the
// human's answers, or a decline with an optional note. Like
// run.respondPermission it is human-only: no MCP tool and no plugin session
// can reach it, and the answer is validated against the question before the
// parked agent call wakes.
func handleRunAnswerQuestion(reg *runs.Registry) handlerFunc {
	return func(_ context.Context, _ *requestContext, raw json.RawMessage) (any, error) {
		var p struct {
			RunID     string                          `json:"runId"`
			RequestID string                          `json:"requestId"`
			Action    string                          `json:"action"`
			Answers   []taskrunner.QuestionAnswerItem `json:"answers"`
			Note      string                          `json:"note"`
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, fmt.Errorf("run.answerQuestion: invalid params: %w", err)
		}
		ans := taskrunner.QuestionAnswer{Action: p.Action, Answers: p.Answers, Note: p.Note}
		if err := reg.RespondQuestion(p.RunID, p.RequestID, ans); err != nil {
			return nil, fmt.Errorf("run.answerQuestion: %w", err)
		}
		return struct{}{}, nil
	}
}

// questionPendingEntry is one row of run.pendingQuestions.
type questionPendingEntry struct {
	RunID     string                     `json:"runId"`
	TaskID    int64                      `json:"taskId"`
	ChatID    int64                      `json:"chatId"`
	RequestID string                     `json:"requestId"`
	Request   taskrunner.QuestionRequest `json:"request"`
}

// handleRunPendingQuestions lists the questions live runs are waiting on
// (read only), optionally for one run.
func handleRunPendingQuestions(reg *runs.Registry) handlerFunc {
	return func(_ context.Context, _ *requestContext, raw json.RawMessage) (any, error) {
		var p struct {
			RunID string `json:"runId"`
		}
		if len(raw) > 0 && string(raw) != "null" {
			if err := json.Unmarshal(raw, &p); err != nil {
				return nil, fmt.Errorf("run.pendingQuestions: invalid params: %w", err)
			}
		}
		out := []questionPendingEntry{}
		for _, q := range reg.PendingQuestions() {
			if p.RunID != "" && q.RunID != p.RunID {
				continue
			}
			out = append(out, questionPendingEntry{RunID: q.RunID, TaskID: q.TaskID, ChatID: q.ChatID, RequestID: q.RequestID, Request: q.Request})
		}
		return struct {
			Questions []questionPendingEntry `json:"questions"`
		}{Questions: out}, nil
	}
}

// rejectLegacyApprovalPolicy fails any request still carrying the removed
// approvalPolicy field (ADR-0019 resolved decision 7): a hard error naming
// the replacement, never a silent remap or ignore.
func rejectLegacyApprovalPolicy(raw json.RawMessage) error {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	return fmt.Errorf("approvalPolicy was removed; use permissionMode (and autoAccept for ACP providers) instead -- see (removed 2026-12-09, see git history)")
}

// runPermissionModeResult is the result of run.setPermissionMode: the
// run's permission settings after the change.
type runPermissionModeResult struct {
	PermissionMode string `json:"permissionMode"`
	AutoAccept     bool   `json:"autoAccept"`
}

// handleRunSetPermissionMode switches a live run's provider-native
// permission mode (modeId, via the provider's own session -- see
// runs.Registry.SetPermissionMode) and/or, for an ACP run, its autoAccept
// toggle, from any connection. At least one must be given. Codex rejects
// a mode switch mid-run; a finished run rejects both.
func handleRunSetPermissionMode(reg *runs.Registry) handlerFunc {
	return func(ctx context.Context, _ *requestContext, raw json.RawMessage) (any, error) {
		var p struct {
			RunID      string `json:"runId"`
			ModeID     string `json:"modeId"`
			AutoAccept *bool  `json:"autoAccept"`
			Source     string `json:"source"`
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, fmt.Errorf("run.setPermissionMode: invalid params: %w", err)
		}
		if p.ModeID == "" && p.AutoAccept == nil {
			return nil, fmt.Errorf("run.setPermissionMode: modeId or autoAccept is required")
		}
		if p.Source == "" {
			p.Source = store.ChatQueueSourceHuman
		}
		switch p.Source {
		case store.ChatQueueSourceHuman, store.ChatQueueSourceOrchestrator, store.ChatQueueSourceAgent:
		default:
			return nil, fmt.Errorf("run.setPermissionMode: invalid source %q", p.Source)
		}
		// ADR-0019 decision 6 (via ADR-0021's source provenance): an
		// auto-approving mode or autoAccept=true picked by a non-human
		// caller would amount to the orchestrator approving its own tool
		// calls, so both are rejected here -- the same guard runs.start
		// applies at enqueue time.
		if !reg.MayAutoApprove(p.Source) {
			if p.ModeID != "" {
				// Fail closed: if the catalog can't be resolved we can't
				// tell whether the mode auto-approves, so reject.
				catalog, err := reg.ProviderCatalogForRun(p.RunID)
				if err != nil {
					return nil, fmt.Errorf("run.setPermissionMode: %w", err)
				}
				if taskrunner.ModeAutoApproves(catalog, taskrunner.PermissionSettings{Mode: p.ModeID}) {
					return nil, fmt.Errorf("run.setPermissionMode: a non-human caller may not pick an auto-approving permission mode (ADR-0019 decision 6); ask a human to switch modes, or to allow it for agents with `smind tools enable full-auto`")
				}
			}
			if p.AutoAccept != nil && *p.AutoAccept {
				return nil, fmt.Errorf("run.setPermissionMode: a non-human caller may not set autoAccept=true (ADR-0019 decision 6); ask a human to enable it, or to allow it for agents with `smind tools enable full-auto`")
			}
		}
		if p.ModeID != "" {
			if err := reg.SetPermissionMode(ctx, p.RunID, p.ModeID); err != nil {
				return nil, fmt.Errorf("run.setPermissionMode: %w", err)
			}
		}
		if p.AutoAccept != nil {
			if err := reg.SetAutoAccept(p.RunID, *p.AutoAccept); err != nil {
				return nil, fmt.Errorf("run.setPermissionMode: %w", err)
			}
		}
		_, status, err := reg.History(p.RunID)
		if err != nil {
			return nil, fmt.Errorf("run.setPermissionMode: %w", err)
		}
		return runPermissionModeResult{PermissionMode: status.PermissionMode, AutoAccept: status.AutoAccept}, nil
	}
}

// configOptionParams is the wire shape of one ACP session config option,
// mirroring acp.ConfigOption the same way permissionOptionParams mirrors
// taskrunner.PermissionOption -- a small dedicated struct so the JSON wire
// contract stays explicit in this package. CurrentValue is passed through
// as raw JSON (its shape varies by option type: {"type":"id","value":...}
// for select options, a bool for boolean options). Options carries a
// "select"-type option's own enumerated choices (empty for every other
// type) -- see acp.ConfigOption's doc comment.
type configOptionParams struct {
	ConfigID     string                     `json:"configId"`
	Name         string                     `json:"name"`
	Description  string                     `json:"description,omitempty"`
	Category     string                     `json:"category,omitempty"`
	Type         string                     `json:"type"`
	CurrentValue json.RawMessage            `json:"currentValue,omitempty"`
	Options      []configSelectOptionParams `json:"options,omitempty"`
}

// configSelectOptionParams is the wire shape of one configOptionParams'
// selectable choices, mirroring acp.ConfigSelectOption.
type configSelectOptionParams struct {
	Value       string `json:"value"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

func toConfigOptionParams(opts []acp.ConfigOption) []configOptionParams {
	out := make([]configOptionParams, len(opts))
	for i, o := range opts {
		var options []configSelectOptionParams
		if len(o.Options) > 0 {
			options = make([]configSelectOptionParams, len(o.Options))
			for j, so := range o.Options {
				options[j] = configSelectOptionParams{Value: so.Value, Name: so.Name, Description: so.Description}
			}
		}
		out[i] = configOptionParams{
			ConfigID:     o.ConfigID,
			Name:         o.Name,
			Description:  o.Description,
			Category:     o.Category,
			Type:         o.Type,
			CurrentValue: o.CurrentValue,
			Options:      options,
		}
	}
	return out
}

// runConfigOptionsResult is the result of run.listConfigOptions and
// run.setConfigOption: the session's full config option list (after any
// change, for set).
type runConfigOptionsResult struct {
	Options []configOptionParams `json:"options"`
}

// handleRunListConfigOptions returns the config options the agent
// advertised for a run's ACP session, from any connection -- an empty list
// (not an error) for a non-ACP provider, mirroring
// taskrunner.Runner.ConfigOptions.
func handleRunListConfigOptions(reg *runs.Registry) handlerFunc {
	return func(_ context.Context, _ *requestContext, raw json.RawMessage) (any, error) {
		var p struct {
			RunID string `json:"runId"`
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, fmt.Errorf("run.listConfigOptions: invalid params: %w", err)
		}
		opts, err := reg.ListConfigOptions(p.RunID)
		if err != nil {
			return nil, fmt.Errorf("run.listConfigOptions: %w", err)
		}
		return runConfigOptionsResult{Options: toConfigOptionParams(opts)}, nil
	}
}

// handleRunSetConfigOption sets one config option on a run's live ACP
// session, returning the refreshed option list. A non-ACP provider or a
// run with no live session fails with the underlying error rather than
// silently no-op'ing (see runs.Registry.SetConfigOption).
func handleRunSetConfigOption(reg *runs.Registry) handlerFunc {
	return func(ctx context.Context, _ *requestContext, raw json.RawMessage) (any, error) {
		var p struct {
			RunID    string `json:"runId"`
			ConfigID string `json:"configId"`
			Value    string `json:"value"`
			Source   string `json:"source"`
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, fmt.Errorf("run.setConfigOption: invalid params: %w", err)
		}
		if p.Source == "" {
			p.Source = store.ChatQueueSourceHuman
		}
		switch p.Source {
		case store.ChatQueueSourceHuman, store.ChatQueueSourceOrchestrator, store.ChatQueueSourceAgent:
		default:
			return nil, fmt.Errorf("run.setConfigOption: invalid source %q", p.Source)
		}
		// ADR-0019 decision 6, fail-closed: a non-human caller may only
		// change live settings that cannot widen permissions -- options in
		// the thought_level or model categories. Anything else (category
		// "mode", an empty/unknown category, or an unknown configId) is
		// rejected before the session is touched.
		if p.Source != store.ChatQueueSourceHuman {
			opts, err := reg.ListConfigOptions(p.RunID)
			if err != nil {
				return nil, fmt.Errorf("run.setConfigOption: %w", err)
			}
			var category string
			found := false
			for _, o := range opts {
				if o.ConfigID == p.ConfigID {
					category, found = o.Category, true
					break
				}
			}
			if !found {
				return nil, fmt.Errorf("run.setConfigOption: unknown configId %q for run %q (ADR-0019 decision 6: a non-human caller may only set thought_level or model options)", p.ConfigID, p.RunID)
			}
			switch category {
			case "thought_level", "model":
			default:
				return nil, fmt.Errorf("run.setConfigOption: a non-human caller may only set options in the thought_level or model categories, not %q (ADR-0019 decision 6)", category)
			}
		}
		opts, err := reg.SetConfigOption(ctx, p.RunID, p.ConfigID, p.Value)
		if err != nil {
			return nil, fmt.Errorf("run.setConfigOption: %w", err)
		}
		return runConfigOptionsResult{Options: toConfigOptionParams(opts)}, nil
	}
}

// providerListResult is the result of provider.list: every provider the
// daemon supports, sourced from the provider registry (internal/providers,
// the single source RunPrompt's dispatch, modes, health check and plugin skill
// delivery all read).
type providerListResult struct {
	Providers []providerListEntry `json:"providers"`
}

// providerListEntry is one provider.list entry: the catalog info (flat, via
// embedding) plus CooldownUntil (RFC 3339 UTC), set while an earlier run
// showed the provider rate limited until then (ADR-0041 F1).
type providerListEntry struct {
	taskrunner.ProviderInfo
	providerEnvView
	CooldownUntil string `json:"cooldownUntil,omitempty"`
	// Gate is why the provider cannot run now and the way out; ModelGates the
	// per-model gates that differ from it (internal/gate, additive). Both are
	// daemon-computed from cache-only state and absent when nothing is gated.
	Gate       *gate.Gate           `json:"gate,omitempty"`
	ModelGates map[string]gate.Gate `json:"modelGates,omitempty"`
}

// handleProviderList returns the daemon's supported providers, each with
// its permission mode catalog (Runner.ProviderCatalog -- never blocks on
// ACP mode discovery). No params.
//
// Params {includeInactive?: bool}: also list the providers of installed
// plugins that are not active (disabled, or plugins off), as rows with
// inactive:true and pluginState; they are never registered and never run
// (ADR-0042 Wave D). inactive is nil outside the daemon wiring.
func handleProviderList(runner *taskrunner.Runner, reg *runs.Registry, gs *gateSource, inactive func() []plugins.InactiveProvider) handlerFunc {
	return func(_ context.Context, _ *requestContext, raw json.RawMessage) (any, error) {
		res := providerListResultFor(runner, reg, gs)
		var p struct {
			IncludeInactive bool `json:"includeInactive"`
		}
		if len(raw) > 0 {
			_ = json.Unmarshal(raw, &p)
		}
		if p.IncludeInactive && inactive != nil {
			var gin gate.Inputs
			now := time.Now()
			if gs != nil {
				gin = gs.inputs()
			}
			for _, ip := range inactive() {
				entry := providerListEntry{ProviderInfo: taskrunner.ProviderInfo{
					ID: taskrunner.Provider(ip.ID), Label: ip.Label, Custom: true, Runner: "acp", Harness: "acp",
					Plugin: pluginOfID(ip.ID), Icon: ip.Icon, Inactive: true, PluginState: ip.State,
				}}
				if gs != nil {
					gs.fill(gin, &entry, now)
				}
				res.Providers = append(res.Providers, entry)
			}
		}
		return res, nil
	}
}

// pluginOfID is the plugin part of a "<plugin>/<provider>" id.
func pluginOfID(id string) string {
	plugin, _, _ := strings.Cut(id, "/")
	return plugin
}

// providerListResultFor builds the provider.list result from the live registry.
func providerListResultFor(runner *taskrunner.Runner, reg *runs.Registry, gs *gateSource) providerListResult {
	var cooling map[string]time.Time
	if reg != nil {
		cooling = reg.ProviderCooldowns()
	}
	catalog := runner.ProviderCatalog()
	entries := make([]providerListEntry, 0, len(catalog))
	var gin gate.Inputs
	now := time.Now()
	if gs != nil {
		gin = gs.inputs()
	}
	for _, info := range catalog {
		e := providerListEntry{ProviderInfo: info, providerEnvView: providerEnvViewFor(runner, string(info.ID))}
		if gs != nil {
			gs.fill(gin, &e, now)
		}
		if until, ok := cooling[string(info.ID)]; ok {
			e.CooldownUntil = until.UTC().Format(time.RFC3339)
		}
		entries = append(entries, e)
	}
	return providerListResult{Providers: entries}
}

// providerTestTimeout bounds how long provider.test's PATH lookup is
// allowed to take before it's reported as a failure rather than left to
// hang the request -- exec.LookPath only stats directories on $PATH so it
// should return near-instantly, but this keeps the RPC's "never hang"
// contract even against a pathological filesystem (e.g. a stuck network
// mount on $PATH).
const providerTestTimeout = 3 * time.Second

// providerTestResult is the result of provider.test: whether the provider
// looks ready to actually start a turn, plus a short human-readable detail
// string for either case (accounts-dialog.tsx shows it inline next to the
// row's status dot).
type providerTestResult struct {
	OK     bool   `json:"ok"`
	Detail string `json:"detail"`

	// path is the executable testProviderCLI resolved, set when OK; it is
	// unexported so it never reaches the wire. testProviderSpec runs
	// `<path> <Health.VersionArg>` for the version check.
	path string
}

// handleProviderTest is a lightweight "test this provider now" diagnostic:
// it never actually starts a run, it just checks whether the provider
// *could* start one. For a cli-kind provider (providerCLICommand above) it
// checks the underlying agent binary is resolvable on $PATH; otherwise it
// treats provider as an account-credential provider id (internal/accounts,
// the anthropic/openai/kimi/xai/antigravity vocabulary) and checks a
// stored, unexpired credential exists for it. Never hits the network and
// never refreshes a credential (accounts.Registry.EnsureFresh does that,
// with real side effects); this only reports what's already there.
func handleProviderTest(acctReg *accounts.Registry, runner *taskrunner.Runner) handlerFunc {
	return func(_ context.Context, _ *requestContext, raw json.RawMessage) (any, error) {
		var p struct {
			Provider string `json:"provider"`
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, fmt.Errorf("provider.test: invalid params: %w", err)
		}
		if p.Provider == "" {
			return nil, fmt.Errorf("provider.test: provider is required")
		}
		// A registered provider with a health command is checked by looking that
		// executable up on PATH and reporting what its Health spec says beyond
		// that (version, install/login hints -- see provider_health.go); an
		// instance additionally reports its own config directory. Otherwise
		// p.Provider names an internal/accounts provider and the credential
		// check applies.
		if runner != nil {
			if spec, ok := runner.Providers().Get(p.Provider); ok && len(spec.HealthCommand) > 0 {
				res := testProviderSpec(spec)
				if d := providerEnvDetail(runner, p.Provider); d != "" {
					res.Detail += "; " + d
				}
				return res, nil
			}
		}
		return testProviderCredential(acctReg, p.Provider), nil
	}
}

// testProviderCLI checks that cmd's executable (cmd[0]) resolves on $PATH,
// bounded by providerTestTimeout so a pathological PATH lookup can't hang
// the request.
func testProviderCLI(cmd []string) providerTestResult {
	if len(cmd) == 0 {
		return providerTestResult{Detail: "no command configured for this provider"}
	}
	type lookupResult struct {
		path string
		err  error
	}
	done := make(chan lookupResult, 1)
	crash.Go("wsapi.providerCLILookup", func() {
		path, err := exec.LookPath(cmd[0])
		done <- lookupResult{path: path, err: err}
	})
	select {
	case r := <-done:
		if r.err != nil {
			detail := fmt.Sprintf("%q not found on PATH: %v", cmd[0], r.err)
			// The desktop app tells the daemon where its PATH came from
			// (see desktop/daemon-client login_path), so a missing CLI there
			// is explainable.
			if src := os.Getenv("SMIND_PATH_SOURCE"); src != "" {
				detail += fmt.Sprintf(" (daemon started by the %s: %s)", src, os.Getenv("PATH"))
			}
			return providerTestResult{Detail: detail}
		}
		return providerTestResult{OK: true, Detail: fmt.Sprintf("found %s", r.path), path: r.path}
	case <-time.After(providerTestTimeout):
		return providerTestResult{Detail: fmt.Sprintf("timed out looking for %q on PATH", cmd[0])}
	}
}

// testProviderCredential checks whether provider (an internal/accounts
// provider id) has at least one stored account whose credential looks
// usable right now: an API key (which doesn't expire) or an OAuth
// credential not already past its ExpiresAt. It reports the first usable
// account found, or -- if provider has accounts but none are usable -- says
// so, distinct from having no account at all.
func testProviderCredential(acctReg *accounts.Registry, provider string) providerTestResult {
	if acctReg == nil {
		return providerTestResult{Detail: "accounts registry is unavailable"}
	}
	all, err := acctReg.List()
	if err != nil {
		return providerTestResult{Detail: fmt.Sprintf("failed to list accounts: %v", err)}
	}

	found := 0
	for _, a := range all {
		if a.Provider != provider {
			continue
		}
		found++
		if a.APIKey != nil && a.APIKey.Key != "" {
			return providerTestResult{OK: true, Detail: fmt.Sprintf("using %q (api key)", a.Label)}
		}
	}
	if found == 0 {
		return providerTestResult{Detail: fmt.Sprintf("no account configured for %q", provider)}
	}
	return providerTestResult{Detail: fmt.Sprintf("found %d account(s) for %q, but all credentials are expired", found, provider)}
}

// handleProfileCreate creates a new agent profile (ADR-0014). Validation
// (empty name, unknown provider, invalid permissionMode/thinkingLevel) is
// profiles.Registry's job, not this handler's -- the error it returns is
// passed straight through, matching handleWorkspaceCreate/handleSpaceCreate's
// passthrough convention.
func handleProfileCreate(profReg *profiles.Registry) handlerFunc {
	return func(_ context.Context, _ *requestContext, raw json.RawMessage) (any, error) {
		var p struct {
			Name                 string          `json:"name"`
			Provider             string          `json:"provider"`
			PermissionMode       string          `json:"permissionMode"`
			AutoAccept           bool            `json:"autoAccept"`
			LegacyApprovalPolicy json.RawMessage `json:"approvalPolicy"`
			ThinkingLevel        string          `json:"thinkingLevel"`
			Model                string          `json:"model"`
			Notes                string          `json:"notes"`
			OnRateLimit          string          `json:"onRateLimit"`
			FallbackProfileID    *int64          `json:"fallbackProfileId"`
			Questions            string          `json:"questions"`
			AgentQuestions       *bool           `json:"agentQuestions"`
			OrchestrationTools   *bool           `json:"orchestrationTools"`
			Instructions         string          `json:"instructions"`
			Skills               []string        `json:"skills"`
			ChildPolicy          string          `json:"childPolicy"`
			ChildProfileIDs      []int64         `json:"childProfileIds"`
			DefaultWorktree      string          `json:"defaultWorktree"`
			// Tools is the MCP tool allowlist (#1283); absent = unset.
			Tools []string `json:"tools"`
			// The per-profile limits (#1068, ADR-0027 R5): nil = unset on
			// create.
			MaxTurns          *int64   `json:"maxTurns"`
			BudgetUSD         *float64 `json:"budgetUsd"`
			MaxConcurrentRuns *int64   `json:"maxConcurrentRuns"`
			// StuckAfterMinutes overrides the seat kind's stuck-after (E6, #1275).
			StuckAfterMinutes *int64 `json:"stuckAfterMinutes"`
			// TargetLeadCount is the Supervisor's target live lead count (#1422).
			TargetLeadCount *int64 `json:"targetLeadCount"`
			TrainsOnData    bool   `json:"trainsOnData"`
			// Brief "required" (#1281) checks agent-sent briefs to this seat.
			Brief string `json:"brief"`
			// FastTools (#1296): nil = the default (on for a managed seat).
			FastTools *bool `json:"fastTools"`
			// CodeMode (#1695): nil/false = off (default), true = attach smind-code.
			CodeMode *bool `json:"codeMode"`
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, fmt.Errorf("profile.create: invalid params: %w", err)
		}
		if err := rejectLegacyApprovalPolicy(p.LegacyApprovalPolicy); err != nil {
			return nil, fmt.Errorf("profile.create: %w", err)
		}
		created, err := profReg.Create(store.AgentProfile{
			AgentQuestions:     p.AgentQuestions != nil && *p.AgentQuestions,
			Name:               p.Name,
			Provider:           p.Provider,
			PermissionMode:     p.PermissionMode,
			AutoAccept:         p.AutoAccept,
			ThinkingLevel:      p.ThinkingLevel,
			Model:              p.Model,
			Notes:              p.Notes,
			OnRateLimit:        p.OnRateLimit,
			FallbackProfileID:  p.FallbackProfileID,
			Questions:          p.Questions,
			OrchestrationTools: p.OrchestrationTools,
			Instructions:       p.Instructions,
			Skills:             p.Skills,
			Tools:              p.Tools,
			ChildPolicy:        p.ChildPolicy,
			ChildProfileIDs:    p.ChildProfileIDs,
			DefaultWorktree:    p.DefaultWorktree,
			MaxTurns:           p.MaxTurns,
			BudgetUSD:          p.BudgetUSD,
			MaxConcurrentRuns:  p.MaxConcurrentRuns,
			StuckAfterMinutes:  p.StuckAfterMinutes,
			TargetLeadCount:    p.TargetLeadCount,
			TrainsOnData:       p.TrainsOnData,
			Brief:              p.Brief,
			FastTools:          p.FastTools,
			CodeMode:           p.CodeMode,
		})
		if err != nil {
			return nil, err
		}
		return profileResult{AgentProfile: created, LimitsNotEnforced: profileLimitsNotEnforced(created)}, nil
	}
}

// profileResult is the profile payload on every profile.* result: the
// stored row plus the derived "not enforced" list of its limits (#1068,
// ADR-0027 §3's "reported, never faked"). Additive: an old client ignores
// the new field; the stored row marshals exactly as before.
type profileResult struct {
	store.AgentProfile
	// LimitsNotEnforced names the profile's limits its provider cannot
	// enforce: max_turns and budget_usd on codex-native. Empty when every
	// set limit is enforced (or none is set).
	LimitsNotEnforced []string `json:"limitsNotEnforced,omitempty"`
	// Available is set for a caller whose workspace policy applies: false
	// means this profile may not run in the caller's workspace. Omitted when
	// no workspace policy context applies.
	Available *bool `json:"available,omitempty"`
	// UnavailableReason explains why Available is false.
	UnavailableReason string `json:"reason,omitempty"`
}

// profileLimitsNotEnforced derives a profile's not-enforced limits from its
// provider (#1068): codex-native has no per-run turn flag and reports no
// cost, so both a turn cap and a budget are reported, never faked. Claude
// and the ACP providers enforce everything one way or another (a flag, or
// the daemon's usage-event stop).
func profileLimitsNotEnforced(p store.AgentProfile) []string {
	spec, ok := providers.Default().Get(p.Provider)
	if !ok || spec.Runner != providers.RunnerCodex {
		return nil
	}
	var out []string
	if p.MaxTurns != nil {
		out = append(out, "max_turns")
	}
	if p.BudgetUSD != nil {
		out = append(out, "budget_usd")
	}
	return out
}

// handleProfileList returns every agent profile, ordered by id. When the caller
// is run-scoped (or passes workspaceId) it also reports workspace-policy
// availability for that workspace (issue #1137).
func handleProfileList(profReg *profiles.Registry, st *store.Store) handlerFunc {
	return func(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
		var p struct {
			WorkspaceID int64 `json:"workspaceId"`
		}
		if len(raw) > 0 {
			_ = json.Unmarshal(raw, &p)
		}
		all, err := profReg.List()
		if err != nil {
			return nil, err
		}
		var pol store.WorkspacePolicy
		hasPol := false
		if st != nil {
			wsID := p.WorkspaceID
			if wsID == 0 && rc != nil && rc.runScoped && rc.ident.taskID != 0 {
				if task, terr := st.GetTask(rc.ident.taskID); terr == nil {
					wsID = task.WorkspaceID
				}
			}
			if wsID != 0 {
				if ws, werr := st.GetWorkspace(wsID); werr == nil {
					pol = ws.Policy.Normalize()
					hasPol = true
				}
			}
		}
		out := make([]profileResult, 0, len(all))
		for _, prof := range all {
			pr := profileResult{AgentProfile: prof, LimitsNotEnforced: profileLimitsNotEnforced(prof)}
			if hasPol {
				providerTrains := false
				if spec, ok := providers.Default().Get(prof.Provider); ok {
					providerTrains = spec.TrainsOnData
				}
				avail, reason := pol.ProfileAvailability(prof, providerTrains)
				pr.Available = &avail
				pr.UnavailableReason = reason
			}
			out = append(out, pr)
		}
		return out, nil
	}
}

// handleProfileGet returns the agent profile with the given id.
func handleProfileGet(profReg *profiles.Registry) handlerFunc {
	return func(_ context.Context, _ *requestContext, raw json.RawMessage) (any, error) {
		var p struct {
			ID int64 `json:"id"`
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, fmt.Errorf("profile.get: invalid params: %w", err)
		}
		got, err := profReg.Get(p.ID)
		if err != nil {
			return nil, err
		}
		return profileResult{AgentProfile: got, LimitsNotEnforced: profileLimitsNotEnforced(got)}, nil
	}
}

// handleProfileUpdate replaces every field of the agent profile p.ID (a
// full-record replace, not a partial patch -- see ADR-0014's wsapi surface
// section).
func handleProfileUpdate(profReg *profiles.Registry) handlerFunc {
	return func(_ context.Context, _ *requestContext, raw json.RawMessage) (any, error) {
		var p struct {
			ID                   int64           `json:"id"`
			Name                 string          `json:"name"`
			Provider             string          `json:"provider"`
			PermissionMode       string          `json:"permissionMode"`
			AutoAccept           bool            `json:"autoAccept"`
			LegacyApprovalPolicy json.RawMessage `json:"approvalPolicy"`
			ThinkingLevel        string          `json:"thinkingLevel"`
			Model                string          `json:"model"`
			Notes                string          `json:"notes"`
			OnRateLimit          string          `json:"onRateLimit"`
			FallbackProfileID    *int64          `json:"fallbackProfileId"`
			Questions            string          `json:"questions"`
			AgentQuestions       *bool           `json:"agentQuestions"`
			OrchestrationTools   *bool           `json:"orchestrationTools"`
			Instructions         string          `json:"instructions"`
			Skills               []string        `json:"skills"`
			ChildPolicy          string          `json:"childPolicy"`
			ChildProfileIDs      []int64         `json:"childProfileIds"`
			DefaultWorktree      string          `json:"defaultWorktree"`
			// The per-profile limits (#1068, ADR-0027 R5). Absent (nil)
			// keeps the stored value, so an older client's full-record
			// replace cannot silently wipe a cap; pass 0 to clear one
			// (validated: a set cap must be >= 1 / > 0).
			MaxTurns          *int64   `json:"maxTurns"`
			BudgetUSD         *float64 `json:"budgetUsd"`
			MaxConcurrentRuns *int64   `json:"maxConcurrentRuns"`
			// StuckAfterMinutes (E6, #1275): absent keeps the stored value,
			// 0 clears it back to the seat kind's default.
			StuckAfterMinutes *int64 `json:"stuckAfterMinutes"`
			// TargetLeadCount (#1422): absent keeps the stored value, 0 clears it
			// (disabling the capacity nudge).
			TargetLeadCount *int64 `json:"targetLeadCount"`
			// Tools (#1283): absent keeps the stored allowlist, [] clears it.
			Tools        *[]string `json:"tools"`
			TrainsOnData *bool     `json:"trainsOnData"`
			// Brief (#1281): absent keeps the stored value; "none" clears it.
			Brief *string `json:"brief"`
			// FastTools (#1296): absent keeps the stored value, null resets
			// it to the default (on for a managed seat), true/false sets it.
			FastTools json.RawMessage `json:"fastTools"`
			// CodeMode (#1695): absent keeps the stored value, null resets it
			// to the default (off), true/false sets it.
			CodeMode json.RawMessage `json:"codeMode"`
			// ExpectedUpdatedAt, when set, makes the update conditional on the profile still having
			// that updatedAt (ADR-0058): an edit since is refused with code conflict.
			ExpectedUpdatedAt *time.Time `json:"expectedUpdatedAt"`
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, fmt.Errorf("profile.update: invalid params: %w", err)
		}
		if err := rejectLegacyApprovalPolicy(p.LegacyApprovalPolicy); err != nil {
			return nil, fmt.Errorf("profile.update: %w", err)
		}
		// An update that does not name agentQuestions keeps the stored value
		// (an older client must not switch an opt-in off or on).
		agentQ := false
		if p.AgentQuestions != nil {
			agentQ = *p.AgentQuestions
		} else if cur, gerr := profReg.Get(p.ID); gerr == nil {
			agentQ = cur.AgentQuestions
		}
		trainsOnData := false
		if p.TrainsOnData != nil {
			trainsOnData = *p.TrainsOnData
		} else if cur, gerr := profReg.Get(p.ID); gerr == nil {
			trainsOnData = cur.TrainsOnData
		}
		// #1068: the same keep-when-absent rule for the per-profile limits.
		var maxTurns, maxConc, stuckAfter, targetLeadCount *int64
		var budget *float64
		if cur, gerr := profReg.Get(p.ID); gerr == nil {
			maxTurns, budget, maxConc, stuckAfter, targetLeadCount = cur.MaxTurns, cur.BudgetUSD, cur.MaxConcurrentRuns, cur.StuckAfterMinutes, cur.TargetLeadCount
		}
		if p.MaxTurns != nil {
			maxTurns = nonZeroPtr(p.MaxTurns)
		}
		if p.BudgetUSD != nil {
			budget = nonZeroFloatPtr(p.BudgetUSD)
		}
		if p.MaxConcurrentRuns != nil {
			maxConc = nonZeroPtr(p.MaxConcurrentRuns)
		}
		if p.StuckAfterMinutes != nil {
			stuckAfter = nonZeroPtr(p.StuckAfterMinutes)
		}
		if p.TargetLeadCount != nil {
			targetLeadCount = nonZeroPtr(p.TargetLeadCount)
		}
		var tools []string
		if p.Tools != nil {
			tools = *p.Tools
		} else if cur, gerr := profReg.Get(p.ID); gerr == nil {
			tools = cur.Tools
		}
		defaultWorktree := p.DefaultWorktree
		if defaultWorktree == "" {
			if cur, gerr := profReg.Get(p.ID); gerr == nil {
				defaultWorktree = cur.DefaultWorktree
			}
		}
		var fastTools *bool
		if cur, gerr := profReg.Get(p.ID); gerr == nil {
			fastTools = cur.FastTools
		}
		if len(p.FastTools) > 0 {
			var v *bool
			if err := json.Unmarshal(p.FastTools, &v); err != nil {
				return nil, fmt.Errorf("profile.update: fastTools must be true, false or null: %w", err)
			}
			fastTools = v
		}
		var codeMode *bool
		if cur, gerr := profReg.Get(p.ID); gerr == nil {
			codeMode = cur.CodeMode
		}
		if len(p.CodeMode) > 0 {
			var v *bool
			if err := json.Unmarshal(p.CodeMode, &v); err != nil {
				return nil, fmt.Errorf("profile.update: codeMode must be true, false or null: %w", err)
			}
			codeMode = v
		}
		brief := ""
		if cur, gerr := profReg.Get(p.ID); gerr == nil {
			brief = cur.Brief
		}
		if p.Brief != nil {
			brief = *p.Brief
			if brief == "none" {
				brief = ""
			}
		}
		updated, err := func() (store.AgentProfile, error) {
			next := store.AgentProfile{
				AgentQuestions:     agentQ,
				ID:                 p.ID,
				Name:               p.Name,
				Provider:           p.Provider,
				PermissionMode:     p.PermissionMode,
				AutoAccept:         p.AutoAccept,
				ThinkingLevel:      p.ThinkingLevel,
				Model:              p.Model,
				Notes:              p.Notes,
				OnRateLimit:        p.OnRateLimit,
				FallbackProfileID:  p.FallbackProfileID,
				Questions:          p.Questions,
				OrchestrationTools: p.OrchestrationTools,
				Instructions:       p.Instructions,
				Skills:             p.Skills,
				Tools:              tools,
				ChildPolicy:        p.ChildPolicy,
				ChildProfileIDs:    p.ChildProfileIDs,
				DefaultWorktree:    defaultWorktree,
				MaxTurns:           maxTurns,
				BudgetUSD:          budget,
				MaxConcurrentRuns:  maxConc,
				StuckAfterMinutes:  stuckAfter,
				TargetLeadCount:    targetLeadCount,
				TrainsOnData:       trainsOnData,
				Brief:              brief,
				FastTools:          fastTools,
				CodeMode:           codeMode,
			}
			if p.ExpectedUpdatedAt != nil {
				return profReg.UpdateIf(next, *p.ExpectedUpdatedAt)
			}
			return profReg.Update(next)
		}()
		if err != nil {
			if errors.Is(err, store.ErrAgentProfileChanged) {
				return nil, &rpcCodeError{code: codeConflict, msg: "profile.update: the profile was changed since it was read", err: err}
			}
			return nil, ownedRPCErr("profile.update", err)
		}
		return profileResult{AgentProfile: updated, LimitsNotEnforced: profileLimitsNotEnforced(updated)}, nil
	}
}

// nonZeroPtr maps an explicit 0 (a client clearing the value) onto nil
// (unset); any other value passes through.
func nonZeroPtr(p *int64) *int64 {
	if *p == 0 {
		return nil
	}
	return p
}

// nonZeroFloatPtr is nonZeroPtr for a float (0 = clear).
func nonZeroFloatPtr(p *float64) *float64 {
	if *p == 0 {
		return nil
	}
	return p
}

// handleProfileDelete permanently removes the agent profile with the given
// id. Nothing else references an agent_profiles row, so there is no
// deleteSummaryResult-shaped body to return -- an empty object confirms
// success.
func handleProfileDelete(profReg *profiles.Registry) handlerFunc {
	return func(_ context.Context, _ *requestContext, raw json.RawMessage) (any, error) {
		var p struct {
			ID int64 `json:"id"`
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, fmt.Errorf("profile.delete: invalid params: %w", err)
		}
		if err := profReg.Delete(p.ID); err != nil {
			return nil, ownedRPCErr("profile.delete", err)
		}
		return struct{}{}, nil
	}
}

// derefStr returns *p, or "" for nil -- the omitempty form of an unknown
// optional string on the wire.
func derefStr(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// publicAttachments decodes a stored attachment set into its wire metadata
// (never bytes, never the on-disk file name); nil when there is none or the
// stored value is unreadable.
func publicAttachments(raw string) []attach.Item {
	set, err := attach.DecodeSet(raw)
	if err != nil || len(set.Items) == 0 {
		return nil
	}
	return set.Public()
}

// runStartOptions is startOptions plus run.start's optional notifyOnFinish.
func runStartOptions(model string, set attach.Set, reg *runs.Registry, notify *bool) []runs.StartOption {
	opts := startOptions(model, set, reg)
	if notify != nil {
		opts = append(opts, runs.WithNotifyOnFinish(*notify))
	}
	return opts
}

// withFallbackAction is the run's derived next action, rebuilt to offer the
// launching profile's fallback when there is one (the runs layer does not know
// it). Only a plan limit with a fallback changes.
func withFallbackAction(status runs.RunStatus, fallbackID int64) *failure.Action {
	if fallbackID == 0 || !failure.IsPlanLimit(status.FailureKind) {
		return status.FailureAction
	}
	return failure.NextAction(status.FailureKind, failure.ActionContext{
		Provider: string(status.Provider), Model: status.Model, Window: status.FailureWindow,
		ResetAt: status.FailureResetAt, FallbackProfileID: fallbackID, Now: time.Now(),
	})
}

// ResponseCapBytes bounds one diff or run-log response (issue #1374; the
// Human decided 8 MB). A larger result is cut and flagged truncated.
const ResponseCapBytes = 8 << 20

// capText cuts s to at most max bytes on a UTF-8 boundary and reports
// whether it cut.
func capText(s string, max int) (string, bool) {
	if len(s) <= max {
		return s, false
	}
	return capUTF8Reveal(s, max), true
}

// capLogEvents keeps the newest events whose approximate size (their
// variable-length fields) fits max, dropping the oldest, and reports whether
// it dropped any.
func capLogEvents(events []runLogEvent, max int) ([]runLogEvent, bool) {
	size := func(e runLogEvent) int {
		return 64 + len(e.Text) + len(e.Summary) + len(e.Input) + len(e.Result) + len(e.Title)
	}
	total := 0
	for i := len(events) - 1; i >= 0; i-- {
		total += size(events[i])
		if total > max {
			return events[i+1:], true
		}
	}
	return events, false
}
