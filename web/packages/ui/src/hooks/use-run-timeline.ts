import type { FailureAction } from "@/lib/failure-class";
import { useCallback, useEffect, useRef, useState, type Dispatch, type SetStateAction } from "react";

import type { DaemonEvents } from "@/hooks/use-daemon-events";
import type { ServedProvider } from "@/lib/provider-catalog";
import { supportsThinking } from "@/lib/thinking-levels";
import type { WsClientLike } from "@/lib/ws-client";
import { resendRequests } from "@/lib/attachments/reuse";
import { runStartParams } from "@/lib/run-start";
import type { AttachmentMeta, AttachmentRequest, PermissionSettings, PermissionDetail, PermissionRequestEventParams, PermissionResolutionReason, PermissionResolvedEventParams, HeredocRef, McpServerState, QuestionAnswer, QuestionRequest, QuestionRequestEventParams, QuestionResolutionReason, QuestionResolvedEventParams, RunUsage, RunAttachResult, RunHistorySource, RunLogEvent, RunLogsResult, RunSetPermissionModeResult, RunStartResult, RunStatusEventPayload, RunCarry, RunStatusValue, RunSummary, ThinkingLevel, ToolCallStatus, WhenBusy } from "@/lib/types";

/** A still-unanswered permission request on a run, as shown by the detail pane. */
export interface PendingPermission {
  requestId: string;
  summary: string;
  options: { id: string; label: string; kind: string }[];
  /** Present only for a plan-review-shaped request. */
  plan?: string;
  /** Structured write/edit/execute detail from the daemon, when it sent one. */
  detail?: PermissionDetail;
}

/** A still-unanswered agent question on a run (ADR-0055), as the question card renders it. */
export interface PendingQuestion {
  requestId: string;
  request: QuestionRequest;
}

/**
 * One rendered row of a run's transcript. The wire's event stream is a
 * flat sequence of small deltas (ADR 0008); this is the coalesced view of
 * it -- consecutive text chunks of the same role become one item, and a
 * tool call is one item however many events describe it.
 *
 * `id` is assigned once, at the moment the item is first appended, and
 * never changes. That is what lets the renderer memoize a row: a new
 * chunk produces a new array with a new *last* item and every earlier
 * item at its original object identity, so React re-renders exactly one
 * row instead of the whole transcript.
 */
export type TimelineItem = TimelineTextItem | TimelineToolCallItem | TimelinePermissionItem | TimelineQuestionItem | TimelinePlanItem | TimelineSteerItem | TimelineUnknownItem;

/** Assistant output, the human's own turn, or the model's reasoning -- three roles, one shape. */
export interface TimelineTextItem {
  kind: "assistant" | "user" | "thinking";
  id: string;
  text: string;
}

/** One tool call, merged across every event carrying its toolCallId. */
export interface TimelineToolCallItem {
  kind: "tool_call";
  id: string;
  toolCallId: string;
  toolName?: string;
  title?: string;
  status: ToolCallStatus;
  input?: unknown;
  result?: unknown;
  /** The elided heredoc bodies behind the command's markers (run.revealToolHeredoc's index keys); kept from the first event that carried them. */
  heredocs?: HeredocRef[];
  /** The run whose history produced this item -- the key run.revealToolHeredoc needs; set by the timeline, never on the wire. */
  runId?: string;
}

/**
 * A resolved permission request, rendered as a small marker row so the
 * transcript keeps a visible trace of *how* it was resolved -- a person
 * clicking an option, an Auto-accept run deciding for them, or the
 * request timing out unanswered (ui-redesign-parity.md's Validation
 * note). There is deliberately no "pending" counterpart item: while a
 * request is unanswered it lives only in `RunEntry.pendingPermission`
 * (the dock), and this item is created once, at the moment
 * "permission_resolved" arrives.
 */
export interface TimelinePermissionItem {
  kind: "permission";
  id: string;
  requestId: string;
  optionId: string;
  /**
   * The chosen option's kind ("allow_once", "reject_once", …), looked up from the request's own options --
   * the resolved event only names the option id. Absent when the request was never seen (a log that starts
   * mid-run); the row then falls back to the reason alone.
   */
  optionKind?: string;
  /** Absent for an older server payload with no reason field -- renders with no reason badge, not a crash. */
  reason?: PermissionResolutionReason;
}

/**
 * A resolved agent question (ADR-0055), rendered as a small marker row --
 * the question twin of TimelinePermissionItem, with the same deliberate
 * "no pending counterpart" rule: while a request is unanswered it lives
 * only in `RunEntry.pendingQuestion` (the dock), and this item is created
 * once, at the moment "question_resolved" arrives. `summary` is the
 * one-line trace of what was asked ("Agent asked: …", built from the
 * request's first question); `answers` carries the human's own answer
 * payload, present only when a person actually answered.
 */
export interface TimelineQuestionItem {
  kind: "question";
  id: string;
  requestId: string;
  reason?: QuestionResolutionReason;
  summary: string;
  /** The human's answer (action/answers/note), only when reason is "human". */
  answers?: QuestionAnswer;
}

/** One step of an ACP plan, as the plan card renders it. */
export interface PlanEntry {
  content: string;
  status: "pending" | "in_progress" | "completed";
  priority: "high" | "medium" | "low";
}

/**
 * The run's plan, from the latest ACP plan session-update. One per run at
 * most: a later update replaces the earlier item *in place* (same id, same
 * position) rather than appending, so the plan stays where it first
 * appeared in the transcript while its entries track the agent's progress.
 */
export interface TimelinePlanItem {
  kind: "plan";
  id: string;
  entries: PlanEntry[];
}

/**
 * An event whose `type` this client does not know. The daemon's event
 * enum is append-only (ADR 0008), so a newer daemon talking to an older
 * tab is a supported state, not a bug -- it renders as a labelled
 * placeholder rather than throwing or silently vanishing.
 *
 * `rawKind`/`rawPayload` are populated only for a "raw" event (ADR 0010):
 * the wire `type` for one of these is always the generic "raw", so
 * showing just `eventType` would always say "raw" -- the actually
 * informative value is the ACP session-update kind the normalizer didn't
 * recognize (e.g. "plan"), carried here so the fallback row can show that
 * instead. Absent for every other unknown event name, which has
 * nothing more specific to show than `eventType` itself.
 */
/** A mid-turn steer (ADR-0021). Queued state means the injection fell back to the queue. */
export interface TimelineSteerItem {
  kind: "steer";
  id: string;
  text: string;
  state: string;
  /** The daemon's id for the steer: every state change of one steer carries the same one. */
  steerId?: string;
}

export interface TimelineUnknownItem {
  kind: "unknown";
  id: string;
  eventType: string;
  rawKind?: string;
  rawPayload?: unknown;
}

/** The wire event names that carry a text delta, and the row role each becomes. */
const TEXT_EVENT_KINDS: Record<string, TimelineTextItem["kind"]> = {
  chunk: "assistant",
  user_message: "user",
  thinking: "thinking",
};

/**
 * ACP session-update kinds that arrive as `raw` events (ADR-0010 keeps them in the persisted
 * log) but are session housekeeping, not transcript: the agent's slash-command list, its
 * session title, mode/config echoes and usage ticks. They produce no row; `plan` and any
 * kind this build has never heard of still render (Detailed view only).
 */
const BENIGN_RAW_KINDS = new Set([
  "available_commands_update",
  "session_info_update",
  "current_mode_update",
  "config_option_update",
  "usage_update",
]);

/** The benign raw kinds after which the live ACP option list (model, thinking, mode) may have changed. */
const CONFIG_REFRESH_RAW_KINDS = new Set(["available_commands_update", "config_option_update"]);

