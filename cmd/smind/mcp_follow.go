package main

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spacingmind/smind/internal/wsclient"
)

// task_follow / task_unfollow (#1276, E7 of Discussion #1229): explicit follows.
// A follow makes your own task hear about a target task's finished runs without
// sending to it. The daemon fills the follower from your run identity; it
// refuses to follow as another task.

// taskFollowInput is task_follow's argument shape (wrapping task.follow).
type taskFollowInput struct {
	TargetTaskID   int64  `json:"targetTaskId" jsonschema:"id of the task to follow"`
	Kinds          string `json:"kinds,omitempty" jsonschema:"what to hear about, comma-separated: run (any finished run, the default), failure (a failed run), handoff (a run that submitted a handoff)"`
	FollowUntil    string `json:"followUntil,omitempty" jsonschema:"optional RFC3339 time after which the follow ends"`
	FollowerChatID int64  `json:"followerChatId,omitempty" jsonschema:"optional chat of your task that receives the notice; default: your task's live chat"`
}

// taskFollowOutput is task_follow's structured output: the created follow, or
// the reason it was suppressed (an archived side creates nothing).
type taskFollowOutput struct {
	Follow     map[string]any `json:"follow,omitempty"`
	Suppressed string         `json:"suppressed,omitempty"`
}

func mcpTaskFollow(client *wsclient.Client) mcp.ToolHandlerFor[taskFollowInput, taskFollowOutput] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in taskFollowInput) (*mcp.CallToolResult, taskFollowOutput, error) {
		params := map[string]any{"targetTaskId": in.TargetTaskID}
		if in.Kinds != "" {
			params["kinds"] = in.Kinds
		}
		if in.FollowUntil != "" {
			params["followUntil"] = in.FollowUntil
		}
		if in.FollowerChatID != 0 {
			params["followerChatId"] = in.FollowerChatID
		}
		var out taskFollowOutput
		if err := callWS(ctx, client, "task_follow", "task.follow", params, &out); err != nil {
			return nil, taskFollowOutput{}, err
		}
		return nil, out, nil
	}
}

// taskUnfollowInput is task_unfollow's argument shape (wrapping
// task.unfollow): one follow id, or every follow of yours on a target.
type taskUnfollowInput struct {
	FollowID     int64 `json:"followId,omitempty" jsonschema:"id of the follow to cancel (returned by task_follow)"`
	TargetTaskID int64 `json:"targetTaskId,omitempty" jsonschema:"instead of followId: cancel every follow of yours on this task"`
}

// taskUnfollowOutput is task_unfollow's structured output: how many follows
// were live and are now cancelled.
type taskUnfollowOutput struct {
	Cancelled int64 `json:"cancelled"`
}

func mcpTaskUnfollow(client *wsclient.Client) mcp.ToolHandlerFor[taskUnfollowInput, taskUnfollowOutput] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in taskUnfollowInput) (*mcp.CallToolResult, taskUnfollowOutput, error) {
		params := map[string]any{}
		if in.FollowID != 0 {
			params["followId"] = in.FollowID
		}
		if in.TargetTaskID != 0 {
			params["targetTaskId"] = in.TargetTaskID
		}
		var out taskUnfollowOutput
		if err := callWS(ctx, client, "task_unfollow", "task.unfollow", params, &out); err != nil {
			return nil, taskUnfollowOutput{}, err
		}
		return nil, out, nil
	}
}
