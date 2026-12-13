import { taskHasGit, isNotTracked } from "@/lib/vcs";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { Checkbox } from "@/components/ui/checkbox";
import { providerListQueryOptions } from "@/hooks/use-provider-catalog";
import { Icons } from "@/lib/icons";

import { DiffHeaderMenu } from "@/components/diff-header-menu";
import { DiffRender, type DiffAnnotation, type DiffOutputFormat } from "@/components/diff-render";
import { FileStatusMarker } from "@/components/file-status-marker";
import { PrAction } from "@/components/git/pr-action";
import { GitActionsMenu } from "@/components/git/git-actions-menu";
import { SyncDialog } from "@/components/git/sync-dialog";
import type { SyncMode } from "@/components/git/sync-model";
import { CommentComposer, ReviewAnnotationFrame, ReviewComments, ReviewDraftCard, type PendingComment } from "@/components/review-comments";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { EmptyState } from "@/components/ui/empty-state";
import { InlineSpinner } from "@/components/ui/inline-spinner";
import { PaneHeader } from "@/components/ui/pane-header";
import { cn } from "@/lib/utils";
import { useIsMobile } from "@/hooks/use-mobile";
import { useTaskDiff } from "@/hooks/use-task-diff";
import { toast } from "@/components/ui/toast";
import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from "@/components/ui/tooltip";
import { useFocusedChatId, useFocusedChatStore } from "@/stores/focused-chat-store";
import { AddToChatButton } from "@/components/add-to-chat-button";
import { useAddToChat } from "@/hooks/use-add-to-chat";
import type { MentionRef } from "@/lib/file-mention";
import { suggestCommitMessage } from "@/lib/commit-suggestion";
import { formatDiffStat, splitDiffByFile } from "@/lib/diff-stat";
import { subscribeDiffReveal, takeDiffReveal } from "@/lib/diff-reveal";
import { diffSideLines, filePathForElement, type DiffLineRef } from "@/lib/diff-lines";
import {
  addReviewDraft,
  buildReviewPrompt,
  capReviewExcerpt,
  removeReviewDrafts,
  useReviewDrafts,
  type ReviewDraft,
} from "@/lib/review-drafts";
import { loadDiffPrefs, saveDiffPrefs } from "@/lib/diff-prefs";
import { recipientRunParams, resolveReviewRecipient } from "@/lib/review-recipient";
import type { DaemonEvents } from "@/hooks/use-daemon-events";
import type { WsClientLike } from "@/lib/ws-client";
import { queryKeys } from "@/lib/query-keys";
import type { Chat, ProviderListResult, RunStartResult, RunStatusEventPayload, Task, TaskCommitResult, TaskFile, TaskFilesResult } from "@/lib/types";

/** One file row's view state: viewed flag (local only this pass). Diff text is derived from the whole task diff. */
interface FileState {
  viewed: boolean;
}

/** What "Draft with agent" sends to the task's chat (G17); exact text, the reply is read in the chat. */
export const DRAFT_COMMIT_PROMPT =
  "Draft a Conventional Commits message for the currently staged changes (`git diff --cached`). Reply with the message only in a fenced block; do not commit.";

/**
 * A per-file review-and-commit surface for a task (ADR 0006): the task's
 * changed files (task.files) as a collapsible list, each rendering its own
 * task.fileDiff via diff2html exactly as the old single-blob view did, a
 * per-file stage/unstage checkbox (task.stage -- per-file, never per-hunk),
 * a local "viewed" indicator, and a commit bar. Commit sends task.commit
 * with the human-written message only -- this is deliberately a human-only
 * surface; the agent author/trailer path exists at the RPC layer but no UI
 * exposes it.
 *
 * Item 19 of the ui-redesign-parity plan adds the review layer on top: a
 * whole-diff view beside the per-file list, a unified/side-by-side
 * toggle, per-line draft comments submitted back to the agent as one
 * prompt, and a files/+/- stat. Per-*hunk* staging stays out of scope --
 * ADR 0006 deliberately collapses staged/unstaged/untracked into one
 * base->worktree diff, and Item 19 restates that.
 */
export function DiffViewerPane(props: Parameters<typeof GitDiffViewerPane>[0]) {
  return taskHasGit(props.task) ? <GitDiffViewerPane {...props} /> : props.task.worktreeMode === "none" ? (
    <p data-testid="no-worktree-panel" className="p-4 text-ui-sm text-foreground-muted">No worktree: this task does not change the repo.</p>
  ) : null;
}