/**
 * Event names that are not transcript rows at all. "done" only drives run
 * status; "permission_request" and "question_request" only drive their
 * pending dock (RunEntry.pendingPermission / pendingQuestion) -- none of
 * them ever becomes an item. "permission_resolved" and
 * "question_resolved" are deliberately *not* in this set: each becomes
 * its own marker item, handled by its own branch below.
 */
const NON_ITEM_EVENTS = new Set(["done", "permission_request", "question_request", "mcp_servers"]);

/**
 * Appends one wire event to a run's item list, returning a new array.
 *
 * Every branch preserves the object identity of items it did not touch
 * (see TimelineItem's doc comment for why that matters), and no branch
 * ever throws: a malformed event -- missing text, missing toolCallId, an
 * unrecognized type -- degrades to either "ignore" or "render a fallback
 * row", because a transcript that crashes on one bad event loses the
 * whole run's history with it.
 */
export function appendTimelineEvent(items: TimelineItem[], event: RunLogEvent, runId?: string): TimelineItem[] {
  const type = event.type;

  if (NON_ITEM_EVENTS.has(type)) return items;

  const textKind = TEXT_EVENT_KINDS[type];
  if (textKind) {
    const text = event.text ?? "";
    if (text === "") return items;
    const last = items[items.length - 1];
    if (last && last.kind === textKind) {
      // Coalesce into the run of text already in progress -- only the
      // last item gets a new object.
      const merged: TimelineTextItem = { ...last, text: last.text + text };
      return [...items.slice(0, -1), merged];
    }
    return [...items, { kind: textKind, id: `${textKind}-${items.length}`, text }];
  }

  if (type === "tool_call") {
    const toolCallId = event.toolCallId;
    if (!toolCallId) return items;
    const index = items.findIndex((item) => item.kind === "tool_call" && item.toolCallId === toolCallId);
    if (index === -1) {
      return [
        ...items,
        {
          kind: "tool_call",
          id: `tool-${items.length}`,
          toolCallId,
          toolName: event.toolName,
          title: event.title,
          // ACP's initial tool_call may omit status entirely; a call
          // that has been announced but not completed is running.
          status: event.status ?? "running",
          input: event.input,
          result: event.result,
          heredocs: event.heredocs,
          runId,
        },
      ];
    }
    // Merge, never replace: a completion event legitimately omits
    // toolName/title/input, and those mean "unchanged", not "cleared".
    const existing = items[index] as TimelineToolCallItem;
    const merged: TimelineToolCallItem = {
      ...existing,
      toolName: event.toolName ?? existing.toolName,
      title: event.title ?? existing.title,
      status: event.status ?? existing.status,
      input: event.input ?? existing.input,
      result: event.result ?? existing.result,
      heredocs: event.heredocs ?? existing.heredocs,
      runId: runId ?? existing.runId,
    };
    const next = items.slice();
    next[index] = merged;
    return next;
  }

  if (type === "permission_resolved") {
    return [
      ...items,
      {
        kind: "permission",
        id: `permission-${items.length}`,
        requestId: event.requestId ?? "",
        optionId: event.optionId ?? "",
        ...(event.optionKind ? { optionKind: event.optionKind } : {}),
        reason: event.reason,
      },
    ];
  }

  // The question twin of the permission branch above (ADR-0055): the
  // resolution is the trace, the request itself never became a row.
  // `summary`/`answers` are filled in from the matching request by the
  // annotator when it was seen; a resolution whose request wasn't (a log
  // starting mid-run) still renders, just less informatively.
  if (type === "question_resolved") {
    return [
      ...items,
      {
        kind: "question",
        id: `question-${items.length}`,
        requestId: event.requestId ?? "",
        reason: event.reason,
        summary: event.questionSummary ?? "Agent asked a question",
        ...(event.reason === "human" && event.questionAnswer ? { answers: event.questionAnswer } : {}),
      },
    ];
  }

  // Per-turn usage (ADR-0020) is bookkeeping for usage reporting, not
  // transcript: the timeline has no row for it yet.
  if (type === "usage") return items;

  if (type === "raw") {
    if (event.kind && BENIGN_RAW_KINDS.has(event.kind)) return items;
    if (event.kind === "plan") {
      const entries = planEntries(event.payload);
      if (entries) {
        const index = items.findIndex((item) => item.kind === "plan");
        if (index === -1) {
          return [...items, { kind: "plan", id: `plan-${items.length}`, entries }];
        }
        const existing = items[index] as TimelinePlanItem;
        const next = items.slice();
        next[index] = { kind: "plan", id: existing.id, entries };
        return next;
      }
    }
    return [
      ...items,
      { kind: "unknown", id: `unknown-${items.length}`, eventType: type, rawKind: event.kind, rawPayload: event.payload },
    ];
  }

  if (type === "user_steer") {
    const text =
      event.steerState === "queued" ? "You steered — queued instead" : event.steerState === "failed" ? "You steered — not delivered" : "You steered";
    const steerId = event.steerId;
    // The daemon records one user_steer per state change (sent, then echoed or
    // queued) and all of them carry the same steerId. One steer is one row: a
    // later event updates the row in place, so live and a reloaded log agree.
    if (steerId) {
      const index = items.findIndex((item) => item.kind === "steer" && item.steerId === steerId);
      if (index !== -1) {
        const next = items.slice();
        next[index] = { ...(items[index] as TimelineSteerItem), text, state: event.steerState ?? "" };
        return next;
      }
    }
    return [...items, { kind: "steer", id: `steer-${items.length}`, text, state: event.steerState ?? "", ...(steerId ? { steerId } : {}) }];
  }

  return [...items, { kind: "unknown", id: `unknown-${items.length}`, eventType: type }];
}

/**
 * Parses a raw plan payload's entries, defensively: the payload is forwarded
 * JSON and may be anything. An entry counts only when its `content` is a
 * non-empty string; an unknown status reads as "pending" and an unknown
 * priority as "medium". Returns undefined when no valid entry remains, so the
 * event falls through to the unknown-item fallback.
 */
function planEntries(payload: unknown): PlanEntry[] | undefined {
  const rawEntries = (payload as { entries?: unknown } | null | undefined)?.entries;
  if (!Array.isArray(rawEntries)) return undefined;
  const entries: PlanEntry[] = [];
  for (const raw of rawEntries) {
    if (!raw || typeof raw !== "object") continue;
    const content = (raw as { content?: unknown }).content;
    if (typeof content !== "string" || content === "") continue;
    const status = (raw as { status?: unknown }).status;
    const priority = (raw as { priority?: unknown }).priority;
    entries.push({
      content,
      status: status === "in_progress" || status === "completed" ? status : "pending",
      priority: priority === "high" || priority === "low" ? priority : "medium",
    });
  }
  return entries.length > 0 ? entries : undefined;
}

/** Folds a whole backfilled event batch (run.logs) into the same item list the live stream builds. */
export function buildTimeline(events: RunLogEvent[], runId?: string): TimelineItem[] {
  const permissionKinds = new PermissionRequestKinds();
  const questionSummaries = new QuestionRequestSummaries();
  let items: TimelineItem[] = [];
  for (const event of events) items = appendTimelineEvent(items, questionSummaries.annotate(permissionKinds.annotate(event)), runId);
  return items;
}

/**
 * Remembers each permission request's options so the later "permission_resolved" event, which only
 * carries the chosen option's id, can be annotated with that option's kind (Deny must not read as
 * "You approved"). One per run's event stream: the backfill builds its own, a live attach keeps one on
 * its Session.
 */
class PermissionRequestKinds {
  private readonly kindsByRequest = new Map<string, Map<string, string>>();

