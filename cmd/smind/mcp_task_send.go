package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spacingmind/smind/internal/taskrunner"
	"github.com/spacingmind/smind/internal/wsclient"

	"github.com/spacingmind/smind/internal/realpath"
)

// task_send, ADR-0017's one write tool: a non-blocking wrapper over the
// same run.start RPC `smind task send` uses (params shape identical, bar
// the streaming half the CLI bolts on afterward), returning {runId}
// immediately for the orchestrator to feed into task_wait/task_logs.
//
// It also carries ADR-0019 decision 6's guard (carried over from
// (removed 2026-12-09, see git history) AC11/S17): an
// orchestrating agent may not pick an auto-approving permission
// configuration itself. Caller-supplied permissionMode/autoAccept values
// are checked with taskrunner.ModeAutoApproves against the provider.list
// catalog and rejected when they auto-approve; the same settings are
// allowed when they come from the human-authored agent profile named by
// profileId (and mixing profileId with explicit caller values is always
// rejected -- explicit values are never trusted).

// taskSendInput is task_send's argument shape. Provider is optional only
// when it can be inferred -- from the profile named by profileId, or from
// an already provider-bound chatId -- mirroring how run.start binds a
// provider to a chat on first prompt.
type taskSendInput struct {
	TaskID         int64  `json:"taskId" jsonschema:"id of the task to send the prompt to"`
	Prompt         string `json:"prompt,omitempty" jsonschema:"the prompt to send; use this or promptFile"`
	PromptFile     string `json:"promptFile,omitempty" jsonschema:"instead of prompt: regular file (max 64 KiB) path relative to the task's worktree; no absolute paths, .. or symlinks leaving it"`
	Provider       string `json:"provider,omitempty" jsonschema:"provider id (e.g. glm, claude-native, codex-native); optional when profileId names one or chatId names an already-bound chat"`
	ChatID         *int64 `json:"chatId,omitempty" jsonschema:"optional id of the chat (conversation thread) to send to; defaults to the task's default chat"`
	PermissionMode string `json:"permissionMode,omitempty" jsonschema:"a provider permission mode id (provider.list); not an auto-approving one"`
	AutoAccept     bool   `json:"autoAccept,omitempty" jsonschema:"auto-approve every prompt (ACP only); an orchestrating agent may not set it"`
	Model          string `json:"model,omitempty" jsonschema:"optional model id from the provider's catalog (provider_list models; claude-native also takes syntax-valid ids such as sonnet). Omit for the default; overrides the profile's model"`
	ThinkingLevel  string `json:"thinkingLevel,omitempty" jsonschema:"optional reasoning level: claude-native off, standard, extended or an effort id (low..max); codex-native a model effort id. Omit for the default. Not with host"`
	ProfileID      *int64 `json:"profileId,omitempty" jsonschema:"optional id of a human-authored agent profile supplying the provider and permission settings; omit to continue the chat's last profile (a seat stays a seat); 0 = no profile"`
	NotifyOnFinish *bool  `json:"notifyOnFinish,omitempty" jsonschema:"false = fire-and-forget: no wake when it finishes; default true"`
	WhenBusy       string `json:"whenBusy,omitempty" jsonschema:"when the chat has a running run: reject (error), queue (default, delivered at the next turn boundary), interrupt (stop it, deliver first), or steer (inject into the running turn if supported, else queue)"`
	FromTaskID     *int64 `json:"fromTaskId,omitempty" jsonschema:"optional: your own task id, for the provenance header on the delivered prompt"`
	FromChatID     *int64 `json:"fromChatId,omitempty" jsonschema:"optional: your own chat id, paired with fromTaskId"`
	Host           any    `json:"host,omitempty" jsonschema:"optional peer host alias/id or {labels,any} selector (hop limit 1); see instructions. Omit for local."`
	IdempotencyKey string `json:"idempotencyKey,omitempty" jsonschema:"only with host: key from an earlier ambiguous or local_write_failed answer; reuse it to retry without sending twice"`
	// Brief (#1068, R8) is the structured Lead brief, rendered into the
	// prompt in a fixed template. Its writeScope is also recorded on the
	// run, so a later start in the same tree with an overlapping scope
	// gets an advisory warning.
	// Route (#1280) is the seat's structured routing decision for this launch.
	Route *taskSendRoute `json:"route,omitempty" jsonschema:"routing decision {profile,reason,confidence 0-1}, recorded on the run; below the Human-set floor nothing starts (held)"`
	Brief *taskSendBrief `json:"brief,omitempty" jsonschema:"optional structured brief (outcome, writeScope, invariants, acceptance, checks, reopenWhen), rendered into the prompt; writeScope is recorded for overlap warnings"`
}