function GitDiffViewerPane({
  client,
  task,
  events,
  chats,
}: {
  client: WsClientLike | null;
  task: Task;
  /** The app's single-subscription event stream; optional so existing tests/mounts render unchanged. A terminal run.status for this task refetches the files list. */
  events?: DaemonEvents | null;
  /** The task's active chats (App.tsx's chat.list) -- a review is addressed to one of them. Without any, "Submit review" is disabled. */
  chats?: Chat[] | null;
}) {
  const queryClient = useQueryClient();
  const isMobile = useIsMobile();
  const focusedChatId = useFocusedChatId(task.ID);
  // Narrow header: the Push / Update items live in the "…" menu, so this pane hosts their dialog.
  const [syncMode, setSyncMode] = useState<SyncMode | null>(null);
  const [lastSyncMode, setLastSyncMode] = useState<SyncMode>("push");
  const addToChat = useAddToChat(task.ID);
  const [files, setFiles] = useState<TaskFile[] | null>(null);
  const [fileStates, setFileStates] = useState<Record<string, FileState>>({});
  const [collapsed, setCollapsed] = useState<Record<string, boolean>>({});
  const [error, setError] = useState<string | null>(null);
  const [loading, setLoading] = useState(false);
  // Per-file task.stage in-flight tracking -- the checkbox for a given
  // path disables only while *its own* call is outstanding (Item 2's
  // "Stage... gain in-flight labels/disabled states"), not the whole list.
  const [stagingPaths, setStagingPaths] = useState<Set<string>>(new Set());
  const [committing, setCommitting] = useState(false);
  const [commitError, setCommitError] = useState<string | null>(null);
  const [message, setMessage] = useState("");
  const [lastCommit, setLastCommit] = useState<TaskCommitResult | null>(null);
  // The path a pending "Reveal in diff" wants scrolled to, cleared as soon
  // as the scroll lands (it's a one-shot action, not a selection).
  const [revealPath, setRevealPath] = useState<string | null>(null);
  const listRef = useRef<HTMLDivElement | null>(null);

  // Item 19: the two view toggles, seeded from (and written back to)
  // localStorage so they survive this pane unmounting on a tab switch.
  const [prefs, setPrefs] = useState(loadDiffPrefs);
  function updatePrefs(patch: Partial<typeof prefs>): void {
    setPrefs((prev) => {
      const next = { ...prev, ...patch };
      saveDiffPrefs(next);
      return next;
    });
  }

  // The whole-diff render and the files/+/- stat both come off one
  // task.diff fetch -- see hooks/use-task-diff.ts.
  const wholeDiff = useTaskDiff(client, task, events);
  // Per-file diffs come from the whole diff (one RPC total), not one task.fileDiff per file.
  const perFileDiffs = useMemo(() => splitDiffByFile(wholeDiff.diff ?? ""), [wholeDiff.diff]);

  // Review drafts live outside React (lib/review-drafts.ts) so they
  // survive collapsing a file and switching tabs; `pending` is the
  // not-yet-written comment whose composer is open, which deliberately
  // does not.
  const drafts = useReviewDrafts(task.ID);
  const [pending, setPending] = useState<PendingComment | null>(null);
  const [submittingReview, setSubmittingReview] = useState(false);
  const [reviewError, setReviewError] = useState<string | null>(null);

  const fetchFiles = useCallback(() => {
    if (!client) return;
    let cancelled = false;
    setLoading(true);
    setError(null);
    client
      .call<TaskFilesResult>("task.files", { taskId: task.ID })
      .then((result) => {
        if (cancelled) return;
        setFiles(result.files ?? []);
        // A new file list means fresh diff state; stale viewed markers and old per-file state must not linger.
        setFileStates({});
      })
      .catch((err: unknown) => {
        if (cancelled) return;
        setError(isNotTracked(err) ? null : err instanceof Error ? err.message : String(err));
      })
      .finally(() => {
        if (!cancelled) setLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, [client, task.ID]);

  useEffect(() => {
    setFiles(null);
    setFileStates({});
    setCollapsed({});
    // An open composer belongs to the task it was opened on: never let it become a note on the next task.
    setPending(null);
    setError(null);
    setLastCommit(null);
    const cancel = fetchFiles();
    return () => {
      cancel?.();
    };
  }, [fetchFiles]);

  // Live refresh: a terminal run.status (done/error/stopped) for the
  // viewed task means the agent just stopped changing files -- refetch.
  useEffect(() => {
    if (!events) return;
    return events.subscribe("run.status", (payload) => {
      const p = payload as Partial<RunStatusEventPayload>;
      if (p.taskId !== task.ID) return;
      if (p.status !== "done" && p.status !== "error" && p.status !== "stopped") return;
      void fetchFiles();
    });
  }, [events, fetchFiles, task.ID]);

  // "Reveal in diff" from the explorer's row menu (Item 17): expand the
  // requested file (even if the user had collapsed it) and scroll it into
  // view. The request is usually *latched* rather than live -- this pane
  // is unmounted while the Files tab is in front -- so the mount path
  // consumes takeDiffReveal(), and the subscription only covers the case
  // where this tab was already open.
  const reveal = useCallback((path: string) => {
    setCollapsed((prev) => (prev[path] ? { ...prev, [path]: false } : prev));
    setRevealPath(path);
  }, []);

  useEffect(() => {
    const latched = takeDiffReveal(task.ID);
    if (latched) reveal(latched.path);
    return subscribeDiffReveal((request) => {
      if (request.taskId === task.ID) reveal(request.path);
    });
  }, [reveal, task.ID]);

  // Scrolling has to wait for the row to exist: a reveal raised while
  // task.files is still in flight has nothing to scroll to yet, so the
  // request stays pending (rather than being dropped) until `files`
  // arrives and this effect re-runs. The lookup is scoped to this pane's
  // own list, not the document, so a second diff pane (Item 6's side
  // dock) can't have its row scrolled by the other one's request.
  useEffect(() => {
    if (!revealPath || !files) return;
    const row = listRef.current?.querySelector(`[data-testid="diff-file-${CSS.escape(revealPath)}"]`);
    row?.scrollIntoView?.({ block: "start" });
    setRevealPath(null);
  }, [revealPath, files]);

  const toggleStage = (file: TaskFile, staged: boolean) => {
    if (!client) return;
    setError(null);
    setStagingPaths((prev) => new Set(prev).add(file.path));
    client
      .call("task.stage", { taskId: task.ID, path: file.path, staged })
      .then(() => {
        setFiles((prev) => prev?.map((f) => (f.path === file.path ? { ...f, staged } : f)) ?? null);
      })
      .catch((err: unknown) => {
        setError(isNotTracked(err) ? null : err instanceof Error ? err.message : String(err));
      })
      .finally(() => {
        setStagingPaths((prev) => {
          const next = new Set(prev);
          next.delete(file.path);
          return next;
        });
      });
  };

  const commit = () => {
    if (!client) return;
    setCommitting(true);
    setCommitError(null);
    client
      .call<TaskCommitResult>("task.commit", { taskId: task.ID, message, author: "human" })
      .then((result) => {
        setLastCommit(result);
        setMessage("");
        setFileStates({});
        fetchFiles();
      })
      .catch((err: unknown) => {
        setCommitError(isNotTracked(err) ? null : err instanceof Error ? err.message : String(err));
      })
      .finally(() => {
        setCommitting(false);
      });
  };

  /**
   * A click opens the composer on one line. A Shift-click on another numbered line of the same file and side, while the
   * composer is open, turns the selection into the range between the first-clicked line and this one, quoting those
   * lines from the file's diff text; a range that is not wholly in the diff (it spans the gap between two hunks) starts
   * over on the clicked line instead of quoting a partial range.
   */
  function selectLine(path: string, ref: DiffLineRef, extend = false): void {
    const fileDiff = perFileDiffs.get(path);
    if (extend && fileDiff && pending && pending.path === path && pending.side === ref.side && pending.anchor !== null && ref.line !== null) {
      const start = Math.min(pending.anchor, ref.line);
      const end = Math.max(pending.anchor, ref.line);
      const lines = start === end ? null : diffSideLines(fileDiff, ref.side, start, end);
      if (lines) {
        const { snippet, truncated } = capReviewExcerpt(lines.map((l) => l.text));
        setPending({ path, side: ref.side, line: start, endLine: end, snippet, snippetTruncated: truncated || undefined, anchor: pending.anchor });
        return;
      }
    }
    const { snippet, truncated } = capReviewExcerpt([ref.text]);
    setPending({ path, line: ref.line, side: ref.side, snippet, snippetTruncated: truncated || undefined, anchor: ref.line });
  }

  function addDraftFromPending(body: string): void {
    if (!pending) return;
    addReviewDraft(task.ID, {
      path: pending.path,
      line: pending.line,
      ...(pending.endLine !== undefined ? { endLine: pending.endLine } : {}),
      side: pending.side,
      snippet: pending.snippet,
      ...(pending.snippetTruncated ? { snippetTruncated: true } : {}),
      body,
    });
    setPending(null);
  }

  // Who the review goes to: the focused chat, with that chat's own run config (lib/review-recipient.ts).
  const recipientResult = resolveReviewRecipient({ taskId: task.ID, chats, focusedChatId, connected: client !== null, providers: queryClient.getQueryData<ProviderListResult>(queryKeys.providerList())?.providers });
  const recipient = recipientResult.kind === "ready" ? recipientResult.recipient : null;

  /**
   * Sends every draft as one prompt (Item 19: "submitted as a single
   * prompt back to the agent"), then clears them so the same review can't
   * be sent twice.
   *
   * The prompt goes to the *focused chat* (`chatId`), queued when that chat
   * is mid-run (`whenBusy: "queue"`, the composer's own default), under the
   * provider/model/permission settings that chat is using -- not "the
   * first provider the daemon lists" into whichever chat was oldest. Only
   * a chat that has never run and has no saved run config falls back to
   * the shared provider catalog's first entry, the composer's default.
   */
  /**
   * Sends `prompt` to the recipient chat as a normal run.start: queued when that chat is mid-run, under the chat's own
   * provider/model/permission settings (nothing pinned). Shared by "Submit review" and "Draft with agent".
   */
  const sendToRecipient = async (prompt: string) => {
    if (!client || !recipient) throw new Error("No agent chat to ask");
    let provider: string | null = recipient.provider;
    if (!provider) {
      provider = "claude-native";
      try {
        // The shared catalog's cache entry: served from the cache while it is fresh, re-read only if
        // it was never fetched or was invalidated -- never a second one-off fetch.
        const result = await queryClient.fetchQuery(providerListQueryOptions(client));
        if (result?.providers?.[0]) provider = result.providers[0].id;
      } catch {
        // provider.list failing shouldn't block the send -- the daemon's
        // own default is the same fallback the composer uses.
      }
    }
    return client.call<RunStartResult>("run.start", {
      taskId: task.ID,
      chatId: recipient.chatId,
      provider,
      prompt,
      whenBusy: "queue",
      ...recipientRunParams(recipient),
    });
  };

  const submitReview = async () => {
    if (!client || !recipient || drafts.length === 0) return;
    // What this send covers, fixed now: the task the drafts belong to and their ids. A note added while the send is
    // pending is not in this prompt, so it must survive the clear below; a failed send clears nothing.
    const taskId = task.ID;
    const submitted = drafts;
    setSubmittingReview(true);
    setReviewError(null);
    try {
      const started = await sendToRecipient(buildReviewPrompt(submitted));
      const count = submitted.length;
      const chatName = recipient.title || "the chat";
      removeReviewDrafts(taskId, submitted.map((d) => d.id));
      // The drafts vanish from this tab and the run starts in another one: say so, and take the reviewer to the chat
      // that received it (a no-op when that chat is already in front).
      toast({
        variant: "success",
        title: "queued" in started ? `Review queued in ${chatName}` : `Review sent to ${chatName}`,
        description:
          `${count} comment${count === 1 ? "" : "s"}` + ("queued" in started ? " · it sends when the current run finishes" : ""),
      });
      useFocusedChatStore.getState().requestRevealChat(task.ID, recipient.chatId);
    } catch (err: unknown) {
      setReviewError(err instanceof Error ? err.message : String(err));
    } finally {
      setSubmittingReview(false);
    }
  };

  // "Draft with agent": a normal prompt to the task's own chat (G17). The reply is a chat turn; nothing fills the textarea.
  const [askingAgent, setAskingAgent] = useState(false);
  const draftWithAgent = async () => {
    if (!recipient || askingAgent) return;
    setAskingAgent(true);
    try {
      const started = await sendToRecipient(DRAFT_COMMIT_PROMPT);
      const chatName = recipient.title || "the chat";
      toast({
        variant: "success",
        title: "queued" in started ? `Draft request queued in ${chatName}` : `Draft request sent to ${chatName}`,
        description: "queued" in started ? "It sends when the current run finishes" : "The agent's reply appears in the chat",
      });
      useFocusedChatStore.getState().requestRevealChat(task.ID, recipient.chatId);
    } catch (err: unknown) {
      toast({ variant: "error", title: "Could not ask the agent", description: err instanceof Error ? err.message : String(err) });
    } finally {
      setAskingAgent(false);
    }
  };

  const refreshAll = () => {
    fetchFiles();
    wholeDiff.refresh();
  };

  const stagedCount = files?.filter((f) => f.staged).length ?? 0;
  // Why "Draft with agent" is unavailable (shown as its tooltip), or null when it can be used.
  const draftDisabledReason = stagedCount === 0 ? "Nothing staged" : recipient === null ? "No agent chat to ask" : null;
  // Item 8: a suggested message derived from the staged set itself
  // (lib/commit-suggestion.ts). Offered as a one-click fill rather than
  // placeholder text -- a placeholder vanishes on focus and can't be
  // acted on -- and only while the message is still empty, so it can
  // never overwrite something the user typed.
  const suggestion = suggestCommitMessage(files ?? []);
  const canCommit = stagedCount > 0 && message.trim() !== "" && !committing;
  const isEmpty = files !== null && files.length === 0;

  return (
    // A container, not the viewport, decides the header's layout: a split pane can be ~300 px wide inside a 1280 px window.
    <div className="@container/diff flex h-full flex-col" data-testid="diff-viewer-pane">
      <PaneHeader
        title="Diff"
        className="flex-col items-stretch @[40rem]/diff:flex-row @[40rem]/diff:items-center"
        actionsClassName="@max-[40rem]/diff:flex-wrap @max-[40rem]/diff:shrink"
        subtitle={
          <span
            className="whitespace-nowrap"
            data-testid="diff-stat"
            data-files={wholeDiff.stat.files}
            data-additions={wholeDiff.stat.additions}
            data-deletions={wholeDiff.stat.deletions}
            title={formatDiffStat(wholeDiff.stat)}
          >
            {wholeDiff.stat.files} file{wholeDiff.stat.files === 1 ? "" : "s"}{" "}
            <span className="text-diff-added">+{wholeDiff.stat.additions}</span>{" "}
            <span className="text-diff-removed">−{wholeDiff.stat.deletions}</span>
          </span>
        }
        actions={
          isMobile ? (
            <>
              <PrAction taskId={task.ID} workspaceId={task.WorkspaceID} title={task.Title} />
              <DiffHeaderMenu
                prefs={prefs}
                onChangePrefs={updatePrefs}
                onRefresh={refreshAll}
                refreshDisabled={!client || loading}
                taskId={task.ID}
                onSync={(mode) => {
                  setLastSyncMode(mode);
                  setSyncMode(mode);
                }}
              />
              <SyncDialog taskId={task.ID} mode={lastSyncMode} open={syncMode !== null} onOpenChange={(open) => !open && setSyncMode(null)} />
            </>
          ) : (
            <>
              <SegmentedToggle
                testId="diff-view-toggle"
                label="Diff view"
                value={prefs.view}
                onChange={(view) => updatePrefs({ view })}
                options={[
                  { value: "by-file", label: "By file" },
                  { value: "whole", label: "Whole diff" },
                ]}
              />
              <SegmentedToggle
                testId="diff-format-toggle"
                label="Diff layout"
                value={prefs.format}
                onChange={(format) => updatePrefs({ format })}
                options={[
                  { value: "line-by-line", label: "Unified" },
                  { value: "side-by-side", label: "Side by side" },
                ]}
              />
              <Button type="button" variant="ghost" size="icon-sm" aria-label="Refresh diff" title="Refresh" data-testid="diff-refresh" disabled={!client || loading} onClick={refreshAll}>
                <Icons.refresh aria-hidden />
              </Button>
              <GitActionsMenu taskId={task.ID} workspaceId={task.WorkspaceID} title={task.Title} />
            </>
          )
        }
      />

      <div ref={listRef} className="flex-1 overflow-auto p-4" data-testid="diff-file-list">
        {error && (
          <p className="text-ui-base text-destructive" data-testid="diff-error">
            {error}
          </p>
        )}
        {loading && files === null && <InlineSpinner label="Loading diff…" />}
        {!error && isEmpty && <EmptyState testId="diff-empty" title="No changes" />}

        {/*
          Whole-diff view: one render of task.diff, so a review can be read
          top to bottom without expanding files one at a time. It shares
          the per-file view's line-click-to-comment wiring -- the path
          comes from the clicked row's own file wrapper rather than from a
          React parent, since one render covers every file.
        */}
        {prefs.view === "whole" && !isEmpty && !error && (
          <div data-testid="whole-diff">
            {wholeDiff.diff === null ? (
              <InlineSpinner label="Loading diff…" />
            ) : (
              <DiffRender
                diff={wholeDiff.diff}
                outputFormat={prefs.format}
                testId="whole-diff-container"
                annotations={reviewAnnotations({
                  taskId: task.ID,
                  drafts,
                  pending,
                  withPath: true,
                  onCancelPending: () => setPending(null),
                  onAddDraft: addDraftFromPending,
                })}
                onSelectLine={(ref, element, extend) => {
                  const path = filePathForElement(element);
                  if (path) selectLine(path, ref, extend);
                }}
              />
            )}
            {wholeDiff.error && (
              <p className="text-ui-base text-destructive" data-testid="whole-diff-error">
                {wholeDiff.error}
              </p>
            )}
            {/* Until the diff is on screen the comments have no line to sit under: list them (DiffRender does the same for one it cannot place). */}
            {wholeDiff.diff === null && (
              <ReviewComments
                taskId={task.ID}
                drafts={drafts}
                pending={pending}
                onCancelPending={() => setPending(null)}
                onAddDraft={addDraftFromPending}
              />
            )}
          </div>
        )}

        {prefs.view === "by-file" &&
          files?.map((file) => (
            <FileRow
              onAddToChat={addToChat.canAdd ? addToChat.add : undefined}
              key={file.path}
              taskId={task.ID}
              file={file}
              diff={wholeDiff.diff === null ? null : (perFileDiffs.get(file.path) ?? "")}
              viewed={fileStates[file.path]?.viewed ?? false}
              collapsed={collapsed[file.path] ?? false}
              outputFormat={prefs.format}
              drafts={drafts.filter((d) => d.path === file.path)}
              pending={pending?.path === file.path ? pending : null}
              onSelectLine={(ref, extend) => selectLine(file.path, ref, extend)}
              onCancelPending={() => setPending(null)}
              onAddDraft={addDraftFromPending}
              onToggleCollapse={() =>
                setCollapsed((prev) => ({ ...prev, [file.path]: !(prev[file.path] ?? false) }))
              }
              onStage={(staged) => toggleStage(file, staged)}
              onMarkViewed={() =>
                setFileStates((prev) => ({
                  ...prev,
                  [file.path]: { viewed: true },
                }))
              }
              disabled={!client || stagingPaths.has(file.path)}
            />
          ))}
      </div>

      {(drafts.length > 0 || reviewError) && (
        <div className="relative z-10 border-t bg-background px-4 py-2" data-testid="review-bar">
          {reviewError && (
            <Alert variant="error" description={`Submit failed: ${reviewError}`} className="mb-2" testId="review-error" />
          )}
          <div className="flex items-center gap-2">
            <Button
              type="button"
              size="sm"
              disabled={!client || !recipient || drafts.length === 0 || submittingReview}
              onClick={() => void submitReview()}
              data-testid="submit-review-button"
            >
              {submittingReview ? "Submitting…" : `Submit review (${drafts.length})`}
            </Button>
            <span className="min-w-0 truncate text-ui-sm text-foreground-muted" data-testid="review-recipient">
              {recipient
                ? `Sent as one prompt to ${recipient.title || "the chat"}, then cleared`
                : recipientResult.kind === "unavailable" && recipientResult.reason === "no-chats"
                  ? "No chat to send to"
                  : "Not connected"}
            </span>
          </div>
        </div>
      )}

      {/*
        Staging is per file (the checkboxes live on the By-file rows), so the commit bar belongs to that view: in the
        whole-diff view it had no checkboxes next to it to explain "Commit (0 staged)".
      */}
      {prefs.view === "by-file" && (
      <div className="relative z-10 border-t bg-background px-4 py-3" data-testid="commit-bar">
        {lastCommit && (
          <p className="mb-2 text-ui-base text-foreground-subtle" data-testid="commit-success">
            Committed {lastCommit.subject} ({lastCommit.commit.slice(0, 8)}) — {lastCommit.files} file
            {lastCommit.files === 1 ? "" : "s"}
          </p>
        )}
        {commitError && (
          <p className="mb-2 text-ui-base text-destructive" data-testid="commit-error">
            {commitError}
          </p>
        )}
        <textarea
          className="mb-2 w-full rounded border p-2 text-ui-base"
          rows={2}
          placeholder="Commit message…"
          value={message}
          onChange={(e) => setMessage(e.target.value)}
          data-testid="commit-message"
        />
        <div className="flex items-center gap-2">
          <Button type="button" size="sm" disabled={!canCommit} onClick={commit} data-testid="commit-button">
            {committing ? "Committing…" : `Commit (${stagedCount} staged)`}
          </Button>
          <TooltipProvider>
            <Tooltip>
              <TooltipTrigger asChild>
                {/* A disabled button swallows pointer events: the span keeps the tooltip reachable. */}
                <span className="inline-flex" data-disabled-reason={draftDisabledReason ?? undefined}>
                  <Button
                    type="button"
                    variant="ghost"
                    size="sm"
                    disabled={draftDisabledReason !== null || askingAgent}
                    onClick={() => void draftWithAgent()}
                    data-testid="commit-draft-agent"
                  >
                    <Icons.draft aria-hidden="true" />
                    Draft with agent
                  </Button>
                </span>
              </TooltipTrigger>
              <TooltipContent>{draftDisabledReason ?? "Ask the agent to draft a message"}</TooltipContent>
            </Tooltip>
          </TooltipProvider>
          {suggestion && message.trim() === "" && (
            <Button
              type="button"
              variant="ghost"
              size="sm"
              onClick={() => setMessage(suggestion)}
              data-testid="commit-suggestion"
            >
              Use “{suggestion}”
            </Button>
          )}
        </div>
      </div>
      )}
    </div>
  );
}

/**
 * One collapsible file entry: header (stage checkbox, viewed toggle,
 * status, path), its diff2html render when expanded, and its review
 * drafts. Drafts render even while the file is *collapsed* -- Item 19's
 * scenario is that a draft survives collapsing, and hiding it would make
 * a surviving draft look lost.
 */
function FileRow({
  taskId,
  file,
  diff,
  viewed,
  collapsed,
  outputFormat,
  drafts,
  pending,
  onSelectLine,
  onCancelPending,
  onAddDraft,
  onToggleCollapse,
  onStage,
  onMarkViewed,
  onAddToChat,
  disabled,
}: {
  taskId: number;
  file: TaskFile;
  diff: string | null;
  viewed: boolean;
  collapsed: boolean;
  outputFormat: DiffOutputFormat;
  drafts: ReviewDraft[];
  pending: PendingComment | null;
  onSelectLine: (line: DiffLineRef, extend: boolean) => void;
  onCancelPending: () => void;
  onAddDraft: (body: string) => void;
  onToggleCollapse: () => void;
  onStage: (staged: boolean) => void;
  onMarkViewed: () => void;
  /** Present when the daemon accepts `file_ref` and a chat can receive it. */
  onAddToChat?: (ref: MentionRef) => void;
  disabled: boolean;
}) {

  return (
    <div className="mb-1 rounded-lg" data-testid={`diff-file-${file.path}`}>
      <div
        className={cn(
          "group flex h-8 items-center gap-2 rounded-lg px-2 transition-colors hover:bg-surface-hover",
          !collapsed && "bg-surface-hover",
        )}
      >
        <Checkbox
          checked={file.staged}
          disabled={disabled}
          onCheckedChange={(on) => onStage(on === true)}
          aria-label={`Stage ${file.path}`}
          data-testid={`stage-${file.path}`}
        />
        <button
          type="button"
          aria-expanded={!collapsed}
          className="flex min-w-0 flex-1 items-center gap-1.5 text-left text-ui-base"
          onClick={onToggleCollapse}
          data-testid={`diff-file-header-${file.path}`}
        >
          <Icons.chevronRight
            aria-hidden="true"
            className={cn("size-3.5 shrink-0 text-foreground-subtle transition-transform", !collapsed && "rotate-90")}
          />
          <span className="min-w-0 flex-1 truncate">{file.path}</span>
          <FileStatusMarker status={file.status} />
        </button>
        {onAddToChat && (
          <AddToChatButton
            label="Add to chat"
            disabledReason={file.status === "deleted" ? "Deleted in this task" : undefined}
            onAdd={() => onAddToChat({ path: file.path })}
            testId={`add-to-chat-${file.path}`}
          />
        )}
        <label className="flex shrink-0 items-center gap-1 text-ui-sm text-foreground-subtle">
          <Checkbox
            checked={viewed}
            onCheckedChange={onMarkViewed}
            data-testid={`viewed-${file.path}`}
          />
          viewed
        </label>
      </div>
      {!collapsed && (
        <div className="mt-1">
          {diff === null ? (
            <p className="text-ui-base text-foreground-subtle">Loading…</p>
          ) : diff === "" ? (
            <p className="text-ui-base text-foreground-subtle">No changes</p>
          ) : (
            <DiffRender
              diff={diff}
              outputFormat={outputFormat}
              onSelectLine={(line, _element, extend) => onSelectLine(line, extend)}
              annotations={reviewAnnotations({ taskId, drafts, pending, withPath: false, onCancelPending, onAddDraft })}
              renderHunkAction={
                onAddToChat && file.status !== "deleted"
                  ? (hunk) => (
                      <AddToChatButton
                        label="Add hunk to chat"
                        className="size-5"
                        onAdd={() => onAddToChat({ path: file.path, ...hunk })}
                        testId="add-hunk-to-chat"
                      />
                    )
                  : undefined
              }
              hideFileHeader
              testId={`diff-container-${file.path}`}
            />
          )}
        </div>
      )}
      {/* The diff shows the comments under their lines; with no diff on screen (collapsed, loading) they are listed here so a draft never looks lost. */}
      {(collapsed || !diff) && (
        <ReviewComments
          taskId={taskId}
          drafts={drafts}
          pending={pending}
          onCancelPending={onCancelPending}
          onAddDraft={onAddDraft}
        />
      )}
    </div>
  );
}

/**
 * The review drafts and the open composer as inline annotations for DiffRender: each sits right under the line it is
 * about. `withPath` is for the whole-diff render, which holds many files and finds the right one by name.
 */
function reviewAnnotations({
  taskId,
  drafts,
  pending,
  withPath,
  onCancelPending,
  onAddDraft,
}: {
  taskId: number;
  drafts: ReviewDraft[];
  pending: PendingComment | null;
  withPath: boolean;
  onCancelPending: () => void;
  onAddDraft: (body: string) => void;
}): DiffAnnotation[] {
  // A note (or the open composer) sits under the first line of its range, found by that line's number and text; the
  // excerpt's first line is that text, or a prefix of it when the excerpt limit cut it.
  const out: DiffAnnotation[] = drafts.map((draft) => ({
    id: draft.id,
    path: withPath ? draft.path : undefined,
    side: draft.side,
    line: draft.line,
    text: draft.snippet.split("\n")[0] ?? "",
    textIsPrefix: draft.snippetTruncated,
    node: (
      <ReviewAnnotationFrame>
        <ReviewDraftCard taskId={taskId} draft={draft} />
      </ReviewAnnotationFrame>
    ),
  }));
  if (pending) {
    out.push({
      // Keyed by where it sits, so the composer moves when the selection's first line does.
      id: `pending-comment:${pending.path}:${pending.side}:${pending.line ?? ""}`,
      path: withPath ? pending.path : undefined,
      side: pending.side,
      line: pending.line,
      text: pending.snippet.split("\n")[0] ?? "",
      textIsPrefix: pending.snippetTruncated,
      node: (
        <ReviewAnnotationFrame>
          <CommentComposer pending={pending} onCancel={onCancelPending} onAdd={onAddDraft} />
        </ReviewAnnotationFrame>
      ),
    });
  }
  return out;
}

/**
 * A two-or-more-option toggle rendered as one bordered group of pressed
 * buttons -- the shape file-editor-pane.tsx's Edit/Preview control
 * already uses, generalized here for Item 19's two toggles rather than
 * hand-rolled a third and fourth time. `aria-pressed` plus the disabled
 * active option is what makes the current value readable both to a screen
 * reader and to a test.
 */
function SegmentedToggle<T extends string>({
  value,
  options,
  onChange,
  label,
  testId,
}: {
  value: T;
  options: { value: T; label: string }[];
  onChange: (value: T) => void;
  label: string;
  testId: string;
}) {
  return (
    <div
      role="group"
      aria-label={label}
      data-testid={testId}
      data-value={value}
      className="flex h-7 items-center rounded-lg border border-input-border p-0.5"
    >
      {options.map((option) => (
        <button
          key={option.value}
          type="button"
          onClick={() => onChange(option.value)}
          disabled={value === option.value}
          aria-pressed={value === option.value}
          data-testid={`${testId}-${option.value}`}
          className="flex h-6 items-center rounded-md px-2 text-ui-sm font-medium disabled:pointer-events-none disabled:bg-muted"
        >
          {option.label}
        </button>
      ))}
    </div>
  );
}