  /** Records a request's options; returns the event unchanged. For a resolution, returns it with `optionKind` set when known. */
  annotate(event: RunLogEvent): RunLogEvent {
    if (event.type === "permission_request" && event.requestId) {
      this.kindsByRequest.set(event.requestId, new Map((event.options ?? []).map((o) => [o.id, o.kind])));
      return event;
    }
    if (event.type === "permission_resolved" && event.requestId && event.optionId) {
      const kind = this.kindsByRequest.get(event.requestId)?.get(event.optionId);
      return kind ? { ...event, optionKind: kind } : event;
    }
    return event;
  }
}

/**
 * The question twin of PermissionRequestKinds (ADR-0055): a
 * "question_resolved" event names only the requestId, so the row's
 * "Agent asked: …" summary has to be remembered from the request's own
 * event when it passes by. One per run's event stream, same lifecycle.
 */
class QuestionRequestSummaries {
  private readonly summaryByRequest = new Map<string, string>();

  /** Records a request's summary; returns the event unchanged. For a resolution, returns it with `questionSummary` set when known. */
  annotate(event: RunLogEvent): RunLogEvent {
    if (event.type === "question_request" && event.requestId) {
      this.summaryByRequest.set(event.requestId, questionSummary(event.question));
      return event;
    }
    if (event.type === "question_resolved" && event.requestId) {
      const summary = this.summaryByRequest.get(event.requestId);
      return summary ? { ...event, questionSummary: summary } : event;
    }
    return event;
  }
}

/** The one-line trace a resolved question's marker row shows: the first question's text, capped at 120 chars. */
export function questionSummary(request: QuestionRequest | undefined): string {
  const text = request?.questions?.[0]?.text?.trim();
  if (!text) return "Agent asked a question";
  return `Agent asked: ${text.length > 120 ? `${text.slice(0, 120)}…` : text}`;
}

/** One run in a task's timeline, as rendered by the detail pane. */
export interface RunEntry {
  id: string;
  provider: string;
  prompt: string;
  status: RunStatusValue;
  startedAt: string;
  /** When the run reached a terminal state, if known -- drives the turn footer's elapsed time. */
  finishedAt?: string;
  /** Stable trace correlation id (derived from run id). */
  traceId?: string;
  /** The run's transcript: backfilled history plus, for a run still streaming, live events folded in as they arrive. */
  items: TimelineItem[];
  stopReason?: string;
  /** Derived by the daemon: "needs-continue" when the run ended done at a turn/token/budget cap (ADR-0027 D13). */
  disposition?: string;
  /** What a run interrupted by a restart may have changed: "some" | "none"; absent when unknown. */
  sideEffects?: string;
  /** ADR-0041: "rate_limited" when the run failed on a provider quota (status stays "error"). */
  failureKind?: string;
  /** The daemon-built next action for the failure (run failure classes). */
  failureAction?: FailureAction;
  /** The quota window that was hit ("5h", "weekly", ...). */
  failureWindow?: string;
  /** When the limit lifts (RFC 3339 UTC). */
  failureResetAt?: string;
  /** True when failureResetAt's zone was assumed (shown as ≈). */
  failureResetInferred?: boolean;
  failureResetZone?: string;
  /** ADR-0041 F2: the agent profile the run launched with. */
  profileId?: number;
  /** ADR-0041 F2: the failed run this one continues after a rate limit. */
  failoverOf?: string;
  /** #1147: how the run's provider session began (run.list / run.status); undefined until recorded. */
  carry?: RunCarry;
  /** A rate-limited run whose profile names a fallback (run.logs): where "Retry on <profile>" would go. */
  fallbackProfileId?: number;
  err?: string;
  /**
   * The run's provider-native permission mode (ADR-0019) -- "" until the
   * daemon reports the resolved default for a just-submitted run, or
   * whatever it was live-switched to since (see setPermissionMode below).
   */
  permissionMode: string;
  /** ACP only: whether every permission prompt is auto-approved (live-switchable). */
  autoAccept: boolean;
  /**
   * The run's Claude-only thinking level, "" (unset) for every other
   * provider or an untouched selector -- immutable for the run's lifetime
   * (unlike permissionMode, there is no live thinking-level switch; see
   * retryWithHigherEffort below for how a *new* run gets a higher tier).
   */
  thinkingLevel: ThinkingLevel;
  /** The effort the run header shows (issue 1061 AC11); absent when the run asked for none. */
  appliedEffort?: string;
  /** True when appliedEffort is the requested level because the CLI reported none (D6). */
  effortUnconfirmed?: boolean;
  /** ADR-0025: the model the run was asked to use, "" for the provider's default. */
  model?: string;
  /**
   * The run's most recent still-unanswered permission request, or
   * undefined if none is currently pending. Set when a "permission_request"
   * event arrives (live, or replayed from run.attach's backfill for a
   * request nobody has answered yet) and cleared when the matching
   * "permission_resolved" event arrives -- from *any* connection, not just
   * one originating from this tab's own respondPermission call, since
   * another connection could answer first.
   */
  pendingPermission?: PendingPermission;
  /**
   * The run's most recent still-unanswered agent question (ADR-0055),
   * with the same lifecycle as pendingPermission: set by a
   * "question_request" event (live or replayed in run.attach's backfill)
   * and cleared by the matching "question_resolved" -- from any
   * connection, since another connection could answer first.
   */
  pendingQuestion?: PendingQuestion;
  /**
   * The run's current per-server MCP state, from the latest "mcp_servers"
   * event (live or backfilled). Undefined when the run reported none.
   */
  mcpServers?: McpServerState[];
  /**
   * The run's usage (ADR-0020): one value per run, REPLACED and never
   * added -- seeded from run.list's `usage`, replaced by a live "usage"
   * event, and by the latest "usage" event of a run.logs backfill.
   * Undefined when the run has no usage row (not an empty object).
   */
  usage?: RunUsage;
  /** ADR-0038: the prompt's attachments (metadata; an image may carry a local `previewUrl` from the optimistic echo). Undefined when it had none. */
  attachments?: AttachmentMeta[];
  /** Who authored the prompt ("human", "orchestrator", "agent", "child_event"); undefined when unknown. Seeded from run.list. */
  origin?: string;
  /** O1 provenance: worktree HEAD at the run's start (undefined when unknown). */
  baseSha?: string;
  /** O1 provenance: worktree HEAD at the terminal state (undefined while running/unknown). */
  headSha?: string;
  /** O1 provenance: dirty at the latest successful capture (undefined when unknown). */
  dirty?: boolean;
  /**
   * Bumped by dropped (non-row) ACP updates that signal the live config options may have
   * changed, so the option refetch (use-run-config-options) still fires for them.
   */
  configRevision?: number;
  /**
   * Where this run's `items` came from (ADR-0053): a full history, a
   * trimmed summary (`reason` names why, `canLoadFull` whether
   * loadFullHistory can rebuild it), or the rebuild itself. Undefined
   * while a backfill that carried no historySource built the items.
   */
  /** run.logs cut the oldest events to stay under the daemon's response cap (#1374). */
  truncated?: boolean;
  history?: { source: RunHistorySource; reason?: string; canLoadFull?: boolean; loadStartsAgent?: boolean; loading?: boolean };
}

/** The latest mcp_servers event's list in events, or undefined when no event carried one -- multiple events per run are possible, latest wins. */
export function latestMcpServers(events: RunLogEvent[]): McpServerState[] | undefined {
  let latest: McpServerState[] | undefined;
  for (const event of events) {
    if (event.type === "mcp_servers") latest = event.mcpServers;
  }
  return latest;
}

/** submitPrompt's result: a run that started, a steer into the live run, or a prompt the daemon queued (ADR-0021 §2). */
export type SubmitResult =
  | { kind: "started"; runId: string }
  | { kind: "steered"; runId: string; steerId: string }
  | { kind: "queued"; queueItemId: number; steerFallback?: string; steerFallbackReason?: string; steerId?: string };