// taskSendRoute is the routing decision a seat records on a child launch
// (#1280): the profile it chose, one sentence of why, and its confidence.
type taskSendRoute struct {
	Profile    string  `json:"profile" jsonschema:"chosen profile name"`
	Reason     string  `json:"reason,omitempty" jsonschema:"why, one sentence"`
	Confidence float64 `json:"confidence" jsonschema:"confidence 0-1"`
}

// taskSendBrief is the brief a Lead sends a Peer (#1068, R8): the seven
// points of the workspace protocol as data.
type taskSendBrief struct {
	Outcome    string   `json:"outcome" jsonschema:"the observable outcome the run owns"`
	WriteScope []string `json:"writeScope,omitempty" jsonschema:"the exact files or directories the run may touch (relative paths); advisory, recorded for overlap warnings"`
	Invariants string   `json:"invariants,omitempty" jsonschema:"contract and invariants the run must keep"`
	Acceptance string   `json:"acceptance,omitempty" jsonschema:"the acceptance evidence, using the exact test names"`
	Checks     string   `json:"checks,omitempty" jsonschema:"the checks to run"`
	ReopenWhen string   `json:"reopenWhen,omitempty" jsonschema:"when to reopen the work"`
}

// renderBrief renders a brief into the fixed template prepended to the
// prompt (#1068, R8). Every field is capped so a brief stays a brief; the
// template is fixed so a receiving agent can always find the sections.
func renderBrief(b *taskSendBrief) string {
	if b == nil {
		return ""
	}
	var sb strings.Builder
	sb.WriteString("[brief]\n")
	sb.WriteString("Outcome: " + capBriefField(b.Outcome) + "\n")
	if len(b.WriteScope) > 0 {
		sb.WriteString("Write scope: " + strings.Join(b.WriteScope, ", ") + "\n")
	}
	writeBriefLine(&sb, "Invariants", b.Invariants)
	writeBriefLine(&sb, "Acceptance", b.Acceptance)
	writeBriefLine(&sb, "Checks", b.Checks)
	writeBriefLine(&sb, "Reopen when", b.ReopenWhen)
	sb.WriteString("[end brief]\n\n")
	return sb.String()
}

func writeBriefLine(sb *strings.Builder, name, text string) {
	if strings.TrimSpace(text) == "" {
		return
	}
	sb.WriteString(name + ": " + capBriefField(text) + "\n")
}

// briefFieldCap keeps one brief field to a paragraph (#1068).
const briefFieldCap = 2000

// capBriefField cuts a brief field to the cap, marking a cut.
func capBriefField(s string) string {
	r := []rune(s)
	if len(r) <= briefFieldCap {
		return s
	}
	return string(r[:briefFieldCap]) + "…"
}

// taskSendOutput is task_send's structured output: either the started
// run's id, a steered injection into the running turn ({steered, runId,
// steerId}), or (when the chat was busy and whenBusy was queue/interrupt,
// or steer fell back -- the default is queue) {queued: true, queueItemId}.
// This tool never blocks on the run finishing either way.
type taskSendOutput struct {
	RunID string `json:"runId,omitempty"`
	// Queued/QueueItemID are set instead of a new run when the prompt was
	// queued (ADR-0021 §2). A steer that injected sets Steered and keeps RunID.
	Queued              bool   `json:"queued,omitempty"`
	QueueItemID         int64  `json:"queueItemId,omitempty"`
	Steered             bool   `json:"steered,omitempty"`
	SteerID             string `json:"steerId,omitempty"`
	SteerFallback       string `json:"steerFallback,omitempty"`
	SteerFallbackReason string `json:"steerFallbackReason,omitempty"`
	// Set for a host send only.
	Host           string `json:"host,omitempty"`
	GlobalID       string `json:"globalId,omitempty"`
	TaskID         int64  `json:"taskId,omitempty"`
	IdempotencyKey string `json:"idempotencyKey,omitempty"`
	Replayed       bool   `json:"replayed,omitempty"`
	// Warnings (#1068, R8) are advisory notes about the started run (the
	// write-scope overlap warning); empty when there is nothing to say.
	Warnings []string `json:"warnings,omitempty"`
	// Headroom (#1430) is the cached-only quota headroom block for Supervisor
	// callers; omitted for other callers.
	Headroom string `json:"headroom,omitempty"`
	// Held (#1280): the route was below the daemon's confidence floor, so
	// nothing was started. Question is what was posted to the tree for your
	// parent or the Human; send again with a higher-confidence route once it
	// is answered.
	Held     bool   `json:"held,omitempty"`
	Question string `json:"question,omitempty"`
}

