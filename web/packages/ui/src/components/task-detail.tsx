import { ChatTracks } from "@/components/chat-tracks";
import { taskHasGit } from "@/lib/vcs";
import { Fragment, useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Icons } from "@/lib/icons";
import { providerLabel, providerRunner } from "@/lib/provider-catalog";

import { TaskLineageChips, TaskSpawnedBy } from "@/components/task-lineage";
import { TaskRelatedSection } from "@/components/task-related-section";
import { ValidationBadge } from "@/components/validation/validation-badge";
import { ValidationCard } from "@/components/validation/validation-card";
import { ValidationHistory } from "@/components/validation/validation-history";
import { useValidations } from "@/hooks/use-validations";
import { BrowserSessionIndicator } from "@/components/browser-session-indicator";
import { resendRequests } from "@/lib/attachments/reuse";
import { AttachmentDropOverlay } from "@/components/composer/attachment-drop-overlay";
import { Composer } from "@/components/composer/composer";
import { seedForkRunConfig } from "@/components/composer/run-config-preference";
import { useAttachmentDraft } from "@/components/composer/use-attachment-draft";
import { useAttachmentDrop } from "@/components/composer/use-attachment-drop";
import type { RunConfigState } from "@/components/composer/run-config-toolbar";
import { FindBar } from "@/components/find/find-bar";
import { CompactionBanner, CompactPanel } from "@/components/chat-compaction";
import { ForkChatDialog } from "@/components/fork-chat-dialog";
import { ForkContext } from "@/components/fork-context";
import { ProviderBoundary } from "@/components/timeline/provider-boundary";
import { enrichProviderBoundary, providerBoundaryAt } from "@/lib/provider-boundary";
import { RetryChatDialog } from "@/components/retry-chat-dialog";
import { UndoFilesDialog } from "@/components/undo-files-dialog";
import { McpServersIndicator } from "@/components/mcp-servers-indicator";
import { PortChip, SetupBadge, SetupDetails, UntrustedBanner } from "@/components/task-setup";
import { PermissionCard } from "@/components/permission/permission-card";
import { QuestionCard } from "@/components/permission/question-card";
import { useProviderCatalog } from "@/hooks/use-provider-catalog";
import { useClearProviderCooldown, activeCooldownUntil } from "@/hooks/use-clear-provider-cooldown";
import { useProfileList } from "@/hooks/use-profiles";
import {
  DETAIL_LEVEL_LABELS,
  DETAIL_LEVEL_TITLES,
  NEXT_DETAIL_LEVEL,
  detailLevelChangesView,
  useDetailLevel,
} from "@/components/timeline/detail-level";
import { RunTimeline } from "@/components/timeline/run-timeline";
import type { DeliverableContext } from "@/components/timeline/deliverable-card";
import { useLocalPathActions } from "@/hooks/use-local-path-actions";
import { continuePrompt } from "@/components/timeline/run-footer-model";
import { ChatOutlineRail } from "@/components/timeline/chat-outline-rail";
import { useAutoFollow } from "@/components/timeline/use-auto-follow";
import { useChatOutline } from "@/components/timeline/use-chat-outline";
import { useChatFind } from "@/components/timeline/use-chat-find";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { EmptyState } from "@/components/ui/empty-state";
import { InlineSpinner } from "@/components/ui/inline-spinner";
import { NoticeBanner } from "@/components/ui/notice-banner";
import { PaneHeader } from "@/components/ui/pane-header";
import type { DaemonEvents } from "@/hooks/use-daemon-events";
import { useLiveTask } from "@/hooks/use-live-task";
import { useTaskLineage } from "@/hooks/use-task-lineage";
import { useTaskRelations } from "@/hooks/use-task-relations";
import { useChatQueue } from "@/hooks/use-chat-queue";
import { useChatCompaction } from "@/hooks/use-chat-compaction";
import { useForkChat } from "@/hooks/use-fork-chat";
import { useUndoTurn } from "@/hooks/use-undo-turn";
import { useForkSource } from "@/hooks/use-fork-source";
import { retryPermission, retrySource, useRetryChat } from "@/hooks/use-retry-chat";
import { useRunConfigOptions } from "@/hooks/use-run-config-options";
import { ChatHtmlExportDialog } from "@/components/chat-html-export-dialog";
import { canRetryWithHigherEffort, useRunTimeline, type RunEntry } from "@/hooks/use-run-timeline";
import { useRunFailoverIndex } from "@/hooks/use-run-failover-index";
import { isRateLimitedRun } from "@/lib/rate-limit";
import { limitedProvidersKey } from "@/lib/rate-limit-providers";
import { agentTreeQueryOptions } from "@/hooks/use-agent-monitoring";
import { queryKeys } from "@/lib/query-keys";
import { runStartParams } from "@/lib/run-start";
import type { RunFailover } from "@/components/timeline/run-failover-actions";
import { useTaskGit } from "@/hooks/use-task-git";
import { useTaskGitFocus } from "@/lib/task-git-focus";
import { effectiveMode, providerModes, supportsAutoAccept, supportsLiveModeSwitch } from "@/lib/permission-modes";
import type { ConnectionStatus } from "@/lib/reconnect";
import type { AgentProfile, Chat, ChatRewindResult, Task, ThinkingLevel, TimelineBoundary } from "@/lib/types";
import type { WsClient, WsClientLike } from "@/lib/ws-client";

/**
 * What the chat's meta row says about the run config. The composer toolbar
 * right below already shows provider, model, mode and thinking, so repeating
 * them is chrome; the one thing it does not show is the saved agent profile
 * the config came from. Returns that name ("<Agent>", or "<Agent> · edited"
 * once hand-edits drifted from it), or null when no agent applies. Pure so it
 * can be unit-tested without mounting the pane.
 */
export function agentChipLabel(state: RunConfigState, profiles: AgentProfile[]): string | null {
  const agent = state.baseAgentId ? profiles.find((p) => String(p.ID) === state.baseAgentId) : undefined;
  if (!agent) return null;
  return state.custom ? `${agent.Name} · edited` : agent.Name;
}

/**
 * The main-content pane for a selected task: identity header, a chat-log
 * timeline of its runs (history plus any still-live streaming), and the
 * composer that starts new runs via run.start + run.attach (never
 * task.prompt -- see the hook this delegates to for why). All data comes
 * from useRunTimeline; this component is presentation plus the wiring
 * that tells the composer which run (if any) is currently live.
 */