/** The latest usage event's RunUsage in events, or undefined when no event carried one (ADR-0020: multiple usage events per run are possible, latest wins). */
export function latestUsage(events: RunLogEvent[]): RunUsage | undefined {
  let latest: RunUsage | undefined;
  for (const event of events) {
    if (event.type === "usage") latest = event.usage;
  }
  return latest;
}

interface TimelineState {
  /** null while the initial run.list fetch for the current task is in flight. */
  runs: RunEntry[] | null;
  error: string | null;
  /**
   * Starts a new run (run.start) and immediately begins streaming it
   * (run.attach) into the timeline. permissionMode is omitted from the
   * run.start payload when it's "" (the provider's own default applies)
   * and autoAccept when false; thinkingLevel is likewise omitted whenever
   * it's "" (unset -- every non-Claude provider, and Claude before the
   * selector is touched).
   */
  submitPrompt: (
    provider: string,
    prompt: string,
    permission?: PermissionSettings,
    thinkingLevel?: ThinkingLevel,
    whenBusy?: WhenBusy,
    model?: string,
    /** ADR-0038: base64 attachments sent inline; `previews` is their metadata for the optimistic echo (thumbnails the client already holds). */
    attachments?: AttachmentRequest[],
    previews?: AttachmentMeta[],
    /** ADR-0041 S2w: the agent profile this run is launched as; sent as run.start's `profileId` only when defined. */
    profileId?: number,
    /** RFC 3339: hold the prompt in the chat's queue until then (the result is then always queued). */
    notBefore?: string,
    /** Switch this chat to provider for the next turn (human only, issue 1146). */
    switchProvider?: boolean,
  ) => Promise<SubmitResult>;
  /**
   * Actually stops runId server-side (run.stop) -- unlike task switch/
   * unmount, which only ever detach. The run's own active run.attach
   * subscription (if any) observes the stop as its terminal response, same
   * as any other subscriber, and updates its status the normal way; this
   * function's caller doesn't need to patch state itself.
   */
  stopRun: (runId: string) => Promise<void>;
  /**
   * Answers runId's pending permission request requestId with optionId
   * (run.respondPermission), from this connection. Never clears
   * pendingPermission itself: the subsequent "permission_resolved" event --
   * which arrives here the same way regardless of whether this call or a
   * different connection answered first -- is what does that, so both
   * cases are handled by the exact same code path.
   */
  respondPermission: (runId: string, requestId: string, optionId: string, reason?: string) => Promise<void>;
  /**
   * Allows this request AND saves it as an "always allow in this project" grant
   * (run.answerPermission with scope "project"). allowProjectCode is the explicit
   * opt-in a command that runs project code needs; the daemon decides whether it
   * does, and refuses (leaving the request pending) when it is missing.
   */
  answerPermissionAlways: (runId: string, requestId: string, optionId: string, allowProjectCode: boolean) => Promise<void>;
  /**
   * Answers runId's pending question requestId (run.answerQuestion,
   * ADR-0055), from this connection. Never clears pendingQuestion itself:
   * the subsequent "question_resolved" event does that, whichever
   * connection answered -- the same single-code-path rule as
   * respondPermission above. A rejected call throws and the request stays
   * pending server-side, so the card stays up and shows the error.
   */
  answerQuestion: (runId: string, requestId: string, answer: QuestionAnswer) => Promise<void>;
  /**
   * Switches runId's live permission mode (modeId, applied through the
   * provider's own session) and/or its ACP autoAccept toggle
   * (run.setPermissionMode). Only meaningful while the run is still
   * running, and not for Codex; the caller gates the control on that (see
   * task-detail.tsx).
   */
  setPermissionMode: (runId: string, change: { modeId?: string; autoAccept?: boolean }) => Promise<void>;
  /**
   * Starts a new run for the same task as `run`, one thinking tier above
   * `run.thinkingLevel` (see nextThinkingTier), with the same prompt,
   * provider, and permission settings -- Item B's "Retry with higher effort". A
   * no-op if there's no higher tier to try (the caller is expected to have
   * already gated the button that invokes this on canRetryWithHigherEffort).
   */
  retryWithHigherEffort: (run: RunEntry) => Promise<void>;
  /**
   * Rebuilds runId's history from the provider's own session (run.logs with
   * detail "full", ADR-0053) and REPLACES the run's items with the fold of
   * the events that come back. A degraded answer (or a failed call) keeps a
   * skeleton `history` naming why, never an unexplained empty transcript.
   */
  loadFullHistory: (runId: string) => Promise<void>;
  /**
   * How many of the chat's older runs are on screen without their
   * transcript yet: the initial load backfills only the newest page
   * (#1371), and loadEarlier fetches the rest a page at a time.
   */
  earlierRuns: number;
  /** Loads the next page of older runs' transcripts; a no-op once none remain. */
  loadEarlier: () => void;
  /** Removes runs retired by a timeline rewind (#1295) from the visible list. */
  retireRuns: (retiredRunIds: readonly string[]) => void;
}

/**
 * Claude's thinking tiers in order, "" (unspecified) deliberately excluded:
 * per the plan doc's Acceptance Criteria, "Retry with higher effort" only
 * ever offers a *known* higher tier to try (off -> standard -> extended),
 * not a guess at what an unset selector's "next" tier would even mean.
 */
const NEXT_THINKING_TIER: Partial<Record<ThinkingLevel, ThinkingLevel>> = {
  off: "standard",
  standard: "extended",
};

/** The next thinking tier up from level, or null if there isn't one (already "extended", or level is "" / unrecognized). */
export function nextThinkingTier(level: ThinkingLevel): ThinkingLevel | null {
  return NEXT_THINKING_TIER[level] ?? null;
}

/**
 * Whether run's failure state should offer "Retry with higher effort"
 * (Item B): a Claude-native run, ended in error, with a higher thinking
 * tier left to try. A successful run, a non-Claude provider, or a run
 * already at "extended" never qualifies.
 */
export function canRetryWithHigherEffort(run: RunEntry, providers?: readonly ServedProvider[]): boolean {
  return run.status === "error" && supportsThinking(run.provider, providers) && nextThinkingTier(run.thinkingLevel) !== null;
}

/** Tracks one task-selection's lifetime: guards async continuations from a superseded selection, and lets an active run.attach be aborted (detached, not stopped) on task switch or unmount. */
interface Session {
  cancelled: boolean;
  controller: AbortController;
  /** The live attach's permission requests, so a resolution can be annotated with the chosen option's kind. */
  permissionRequests: PermissionRequestKinds;
  /** The live attach's question requests, so a resolution can be annotated with what was asked (ADR-0055). */
  questionRequests: QuestionRequestSummaries;
}

/**
 * The daemon's attachment metadata, keeping the local thumbnail URL for ids that had one: the optimistic echo's
 * object URL stays on screen when the daemon's row replaces its metadata, so the thumbnail never flickers.
 */
export function mergeAttachments(local: AttachmentMeta[] | undefined, remote: AttachmentMeta[] | undefined): AttachmentMeta[] | undefined {
  if (!remote || remote.length === 0) return local;
  return remote.map((a) => {
    const previewUrl = local?.find((l) => l.id === a.id)?.previewUrl;
    return previewUrl ? { ...a, previewUrl } : a;
  });
}

function patch(setRuns: Dispatch<SetStateAction<RunEntry[] | null>>, id: string, changes: Partial<RunEntry>): void {
  setRuns((prev) =>
    prev
      ? prev.map((r) => {
          if (r.id !== id) return r;
          const merged = { ...r, ...changes };
          if ("attachments" in changes) {
            const attachments = mergeAttachments(r.attachments, changes.attachments);
            if (attachments) merged.attachments = attachments;
            else delete merged.attachments;
          }
          return merged;
        })
      : prev,
  );
}

