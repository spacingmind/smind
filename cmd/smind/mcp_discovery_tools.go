package main

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spacingmind/smind/internal/providers"
	"github.com/spacingmind/smind/internal/runs"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/wsclient"
)

// registerMCPDiscoveryTools adds PR-A's read-only discovery tools: the
// workspace/task/run/provider/profile listings an orchestrator walks
// before creating anything. Like every other tool here, each is one
// wsapi round trip over the same client the CLI uses, wrapping the
// daemon's result in an object ({"workspaces": [...]}, ...) per the
// output-shape note on taskNewOutput -- never a bare array, and an empty
// list is empty, not null.
func registerMCPDiscoveryTools(srv *mcp.Server, client *wsclient.Client) {
	mcp.AddTool(srv, &mcp.Tool{Name: "workspace_list", Annotations: readOnlyTool, Description: "List workspaces. Keys: workspaces[{id,title,path}], host."}, mcpWorkspaceList(client))
	mcp.AddTool(srv, &mcp.Tool{Name: "task_get", Annotations: readOnlyTool, Description: "Get one task by id. Keys: task{id,title,status,branch,worktreePath,parentTaskId,budgetUsd/budgetSpentUsd/budgetRemainingUsd/overBudget (root budget),...}."}, mcpTaskGet(client))
	mcp.AddTool(srv, &mcp.Tool{Name: "run_list", Annotations: readOnlyTool, Description: "List runs newest-first (capped). Params: taskId, chatId, status, limit, fields. Keys: runs[{id,taskId,chatId,status,stopReason,err,failureKind,window,resetAt,action,...}]."}, mcpRunList(client))
	mcp.AddTool(srv, &mcp.Tool{Name: "model_suggest", Description: "Rank quick/default/deep models. Free endpoints may retain prompts.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}}, mcpModelSuggest(client))
	mcp.AddTool(srv, &mcp.Tool{Name: "provider_list", Annotations: readOnlyTool, Description: "List providers, modes, models and gates."}, mcpProviderList(client))
	mcp.AddTool(srv, &mcp.Tool{Name: "profile_list", Annotations: readOnlyTool, Description: "List human-authored profiles and availability."}, mcpProfileList(client))
}

// workspaceListOutput is workspace_list's structured output: every
// workspace under "workspaces", empty rather than null when none.
type workspaceListOutput struct {
	Workspaces []map[string]any `json:"workspaces"`
	Host       string           `json:"host,omitempty"`
}

// workspaceListInput is workspace_list's argument shape: only the optional host.
type workspaceListInput struct {
	Host any `json:"host,omitempty" jsonschema:"optional peer host alias/id or {labels,any} selector (hop limit 1); see instructions. Omit for local."`
}

// mcpWorkspaceList wraps workspace.list (no params): every workspace the
// daemon knows, id/title/path riding the store.Workspace wire shape.
func mcpWorkspaceList(client *wsclient.Client) mcp.ToolHandlerFor[workspaceListInput, workspaceListOutput] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in workspaceListInput) (*mcp.CallToolResult, workspaceListOutput, error) {
		if mcpHostSet(in.Host) {
			out, err := remoteWorkspaceList(ctx, client, in.Host)
			return nil, out, err
		}
		var workspaces []map[string]any
		if err := callWS(ctx, client, "workspace_list", "workspace.list", nil, &workspaces); err != nil {
			return nil, workspaceListOutput{}, err
		}
		if workspaces == nil {
			workspaces = []map[string]any{}
		}
		return nil, workspaceListOutput{Workspaces: workspaces}, nil
	}
}

// taskGetInput is task_get's argument shape (wrapping task.get).
type taskGetInput struct {
	ID   int64 `json:"id" jsonschema:"id of the task to fetch"`
	Host any   `json:"host,omitempty" jsonschema:"optional peer host alias/id or {labels,any} selector (hop limit 1); see instructions. Omit for local."`
}

// taskGetOutput is task_get's structured output: the task under "task"
// (id, title, status, branch, worktreePath, parentTaskId -- the
// store.Task wire shape).
type taskGetOutput struct {
	Task map[string]any `json:"task"`
}

