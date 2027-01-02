package main

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spacingmind/smind/internal/wsclient"
)

// Schedules and heartbeats (#1776), part of the "automations" tool set. The
// daemon takes workspace, chat, seat and permission mode from the caller's run.

type scheduleCreateInput struct {
	Name         string `json:"name" jsonschema:"unique name: letters, digits, space . _ -"`
	Prompt       string `json:"prompt" jsonschema:"what each run is told"`
	Cron         string `json:"cron,omitempty" jsonschema:"5-field cron in UTC, at least 5 minutes apart"`
	EveryMinutes int    `json:"everyMinutes,omitempty" jsonschema:"interval, instead of cron"`
}

type scheduleUpdateInput struct {
	ID           int64  `json:"id"`
	Name         string `json:"name,omitempty"`
	Prompt       string `json:"prompt,omitempty"`
	Cron         string `json:"cron,omitempty"`
	EveryMinutes int    `json:"everyMinutes,omitempty"`
	Paused       *bool  `json:"paused,omitempty" jsonschema:"true pauses, false resumes your pause"`
}

type scheduleIDInput struct {
	ID int64 `json:"id"`
}

type scheduleListInput struct{}

// scheduleCall forwards the input to one agentSchedule method.
func scheduleCall[In any](client *wsclient.Client, tool, method string, params func(In) any) mcp.ToolHandlerFor[In, map[string]any] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in In) (*mcp.CallToolResult, map[string]any, error) {
		var p any = in
		if params != nil {
			p = params(in)
		}
		out := map[string]any{}
		if err := callWS(ctx, client, tool, method, p, &out); err != nil {
			return nil, nil, err
		}
		return nil, out, nil
	}
}

func addScheduleTools(srv *mcp.Server, client *wsclient.Client) {
	mcp.AddTool(srv, &mcp.Tool{Name: "schedule_create", Description: "Start a new task in your workspace, with your seat and permission mode, on a cron or interval."},
		scheduleCall[scheduleCreateInput](client, "schedule_create", "agentSchedule.create", nil))
	mcp.AddTool(srv, &mcp.Tool{Name: "heartbeat_create", Description: "Send a prompt to this chat on a cron or interval, until your task is archived."},
		scheduleCall(client, "heartbeat_create", "agentSchedule.create", func(in scheduleCreateInput) any {
			return struct {
				scheduleCreateInput
				Heartbeat bool `json:"heartbeat"`
			}{in, true}
		}))
	mcp.AddTool(srv, &mcp.Tool{Name: "schedule_list", Annotations: readOnlyTool, Description: "List the schedules and heartbeats your task tree created."},
		scheduleCall[scheduleListInput](client, "schedule_list", "agentSchedule.list", nil))
	mcp.AddTool(srv, &mcp.Tool{Name: "schedule_update", Description: "Change, pause or resume a schedule or heartbeat."},
		scheduleCall[scheduleUpdateInput](client, "schedule_update", "agentSchedule.update", nil))
	mcp.AddTool(srv, &mcp.Tool{Name: "schedule_delete", Description: "Delete a schedule or heartbeat."},
		scheduleCall[scheduleIDInput](client, "schedule_delete", "agentSchedule.delete", nil))
	mcp.AddTool(srv, &mcp.Tool{Name: "schedule_run", Description: "Run a schedule or heartbeat once, now."},
		scheduleCall[scheduleIDInput](client, "schedule_run", "agentSchedule.run", nil))
	mcp.AddTool(srv, &mcp.Tool{Name: "schedule_logs", Annotations: readOnlyTool, Description: "Show the last 20 firings of a schedule or heartbeat."},
		scheduleCall[scheduleIDInput](client, "schedule_logs", "agentSchedule.logs", nil))
}