function appendEvent(setRuns: Dispatch<SetStateAction<RunEntry[] | null>>, id: string, event: RunLogEvent): void {
  setRuns((prev) =>
    prev
      ? prev.map((r) => {
          if (r.id !== id) return r;
          const items = appendTimelineEvent(r.items, event, id);
          // Identical array means the event changed nothing (an empty
          // chunk, a "done") -- returning the same run object keeps the
          // whole list's identity stable and skips the re-render.
          if (items === r.items) {
            // The one exception: a dropped session-housekeeping update that says the live
            // option list may have changed -- bump the revision the config-option refetch keys on.
            return event.type === "raw" && event.kind && CONFIG_REFRESH_RAW_KINDS.has(event.kind)
              ? { ...r, configRevision: (r.configRevision ?? 0) + 1 }
              : r;
          }
          return { ...r, items };
        })
      : prev,
  );
}

function setPendingPermission(
  setRuns: Dispatch<SetStateAction<RunEntry[] | null>>,
  runId: string,
  params: PermissionRequestEventParams,
): void {
  patch(setRuns, runId, {
    pendingPermission: {
      requestId: params.requestId,
      summary: params.summary,
      options: params.options,
      plan: params.plan,
      detail: params.detail,
    },
  });
}

/**
 * Clears runId's pendingPermission, but only if it's still the request
 * being resolved -- guarding against an out-of-order/duplicate
 * "permission_resolved" event clearing a *later* pending request that
 * happened to arrive first (defensive; the server only ever resolves one
 * request at a time per internal/runs.Registry's own invariants, but the
 * UI shouldn't rely on wire-ordering guarantees it hasn't verified).
 */
function clearPendingPermission(
  setRuns: Dispatch<SetStateAction<RunEntry[] | null>>,
  runId: string,
  params: PermissionResolvedEventParams,
): void {
  setRuns((prev) =>
    prev
      ? prev.map((r) => (r.id === runId && r.pendingPermission?.requestId === params.requestId ? { ...r, pendingPermission: undefined } : r))
      : prev,
  );
}

/**
 * Clears runId's pendingQuestion, but only if it's still the request being
 * resolved -- same requestId guard as clearPendingPermission, for the same
 * out-of-order/duplicate-event reason.
 */
function clearPendingQuestion(
  setRuns: Dispatch<SetStateAction<RunEntry[] | null>>,
  runId: string,
  params: QuestionResolvedEventParams,
): void {
  setRuns((prev) =>
    prev
      ? prev.map((r) => (r.id === runId && r.pendingQuestion?.requestId === params.requestId ? { ...r, pendingQuestion: undefined } : r))
      : prev,
  );
}

/** Sets runId's pendingQuestion from a "question_request" event's params (ADR-0055). */
function setPendingQuestion(
  setRuns: Dispatch<SetStateAction<RunEntry[] | null>>,
  runId: string,
  params: QuestionRequestEventParams,
): void {
  patch(setRuns, runId, { pendingQuestion: { requestId: params.requestId, request: params.request } });
}

/**
 * Subscribes runId's remaining live output into the timeline via
 * run.attach: backfill of everything emitted so far, then the live tail
 * (see internal/wsapi/handlers.go's handleRunAttach). session.controller's
 * signal is what detaches this subscription on task switch/unmount --
 * never run.stop, matching the "switching tasks/closing the tab only
 * detaches" requirement in (removed 2026-12-09, see git history)
 *
 * On successful completion, the server's own terminal result carries the
 * authoritative stopReason. On failure, if it wasn't our own abort (i.e.
 * the run itself ended in error/stopped), a best-effort run.logs call
 * fetches the authoritative terminal status -- the live text already
 * accumulated via streamed chunks needs no re-fetching, since attach
 * forwards every chunk event regardless of how the run ends.
 */
function streamRun(client: WsClientLike, session: Session, setRuns: Dispatch<SetStateAction<RunEntry[] | null>>, runId: string): void {
  client
    .callStream<RunAttachResult>(
      "run.attach",
      { runId },
      (event, params) => {
        if (session.cancelled) return;
        if (event === "permission_request") {
          const request = params as PermissionRequestEventParams;
          session.permissionRequests.annotate({ ...request, type: event });
          setPendingPermission(setRuns, runId, request);
          return;
        }
        if (event === "question_request") {
          const request = params as QuestionRequestEventParams;
          // Record the request (as the logs-entry shape the annotator reads) so its later resolution can carry the summary.
          session.questionRequests.annotate({ type: event, requestId: request.requestId, question: request.request });
          setPendingQuestion(setRuns, runId, request);
          return;
        }
        if (event === "mcp_servers") {
          patch(setRuns, runId, { mcpServers: (params as { mcpServers: McpServerState[] }).mcpServers });
        }
        if (event === "usage") {
          const usage = (params as { usage?: RunUsage }).usage;
          if (usage !== undefined) patch(setRuns, runId, { usage });
        }
        if (event === "permission_resolved") {
          clearPendingPermission(setRuns, runId, params as PermissionResolvedEventParams);
          // Also falls through to appendEvent below, so the resolution
          // still lands its own TimelinePermissionItem -- clearing the
          // dock and recording the trace are two separate effects of the
          // same event, not a fork in how it's handled.
        }
        if (event === "question_resolved") {
          const resolved = params as QuestionResolvedEventParams;
          clearPendingQuestion(setRuns, runId, resolved);
          // Same two effects as permission_resolved, appended here because
          // the streamed shape names the answer `answer` while the reducer
          // reads the logs-entry shape's `questionAnswer` -- re-keying it
          // is the whole translation a fall-through would need anyway.
          appendEvent(
            setRuns,
            runId,
            session.questionRequests.annotate({
              type: event,
              requestId: resolved.requestId,
              reason: resolved.reason,
              ...(resolved.answer ? { questionAnswer: resolved.answer } : {}),
            } as RunLogEvent),
          );
          return;
        }
        // Everything else goes through the same reducer the backfill
        // does, so a live event and a replayed one can't diverge. The
        // streamed shape is the batched one minus its `type` field
        // (internal/wsapi/handlers.go emits the same params either way),
        // so re-attaching the name is the whole translation.
        appendEvent(setRuns, runId, session.permissionRequests.annotate({ ...(params as object), type: event } as RunLogEvent));
      },
      { signal: session.controller.signal },
    )
    .then((result) => {
      if (session.cancelled) return;
      patch(setRuns, runId, {
        status: "done",
        stopReason: result.stopReason,
        disposition: result.disposition,
        finishedAt: new Date().toISOString(),
        ...historyOf(result),
      });
    })
    .catch(() => {
      if (session.cancelled) return;
      client
        .call<RunLogsResult>("run.logs", { runId })
        .then((logs) => {
          if (session.cancelled) return;
          patch(setRuns, runId, {
            status: logs.status,
            stopReason: logs.stopReason,
            disposition: logs.disposition,
            ...failureOf(logs),
            ...lineageOf(logs),
            err: logs.err,
            ...provenanceOf(logs),
            ...attachmentsOf(logs),
            ...historyOf(logs),
            finishedAt: new Date().toISOString(),
          });
        })
        .catch(() => {
          // Best-effort finalize only -- the timeline already shows
          // everything streamed before the run ended.
        });
    });
}

/**
 * The rate-limit failure fields of a run.logs result or run.status payload
 * (ADR-0041): always all three keys, with an empty value as undefined, so a
 * terminal answer replaces whatever a list-seeded entry carried.
 */
function failureOf(src: { failureKind?: string; window?: string; resetAt?: string; resetInferred?: boolean; action?: FailureAction | null }): Pick<RunEntry, "failureKind" | "failureAction" | "failureWindow" | "failureResetAt" | "failureResetInferred"> {
  return { failureKind: src.failureKind || undefined, failureAction: src.action ?? undefined, failureWindow: src.window || undefined, failureResetAt: src.resetAt || undefined, failureResetInferred: src.resetInferred || undefined };
}

