package main

import (
	"context"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spacingmind/smind/internal/wsclient"
)

// registerMCPTools wires ADR-0017's read-only/simple tool set onto srv.
// Each tool is one wsapi round trip over the same client the CLI uses;
// the wire-shape structs below follow cmd/smind's existing convention of
// mirroring internal/wsapi's unexported result types field for field (see
// task.go's doc comment) -- the JSON wire contract is the interface, not
// a shared Go struct.
//
// No task_approve/task_deny here, by design (ADR-0017 resolved decision
// 1): an orchestrating agent must never resolve a sub-agent's permission
// request. task_send/task_wait/task_stop (steps 3-5 of the plan) land in
// later tasks.
func registerMCPTools(srv *mcp.Server, client *wsclient.Client) {
	mcp.AddTool(srv, &mcp.Tool{Name: "task_new", Description: "Create a new sMind task (agent workspace) in a workspace. Returns the created task with its id, worktree path, and branch. The task's starting point is chosen with exactly ONE optional argument among baseRef (new branch at that ref's commit, e.g. origin/develop; the daemon best-effort fetches the remote branch first and falls back to the stale tracking ref), branch (check out an EXISTING local or origin-tracking branch into the worktree, no new branch; a later archive checkpoints onto that same branch), or prNumber (GitHub-hosted origin only: fetch refs/pull/<n>/head and branch smind/pr-<n>-<slug> from it). Supplying more than one is an error; omitting all three branches off the workspace checkout's current HEAD. Set worktree='none' for a no-git-worktree task that runs in its own scratch folder (no branch/worktree; git-only actions refused)."}, mcpTaskNew(client))
	mcp.AddTool(srv, &mcp.Tool{Name: "task_list", Description: "List a workspace's sMind tasks (id, title, status, branch)."}, mcpTaskList(client))
	mcp.AddTool(srv, &mcp.Tool{Name: "chat_list", Description: "List a task's chats (conversation threads)."}, mcpChatList(client))
	mcp.AddTool(srv, &mcp.Tool{Name: "chat_new", Description: "Create a new chat (conversation thread) under a task."}, mcpChatNew(client))
	mcp.AddTool(srv, &mcp.Tool{Name: "task_send", Description: "Send a prompt to a task, starting a run. Returns {runId} immediately -- never blocks on the run; follow up with task_wait/task_status/task_logs. Optional provider-native permission settings (permissionMode/autoAccept) may not name an auto-approving configuration (bypass modes, autoAccept) -- an orchestrating agent cannot pick those itself; pass profileId to use a human-authored profile's settings instead. Optional model picks the run's model: any catalog id of the chosen provider (see the provider.list models), omitted for the provider's default; a profile's model applies unless you pass one."}, mcpTaskSend(client))
	mcp.AddTool(srv, &mcp.Tool{Name: "task_archive", Description: "Archive a finished task. Commits everything uncommitted as a checkpoint commit onto the task's checked-out branch (for a task created from an existing branch that is the user's own branch) and removes the worktree directory; ignored files (.env, node_modules) are NOT preserved. Refuses while the task has a running or queued run -- stop it with task_stop first. A checkpoint failure aborts and keeps the worktree intact. Never deletes the branch (only the user's archive dialog can), so the work stays restorable."}, mcpTaskArchive(client))
	registerMCPRunTools(srv, client)
	registerMCPTreeTools(srv, client)
	registerMCPDiscoveryTools(srv, client)
	registerMCPLiveTools(srv, client)
	registerMCPReviewTools(srv, client)
	registerMCPAccountUsageTool(srv, client)
	registerMCPValidationTools(srv, client)
	registerMCPHostTools(srv, client)
	registerMCPHandoffTools(srv, client)
}

// callWS is the one wsapi invocation every tool handler funnels through:
// it carries the tool's own error text back so an MCP caller sees
// "task_list: <daemon rejection>" rather than an unlabeled string.
func callWS(ctx context.Context, client *wsclient.Client, tool, method string, params, out any) error {
	if err := client.Call(ctx, method, params, out); err != nil {
		if prefix := folderBusyPrefix(err); prefix != "" {
			return fmt.Errorf("%s: %s%w", tool, prefix, err)
		}
		return fmt.Errorf("%s: %w", tool, err)
	}
	return nil
}