// mcpTaskSend wraps run.start (the non-blocking half of task.prompt, the
// same RPC cmdTaskSend calls) behind the ADR-0019 permission guard.
func mcpTaskSend(client *wsclient.Client) mcp.ToolHandlerFor[taskSendInput, taskSendOutput] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in taskSendInput) (*mcp.CallToolResult, taskSendOutput, error) {
		if mcpHostSet(in.Host) {
			out, err := remoteTaskSend(ctx, client, in)
			return nil, out, err
		}
		if in.TaskID <= 0 {
			return nil, taskSendOutput{}, fmt.Errorf("task_send: taskId is required")
		}
		if in.PromptFile != "" {
			if in.Prompt != "" {
				return nil, taskSendOutput{}, fmt.Errorf("task_send: pass prompt or promptFile, not both")
			}
			var task struct {
				WorktreePath *string `json:"WorktreePath"`
			}
			if err := callWS(ctx, client, "task_send", "task.get", map[string]any{"id": in.TaskID}, &task); err != nil {
				return nil, taskSendOutput{}, err
			}
			if task.WorktreePath == nil || *task.WorktreePath == "" {
				return nil, taskSendOutput{}, fmt.Errorf("task_send: task %d has no worktree to read promptFile from", in.TaskID)
			}
			text, err := readPromptFile(*task.WorktreePath, in.PromptFile)
			if err != nil {
				return nil, taskSendOutput{}, fmt.Errorf("task_send: promptFile: %w", err)
			}
			in.Prompt = text
		}
		if strings.TrimSpace(in.Prompt) == "" {
			return nil, taskSendOutput{}, fmt.Errorf("task_send: prompt is required (or promptFile)")
		}

		provider := in.Provider
		model := in.Model
		// A reasoning level is not a permission decision (#1061 AC12): an
		// explicit value overrides a profile pin, the same way model does.
		// Omitted, the profile's own pin is what the run starts with.
		thinking := in.ThinkingLevel
		settings := taskrunner.PermissionSettings{Mode: in.PermissionMode, AutoAccept: in.AutoAccept}
		explicitMode := in.PermissionMode != ""
		explicitAutoAccept := in.AutoAccept

		// A profile is the one trusted source of auto-approving settings:
		// its provider/mode/autoAccept were chosen by a human. Explicit
		// caller values alongside it are never trusted -- reject rather
		// than merge.
		namedProfile := in.ProfileID != nil && *in.ProfileID != 0
		if namedProfile {
			if explicitMode || explicitAutoAccept {
				return nil, taskSendOutput{}, fmt.Errorf("task_send: permissionMode/autoAccept cannot be combined with profileId -- explicit caller values are never trusted (ADR-0019)")
			}
			var profile struct {
				Provider       string `json:"Provider"`
				PermissionMode string `json:"PermissionMode"`
				AutoAccept     bool   `json:"AutoAccept"`
				Model          string `json:"Model"`
				ThinkingLevel  string `json:"ThinkingLevel"`
			}
			if err := callWS(ctx, client, "task_send", "profile.get", map[string]any{"id": *in.ProfileID}, &profile); err != nil {
				return nil, taskSendOutput{}, err
			}
			if provider == "" {
				provider = profile.Provider
			} else if provider != profile.Provider {
				return nil, taskSendOutput{}, fmt.Errorf("task_send: provider %q does not match profileId %d's provider %q", provider, *in.ProfileID, profile.Provider)
			}
			settings = taskrunner.PermissionSettings{Mode: profile.PermissionMode, AutoAccept: profile.AutoAccept}
			// A profile's model applies unless the call names its own
			// (ADR-0025). Choosing a model is not a permission decision, so
			// unlike permissionMode it may ride along with profileId.
			if model == "" {
				model = profile.Model
			}
			if thinking == "" {
				thinking = profile.ThinkingLevel
			}
		} else if provider == "" && in.ChatID != nil {
			// An already-bound chat pins the provider; a fresh chat does
			// not, and run.start's bind-on-first-prompt needs one.
			p, err := chatProviderFor(ctx, client, in.TaskID, *in.ChatID)
			if err != nil {
				return nil, taskSendOutput{}, err
			}
			provider = p
		}
		if provider == "" {
			return nil, taskSendOutput{}, fmt.Errorf("task_send: provider is required (or a profileId/chatId it can be inferred from)")
		}
		// Syntax only. The daemon rejects an id the model does not list.
		if !taskrunner.ThinkingLevel(thinking).IsValid() {
			return nil, taskSendOutput{}, fmt.Errorf("task_send: invalid thinkingLevel %q (want a lowercase level: off, standard, extended, or an effort id for claude-native; the model's own effort for codex-native)", thinking)
		}

		// The guard itself, only over caller-supplied settings -- a
		// profile's auto-approving configuration was human-approved.
		if !namedProfile {
			catalog, err := providerCatalogFor(ctx, client, provider)
			if err != nil {
				return nil, taskSendOutput{}, err
			}
			if settings.AutoAccept {
				return nil, taskSendOutput{}, fmt.Errorf("task_send: autoAccept may not be set by an orchestrating agent; ask a human, or pass a profileId whose profile carries it (ADR-0019)")
			}
			if explicitMode && taskrunner.ModeAutoApproves(catalog, settings) {
				return nil, taskSendOutput{}, fmt.Errorf("task_send: permissionMode %q auto-approves tool calls without asking a human; an orchestrating agent may not pick it -- pass a profileId whose profile carries it instead (ADR-0019)", settings.Mode)
			}
		}

		whenBusy := in.WhenBusy
		if whenBusy == "" {
			// ADR-0021 §9: MCP task_send defaults to queue, so a peer
			// escalation to a busy lead is never lost.
			whenBusy = "queue"
		}
		// Provenance (ADR-0021 §4): an agent names itself with
		// fromTaskId/fromChatId; anything else is an orchestrator. A
		// profileId send is the one non-human call that may carry
		// auto-approving settings, because the profile itself is the
		// human-authored authorization (ADR-0019 decision 6) -- so it
		// rides as a human-sourced item.
		source := "orchestrator"
		if in.FromTaskID != nil && in.FromChatID != nil {
			source = "agent"
		}
		// Known limitation (ADR-0021 §4 vs ADR-0019 decision 6): a
		// profileId send rides as source=human, so the server's
		// non-human auto-approve guard accepts the profile's
		// human-authored settings -- which also means the [message from
		// task #T, chat #C] header is still not shown for profile sends.
		// The sender ids do ride along (below) so the daemon can notify
		// the parent chat when the child finishes (ADR-0041 B3).
		if namedProfile {
			source = "human"
		}
		// The brief (#1068, R8) is rendered into the prompt in the fixed
		// template; its writeScope rides run.start so the daemon can warn
		// later starts in the same tree about overlap. Host sends carry
		// text only (the protocol's remote rules), so no brief there.
		if in.Brief != nil {
			for _, p := range in.Brief.WriteScope {
				if p == "" || strings.HasPrefix(p, "/") || strings.Contains(p, "..") {
					return nil, taskSendOutput{}, fmt.Errorf("task_send: brief writeScope %q must be a relative path without ..", p)
				}
			}
			in.Prompt = renderBrief(in.Brief) + in.Prompt
		}
		params := map[string]any{
			"taskId": in.TaskID, "provider": provider, "prompt": in.Prompt,
			"permissionMode": settings.Mode, "autoAccept": settings.AutoAccept,
			"whenBusy": whenBusy, "source": source,
		}
		if model != "" {
			params["model"] = model
		}
		if thinking != "" {
			params["thinkingLevel"] = thinking
		}
		if in.ProfileID != nil {
			params["profileId"] = *in.ProfileID
		}
		if in.NotifyOnFinish != nil {
			params["notifyOnFinish"] = *in.NotifyOnFinish
		}
		if in.ChatID != nil {
			params["chatId"] = *in.ChatID
		}
		if in.Brief != nil && len(in.Brief.WriteScope) > 0 {
			params["writeScope"] = in.Brief.WriteScope
		}
		if in.Route != nil {
			params["route"] = in.Route
		}
		if source == "agent" || (in.FromTaskID != nil && in.FromChatID != nil) {
			params["fromTaskId"] = *in.FromTaskID
			params["fromChatId"] = *in.FromChatID
		}
		var start struct {
			RunID               string   `json:"runId"`
			Queued              bool     `json:"queued"`
			QueueItemID         int64    `json:"queueItemId"`
			Steered             bool     `json:"steered"`
			SteerID             string   `json:"steerId"`
			SteerFallback       string   `json:"steerFallback"`
			SteerFallbackReason string   `json:"steerFallbackReason"`
			Warnings            []string `json:"warnings"`
			Headroom            string   `json:"headroom"`
			Held                bool     `json:"held"`
			Question            string   `json:"question"`
		}
		if err := callWS(ctx, client, "task_send", "run.start", params, &start); err != nil {
			return nil, taskSendOutput{}, err
		}
		return nil, taskSendOutput{
			RunID: start.RunID, Queued: start.Queued, QueueItemID: start.QueueItemID,
			Steered: start.Steered, SteerID: start.SteerID,
			SteerFallback: start.SteerFallback, SteerFallbackReason: start.SteerFallbackReason,
			Warnings: start.Warnings, Headroom: start.Headroom,
			Held: start.Held, Question: start.Question,
		}, nil
	}
}