/** The profile/failover keys a run.logs result carries -- only those, so a missing one never overwrites a list-seeded value. */
function lineageOf(logs: RunLogsResult): Pick<RunEntry, "profileId" | "failoverOf" | "fallbackProfileId"> {
  return {
    ...(logs.profileId ? { profileId: logs.profileId } : {}),
    ...(logs.failoverOf ? { failoverOf: logs.failoverOf } : {}),
    ...(logs.fallbackProfileId ? { fallbackProfileId: logs.fallbackProfileId } : {}),
  };
}

/** The provenance keys a run.logs result actually carries -- only those, so a missing one never overwrites a list-seeded value with undefined. */
function provenanceOf(logs: RunLogsResult): Pick<RunEntry, "baseSha" | "headSha" | "dirty"> {
  return {
    ...(logs.baseSha ? { baseSha: logs.baseSha } : {}),
    ...(logs.headSha ? { headSha: logs.headSha } : {}),
    ...(logs.dirty !== undefined ? { dirty: logs.dirty } : {}),
  };
}

/** `attachments` only when run.logs carries some, so an older daemon (or a prompt without any) never clears a list-seeded value. */
function attachmentsOf(logs: RunLogsResult): Pick<RunEntry, "attachments"> | Record<string, never> {
  return logs.attachments && logs.attachments.length > 0 ? { attachments: logs.attachments } : {};
}

/**
 * The history-provenance keys a run.attach/run.logs result carries -- only
 * when it names a historySource at all, so an older daemon (or an
 * unaffected run) leaves `history` untouched rather than blanking it.
 */
function historyOf(src: { historySource?: RunHistorySource; skeletonReason?: string; canLoadFull?: boolean; loadStartsAgent?: boolean; truncated?: boolean }): Pick<RunEntry, "history" | "truncated"> | Record<string, never> {
  const truncated = src.truncated ? { truncated: true as const } : {};
  return src.historySource
    ? {
        ...truncated,
        history: {
          source: src.historySource,
          ...(src.skeletonReason ? { reason: src.skeletonReason } : {}),
          ...(src.canLoadFull !== undefined ? { canLoadFull: src.canLoadFull } : {}),
          ...(src.loadStartsAgent ? { loadStartsAgent: true } : {}),
        },
      }
    : truncated;
}

/** Maps one run.list entry to its timeline entry -- shared by the initial load and the adopt-unknown-runs path below, so the two can't drift. */
function toRunEntry(r: RunSummary): RunEntry {
  return {
    id: r.ID,
    provider: r.Provider,
    prompt: r.Prompt,
    status: r.Status,
    startedAt: r.StartedAt,
    finishedAt: r.FinishedAt ?? undefined,
    traceId: r.traceId || undefined,
    items: [],
    stopReason: r.StopReason || undefined,
    disposition: r.Disposition || undefined,
    sideEffects: r.sideEffects || undefined,
    failureKind: r.FailureKind || undefined,
    failureAction: r.FailureAction ?? undefined,
    failureWindow: r.FailureWindow || undefined,
    failureResetAt: r.FailureResetAt || undefined,
    failureResetInferred: r.FailureResetInferred || undefined,
    failureResetZone: r.FailureResetZone || undefined,
    ...(r.ProfileID ? { profileId: r.ProfileID } : {}),
    ...(r.FailoverOf ? { failoverOf: r.FailoverOf } : {}),
    ...(r.carry ? { carry: r.carry } : {}),
    err: r.Err || undefined,
    permissionMode: r.PermissionMode,
    autoAccept: r.AutoAccept,
    thinkingLevel: r.ThinkingLevel,
    ...(r.AppliedEffort ? { appliedEffort: r.AppliedEffort, effortUnconfirmed: r.EffortUnconfirmed || undefined } : {}),
    model: r.Model ?? "",
    origin: r.origin || undefined,
    ...(r.attachments && r.attachments.length > 0 ? { attachments: r.attachments } : {}),
    ...(r.usage ? { usage: r.usage } : {}),
    ...(r.BaseSHA ? { baseSha: r.BaseSHA } : {}),
    ...(r.HeadSHA ? { headSha: r.HeadSHA } : {}),
    ...(r.Dirty !== undefined && r.Dirty !== null ? { dirty: r.Dirty } : {}),
  };
}

/**
 * How many runs a chat backfills on open, and how many each "load earlier"
 * click adds: a chat with hundreds of runs must not fire one run.logs per
 * run (#1371).
 */
export const RUN_BACKFILL_PAGE_SIZE = 20;
/** How many run.logs requests one backfill keeps in flight at once (#1371's concurrency cap, not a burst). */
export const RUN_BACKFILL_CONCURRENCY = 4;

/**
 * Starts at most `limit` of `items` at once, beginning the next as one
 * settles -- the concurrency cap a page of run.logs needs (#1371). Each
 * task handles its own errors.
 */
function runLimited<T>(items: readonly T[], limit: number, task: (item: T) => Promise<unknown>): void {
  let next = 0;
  const startNext = (): void => {
    if (next >= items.length) return;
    const item = items[next++];
    void task(item).then(startNext, startNext);
  };
  for (let i = 0; i < Math.min(limit, items.length); i++) startNext();
}

/**
 * Loads chatId's run history and keeps it live. run.list's chatId filter
 * (ADR-0016 P1.4) does the scoping server-side; sorting chronologically
 * still happens here. Any run still `running` when the pane opens is
 * followed via streamRun (backfill + live tail) regardless of which
 * connection started it -- that cross-connection reattach is this
 * feature's whole point. Already-terminal runs get their history via a
 * one-shot run.logs, but only the newest page of them: every older run
 * stays a row with an empty transcript until "load earlier" fetches its
 * page (#1371 -- hundreds of runs used to fire hundreds of run.logs at
 * once on every chat open, reconnect and fork-parent load).
 *
 * Switching chatId (or unmounting) aborts any in-flight run.attach
 * subscriptions and guards every async continuation via a per-selection
 * Session so a stale fetch from a superseded chatId can never clobber the
 * current selection's view -- the same `cancelled`-flag pattern
 * app-sidebar.tsx's useWorkspaceTree already established, extended here to
 * also cover live subscriptions (not just one-shot fetches).
 */