// taskNewInput is task_new's argument shape (wrapping task.create).
type taskNewInput struct {
	WorkspaceID  int64  `json:"workspaceId" jsonschema:"id of the workspace the task is created in"`
	SpaceID      *int64 `json:"spaceId,omitempty" jsonschema:"optional space id within the workspace to group the task under"`
	ParentTaskID *int64 `json:"parentTaskId,omitempty" jsonschema:"optional id of an existing task in the same workspace to make this task a child of"`
	Title        string `json:"title" jsonschema:"title for the new task"`
	ProfileID    int64  `json:"profileId,omitempty" jsonschema:"optional profile whose defaultWorktree selects task isolation; explicit worktree overrides it; does not start a run"`
	// BaseRef/Branch/PRNumber are mutually exclusive ref modes; the
	// jsonschema descriptions state the exclusion so the model sees it.
	BaseRef  string `json:"baseRef,omitempty" jsonschema:"optional git ref (e.g. origin/develop) to branch the new task branch from at that ref's commit; mutually exclusive with branch and prNumber"`
	Branch   string `json:"branch,omitempty" jsonschema:"optional name of an EXISTING branch (local, or origin/<name>) to check out into the new worktree without creating a new branch; mutually exclusive with baseRef and prNumber"`
	PRNum    *int64 `json:"prNumber,omitempty" jsonschema:"optional GitHub pull request number to build the task from (GitHub-hosted origin only); mutually exclusive with baseRef and branch"`
	Worktree string `json:"worktree,omitempty" jsonschema:"optional worktree mode: 'git' (default) creates a git worktree/branch, 'none' creates no branch/worktree and runs in a per-task scratch folder (for coordination/review/automation tasks); mutually exclusive with baseRef, branch, prNumber"`
	// Host fields: a remote task_new creates the task AND starts its first run.
	Host           any    `json:"host,omitempty" jsonschema:"optional connected host: an alias or id string (see list_hosts), OR a label selector {'labels':{'os':'windows'},'any':false}: it must match exactly one enabled, connected host (zero or several matches are an error naming the candidates) unless any is true, which picks the host with the fewest live remote agents (ties by alias). There is no automatic retry on another host. Act on that host instead of this daemon. Direct only (hop limit 1): a task created by a peer cannot use it. Omit for this daemon. With host, workspaceId is the REMOTE workspace id (workspace_list with host) and provider, model and prompt are required"`
	Provider       string `json:"provider,omitempty" jsonschema:"only with host: provider id for the first run (required with host)"`
	Model          string `json:"model,omitempty" jsonschema:"only with host: model id for the first run (required with host)"`
	Prompt         string `json:"prompt,omitempty" jsonschema:"only with host: the first prompt (required with host)"`
	IdempotencyKey string `json:"idempotencyKey,omitempty" jsonschema:"only with host: key from an earlier ambiguous or local_write_failed answer; reuse it to retry without creating twice"`
}

// Output-shape note: the outputs below deliberately wrap daemon results
// in objects ({"task": {...}}, {"tasks": [...]}) rather than passing a
// bare array/object through as structuredContent -- MCP's
// structuredContent is specified as a JSON object, and a bare array
// risks rejection by clients that enforce that. The daemon's own shapes
// (store.Task, store.Chat: bare Go field names) ride along as
// map[string]any -- the wire contract with the daemon is dynamic, and
// json.RawMessage would make the SDK's output-schema validation reject
// an object where it inferred "array or null".

// taskNewOutput is task_new's structured output: the created task. The
// daemon's own store.Task wire shape (bare Go field names) passes through
// as-is under "task".
type taskNewOutput struct {
	Task map[string]any `json:"task"`
	// The rest is set for a host create only; Task then carries just id,
	// globalId and host.
	Host           string `json:"host,omitempty"`
	GlobalID       string `json:"globalId,omitempty"`
	TaskID         int64  `json:"taskId,omitempty"`
	RunID          string `json:"runId,omitempty"`
	Branch         string `json:"branch,omitempty"`
	IdempotencyKey string `json:"idempotencyKey,omitempty"`
	Replayed       bool   `json:"replayed,omitempty"`
	Note           string `json:"note,omitempty"`
}

// mcpTaskNew wraps task.create: {workspaceId, title, spaceId?} -> the
// created task.
func mcpTaskNew(client *wsclient.Client) mcp.ToolHandlerFor[taskNewInput, taskNewOutput] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in taskNewInput) (*mcp.CallToolResult, taskNewOutput, error) {
		if mcpHostSet(in.Host) {
			if in.Worktree != "" || in.ProfileID != 0 {
				return nil, taskNewOutput{}, fmt.Errorf("task_new: worktree and profileId are supported for local task creation only")
			}
			out, err := remoteTaskNew(ctx, client, in)
			return nil, out, err
		}
		params := map[string]any{"workspaceId": in.WorkspaceID, "title": in.Title}
		if in.SpaceID != nil {
			params["spaceId"] = *in.SpaceID
		}
		if in.ParentTaskID != nil {
			params["parentTaskId"] = *in.ParentTaskID
		}
		if in.BaseRef != "" {
			params["baseRef"] = in.BaseRef
		}
		if in.Branch != "" {
			params["branch"] = in.Branch
		}
		if in.PRNum != nil {
			params["prNumber"] = *in.PRNum
		}
		if in.ProfileID != 0 {
			params["profileId"] = in.ProfileID
		}
		if in.Worktree != "" {
			params["worktree"] = in.Worktree
		}
		var task map[string]any
		if err := callWS(ctx, client, "task_new", "task.create", params, &task); err != nil {
			return nil, taskNewOutput{}, err
		}
		return nil, taskNewOutput{Task: task}, nil
	}
}

