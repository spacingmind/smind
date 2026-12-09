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
	mcp.AddTool(srv, &mcp.Tool{Name: "task_new", Description: "Create a task in a workspace. Returns {task:{id,worktreePath,branch,...}} (or host create: {task,host,globalId,taskId,runId,branch,idempotencyKey,replayed,note}). Pick at most one of baseRef/branch/prNumber for start point; worktree='none' for no-git scratch task."}, mcpTaskNew(client))
	mcp.AddTool(srv, &mcp.Tool{Name: "task_list", Description: "List tasks in a workspace. Keys: tasks[{id,title,status,branch,worktreePath,...}], nextCursor, host."}, mcpTaskList(client))
	mcp.AddTool(srv, &mcp.Tool{Name: "chat_list", Description: "List a task's chats. Keys: chats[{id,title,archived,...}]."}, mcpChatList(client))
	mcp.AddTool(srv, &mcp.Tool{Name: "chat_new", Description: "Create a chat under a task. Its first run gets a bounded task handoff seed by default; noSeed opts out. Keys: chat{id,title,...}."}, mcpChatNew(client))
	mcp.AddTool(srv, &mcp.Tool{Name: "task_send", Description: "Start a run (returns {runId} immediately). Keys: runId, chatId, queued, queueId, position, host. Optional: profileId, model, permissionMode (no auto-approving modes), prompt or promptFile, brief. With host: starts remote run."}, mcpTaskSend(client))
	mcp.AddTool(srv, &mcp.Tool{Name: "task_archive", Description: "Archive a finished task (checkpoints uncommitted changes onto its branch, removes worktree dir). Refuses while a run is active. Keys: task{id,...}."}, mcpTaskArchive(client))
	mcp.AddTool(srv, &mcp.Tool{Name: "pr_watch", Description: "Watch your own task's PR."}, mcpPRWatch(client))
	mcp.AddTool(srv, &mcp.Tool{Name: "task_follow", Description: "Follow a task: hear about its finished runs on your own chat without sending to it. Keys: follow{id,targetTaskId,kinds,state,followUntil}, suppressed. Optional kinds (run|failure|handoff) and followUntil (RFC3339)."}, mcpTaskFollow(client))
	mcp.AddTool(srv, &mcp.Tool{Name: "task_unfollow", Description: "Cancel a follow: by followId, or every follow of yours on targetTaskId. Keys: cancelled."}, mcpTaskUnfollow(client))
	mcp.AddTool(srv, &mcp.Tool{Name: "tree_post", Description: "Post to tree channel."}, mcpTreePost(client))
	mcp.AddTool(srv, &mcp.Tool{Name: "tree_read", Description: "Read tree channel."}, mcpTreeRead(client))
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
	Profile      string `json:"profile,omitempty" jsonschema:"set to 'auto' with seatClass (lead, peer, validator) to pick the eligible child profile with the most cached quota headroom"`
	SeatClass    string `json:"seatClass,omitempty" jsonschema:"seat class for profile: 'auto' (lead, peer, or validator)"`
	// BaseRef/Branch/PRNumber are mutually exclusive ref modes; the
	// jsonschema descriptions state the exclusion so the model sees it.
	BaseRef  string `json:"baseRef,omitempty" jsonschema:"optional git ref (e.g. origin/develop) to branch the new task branch from at that ref's commit; mutually exclusive with branch and prNumber"`
	Branch   string `json:"branch,omitempty" jsonschema:"optional name of an EXISTING branch (local, or origin/<name>) to check out into the new worktree without creating a new branch; mutually exclusive with baseRef and prNumber"`
	PRNum    *int64 `json:"prNumber,omitempty" jsonschema:"optional GitHub pull request number to build the task from (GitHub-hosted origin only); mutually exclusive with baseRef and branch"`
	Worktree string `json:"worktree,omitempty" jsonschema:"optional worktree mode: 'git' (default) creates a git worktree/branch, 'none' creates no branch/worktree and runs in a per-task scratch folder (for coordination/review/automation tasks); mutually exclusive with baseRef, branch, prNumber"`
	// Host fields: a remote task_new creates the task AND starts its first run.
	Host           any    `json:"host,omitempty" jsonschema:"optional peer host alias/id or {labels,any} selector (hop limit 1); see instructions. Omit for local."`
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
	// Quota headroom and auto-pick result (#1430).
	Headroom       string `json:"headroom,omitempty"`
	ProfileID      int64  `json:"profileId,omitempty"`
	ProfileName    string `json:"profileName,omitempty"`
	AutoPickReason string `json:"autoPickReason,omitempty"`
}

// mcpTaskNew wraps task.create: {workspaceId, title, spaceId?} -> the
// created task.
func mcpTaskNew(client *wsclient.Client) mcp.ToolHandlerFor[taskNewInput, taskNewOutput] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in taskNewInput) (*mcp.CallToolResult, taskNewOutput, error) {
		if mcpHostSet(in.Host) {
			if in.Worktree != "" || in.ProfileID != 0 || in.Profile != "" || in.SeatClass != "" {
				return nil, taskNewOutput{}, fmt.Errorf("task_new: worktree, profileId, profile and seatClass are supported for local task creation only")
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
		if in.Profile != "" {
			params["profile"] = in.Profile
		}
		if in.SeatClass != "" {
			params["seatClass"] = in.SeatClass
		}
		if in.Worktree != "" {
			params["worktree"] = in.Worktree
		}
		var task map[string]any
		if err := callWS(ctx, client, "task_new", "task.create", params, &task); err != nil {
			return nil, taskNewOutput{}, err
		}
		out := taskNewOutput{Task: task}
		if h, ok := task["headroom"].(string); ok {
			out.Headroom = h
		}
		if pid, ok := task["profileId"].(float64); ok && pid > 0 {
			out.ProfileID = int64(pid)
		}
		if pname, ok := task["profileName"].(string); ok {
			out.ProfileName = pname
		}
		if reason, ok := task["autoPickReason"].(string); ok {
			out.AutoPickReason = reason
		}
		return nil, out, nil
	}
}

// taskListInput is task_list's argument shape (wrapping task.list).
type taskListInput struct {
	WorkspaceID  int64  `json:"workspaceId" jsonschema:"id of the workspace whose tasks to list"`
	ParentTaskID *int64 `json:"parentTaskId,omitempty" jsonschema:"optional: list only the direct children of this task id, instead of every task in the workspace"`
	Host         any    `json:"host,omitempty" jsonschema:"optional peer host alias/id or {labels,any} selector (hop limit 1); see instructions. Omit for local."`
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
	NoSeed bool   `json:"noSeed,omitempty" jsonschema:"skip the default first-run task handoff seed"`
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
			"taskId": in.TaskID, "title": in.Title, "noSeed": in.NoSeed,
		}, &chat); err != nil {
			return nil, chatNewOutput{}, err
		}
		return nil, chatNewOutput{Chat: chat}, nil
	}
}