export function useRunTimeline(
  client: WsClientLike | null,
  taskId: number | null,
  chatId: number | null,
  events: DaemonEvents | null = null,
  /** Load only the chat's runs up to and including this one (a fork's source turns: nothing after the fork point is fetched or streamed). */
  stopAtRunId: string | null = null,
): TimelineState {
  const [runs, setRuns] = useState<RunEntry[] | null>(null);
  const [error, setError] = useState<string | null>(null);
  /** Older runs still waiting for a transcript page (#1371); 0 hides the "load earlier" affordance. */
  const [earlierRuns, setEarlierRuns] = useState(0);
  const sessionRef = useRef<Session | null>(null);
  // The latest runs, for callbacks that read a run's state without re-creating on every change.
  const runsRef = useRef(runs);
  useEffect(() => {
    runsRef.current = runs;
  }, [runs]);
  // Every run id this selection has already appended and/or attached a
  // stream to -- the dedupe that keeps a run.status racing submitPrompt's
  // run.start response from producing a duplicate entry or a second
  // run.attach (ADR-0021 §9).
  const knownRuns = useRef<Set<string>>(new Set());
  // runIds whose adoption run.list is already in flight -- collapses a
  // burst of run.status events for the same run into one merge without
  // pre-adding the id to knownRuns (which would filter the run out of
  // the very list it's being adopted from).
  const adopting = useRef<Set<string>>(new Set());
  // The older runs' transcripts still to fetch, oldest first: loadEarlier
  // takes the newest page off the end (#1371).
  const earlierQueue = useRef<RunSummary[]>([]);
  const loadEarlierRef = useRef<() => void>(() => {});
  // Run ids this selection already backfilled or attached, so a page can
  // never fetch a run twice.
  const loadedRuns = useRef<Set<string>>(new Set());
  // Whether the initial run.list has resolved: adoption waits for it, so a
  // reconnect's burst of run.status events can't fetch 200 logs before the
  // list itself lands (#1371).
  const listLoadedRef = useRef(false);

  useEffect(() => {
    setRuns(null);
    setError(null);
    setEarlierRuns(0);
    earlierQueue.current = [];
    loadEarlierRef.current = () => {};

    if (!client || taskId === null || chatId === null) {
      sessionRef.current = null;
      return;
    }

    const session: Session = { cancelled: false, controller: new AbortController(), permissionRequests: new PermissionRequestKinds(), questionRequests: new QuestionRequestSummaries() };
    sessionRef.current = session;
    knownRuns.current = new Set();
    adopting.current = new Set();
    loadedRuns.current = new Set();
    listLoadedRef.current = false;

    // Fetches one page of runs' transcripts: running runs are live-attached,
    // terminal ones get one run.logs each under the concurrency cap (#1371).
    const backfill = (page: RunSummary[]): void => {
      for (const r of page) {
        loadedRuns.current.add(r.ID);
        if (r.Status === "running") streamRun(client, session, setRuns, r.ID);
      }
      runLimited(
        page.filter((r) => r.Status !== "running"),
        RUN_BACKFILL_CONCURRENCY,
        (r) =>
          client
            .call<RunLogsResult>("run.logs", { runId: r.ID, detail: "auto" })
            .then((logs) => {
              if (session.cancelled) return;
              const usage = latestUsage(logs.events);
              patch(setRuns, r.ID, {
                items: buildTimeline(logs.events, r.ID),
                mcpServers: latestMcpServers(logs.events),
                // Only set the key when a usage event exists, so a
                // backfill never overwrites a list-seeded value with
                // undefined.
                ...(usage !== undefined ? { usage } : {}),
                ...provenanceOf(logs),
                ...attachmentsOf(logs),
                status: logs.status,
                stopReason: logs.stopReason,
                disposition: logs.disposition,
                ...failureOf(logs),
                ...lineageOf(logs),
                err: logs.err,
                ...historyOf(logs),
              });
            })
            .catch((err: unknown) => {
              if (!session.cancelled) setError(err instanceof Error ? err.message : String(err));
            }),
      );
    };

    loadEarlierRef.current = () => {
      if (session.cancelled) return;
      const next = earlierQueue.current.splice(-RUN_BACKFILL_PAGE_SIZE);
      setEarlierRuns(earlierQueue.current.length);
      backfill(next);
    };

    client
      .call<RunSummary[]>("run.list", { chatId })
      .then((list) => {
        if (session.cancelled) return;
        listLoadedRef.current = true;

        const sorted = [...list].sort((a, b) => a.StartedAt.localeCompare(b.StartedAt));
        const stopAt = stopAtRunId === null ? -1 : sorted.findIndex((r) => r.ID === stopAtRunId);
        // A fork point that is no longer among the runs (retention) loads NOTHING: failing open would fetch (and stream) every run after it.
        const mine = stopAtRunId === null ? sorted : sorted.slice(0, stopAt + 1);

        // An adoption may have landed while this fetch was in flight;
        // only the entries it doesn't already know about are new. Fresh
        // (older) history goes first, adopted entries after.
        const fresh = mine.filter((r) => !knownRuns.current.has(r.ID));
        for (const r of fresh) knownRuns.current.add(r.ID);
        setRuns((prev) => [...fresh.map(toRunEntry), ...(prev ?? [])]);

        // The newest page's transcripts load now; the rest wait for
        // "load earlier" (#1371).
        const pending = fresh.filter((r) => !loadedRuns.current.has(r.ID));
        const page = pending.slice(-RUN_BACKFILL_PAGE_SIZE);
        earlierQueue.current = pending.slice(0, pending.length - page.length);
        setEarlierRuns(earlierQueue.current.length);
        backfill(page);
      })
      .catch((err: unknown) => {
        if (!session.cancelled) setError(err instanceof Error ? err.message : String(err));
      });

    return () => {
      session.cancelled = true;
      session.controller.abort();
      if (sessionRef.current === session) sessionRef.current = null;
      loadEarlierRef.current = () => {};
      earlierQueue.current = [];
    };
  }, [client, taskId, chatId, stopAtRunId]);

  const submitPrompt = useCallback(
    async (
      provider: string,
      prompt: string,
      permission?: PermissionSettings,
      thinkingLevel?: ThinkingLevel,
      whenBusy: WhenBusy = "queue",
      model?: string,
      attachments?: AttachmentRequest[],
      previews?: AttachmentMeta[],
      profileId?: number,
      notBefore?: string,
      switchProvider?: boolean,
    ) => {
      const session = sessionRef.current;
      if (!client || taskId === null || chatId === null || !session) {
        throw new Error("no chat selected");
      }

      const result = await client.call<RunStartResult>(
        "run.start",
        runStartParams({ taskId, chatId, provider, prompt, whenBusy, permission, thinkingLevel, model, profileId, attachments, notBefore, switchProvider }),
      );
      // A steer that landed keeps the same run. It carries runId, so this
      // check is first: appending a RunEntry or attaching would look like a new run.
      if ("steered" in result && result.steered) {
        return { kind: "steered" as const, runId: result.runId, steerId: result.steerId };
      }
      // ADR-0021 §2: a queued result has no run yet -- no entry is
      // appended; the server delivers it later and run.status adopts it.
      if (!("runId" in result)) {
        return {
          kind: "queued" as const,
          queueItemId: result.queueItemId,
          ...(result.steerFallback ? { steerFallback: result.steerFallback } : {}),
          ...(result.steerFallbackReason ? { steerFallbackReason: result.steerFallbackReason } : {}),
          ...(result.steerId ? { steerId: result.steerId } : {}),
        };
      }
      const runId = result.runId;

      // A superseded selection still gets the truthful result -- the
      // server already started the run -- but no UI mutation, which is
      // now the new selection's to make.
      if (session.cancelled) return { kind: "started" as const, runId };

      // A run.status that arrived while the run.start response was in
      // flight may already have adopted (and attached) this run.
      if (!knownRuns.current.has(runId)) {
        knownRuns.current.add(runId);
        const entry: RunEntry = {
          id: runId,
          provider,
          prompt,
          status: "running",
          startedAt: new Date().toISOString(),
          items: [],
          permissionMode: permission?.permissionMode ?? "",
          autoAccept: permission?.autoAccept ?? false,
          thinkingLevel: thinkingLevel ?? "",
          model: model ?? "",
          ...(previews && previews.length > 0 ? { attachments: previews } : {}),
        };
        setRuns((prev) => (prev ? [...prev, entry] : [entry]));

        streamRun(client, session, setRuns, runId);
      } else if (previews && previews.length > 0) {
        // run.status adopted the run first (attachments seeded from run.list): graft the local thumbnails onto it.
        setRuns((prev) =>
          prev ? prev.map((r) => (r.id === runId ? { ...r, attachments: mergeAttachments(previews, r.attachments) ?? previews } : r)) : prev,
        );
      }
      return { kind: "started" as const, runId };
    },
    [client, taskId, chatId],
  );

  // Server-delivered queue items (ADR-0021 §9): the daemon starts the
  // run itself, so an unknown runId on this chat's run.status is the
  // signal to merge run.list's unknown entries in -- a running one gets
  // streamed exactly once, a terminal one gets its run.logs, both
  // guarded against duplicates by knownRuns.
  useEffect(() => {
    if (!client || taskId === null || chatId === null || !events) return;
    // A permission.pending for an already-known run is ignored here: the
    // attach stream owns pendingPermission, and applying the bus event too
    // could resurrect a card the stream already resolved. For an unknown
    // run it is an adoption trigger exactly like run.status -- the attach
    // backfill replays the unresolved permission_request.
    const adopt = (payload: unknown) => {
      const p = payload as Partial<RunStatusEventPayload>;
      const runId = p.runId;
      if (p.chatId !== chatId || !runId) return;
      if (knownRuns.current.has(runId)) {
        const provenance: Pick<RunEntry, "baseSha" | "headSha" | "dirty"> = {};
        let has = false;
        if (p.baseSha !== undefined) { provenance.baseSha = p.baseSha; has = true; }
        if (p.headSha !== undefined) { provenance.headSha = p.headSha; has = true; }
        if (p.dirty !== undefined) { provenance.dirty = p.dirty; has = true; }
        if (has) patch(setRuns, runId, provenance);
        // A terminal run.status for a known run carries the rate-limit failure (ADR-0041); only a kind-bearing payload patches it.
        if (p.failureKind) patch(setRuns, runId, failureOf(p));
        if (p.appliedEffort) patch(setRuns, runId, { appliedEffort: p.appliedEffort, effortUnconfirmed: p.effortUnconfirmed });
        if (p.carry) patch(setRuns, runId, { carry: p.carry });
        return;
      }
      const session = sessionRef.current;
      if (!session || adopting.current.has(runId)) return;
      adopting.current.add(runId);

      client
        .call<RunSummary[]>("run.list", { chatId })
        .then((list) => {
          if (session.cancelled) return;
          const unknown = [...list]
            .sort((a, b) => a.StartedAt.localeCompare(b.StartedAt))
            .filter((r) => !knownRuns.current.has(r.ID));
          // Before the initial list lands, every run is unknown: adopt only
          // the run this event named, or a reconnect's burst of run.status
          // events would fetch a log per run -- the storm #1371 fixes. The
          // list itself covers everything that started before its snapshot.
          const adoptable = listLoadedRef.current ? unknown : unknown.filter((r) => r.ID === runId);
          if (adoptable.length === 0) return;
          for (const r of adoptable) knownRuns.current.add(r.ID);
          setRuns((prev) => (prev ? [...prev, ...adoptable.map(toRunEntry)] : adoptable.map(toRunEntry)));
          for (const r of adoptable) {
            if (r.Status === "running") {
              streamRun(client, session, setRuns, r.ID);
            } else {
              client
                .call<RunLogsResult>("run.logs", { runId: r.ID })
                .then((logs) => {
                  if (session.cancelled) return;
                  patch(setRuns, r.ID, {
                    items: buildTimeline(logs.events, r.ID),
                    ...attachmentsOf(logs),
                    ...lineageOf(logs),
                    status: logs.status,
                    stopReason: logs.stopReason,
                    disposition: logs.disposition,
                    ...failureOf(logs),
                    err: logs.err,
                    ...historyOf(logs),
                  });
                })
                .catch(() => {});
            }
          }
        })
        .catch(() => {})
        // An empty/error answer may simply predate the run's arrival --
        // allow the next run.status for this run to try again.
        .finally(() => {
          adopting.current.delete(runId);
        });
    };
    const offStatus = events.subscribe("run.status", adopt);
    const offPermission = events.subscribe("permission.pending", adopt);
    return () => {
      offStatus();
      offPermission();
    };
  }, [client, taskId, chatId, events]);

  const stopRun = useCallback(
    async (runId: string) => {
      if (!client) throw new Error("not connected");
      await client.call("run.stop", { runId });
    },
    [client],
  );

  const respondPermission = useCallback(
    async (runId: string, requestId: string, optionId: string, reason?: string) => {
      if (!client) throw new Error("not connected");
      // No reason (or an empty one) keeps the params exactly as they were,
      // so the daemon's old no-reason path stays the default.
      await client.call("run.respondPermission", reason ? { runId, requestId, optionId, reason } : { runId, requestId, optionId });
    },
    [client],
  );

  const answerPermissionAlways = useCallback(
    async (runId: string, requestId: string, optionId: string, allowProjectCode: boolean) => {
      if (!client) throw new Error("not connected");
      await client.call("run.answerPermission", { runId, requestId, optionId, scope: "project", ...(allowProjectCode ? { allowProjectCode: true } : {}) });
    },
    [client],
  );

  const answerQuestion = useCallback(
    async (runId: string, requestId: string, answer: QuestionAnswer) => {
      if (!client) throw new Error("not connected");
      await client.call("run.answerQuestion", { runId, requestId, ...answer });
    },
    [client],
  );

  const setPermissionMode = useCallback(
    async (runId: string, change: { modeId?: string; autoAccept?: boolean }) => {
      if (!client) throw new Error("not connected");
      const result = await client.call<RunSetPermissionModeResult>("run.setPermissionMode", { runId, ...change });
      patch(setRuns, runId, { permissionMode: result.permissionMode, autoAccept: result.autoAccept });
    },
    [client],
  );

  const retryWithHigherEffort = useCallback(
    async (run: RunEntry) => {
      const tier = nextThinkingTier(run.thinkingLevel);
      if (!tier) return;
      const reuse = resendRequests(run.id, run.attachments);
      await submitPrompt(
        run.provider,
        run.prompt,
        { permissionMode: run.permissionMode, autoAccept: run.autoAccept },
        tier,
        undefined,
        undefined,
        reuse.length > 0 ? reuse : undefined,
        reuse.length > 0 ? run.attachments : undefined,
      );
    },
    [submitPrompt],
  );

  const loadFullHistory = useCallback(
    async (runId: string) => {
      if (!client) throw new Error("not connected");
      const session = sessionRef.current;
      // The caller already confirmed with the human when loading starts the agent (ACP run).
      const startsAgent = runsRef.current?.find((r) => r.id === runId)?.history?.loadStartsAgent === true;
      // Keep the sentence that is already on screen (its reason) and only
      // flip it into its loading state -- patch replaces `history`
      // wholesale, so the merge happens against the current run here.
      setRuns((prev) =>
        prev ? prev.map((r) => (r.id === runId && r.history ? { ...r, history: { ...r.history, loading: true } } : r)) : prev,
      );
      try {
        const logs = await client.call<RunLogsResult>("run.logs", { runId, detail: "full", ...(startsAgent ? { confirmStart: true } : {}) });
        if (session?.cancelled) return;
        patch(setRuns, runId, {
          items: buildTimeline(logs.events, runId),
          history: {
            source: logs.historySource ?? "rebuilt",
            ...(logs.skeletonReason ? { reason: logs.skeletonReason } : {}),
            ...(logs.canLoadFull !== undefined ? { canLoadFull: logs.canLoadFull } : {}),
            ...(logs.loadStartsAgent ? { loadStartsAgent: true } : {}),
            loading: false,
          },
        });
      } catch {
        if (session?.cancelled) return;
        patch(setRuns, runId, { history: { source: "skeleton", reason: "rebuild_failed", canLoadFull: true, ...(startsAgent ? { loadStartsAgent: true } : {}), loading: false } });
      }
    },
    [client],
  );

  const loadEarlier = useCallback(() => loadEarlierRef.current(), []);

  const retireRuns = useCallback((retiredRunIds: readonly string[]) => {
    if (retiredRunIds.length === 0) return;
    const retired = new Set(retiredRunIds);
    setRuns((prev) => (prev ? prev.filter((r) => !retired.has(r.id)) : prev));
  }, []);

  return { runs, error, submitPrompt, stopRun, respondPermission, answerPermissionAlways, answerQuestion, setPermissionMode, retryWithHigherEffort, loadFullHistory, earlierRuns, loadEarlier, retireRuns };
}