// providerCatalogFor fetches provider.list and returns provider's entry,
// decoded into taskrunner's own ProviderInfo so ModeAutoApproves sees the
// same catalog shape the daemon validated against.
func providerCatalogFor(ctx context.Context, client *wsclient.Client, provider string) (taskrunner.ProviderInfo, error) {
	var listed struct {
		Providers []taskrunner.ProviderInfo `json:"providers"`
	}
	if err := callWS(ctx, client, "task_send", "provider.list", nil, &listed); err != nil {
		return taskrunner.ProviderInfo{}, err
	}
	for _, p := range listed.Providers {
		if string(p.ID) == provider {
			return p, nil
		}
	}
	return taskrunner.ProviderInfo{}, fmt.Errorf("task_send: unknown provider %q", provider)
}

// chatProviderFor returns the provider chatID is already bound to, via
// chat.list -- an unbound chat yields "" (the caller's error, not ours).
func chatProviderFor(ctx context.Context, client *wsclient.Client, taskID, chatID int64) (string, error) {
	var chats []map[string]any
	if err := callWS(ctx, client, "task_send", "chat.list", map[string]any{"taskId": taskID, "includeArchived": true}, &chats); err != nil {
		return "", err
	}
	for _, chat := range chats {
		if id, ok := chat["ID"].(float64); ok && int64(id) == chatID {
			if provider, ok := chat["Provider"].(string); ok {
				return provider, nil
			}
			return "", nil
		}
	}
	return "", fmt.Errorf("task_send: chat %d does not belong to task %d", chatID, taskID)
}