export function TaskDetailPane({
  client,
  task: taskProp,
  chat,
  isDefaultChat,
  otherRunningChat,
  onJumpToChat,
  connectionStatus = "connected",
  events,
  onOpenFile,
  onOpenDiffTab,
  onOpenFilesTab,
  onOpenAgents,
  onJumpToTask,
  onOpenIssue,
  onOpenForkedChat,
  parentChat,
  onOpenParentChat,
}: {
  client: WsClientLike | null;
  task: Task;
  /** The chat this pane shows (ADR-0016 P3) -- one tab, one chat: the timeline, composer, and run-config toolbar below are all scoped to chat.ID, never the whole task. */
  chat: Chat;
  /** Whether chat is task's default (oldest) chat -- migrates the pre-ADR-0016 per-task-only run-config key onto it. */
  isDefaultChat: boolean;
  /** Another of this task's chats currently running a run, if any -- drives the composer's "Also running" chip (another chat is running in this worktree). */
  otherRunningChat?: { id: number; title: string } | null;
  /** Jumps to otherRunningChat's own tab -- the concurrency chip's click target. */
  onJumpToChat?: (chatId: number) => void;
  /** Real-time connection status from App.tsx -- lets an active run.attach subscription visibly reflect a break instead of silently freezing on stale "live" output. Defaults to "connected" so every existing caller/test not wired up to App.tsx's status keeps behaving exactly as before. */
  connectionStatus?: ConnectionStatus;
  /** The app's single-subscription event stream, optional so existing tests/mounts render unchanged: feeds both run.status adoption and the chat's queue view. */
  events?: DaemonEvents | null;
  /** Opens a worktree-relative path as a file tab. Optional: without it, a tool-call card naming a file simply isn't click-through. */
  onOpenFile?: (path: string) => void;
  /** Brings the task's Diff tab forward -- the composer's diff-stat pill's click target. Optional: without it (no tab strip above) the pill is omitted. */
  onOpenDiffTab?: () => void;
  /** Brings the task's Files tab forward -- the deliverable cards' "+ N more files" target. Optional: without it the summary is plain text. */
  onOpenFilesTab?: () => void;
  onOpenAgents?: () => void;
  /** Selects another task (the lineage strip's parent/child jump targets). Optional: without it the strip renders but isn't click-through. */
  onJumpToTask?: (taskId: number) => void;
  /** Opens the issue-centred view for a linked GitHub issue (#1175). */
  onOpenIssue?: (issueNumber: number) => void;
  /** Opens a chat.fork result as its own tab (App.tsx's openChatTab); without it a successful fork only lands via the chat list. */
  onOpenForkedChat?: (chat: Chat) => void;
  /** The chat this one branched off (chat.fork.parentChatId looked up in the task's chats); the fork banner names it. */
  parentChat?: Chat | null;
  /** The fork banner's "View original": open the parent chat's tab. */
  onOpenParentChat?: (chatId: number) => void;
}) {
  // Worktree setup state changes after the task was selected (ADR-0024), so
  // follow the task's own update events instead of the selection snapshot.
  const { task, apply: applyTask } = useLiveTask(taskProp, events);
  // Hierarchy strip (task-hierarchy-tiers PR-U2): parent breadcrumb, child
  // pills, subtree rollups. Never blocks the pane on load -- it renders
  // nothing until the lineage arrives.
  // The rail owns the shared task.tree read. The meta-row lineage observes
  // the same snapshot so its pills cannot disagree with the rail or Agents.
  const { data: sharedTree } = useQuery({
    ...agentTreeQueryOptions(client, task.ID), enabled: false,
  });
  const lineage = useTaskLineage(client, task, events, sharedTree ?? null);
  const taskRelations = useTaskRelations(client, task.ID, events);
  const { runs, error, submitPrompt, stopRun, respondPermission, answerPermissionAlways, answerQuestion, setPermissionMode, retryWithHigherEffort, loadFullHistory, earlierRuns, loadEarlier, retireRuns } = useRunTimeline(
    client,
    task.ID,
    chat.ID,
    events,
  );
  const forkSource = useForkSource(client, task, chat);
  // The daemon's per-chat prompt queue (ADR-0021 §9) -- one owner here,
  // the composer only renders/cancels what it's handed.
  const queue = useChatQueue(client, events ?? null, chat.ID);
  // provider.list's id→label map for the run headers ("label ?? id",
  // run-config IA): run entries carry only the wire provider id, and the
  // header should say "Claude Code", not "claude-native". Empty until the
  // fetch resolves -- RunTimeline falls back to the raw id, its exact
  // pre-existing behavior.
  const providers = useProviderCatalog().providers;
  const providerLabels = useMemo(() => Object.fromEntries(providers.map((p) => [p.id, providerLabel(p.id, [p])])), [providers]);
  // The run footer's human model labels: every catalog entry plus the
  // provider's default model under a bare `${id}/` key (the footer's
  // fallback order lives in run-footer-model.ts).
  const modelLabels = useMemo(() => {
    const labels: Record<string, string> = {};
    for (const p of providers) {
      for (const m of p.models ?? []) {
        labels[`${p.id}/${m.id}`] = m.label;
        if (m.default) labels[`${p.id}/`] = m.label;
      }
    }
    return labels;
  }, [providers]);
  // The header run-config pill's agent-name lookup (run-config IA), from
  // the same shared profile.list cache the composer picker reads.
  const profiles = useProfileList();
  // A run that failed rate limited needs provider.list re-read: the footer's
  // "I reset my quota, retry now" shows only once that cache (staleTime
  // Infinity) carries the provider's cooldownUntil. The key changes exactly
  // when a provider enters or leaves the limited set, so the refetch fires
  // then -- not on every render.
  const limitedKey = limitedProvidersKey(runs, new Date());
  const queryClient = useQueryClient();
  useEffect(() => {
    if (limitedKey) void queryClient.invalidateQueries({ queryKey: queryKeys.providerList() });
  }, [limitedKey, queryClient]);
  // Mirrors RunConfigToolbar's own shared state (run-config IA): the
  // header pill is "display-only, derived from the same state the toolbar
  // reads" -- this is that read, not a second source of truth. Null until
  // the composer's first onChange fires (its own mount effect, near-
  // immediate).
  const [runConfigState, setRunConfigState] = useState<RunConfigState | null>(null);
  // The composer's chips (diff stat, PR, conflicts) read the task's shared git state (ADR-0039); the Diff
  // pane keeps its own task.diff query. This is the one place the daemon is asked to keep the open task's
  // git state fresh (task.gitFocus): TaskDetail is mounted exactly while a task is open.
  const git = useTaskGit(task);
  useTaskGitFocus(taskHasGit(task) ? task.ID : null);
  const { data: validations = [] } = useValidations(task.ID);

  // Every run currently holding an unanswered permission request or agent
  // question (ADR-0055) -- in practice at most one (a task has one active
  // run at a time), but this stays a list so nothing here assumes that.
  // Rendered in a dock pinned between the scrolling log and the prompt
  // form (see below) rather than inline per-run, so it can't be scrolled
  // out of view while log chunks keep streaming in above/below it.
  // A question belongs to a RUNNING run only: after a restart or a stop a stored, unresolved
  // question_request must never draw a live card for a dead run (ADR-0055).
  const liveQuestion = (run: { status: string; pendingQuestion?: unknown }) => run.status === "running" && !!run.pendingQuestion;
  const pendingRuns = runs?.filter((run) => run.pendingPermission || liveQuestion(run)) ?? [];

  // The chat's most recent run only -- the header pill shows that run's
  // MCP servers, never an older run's (no fallback when it reported none).
  const latestRun = runs?.[runs.length - 1];

  // The task's live run, if any. A task has at most one at a time, so the
  // first match is the one the composer's Stop and queue drain act on.
  const runningRun = runs?.find((run) => run.status === "running") ?? null;
  const runningRunId = runningRun?.id ?? null;

  // The live-session-scoped config-option control (GLM/Kimi's thinking
  // level etc, see use-run-config-options; Claude's synthetic `model`
  // option, ADR-0025) -- Codex (no live option, its model applies from the
  // next run) and no-live-run pass null, which the hook treats as "nothing
  // to show". Keyed off the
  // running run's own item count so a fresh option list is fetched as the
  // session progresses (see the hook's own doc comment for why there's no
  // dedicated push notification for this instead).
  const configOptionsRunId = runningRun && providerRunner(runningRun.provider, providers) !== "codex-native" ? runningRun.id : null;
  // D1: while a live-switch-capable run is active the composer's Mode/Auto-accept pills drive it.
  const liveRunId = runningRun?.id;
  const liveProvider = runningRun?.provider;
  const liveMode = runningRun?.permissionMode;
  const liveAutoAccept = runningRun?.autoAccept;
  const liveInFlight = useRef(false);
  const liveRun = useMemo(
    () =>
      liveRunId && liveProvider && supportsLiveModeSwitch(providers, liveProvider)
        ? {
            provider: liveProvider,
            runId: liveRunId,
            modes: providerModes(providers, liveProvider),
            mode: effectiveMode(providers, liveProvider, liveMode ?? ""),
            autoAccept: liveAutoAccept ?? false,
            showAutoAccept: supportsAutoAccept(providers, liveProvider),
            // One switch at a time: a second change (a rapid Shift+Tab, a click during the
            // RPC) would be computed from the not-yet-updated mode and double-fire.
            onChange: async (change: { modeId?: string; autoAccept?: boolean }) => {
              if (liveInFlight.current) return;
              liveInFlight.current = true;
              try {
                await setPermissionMode(liveRunId, change);
              } finally {
                liveInFlight.current = false;
              }
            },
          }
        : null,
    [liveRunId, liveProvider, liveMode, liveAutoAccept, providers, setPermissionMode],
  );
  const configOptions = useRunConfigOptions(client, configOptionsRunId, runningRun?.configRevision ?? 0);

  // Auto-follow keys off the total item count across every run: that is
  // the one number that changes whenever anything is appended anywhere in
  // the transcript, and it's O(runs) rather than O(items) to compute.
  const itemCount = runs?.reduce((total, run) => total + run.items.length, 0) ?? 0;
  const follow = useAutoFollow<HTMLDivElement>(itemCount);
  // #1147: what a provider boundary's fresh session was given, read when its summary is first opened.
  const loadCarriedSummary = useCallback(
    (runId: string) => (client ? client.call<{ summary: string }>("run.carriedSummary", { runId }).then((r) => r.summary) : Promise.reject(new Error("not connected"))),
    [client],
  );
  // #1171: per-run efficiency summary, read lazily when the user opens a completed run's popover.
  const loadRunEfficiency = useCallback(
    (runId: string) => (client ? client.call<{ run: import("@/lib/types").RunEfficiency }>("runs.efficiency", { runId }).then((r) => r.run) : Promise.reject(new Error("not connected"))),
    [client],
  );
  // #1295: daemon-recorded timeline boundaries for rewind and fallback labels.
  // Fails silently against older daemons that do not expose chat.boundaries.
  const [timelineBoundaries, setTimelineBoundaries] = useState<TimelineBoundary[]>([]);
  const runCount = runs?.length ?? 0;
  useEffect(() => {
    if (!client) {
      setTimelineBoundaries([]);
      return;
    }
    let cancelled = false;
    client
      .call<{ items: TimelineBoundary[] }>("chat.boundaries", { chatId: chat.ID })
      .then((res) => {
        if (!cancelled) setTimelineBoundaries(res.items ?? []);
      })
      .catch(() => {
        // Older daemon or disconnected: keep derived provider boundaries.
      });
    return () => {
      cancelled = true;
    };
  }, [client, chat.ID, chat.Provider, runCount]);
  const boundaryByAfterRun = useMemo(() => {
    const map = new Map<string, TimelineBoundary>();
    for (const b of timelineBoundaries) {
      if (b.afterRunId) map.set(b.afterRunId, b);
    }
    return map;
  }, [timelineBoundaries]);
  const rewindToBoundary = useCallback(
    async (boundaryId: number) => {
      if (!client) return;
      setActionError(null);
      try {
        const res = await client.call<ChatRewindResult>("chat.rewind", { chatId: chat.ID, boundaryId });
        retireRuns(res.retiredRunIds ?? []);
        setTimelineBoundaries((prev) => prev.filter((b) => b.id < boundaryId));
      } catch (err) {
        setActionError(err instanceof Error ? err.message : "Could not rewind timeline");
      }
    },
    [client, chat.ID, retireRuns],
  );
  const visibleRuns = useMemo(() => (runs ? (earlierRuns > 0 ? runs.slice(earlierRuns) : runs) : null), [runs, earlierRuns]);
  const prependAnchorRef = useRef<{ scrollHeight: number; scrollTop: number } | null>(null);
  const lastAutoLoadedKeyRef = useRef<string | null>(null);
  useEffect(() => {
    lastAutoLoadedKeyRef.current = null;
    prependAnchorRef.current = null;
  }, [chat.ID]);
  const loadEarlierWithAnchor = useCallback(
    (fn: () => void) => {
      const el = follow.ref.current;
      if (el) prependAnchorRef.current = { scrollHeight: el.scrollHeight, scrollTop: el.scrollTop };
      fn();
    },
    [follow.ref],
  );
  useLayoutEffect(() => {
    const anchor = prependAnchorRef.current;
    const el = follow.ref.current;
    if (!anchor || !el) return;
    const delta = el.scrollHeight - anchor.scrollHeight;
    if (delta > 0) el.scrollTop = anchor.scrollTop + delta;
    prependAnchorRef.current = null;
  }, [visibleRuns?.length, forkSource.earlierRuns, follow.ref]);
  const handleTimelineScroll = useCallback(() => {
    follow.onScroll();
    const el = follow.ref.current;
    if (!el || el.scrollHeight <= el.clientHeight || el.scrollTop > 160) return;
    if (earlierRuns > 0) {
      const key = `runs:${earlierRuns}`;
      if (lastAutoLoadedKeyRef.current !== key) {
        lastAutoLoadedKeyRef.current = key;
        loadEarlierWithAnchor(loadEarlier);
      }
      return;
    }
    if (forkSource.earlierRuns > 0) {
      const key = `fork:${forkSource.earlierRuns}`;
      if (lastAutoLoadedKeyRef.current !== key) {
        lastAutoLoadedKeyRef.current = key;
        loadEarlierWithAnchor(forkSource.loadEarlier);
      }
    }
  }, [follow, earlierRuns, loadEarlier, forkSource.earlierRuns, forkSource.loadEarlier, loadEarlierWithAnchor]);
  const outline = useChatOutline(follow.ref, visibleRuns);

  // Chat Find's revision signal: item count alone misses a streamed chunk
  // appended to the *last* item (no new item, just more text), so this
  // also sums text length -- the one other thing that changes whenever the
  // transcript's searchable content grows. See use-chat-find.ts's doc
  // comment for why a re-walk (not incremental patching) needs this.
  const textLength =
    runs?.reduce(
      (total, run) =>
        total +
        run.items.reduce(
          (n, item) => n + (item.kind === "assistant" || item.kind === "user" || item.kind === "thinking" ? item.text.length : 0),
          0,
        ),
      0,
    ) ?? 0;
  const chatFind = useChatFind(follow.ref, `${itemCount}:${textLength}`);

  const [detailLevel, setDetailLevel] = useDetailLevel();
  const [exportOpen, setExportOpen] = useState(false);
  // Chat Find walks the rendered DOM: tool rows folded into a summary are not in it, so while Find is open the automatic
  // collapse is off and a match inside a tool call is found (an explicit Overview stays as the user chose it).
  const renderedLevel = detailLevel === "auto" && chatFind.open ? "detailed" : detailLevel;
  // The control only shows when it has something to reveal (or to undo): on an error-only run it was an unexplained button.
  const showDetailToggle = useMemo(() => detailLevel !== "auto" || detailLevelChangesView(runs ?? []), [detailLevel, runs]);

  // App.tsx re-creates its openFileTab closure on every render, which
  // would defeat TimelineRow's memo if passed straight through. Pinning
  // it behind a ref gives every row a callback whose identity never
  // changes while still calling the current one.
  const openFileRef = useRef(onOpenFile);
  openFileRef.current = onOpenFile;
  const openFile = useCallback((path: string) => openFileRef.current?.(path), []);

  // The deliverable cards under each answer (ADR-0049 section 4). One object per pane, stable across renders so the memoised
  // RunTimeline rows are not re-rendered by it; local-path actions are read once here, not once per card.
  const pathActions = useLocalPathActions();
  const openFilesTabRef = useRef(onOpenFilesTab);
  openFilesTabRef.current = onOpenFilesTab;
  const showFiles = useCallback(() => openFilesTabRef.current?.(), []);
  const deliverableCtx = useMemo<DeliverableContext>(
    () => ({ client, taskId: task.ID, pathActions, onShowFiles: onOpenFilesTab ? showFiles : undefined }),
    [client, task.ID, pathActions, showFiles, onOpenFilesTab !== undefined],
  );

  // Message hover actions. Pinned behind refs so RunTimeline's memo keeps
  // bailing out while these always call the latest submitPrompt.
  const [prefill, setPrefill] = useState<{ text: string; nonce: number } | undefined>();
  const [actionError, setActionError] = useState<string | null>(null);
  const submitPromptRef = useRef(submitPrompt);
  submitPromptRef.current = submitPrompt;
  const runConfigRef = useRef(runConfigState);
  runConfigRef.current = runConfigState;
  const queueRefreshRef = useRef(queue.refresh);
  queueRefreshRef.current = queue.refresh;
  const rerunsInFlight = useRef(new Set<string>());
  // The shared path under Re-run and the footer's Continue: submit `prompt`
  // on the run's own config. Provider, model and thinking come from the
  // run; the permission settings come from what the composer shows NOW
  // (when it is on the same provider), so a re-submit never silently
  // replays a looser mode the old run was live-switched to.
  const resubmit = useCallback((run: RunEntry, prompt: string) => {
    // One re-submit per run at a time: a double click must not start (or queue) the prompt twice.
    if (rerunsInFlight.current.has(run.id)) return;
    rerunsInFlight.current.add(run.id);
    setActionError(null);
    const composer = runConfigRef.current;
    const permission =
      composer && composer.provider === run.provider
        ? { permissionMode: composer.permissionMode, autoAccept: composer.autoAccept }
        : { permissionMode: run.permissionMode, autoAccept: run.autoAccept };
    // ADR-0038: the earlier run's attachments ride along as `reuse`/ref requests (the daemon copies the stored files).
    const reuse = resendRequests(run.id, run.attachments);
    submitPromptRef
      .current(
        run.provider,
        prompt,
        permission,
        run.thinkingLevel,
        "queue",
        run.model || undefined,
        reuse.length > 0 ? reuse : undefined,
        reuse.length > 0 ? run.attachments : undefined,
      )
      .then((result) => {
        // A queued prompt shows up in the composer's queue list straight away.
        if (result.kind === "queued") queueRefreshRef.current();
      })
      .catch((err: unknown) => setActionError(err instanceof Error ? err.message : String(err)))
      .finally(() => rerunsInFlight.current.delete(run.id));
  }, []);
  const rerun = useCallback((run: RunEntry) => resubmit(run, run.prompt), [resubmit]);
  const continueRun = useCallback((run: RunEntry) => resubmit(run, continuePrompt(run)), [resubmit]);
  const editPrompt = useCallback((run: RunEntry) => {
    setActionError(null);
    setPrefill((prev) => ({ text: run.prompt, nonce: (prev?.nonce ?? 0) + 1 }));
  }, []);

  // "Fork from here": the run whose turn the dialog targets (null = closed).
  // Like the hover actions above, the callback is stable so RunTimeline's
  // memo keeps bailing out; only this pane's state opens the dialog.
  const [forkTarget, setForkTarget] = useState<{ chatId: number; runId: string } | null>(null);
  const forkTurn = forkTarget && runs ? runs.findIndex((r) => r.id === forkTarget.runId) + 1 || undefined : undefined;
  const { fork: forkChat } = useForkChat(client);
  const chatCompaction = useChatCompaction(client, chat);
  const [compactOpen, setCompactOpen] = useState(false);
  const forkRun = useCallback((run: RunEntry) => setForkTarget({ chatId: chat.ID, runId: run.id }), [chat.ID]);
  const [undoRunId, setUndoRunId] = useState<string | null>(null);
  const { undo: undoTurn } = useUndoTurn(client);
  const offerUndo = taskHasGit(task);
  const undoFiles = useCallback((run: RunEntry) => setUndoRunId(run.id), []);
  const undoOpen = useCallback(
    (opts: { dryRun?: boolean; confirmShared?: boolean }) => undoTurn(undoRunId ?? "", opts),
    [undoTurn, undoRunId],
  );

  // "Edit & retry": the run whose prompt the dialog edits (null = closed).
  // Same shape as the fork wiring above -- a stable callback so RunTimeline's
  // memo keeps bailing out; only this pane's state opens the dialog.
  const [retryRunId, setRetryRunId] = useState<string | null>(null);
  const { retry: retryChat } = useRetryChat(client);
  const retryPrompt = useCallback((run: RunEntry) => setRetryRunId(run.id), []);
  const retryTarget = retryRunId ? runs?.find((r) => r.id === retryRunId) ?? null : null;

  // ADR-0041 F2: the rate-limited footer's way out and the failed-run <-> successor links.
  const failoverIndex = useRunFailoverIndex(
    client,
    task.ID,
    events ?? null,
    runs?.some((r) => isRateLimitedRun(r) || r.failoverOf !== undefined) ?? false,
  );
  const taskId = task.ID;
  const onJumpToChatRef = useRef(onJumpToChat);
  onJumpToChatRef.current = onJumpToChat;
  const queueItems = queue.items;
  const { clear: clearProviderCooldown } = useClearProviderCooldown();
  const failover = useMemo<RunFailover<RunEntry>>(
    () => ({
      fallbackName: (profileId) => profiles.find((p) => p.ID === profileId)?.Name,
      // A NEW chat of this task, started the way the composer sends an applied profile (provider/mode/model/thinking/profileId).
      retryOnFallback: async (run) => {
        const p = profiles.find((x) => x.ID === run.fallbackProfileId);
        if (!client || !p) throw new Error("fallback profile not available");
        const chat = await client.call<Chat>("chat.create", { taskId });
        const reuse = resendRequests(run.id, run.attachments);
        await client.call(
          "run.start",
          runStartParams({
            taskId,
            chatId: chat.ID,
            provider: p.Provider,
            prompt: run.prompt,
            whenBusy: "queue",
            permission: { permissionMode: p.PermissionMode, autoAccept: p.AutoAccept },
            thinkingLevel: p.ThinkingLevel as ThinkingLevel,
            model: p.Model || undefined,
            profileId: p.ID,
            attachments: reuse.length > 0 ? reuse : undefined,
          }),
        );
        onJumpToChatRef.current?.(chat.ID);
      },
      // The same chat, the run's own config, held until the limit lifts.
      waitUntil: async (run, notBefore) => {
        const reuse = resendRequests(run.id, run.attachments);
        await submitPromptRef.current(
          run.provider,
          run.prompt,
          { permissionMode: run.permissionMode, autoAccept: run.autoAccept },
          run.thinkingLevel,
          "queue",
          run.model || undefined,
          reuse.length > 0 ? reuse : undefined,
          reuse.length > 0 ? run.attachments : undefined,
          run.profileId,
          notBefore,
        );
        queueRefreshRef.current();
      },
      isHeld: (run) => queueItems.some((i) => i.Status === "queued" && i.NotBefore && i.Prompt === run.prompt),
      cooldownActive: (provider) => activeCooldownUntil(providers.find((p) => p.id === provider), new Date()) !== null,
      clearCooldown: (provider) => clearProviderCooldown(provider),
      successor: (runId) => failoverIndex.successors.get(runId),
      continues: (runId) => failoverIndex.continues.get(runId),
      openChat: (chatId) => onJumpToChatRef.current?.(chatId),
    }),
    [client, taskId, profiles, queueItems, failoverIndex, providers, clearProviderCooldown],
  );

  const composerTextareaRef = useRef<HTMLTextAreaElement | null>(null);
  const focusComposer = useCallback(() => composerTextareaRef.current?.focus(), []);

  // The header pill's click target (AC: "clicking it moves focus to the
  // composer toolbar"). tabIndex=-1 on the row itself (composer.tsx) is
  // what makes a plain div a valid .focus() target.
  const toolbarRef = useRef<HTMLDivElement | null>(null);
  const focusToolbar = useCallback(() => toolbarRef.current?.focus(), []);

  // Dropping files anywhere on the pane attaches them to this chat's draft (ADR-0038 §7); inert without daemon support.
  const attachDraft = useAttachmentDraft(task.ID, chat.ID);
  const dropZone = useAttachmentDrop({ enabled: attachDraft.limits !== null, onFiles: attachDraft.add });

  const agentLabel = runConfigState ? agentChipLabel(runConfigState, profiles) : null;

  return (
    <div className="@container/chat relative flex h-full flex-col" {...dropZone.handlers}>
      {attachDraft.limits && <AttachmentDropOverlay active={dropZone.dragging} />}
      <ChatHtmlExportDialog open={exportOpen} onOpenChange={setExportOpen} title={chat.Title || task.Title} runs={(runs ?? []) as RunEntry[]} providerLabels={providerLabels} />
      {/*
       * The task's title, branch and status live in the app header (and its
       * hover card); this row keeps only what is specific to this chat.
       */}
      <PaneHeader
        testId="task-chat-meta"
        className="items-start border-b-0"
        subtitle={
          <>
            <SetupBadge status={task.SetupStatus} />
            <PortChip port={task.Port} />
            {agentLabel && (
              <button
                type="button"
                data-testid="task-run-config-pill"
                title="Agent profile — click to edit the run config"
                onClick={focusToolbar}
                className="truncate rounded-full border px-2 py-0.5 text-ui-sm text-foreground-muted transition-colors hover:bg-hover hover:text-foreground"
              >
                {agentLabel}
              </button>
            )}
            <McpServersIndicator servers={latestRun?.mcpServers} />
            <BrowserSessionIndicator workspaceId={task.WorkspaceID} />
            <TaskLineageChips lineage={lineage} onJumpToTask={onJumpToTask} />
            <ValidationBadge taskId={task.ID} />
          </>
        }
        actions={
          <div className="flex items-center gap-2">
            <Button type="button" variant="ghost" size="xs" data-testid="chat-export-html" onClick={() => setExportOpen(true)}>
              Export HTML
            </Button>
            <Button
              type="button"
              variant="ghost"
              size="xs"
              data-testid="chat-compact-action"
              title="Summarize the older turns so the next run fits the context window; history stays stored"
              aria-expanded={compactOpen}
              disabled={!client || !!runningRun}
              onClick={() => setCompactOpen((o) => !o)}
            >
              Compact
            </Button>
            {showDetailToggle && (
              <Button
                type="button"
                variant="ghost"
                size="xs"
                title={DETAIL_LEVEL_TITLES[detailLevel]}
                data-testid="detail-level-toggle"
                data-level={detailLevel}
                onClick={() => setDetailLevel(NEXT_DETAIL_LEVEL[detailLevel])}
              >
                Detail: {DETAIL_LEVEL_LABELS[detailLevel]}
                <Icons.chevronDown aria-hidden className="size-3 opacity-60" />
              </Button>
            )}
          </div>
        }
      />
      <TaskRelatedSection
        relations={taskRelations.relations}
        issueNumbers={taskRelations.issueNumbers}
        onJumpToTask={onJumpToTask}
        onOpenIssue={onOpenIssue}
        task={task}
        client={client as WsClient | null}
      />
      {validations.length > 0 && (
        <div className="flex flex-col gap-2 border-b px-3 py-2">
          <ValidationCard validations={validations} prHeadSha={git?.pr?.headSha} />
          <ValidationHistory validations={validations} prHeadSha={git?.pr?.headSha} />
        </div>
      )}

      {task.worktreeMode === "none" && (
        <p data-testid="no-worktree-notice" className="border-b px-3 py-2 text-ui-sm text-foreground-muted">
          No worktree: this task does not change the repo.
        </p>
      )}
      <UntrustedBanner task={task} onTask={applyTask} />
      {chat.fork && (
        <NoticeBanner tone="info" testId="chat-fork-banner">
          <span className="flex flex-wrap items-center gap-x-2 gap-y-1">
            <span>
              {chat.fork.kind === "retry"
                ? `Retry from ${parentChat?.Title || "another chat"}${forkSource.turn !== null ? ` after turn ${forkSource.turn}` : ""}.`
                : `Forked from ${parentChat?.Title || "another chat"}${forkSource.turn !== null ? ` at turn ${forkSource.turn}` : ""}.`}
              {chat.fork.lossy && " The agent was given a summary of the earlier turns, so it does not remember tool calls or reasoning."}
            </span>
            {parentChat && onOpenParentChat && (
              <Button
                variant="link"
                size="xs"
                data-testid="chat-fork-view-original"
                onClick={() => chat.fork && onOpenParentChat(chat.fork.parentChatId)}
              >
                View original
              </Button>
            )}
          </span>
        </NoticeBanner>
      )}
      {compactOpen && (
        <CompactPanel
          busy={chatCompaction.busy}
          error={chatCompaction.error}
          hasCompaction={!!chatCompaction.compaction}
          onCompact={chatCompaction.compact}
          onClose={() => setCompactOpen(false)}
        />
      )}
      {chatCompaction.compaction && (
        <CompactionBanner
          compaction={chatCompaction.compaction}
          history={chatCompaction.history}
          busy={chatCompaction.busy}
          error={compactOpen ? null : chatCompaction.error}
          onExpand={chatCompaction.refreshHistory}
          onRestore={() => void chatCompaction.restore()}
        />
      )}
      <SetupDetails client={client} task={task} onTask={applyTask} />

      {connectionStatus === "reconnecting" && (
        <Alert
          testId="connection-banner"
          variant="warning"
          className="rounded-none border-x-0 border-t-0"
          description="Connection lost — reconnecting to the daemon…"
        />
      )}

      <div className="relative flex-1 min-h-0">
        <div
          ref={follow.ref}
          onScroll={handleTimelineScroll}
          onFocus={chatFind.onFocus}
          onBlur={chatFind.onBlur}
          tabIndex={-1}
          data-testid="run-log-scroll"
          data-following={follow.following}
          className="h-full overflow-y-auto px-4 py-3 outline-none"
        >
          {/*
           * Dogfood Item 2: the chat timeline is a reading column, not a
           * pane -- cap it (and center it) on wide screens instead of
           * stretching line length edge-to-edge. The wrapper lives
           * *inside* the scroll container (so it scrolls with the log)
           * and only the chat tab gets it: files/diff/terminal render
           * their own full-width roots.
           */}
          <div data-testid="run-log-column" className="mx-auto max-w-3xl @[1100px]/chat:max-w-4xl">
            {chat.fork && (
              <ForkContext
                chat={chat}
                parentTitle={parentChat?.Title || "another chat"}
                inherited={forkSource.inherited}
                seed={forkSource.seed}
                seedFailed={forkSource.seedFailed}
                loading={forkSource.loading}
                worktreePath={task.WorktreePath ?? undefined}
                earlierTurns={forkSource.earlierRuns}
                onLoadEarlier={() => loadEarlierWithAnchor(forkSource.loadEarlier)}
              />
            )}
            {error && <Alert variant="error" description={error} />}
            {!error && runs === null && <InlineSpinner label="Loading runs…" />}
            {!error && runs !== null && runs.length === 0 && (
              chat.fork ? (
                <EmptyState title="Continue from here" description="Send a prompt to continue this chat" />
              ) : (
                <EmptyState title="No runs yet" description="Send a prompt to start one" />
              )
            )}
            {runs !== null && runs.length > 0 && (
              <>
                {earlierRuns > 0 && (
                  // #1371: a chat opens with only the newest page of
                  // transcripts; scrolling near the top (or clicking here) fetches the next page.
                  <div className="flex justify-center pb-3">
                    <Button type="button" variant="outline" size="sm" data-testid="load-earlier-runs" onClick={() => loadEarlierWithAnchor(loadEarlier)}>
                      Show earlier runs ({earlierRuns})
                    </Button>
                  </div>
                )}
                <ul className="space-y-(--transcript-turn-gap)">
                  {(visibleRuns ?? []).map((run, i) => {
                    // #1147 / #1295: compared with the turn before it in the whole chat, enriched with daemon boundary metadata.
                    const boundary = enrichProviderBoundary(providerBoundaryAt(runs, i + earlierRuns), boundaryByAfterRun.get(run.id));
                    return (
                      <Fragment key={run.id}>
                        {boundary && (
                          <ProviderBoundary
                            runId={run.id}
                            boundary={boundary}
                            providerLabel={providerLabels[boundary.provider]}
                            loadSummary={loadCarriedSummary}
                            onRewind={boundary.id !== undefined ? rewindToBoundary : undefined}
                            rewindDisabled={runningRun !== null}
                          />
                        )}
                        <RunTimeline
                          run={run}
                          detailLevel={renderedLevel}
                          worktreePath={task.WorktreePath ?? undefined}
                          onOpenFile={openFile}
                          onRetry={canRetryWithHigherEffort(run, providers) ? retryWithHigherEffort : undefined}
                          onRerun={rerun}
                          onFork={forkRun}
                          onUndoFiles={offerUndo ? undoFiles : undefined}
                          onRetryPrompt={retryPrompt}
                          onEditPrompt={editPrompt}
                          onContinue={continueRun}
                          failover={failover}
                          providerLabels={providerLabels}
                          modelLabels={modelLabels}
                          isLatest={run.id === runs[runs.length - 1]?.id}
                          deliverables={deliverableCtx}
                          onLoadFullHistory={(r) => void loadFullHistory(r.id)}
                          onLoadEfficiency={client ? loadRunEfficiency : undefined}
                        />
                      </Fragment>
                    );
                  })}
                </ul>
              </>
            )}
            {/* After the list, where the log follows the tail: a failed Re-run is visible where the user just clicked. */}
            {actionError && <Alert variant="error" description={actionError} testId="rerun-error" className="mt-3" />}
          </div>
        </div>

        {outline.visible && (
          <ChatOutlineRail
            prompts={outline.prompts}
            activePrompt={outline.activePrompt}
            onJump={outline.jump}
            onScrub={outline.scrub}
          />
        )}

        {chatFind.open && (
          <div className="absolute top-2 right-3 z-10">
            <FindBar
              ref={chatFind.barRef}
              query={chatFind.query}
              status={chatFind.status}
              canNavigate={chatFind.count > 0}
              onQueryChange={chatFind.setQuery}
              onNext={chatFind.next}
              onPrevious={chatFind.previous}
              onClose={chatFind.close}
            />
          </div>
        )}
      </div>

      {/* In flow, between the log and the composer: the log viewport shrinks by this row, so the pill never covers content. */}
      {!follow.following && (
        <div data-testid="jump-to-latest-slot" className="flex shrink-0 justify-center py-1.5">
          <Button
            type="button"
            variant="outline"
            size="sm"
            data-testid="jump-to-latest"
            onClick={follow.jumpToLatest}
            className="rounded-full border-border bg-background shadow-md dark:border-input-border dark:bg-background dark:hover:bg-muted"
          >
            <Icons.down className="size-3" />
            Jump to latest
          </Button>
        </div>
      )}

      {/*
       * The pending-permission dock: a sibling of the scrolling log above,
       * not a descendant of it, so it stays pinned in place (like the
       * prompt form right below it) no matter how far the log has
       * scrolled or how much new output streams in (see the plan's Item 3)
       * -- and aligned to the same reading column as that log (dogfood
       * Item 2): mx-auto with the same max-w-3xl keeps a permission card
       * sitting at the bottom of the log visually continuous with it on
       * wide screens.
       */}
      {pendingRuns.length > 0 && (
        <div
          data-testid="pending-permission-dock"
          className="mx-auto w-full max-w-3xl @[1100px]/chat:max-w-4xl shrink-0 space-y-2 border-t border-border bg-background px-4 py-2 shadow-[0_-6px_10px_-8px_rgb(0_0_0/0.18)] md:border-t-0 md:bg-transparent md:shadow-none"
        >
          {pendingRuns.map((run) => (
            <Fragment key={run.id}>
              {run.pendingPermission && (
                <PermissionCard key={run.pendingPermission.requestId} runId={run.id} pending={run.pendingPermission} onRespond={respondPermission} onAlwaysAllow={answerPermissionAlways} onChat={focusComposer} />
              )}
              {run.pendingQuestion && liveQuestion(run) && (
                <QuestionCard
                  key={`${run.id}:${run.pendingQuestion.requestId}`}
                  runId={run.id}
                  pending={run.pendingQuestion}
                  onAnswer={answerQuestion}
                />
              )}
            </Fragment>
          ))}
        </div>
      )}

      {/* The way back to the parent sits directly above the card; the work tracks share the status row under it. */}
      <TaskSpawnedBy lineage={lineage} onJumpToTask={onJumpToTask} className="mx-auto w-full max-w-3xl px-4 pb-1.5 @[1100px]/chat:max-w-4xl" />
      <Composer
        client={client}
        taskId={task.ID}
        workspaceId={task.WorkspaceID}
        chatId={chat.ID}
        isDefaultChat={isDefaultChat}
        boundProvider={chat.Provider}
        connected={client !== null && connectionStatus === "connected"}
        runningRunId={runningRunId}
        runStartedAt={runningRun?.startedAt ?? null}
        waitingOnUser={!!(runningRun?.pendingPermission || (runningRun && liveQuestion(runningRun)))}
        git={git}
        onOpenDiff={onOpenDiffTab}
        queuedItems={queue.items}
        onCancelQueued={queue.cancel}
        onQueued={queue.refresh}
        onSubmit={submitPrompt}
        onStop={stopRun}
        textareaRef={composerTextareaRef}
        prefill={prefill}
        toolbarRef={toolbarRef}
        onRunConfigChange={setRunConfigState}
        liveRun={liveRun}
        dropActive={dropZone.dragging}
        otherRunningChat={otherRunningChat}
        onJumpToChat={onJumpToChat}
        configOptions={{ options: configOptions.options, error: configOptions.error, onSetOption: configOptions.setOption }}
        supportsSteer={providers.find((p) => p.id === (runConfigState?.provider || chat.Provider || ""))?.supportsSteer === true}
        statusExtra={<ChatTracks key={`${task.ID}:${chat.ID}`} client={client} task={task} chatId={chat.ID} events={events} disconnected={connectionStatus !== "connected"} onOpenTask={onJumpToTask} onOpenAgents={onOpenAgents} />}
      />

      {/*
       * The "Fork from here" confirm, opened by a finished turn's action.
       * A successful fork's tab opens via onOpenForkedChat (App.tsx's
       * openChatTab); the chat itself lands in the pane's list through the
       * chat.created event useTaskChats already applies.
       */}
      <ForkChatDialog
        open={forkTarget !== null && forkTarget.chatId === chat.ID}
        onOpenChange={(open) => {
          if (!open) setForkTarget(null);
        }}
        chatTitle={chat.Title}
        turn={forkTurn}
        runId={forkTarget?.runId ?? ""}
        onFork={async (mode) => {
          if (!forkTarget) throw new Error("no turn selected");
          const forked = await forkChat(forkTarget.chatId, forkTarget.runId, mode);
          // The fork continues with the model and run settings of the turn it was forked at (#1728).
          const origin = runs?.find((r) => r.id === forkTarget.runId);
          // A fork bound to another provider (the chat switched provider after this turn) would only
          // discard the seed, so it is not written.
          if (origin && (!forked.Provider || forked.Provider === origin.provider)) {
            // The turn's own mode may have been live-switched since it started; like a retry, the fork
            // never runs more permissively than the composer shows (retryPermission).
            const { permission } = retryPermission(runConfigRef.current, origin.provider);
            const sameMode = permission.permissionMode === origin.permissionMode && permission.autoAccept === origin.autoAccept;
            seedForkRunConfig(task.ID, forked.ID, {
              ...origin,
              permissionMode: permission.permissionMode,
              autoAccept: permission.autoAccept,
              profileId: sameMode ? origin.profileId : undefined,
            });
          }
          return forked;
        }}
        onForked={onOpenForkedChat}
        onUndoFiles={offerUndo && forkTarget ? () => setUndoRunId(forkTarget.runId) : undefined}
      />
      <UndoFilesDialog
        open={undoRunId !== null}
        onOpenChange={(open) => {
          if (!open) setUndoRunId(null);
        }}
        runId={undoRunId ?? ""}
        onUndo={undoOpen}
      />

      {/*
       * The "Edit & retry" editor, opened by a prompt action. The retry
       * runs in a child chat (useRetryChat forks at the turn before the
       * replaced one); its tab opens via onOpenForkedChat, exactly like a
       * fork's.
       */}
      {retryTarget && runs && (
        <RetryChatDialog
          open
          onOpenChange={(open) => {
            if (!open) setRetryRunId(null);
          }}
          chatTitle={chat.Title}
          turn={runs.findIndex((r) => r.id === retryTarget.id) + 1}
          initialPrompt={retryTarget.prompt}
          hasAnchor={retrySource(chat, runs, retryTarget) !== null}
          permissionNote={
            retryPermission(runConfigRef.current, retryTarget.provider).fromComposer
              ? `It runs in the mode shown in the composer${runConfigRef.current?.permissionMode ? ` (${runConfigRef.current.permissionMode})` : " (the provider's default)"}, never in the mode this turn was switched to.`
              : "It runs in the provider's default mode, never in the mode this turn was switched to."
          }
          attachmentNames={(retryTarget.attachments ?? []).map((a) => a.name || a.title || a.path || a.kind)}
          onRetry={(prompt, mode, keepAttachments) => {
            // A provider that is no longer configured is refused before any chat is created.
            // (An empty catalog means it has not loaded yet: that never refuses.)
            if (providers.length > 0 && !providers.some((p) => p.id === retryTarget.provider)) {
              return Promise.reject(new Error(`The agent of this turn (${retryTarget.provider}) is no longer available: start the prompt from the composer instead.`));
            }
            const { permission } = retryPermission(runConfigRef.current, retryTarget.provider);
            return retryChat({ taskId: task.ID, chat, runs, run: retryTarget, prompt, mode, permission, keepAttachments });
          }}
          onRetried={(child) => onOpenForkedChat?.(child)}
          onUndoFiles={offerUndo ? () => setUndoRunId(retryTarget.id) : undefined}
        />
      )}
    </div>
  );
}