// taskListInput is task_list's argument shape (wrapping task.list).
type taskListInput struct {
	WorkspaceID  int64  `json:"workspaceId" jsonschema:"id of the workspace whose tasks to list"`
	ParentTaskID *int64 `json:"parentTaskId,omitempty" jsonschema:"optional: list only the direct children of this task id, instead of every task in the workspace"`
	Host         any    `json:"host,omitempty" jsonschema:"optional connected host: an alias or id string (see list_hosts), OR a label selector {'labels':{'os':'windows'},'any':false}: it must match exactly one enabled, connected host (zero or several matches are an error naming the candidates) unless any is true, which picks the host with the fewest live remote agents (ties by alias). There is no automatic retry on another host. Read that host instead of this daemon. Direct reads only (hop limit 1): a task created by a peer cannot use it. Omit for this daemon"`
	Cursor       int64  `json:"cursor,omitempty" jsonschema:"only with host: continue a peer listing from this cursor"`
	Limit        int    `json:"limit,omitempty" jsonschema:"only with host: maximum rows from the peer"`
}

// taskListOutput is task_list's structured output: the workspace's tasks
// under "tasks" (an object, not a bare array -- see the note above
// taskNewOutput), empty rather than null when there are none.
type taskListOutput struct {
	Tasks      []map[string]any `json:"tasks"`
	NextCursor int64            `json:"nextCursor,omitempty"`
	Host       string           `json:"host,omitempty"`
}

// mcpTaskList wraps task.list: {workspaceId} -> the workspace's tasks.
func mcpTaskList(client *wsclient.Client) mcp.ToolHandlerFor[taskListInput, taskListOutput] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in taskListInput) (*mcp.CallToolResult, taskListOutput, error) {
		if mcpHostSet(in.Host) {
			out, err := remoteTaskList(ctx, client, in)
			return nil, out, err
		}
		params := map[string]any{"workspaceId": in.WorkspaceID}
		if in.ParentTaskID != nil {
			params["parentTaskId"] = *in.ParentTaskID
		}
		var tasks []map[string]any
		if err := callWS(ctx, client, "task_list", "task.list", params, &tasks); err != nil {
			return nil, taskListOutput{}, err
		}
		if tasks == nil {
			tasks = []map[string]any{}
		}
		return nil, taskListOutput{Tasks: tasks}, nil
	}
}

// chatListInput is chat_list's argument shape (wrapping chat.list).
type chatListInput struct {
	TaskID          int64 `json:"taskId" jsonschema:"id of the task whose chats to list"`
	IncludeArchived bool  `json:"includeArchived,omitempty" jsonschema:"include archived chats (default: active only)"`
}

// mcpChatList wraps chat.list (ADR-0016): {taskId, includeArchived?} ->
// the task's chats, so an orchestrator can address a specific
// conversation rather than always the task's default chat.
// chatListOutput is chat_list's structured output: the task's chats
// under "chats", empty rather than null when there are none.
type chatListOutput struct {
	Chats []map[string]any `json:"chats"`
}

func mcpChatList(client *wsclient.Client) mcp.ToolHandlerFor[chatListInput, chatListOutput] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in chatListInput) (*mcp.CallToolResult, chatListOutput, error) {
		var chats []map[string]any
		if err := callWS(ctx, client, "chat_list", "chat.list", map[string]any{
			"taskId": in.TaskID, "includeArchived": in.IncludeArchived,
		}, &chats); err != nil {
			return nil, chatListOutput{}, err
		}
		if chats == nil {
			chats = []map[string]any{}
		}
		return nil, chatListOutput{Chats: chats}, nil
	}
}

// chatNewInput is chat_new's argument shape (wrapping chat.create).
type chatNewInput struct {
	TaskID int64  `json:"taskId" jsonschema:"id of the task to create the chat under"`
	Title  string `json:"title,omitempty" jsonschema:"optional title for the new chat"`
}

// mcpChatNew wraps chat.create: {taskId, title?} -> the created chat. An
// omitted title is stored as a genuinely untitled chat, never defaulted
// (see handleChatCreate).
// chatNewOutput is chat_new's structured output: the created chat.
type chatNewOutput struct {
	Chat map[string]any `json:"chat"`
}

func mcpChatNew(client *wsclient.Client) mcp.ToolHandlerFor[chatNewInput, chatNewOutput] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in chatNewInput) (*mcp.CallToolResult, chatNewOutput, error) {
		var chat map[string]any
		if err := callWS(ctx, client, "chat_new", "chat.create", map[string]any{
			"taskId": in.TaskID, "title": in.Title,
		}, &chat); err != nil {
			return nil, chatNewOutput{}, err
		}
		return nil, chatNewOutput{Chat: chat}, nil
	}
}