// mcpTaskGet wraps task.get: {id} -> the task. An unknown id surfaces as
// the daemon's own "not found" rejection via callWS, so the orchestrator
// sees a clear tool error rather than an empty success.
func mcpTaskGet(client *wsclient.Client) mcp.ToolHandlerFor[taskGetInput, taskGetOutput] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in taskGetInput) (*mcp.CallToolResult, taskGetOutput, error) {
		if mcpHostSet(in.Host) {
			out, err := remoteTaskGet(ctx, client, in)
			return nil, out, err
		}
		var task map[string]any
		if err := callWS(ctx, client, "task_get", "task.get", map[string]any{"id": in.ID}, &task); err != nil {
			return nil, taskGetOutput{}, err
		}
		if budget, ok := task["budgetUsd"].(float64); ok {
			spent, _ := task["budgetSpentUsd"].(float64)
			task["budgetRemainingUsd"] = budgetRemaining(budget, spent)
		}
		return nil, taskGetOutput{Task: task}, nil
	}
}

// runListInput is run_list's argument shape (wrapping run.list): all
// filters optional -- none set means every run, newest first.

// mcpRunListCap bounds run_list's result client-side: the daemon's
// filtered run.list path already caps at 200, but the unfiltered path
// (no taskId/status) is the registry's full retention set -- truncate
// here to the newest mcpRunListCap so the tool's bound holds either way.
const mcpRunListCap = 200

// capRuns empties nil into an empty list (never null) and truncates to
// the newest mcpRunListCap entries; runs must already be newest first
// (index 0 is the newest), which every run.list path guarantees, so the
// cap drops from the tail -- the oldest -- end.
func capRuns(runs []map[string]any) []map[string]any {
	return capRunsLimit(runs, mcpRunListCap)
}

func capRunsLimit(runs []map[string]any, limit int) []map[string]any {
	if runs == nil {
		return []map[string]any{}
	}
	if limit <= 0 || limit > mcpRunListCap {
		limit = mcpRunListCap
	}
	if len(runs) > limit {
		runs = runs[:limit]
	}
	for _, row := range runs {
		addFailureFields(row)
	}
	return runs
}

func pickRunFields(runs []map[string]any, fields []string) []map[string]any {
	if len(fields) == 0 {
		return runs
	}
	allow := make(map[string]bool, len(fields))
	for _, f := range fields {
		if f != "" {
			allow[f] = true
		}
	}
	out := make([]map[string]any, 0, len(runs))
	for _, row := range runs {
		m := make(map[string]any, len(allow))
		for k, v := range row {
			if allow[k] {
				m[k] = v
			}
		}
		out = append(out, m)
	}
	return out
}

type runListInput struct {
	TaskID *int64   `json:"taskId,omitempty" jsonschema:"optional: restrict to one task's runs, across all of its chats"`
	ChatID *int64   `json:"chatId,omitempty" jsonschema:"optional: restrict to one chat's runs"`
	Status string   `json:"status,omitempty" jsonschema:"optional: restrict to runs in exactly this status (running, done, error, stopped)"`
	Limit  int      `json:"limit,omitempty" jsonschema:"max runs to return (default 200, max 200)"`
	Fields []string `json:"fields,omitempty" jsonschema:"optional allowlist of run fields to keep (e.g. id,taskId,status,stopReason,err,failureKind)"`
}

// runListOutput is run_list's structured output: the runs under "runs",
// empty rather than null when none match.
type runListOutput struct {
	Runs []map[string]any `json:"runs"`
}

// mcpRunList wraps run.list: {taskId?, chatId?, status?} -> runs, newest
// first (the daemon caps the filtered listing at 200). Recovering a lost
// run id after task_send is this tool's main job: run_list {taskId} then
// read the newest run's id.
func mcpRunList(client *wsclient.Client) mcp.ToolHandlerFor[runListInput, runListOutput] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in runListInput) (*mcp.CallToolResult, runListOutput, error) {
		params := map[string]any{}
		if in.TaskID != nil {
			params["taskId"] = *in.TaskID
		}
		if in.ChatID != nil {
			params["chatId"] = *in.ChatID
		}
		if in.Status != "" {
			params["status"] = in.Status
		}
		var runs []map[string]any
		if err := callWS(ctx, client, "run_list", "run.list", params, &runs); err != nil {
			return nil, runListOutput{}, err
		}
		runs = capRunsLimit(runs, in.Limit)
		runs = pickRunFields(runs, in.Fields)
		return nil, runListOutput{Runs: runs}, nil
	}
}