// mcpPromptFileMaxBytes caps a promptFile's size.
const mcpPromptFileMaxBytes = 64 * 1024

// readPromptFile reads rel, a path relative to worktree, as a prompt. It
// runs in the MCP process (which shares the daemon's filesystem) and is
// deliberately strict: no absolute paths, no ".." components, the
// symlink-resolved target must stay inside the symlink-resolved worktree,
// and the target must be a regular file of at most 64 KiB.
func readPromptFile(worktree, rel string) (string, error) {
	if filepath.IsAbs(rel) || strings.HasPrefix(rel, "/") || strings.HasPrefix(rel, `\\`) || filepath.VolumeName(rel) != "" {
		return "", fmt.Errorf("path must be relative to the task's worktree, got %q", rel)
	}
	for _, part := range strings.FieldsFunc(rel, func(r rune) bool { return r == '/' || r == '\\' }) {
		if part == ".." {
			return "", fmt.Errorf("path %q must not contain \"..\"", rel)
		}
	}
	root, err := realpath.Resolve(worktree)
	if err != nil {
		return "", fmt.Errorf("resolve worktree: %w", err)
	}
	resolved, err := realpath.Resolve(filepath.Join(root, rel))
	if err != nil {
		return "", fmt.Errorf("resolve %q: %w", rel, err)
	}
	inside, err := filepath.Rel(root, resolved)
	if err != nil || inside == ".." || strings.HasPrefix(inside, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("%q resolves outside the task's worktree", rel)
	}
	f, err := os.Open(resolved)
	if err != nil {
		return "", err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("%q is not a regular file", rel)
	}
	if info.Size() > mcpPromptFileMaxBytes {
		return "", fmt.Errorf("%q is %d bytes, over the %d byte limit", rel, info.Size(), mcpPromptFileMaxBytes)
	}
	data, err := io.ReadAll(io.LimitReader(f, mcpPromptFileMaxBytes+1))
	if err != nil {
		return "", err
	}
	if len(data) > mcpPromptFileMaxBytes {
		return "", fmt.Errorf("%q is over the %d byte limit", rel, mcpPromptFileMaxBytes)
	}
	return string(data), nil
}