// providerListOutput is provider_list's structured output: the
// providers under "providers", each carrying its own modes (with
// autoApproves per mode) and defaultMode -- the providerInfo wire shape.
// Entries are passed through as-is, so a provider.list entry's
// cooldownUntil (ADR-0041 F1: RFC 3339 UTC, present only while the provider
// is rate limited) reaches the agent unchanged.
type providerListOutput struct {
	Providers []map[string]any `json:"providers"`
}

type providerListInput struct {
	IncludeInactive bool `json:"includeInactive,omitempty" jsonschema:"include installed inactive plugin providers with their state and action"`
}

// mcpProviderList wraps provider.list: every supported
// provider with its permission-mode catalog. The mode entries'
// autoApproves flags exist so an orchestrator can *avoid* those modes
// (ADR-0019 decision 6): selecting one requires a human-authored profile.
func mcpProviderList(client *wsclient.Client) mcp.ToolHandlerFor[providerListInput, providerListOutput] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in providerListInput) (*mcp.CallToolResult, providerListOutput, error) {
		var result struct {
			Providers []map[string]any `json:"providers"`
		}
		var params any
		if in.IncludeInactive {
			params = map[string]any{"includeInactive": true}
		}
		if err := callWS(ctx, client, "provider_list", "provider.list", params, &result); err != nil {
			return nil, providerListOutput{}, err
		}
		if result.Providers == nil {
			result.Providers = []map[string]any{}
		}
		return nil, providerListOutput{Providers: result.Providers}, nil
	}
}

// profileListOutput is profile_list's structured output: the
// human-authored profiles under "profiles", empty rather than null.
type profileListOutput struct {
	Profiles []map[string]any `json:"profiles"`
}

// mcpProfileList wraps profile.list (no params): every agent profile
// (id, name, provider, permissionMode, autoAccept, thinkingLevel,
// notes). The notes field is the human's own guidance for when the
// profile applies -- an orchestrator choosing between profiles should
// read it.
func mcpProfileList(client *wsclient.Client) mcp.ToolHandlerFor[struct{}, profileListOutput] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, profileListOutput, error) {
		var raw json.RawMessage
		if err := callWS(ctx, client, "profile_list", "profile.list", nil, &raw); err != nil {
			return nil, profileListOutput{}, err
		}
		var profiles []map[string]any
		var typed []store.AgentProfile
		if err := json.Unmarshal(raw, &profiles); err != nil {
			return nil, profileListOutput{}, fmt.Errorf("profile_list: decode: %w", err)
		}
		if err := json.Unmarshal(raw, &typed); err != nil {
			return nil, profileListOutput{}, fmt.Errorf("profile_list: decode: %w", err)
		}
		if profiles == nil {
			profiles = []map[string]any{}
		}
		for i, p := range profiles {
			addProfileFailoverFields(p)
			addProfileContractFields(p, typed[i])
			addProfileLimitFields(p, typed[i])
		}
		return nil, profileListOutput{Profiles: profiles}, nil
	}
}

// addFailureFields adds the camelCase failureKind, window and resetAt keys
// (ADR-0041) to a run.list row that carries a typed failure; resetAt is
// RFC 3339 UTC and absent when the reset time is unknown. Rows without a
// failure are left untouched.
func addFailureFields(row map[string]any) {
	kind, _ := row["FailureKind"].(string)
	if kind == "" {
		return
	}
	row["failureKind"] = kind
	if a, ok := row["FailureAction"]; ok && a != nil {
		row["action"] = a
	}
	if w, _ := row["FailureWindow"].(string); w != "" {
		row["window"] = w
	}
	if s, _ := row["FailureResetAt"].(string); s != "" {
		if ts, err := time.Parse(time.RFC3339Nano, s); err == nil {
			row["resetAt"] = ts.UTC().Format(time.RFC3339)
		}
	}
	if inferred, _ := row["FailureResetInferred"].(bool); inferred {
		row["resetInferred"] = true
	}
}

// addProfileContractFields adds the camelCase ADR-0041 seat-contract keys
// to one decoded profile: orchestrationTools (omitted when unmanaged), role,
// childPolicy, childProfileIds and skills (omitted when empty). The
// instructions text is never returned -- role text can be long and is for the
// run, not for browsing -- so the Go-named Instructions key is removed and
// hasInstructions reports whether there is any.
func addProfileContractFields(p map[string]any, t store.AgentProfile) {
	if t.OrchestrationTools != nil {
		p["orchestrationTools"] = *t.OrchestrationTools
	}
	p["role"] = profileRole(t)
	p["childPolicy"] = t.ChildPolicy
	ids := t.ChildProfileIDs
	if ids == nil {
		ids = []int64{}
	}
	p["childProfileIds"] = ids
	if len(t.Skills) > 0 {
		p["skills"] = t.Skills
	}
	delete(p, "Instructions")
	if t.Instructions != "" {
		p["hasInstructions"] = true
	}
}

// addProfileFailoverFields adds the camelCase onRateLimit /
// fallbackProfileId keys (ADR-0041 F2) to one decoded profile, omitting
// them when the policy is "none" / there is no fallback. The profile's
// Go-named keys (OnRateLimit, FallbackProfileID) are left as they are.
func addProfileFailoverFields(p map[string]any) {
	if v, ok := p["OnRateLimit"].(string); ok && v != "" && v != "none" {
		p["onRateLimit"] = v
	}
	// questions (ADR-0055): shown unless it is the default "ask".
	if v, ok := p["Questions"].(string); ok && v != "" && v != "ask" {
		p["questions"] = v
	}
	if v, ok := p["FallbackProfileID"]; ok && v != nil {
		p["fallbackProfileId"] = v
	}
}

// addProfileLimitFields surfaces the per-profile limits (#1068,
// ADR-0027 R5) in their camelCase wire names, with the honest
// limitsNotEnforced list (a cap the provider cannot enforce is reported,
// never faked). The profile's Go-named keys (MaxTurns, BudgetUSD,
// MaxConcurrentRuns, LimitsNotEnforced) are removed in favour of these.
func addProfileLimitFields(p map[string]any, t store.AgentProfile) {
	if t.MaxTurns != nil {
		p["maxTurns"] = *t.MaxTurns
	}
	if t.BudgetUSD != nil {
		p["budgetUsd"] = *t.BudgetUSD
	}
	if t.MaxConcurrentRuns != nil {
		p["maxConcurrentRuns"] = *t.MaxConcurrentRuns
	}
	if notEnforced := notEnforcedLimitsFor(t); len(notEnforced) > 0 {
		p["limitsNotEnforced"] = notEnforced
	}
	delete(p, "MaxTurns")
	delete(p, "BudgetUSD")
	delete(p, "MaxConcurrentRuns")
	delete(p, "LimitsNotEnforced")
}

// notEnforcedLimitsFor names a profile's limits its provider cannot
// enforce (#1068): codex-native has neither a per-run turn flag nor a
// cost report, so both caps are reported, never faked.
func notEnforcedLimitsFor(t store.AgentProfile) []string {
	spec, ok := providers.Default().Get(t.Provider)
	if !ok || spec.Runner != providers.RunnerCodex {
		return nil
	}
	var out []string
	if t.MaxTurns != nil {
		out = append(out, "max_turns")
	}
	if t.BudgetUSD != nil {
		out = append(out, "budget_usd")
	}
	return out
}

// Keep the typed response as structured content without advertising its
// entire nested schema in every agent's tools/list.
func mcpModelSuggest(client *wsclient.Client) mcp.ToolHandlerFor[runs.ModelSuggestParams, any] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in runs.ModelSuggestParams) (*mcp.CallToolResult, any, error) {
		var out runs.ModelSuggestions
		err := callWS(ctx, client, "model_suggest", "model.suggest", in, &out)
		return nil, out, err
	}
}
