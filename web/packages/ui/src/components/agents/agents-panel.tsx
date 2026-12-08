import { useCallback, useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";

import { ArchiveFinishedDialog } from "@/components/tree-action-dialogs";
import { Button } from "@/components/ui/button";
import { EmptyState } from "@/components/ui/empty-state";
import { InlineSpinner } from "@/components/ui/inline-spinner";
import { useAgentMonitoring, useAgentTrackFocus } from "@/hooks/use-agent-monitoring";
import { TrackRows } from "@/components/chat-tracks";
import { childTrack, UNAVAILABLE_TRACKS, TRACK_LABELS } from "@/lib/chat-tracks";
import { type AgentTaskRow } from "@/lib/agent-monitoring";
import { ValidationBadge } from "@/components/validation/validation-badge";
import { relationStateTone, relationTypeLabel } from "@/components/task-related-section";
import type { ValidationView } from "@/lib/validation-types";
import type { DaemonEvents } from "@/hooks/use-daemon-events";
import { queryKeys } from "@/lib/query-keys";
import { useActiveInterval } from "@/hooks/use-page-active";
import type { Task } from "@/lib/types";
import { cn } from "@/lib/utils";
import type { WsClient } from "@/lib/ws-client";

interface WsClientLike {
  call(method: string, params?: unknown): Promise<any>;
}

function fmtElapsed(ms: number | null): string {
  if (ms === null) return "unavailable";
  if (ms < 1000) return `${ms}ms`;
  const sec = Math.floor(ms / 1000);
  if (sec < 60) return `${sec}s`;
  const min = Math.floor(sec / 60);
  const rem = sec % 60;
  if (min < 60) return rem > 0 ? `${min}m ${rem}s` : `${min}m`;
  const hr = Math.floor(min / 60);
  const remMin = min % 60;
  return remMin > 0 ? `${hr}h ${remMin}m` : `${hr}h`;
}

function fmtTokens(n: number | null | undefined): string {
  if (typeof n !== "number" || !Number.isFinite(n)) return "n/a";
  if (n >= 1_000_000) return `${(n / 1_000_000).toFixed(1)}M`;
  if (n >= 1_000) return `${(n / 1_000).toFixed(1)}k`;
  return String(Math.round(n));
}

function fmtCost(n: number | null | undefined): string {
  if (typeof n !== "number" || !Number.isFinite(n)) return "n/a";
  return `$${n.toFixed(4)}`;
}

function stateLabel(row: AgentTaskRow): string {
  const s = row.node.run.state as string;
  if (s === "waiting_permission") return "waiting permission";
  if (s === "waiting_question") return "waiting question";
  return s;
}

function stateClass(row: AgentTaskRow): string {
  const s = row.node.run.state as string;
  if (s === "error") return "bg-destructive/10 text-destructive border-destructive/30";
  if (s === "waiting_permission" || s === "waiting_question") return "bg-warning/10 text-warning-text border-warning/30";
  if (s === "running") return "bg-success/10 text-success border-success/30";
  return "bg-muted text-muted-foreground border-border";
}

function contextLabel(row: AgentTaskRow): string {
  if (!row.context) return "context unavailable";
  return `context ${Math.round(row.context.percent)}% (${fmtTokens(row.context.used)}/${fmtTokens(row.context.limit)})`;
}

export function AgentsPanelPane({
  client,
  task,
  events,
  onJumpToTask,
  onOpenIssue,
}: {
  client: WsClientLike | null;
  task: Task;
  events: DaemonEvents | null | undefined;
  onJumpToTask: (taskId: number) => void;
  onOpenIssue?: (issueNumber: number) => void;
}) {
  const queryClient = useQueryClient();
  const { model, treeQuery, stale, error: treeError, refresh } = useAgentMonitoring(client, task.ID, events);
  const validationsQuery = useQuery<ValidationView[]>({
    queryKey: queryKeys.validationList(task.ID),
    queryFn: async () => {
      if (!client) throw new Error("not connected");
      const raw = await client.call("validation.list", { taskId: task.ID });
      return Array.isArray(raw) ? (raw as ValidationView[]) : [];
    },
    enabled: !!client && Number.isFinite(task.ID) && task.ID > 0,
  });

  const overviewPollMs = useActiveInterval(60_000);
  const overviewQuery = useQuery<{ total?: number; done?: number; running?: number; blocked?: number; failed?: number; workstreams?: Array<{ authorTaskId: number; authorTitle?: string; lastBody?: string }>; recent?: Array<{ body?: string; authorTaskId: number; kind: string; mentionTaskId?: number }> }>({
    queryKey: queryKeys.treeOverview(task.ID),
    queryFn: async () => {
      if (!client) throw new Error("not connected");
      return await client.call("tree.overview", { taskId: task.ID }) as any;
    },
    enabled: !!client && Number.isFinite(task.ID) && task.ID > 0,
    // Refreshed with the shared debounced burst in useAgentMonitoring; tree posts emit no client event, so only a slow
    // fallback (it pauses in a background tab) catches them.
    refetchInterval: overviewPollMs,
  });
  const [category, selectCategory] = useAgentTrackFocus(task.ID);
  const [archiveFinishedOpen, setArchiveFinishedOpen] = useState(false);

  const stopRun = useCallback(
    async (runId: string) => {
      if (!client) return;
      try {
        await client.call("run.stop", { runId });
        void queryClient.invalidateQueries({ queryKey: queryKeys.runList() });
        void queryClient.invalidateQueries({ queryKey: queryKeys.taskTree(task.ID) });
      } catch (err) {
        console.error("run.stop failed", err);
      }
    },
    [client, queryClient, task.ID],
  );

  if (!client && !model) {
    return <EmptyState title="Not connected" description="Connect to a daemon to view agents." />;
  }

  if (treeError && !model) {
    return <div className="p-4 text-ui-sm"><p>Could not load child tasks. No count is reported.</p><Button size="sm" variant="outline" onClick={refresh}>Retry</Button></div>;
  }
  if (treeQuery.isLoading || !model) {
    return (
      <div className="flex h-full items-center justify-center p-6">
        <InlineSpinner label="Loading agents…" />
      </div>
    );
  }

  const isRemote = (row: AgentTaskRow) => row.node.remote === true || row.node.id < 0;

  return (
    <div className="flex h-full min-h-0 flex-col" data-testid="agents-panel">
      <div className="border-b px-4 py-3">
        <div className="flex items-center justify-between gap-2">
          <div>
            <h2 className="text-ui-sm font-medium">Agents</h2>
            <p className="text-ui-xs text-muted-foreground">Live task tree for this work item.</p>
          </div>
          <div className="flex items-center gap-2 text-ui-xs">
            {stale && <span className="rounded border px-2 py-0.5 text-muted-foreground">Stale</span>}
            {treeError && <Button size="sm" variant="outline" onClick={refresh}>Refresh error · Retry</Button>}
            <Button size="sm" variant="outline" onClick={() => setArchiveFinishedOpen(true)}>
              Archive finished
            </Button>
          </div>
        </div>
        <div className="mt-2 flex flex-wrap gap-x-4 gap-y-1 text-ui-xs text-muted-foreground">
          <span>Owner phase: {model.ownerReport ? String((model.ownerReport as any).phase ?? "reported") : "not reported"}</span>
          <span>Accepted/planned: {model.ownerReport ? "reported" : "not reported"}</span>
          <span>{model.rows.some((r:any) => r.kind === "provider-subagent") ? "Provider subagent feed: live" : "Provider subagent feed: unavailable"}</span>
          <span>{model.backgroundWork.length > 0 ? `Watched background jobs: ${model.backgroundWork.length}` : "Watched background jobs: unavailable"}</span>
        </div>
      </div>
      {overviewQuery.data && (
        <div className="border-b px-4 py-3" data-testid="agents-board">
          <div className="mb-2 text-ui-xs font-medium text-muted-foreground">Board</div>
          <div className="flex flex-wrap gap-2 text-ui-xs">
            <span className="rounded border px-2 py-1">Done {overviewQuery.data.done ?? 0}/{overviewQuery.data.total ?? 0}</span>
            {(overviewQuery.data.running ?? 0) > 0 && <span className="rounded border px-2 py-1">Running {overviewQuery.data.running}</span>}
            {(overviewQuery.data.blocked ?? 0) > 0 && <span className="rounded border border-warning/30 bg-warning/10 px-2 py-1 text-warning-text">Blocked {overviewQuery.data.blocked}</span>}
            {(overviewQuery.data.failed ?? 0) > 0 && <span className="rounded border border-destructive/30 bg-destructive/10 px-2 py-1 text-destructive">Failed {overviewQuery.data.failed}</span>}
          </div>
          {(overviewQuery.data.workstreams?.length ?? 0) > 0 && (
            <div className="mt-2 space-y-1">
              {overviewQuery.data.workstreams!.map((ws) => (
                <div key={ws.authorTaskId} className="text-ui-xs text-muted-foreground">
                  <span className="font-medium text-foreground">{ws.authorTitle || `Task ${ws.authorTaskId}`}</span>
                  {ws.lastBody ? <span>: {ws.lastBody}</span> : null}
                </div>
              ))}
            </div>
          )}
        </div>
      )}
      <div className="flex shrink-0 gap-2 overflow-x-auto border-b p-2" aria-label="Agent branches">
        {(["children", "provider", "background", "todos"] as const).map((id) => <Button key={id} size="sm" variant={category === id ? "secondary" : "ghost"} aria-pressed={category === id} onClick={() => selectCategory(id)}>{TRACK_LABELS[id]}</Button>)}
      </div>
      <div className="min-h-0 flex-1 overflow-auto p-2">
        {category !== "children" ? <TrackRows track={UNAVAILABLE_TRACKS.find((t) => t.category === category)!} /> : <>
        <p className="px-3 py-2 text-ui-xs text-muted-foreground" data-testid="agents-child-summary">Child tasks · {childTrack(model, task.ID, "ready").summary}</p>
        {model.rows.length === 0 ? (
          <EmptyState title="No agents" description="No tasks in this tree." />
        ) : (
          <div className="space-y-1" role="tree" aria-label="Agent task tree">
            {model.rows.map((row) => {
              const runId = row.run?.ID;
              const remote = isRemote(row);
              const canStop = !remote && !!runId && (row.node.run.state as string) === "running";
              const pendingQuestions = (row.node.run as unknown as { pendingQuestions?: number }).pendingQuestions ?? 0;
              return (
                <div
                  key={row.key}
                  role="treeitem"
                  tabIndex={0}
                  className={cn(
                    "rounded-md border px-3 py-2 text-ui-sm focus:outline-none focus:ring-2 focus:ring-ring",
                    (row.node.run.state as string) === "error" && "border-destructive/40",
                  )}
                  style={{ marginLeft: `${Math.min(row.node.depth, 6) * 16}px` }}
                  data-testid="agent-row"
                  data-task-id={row.node.id}
                >
                  <div className="flex flex-wrap items-center gap-2">
                    <span className="font-medium">{row.node.title || `Task ${row.node.id}`}</span>
                    <span className={cn("inline-flex items-center rounded border px-1.5 py-0.5 text-ui-xs", stateClass(row))}>
                      {stateLabel(row)}
                    </span>
                    {row.profileName && <span className="rounded border px-1.5 py-0.5 text-ui-xs text-muted-foreground">{row.profileName}</span>}
                    {row.node.depth === 0 && (
                      <span data-testid="agent-validation-badge">
                        <ValidationBadge validations={validationsQuery.data} />
                      </span>
                    )}
                    {row.model && <span className="text-ui-xs text-muted-foreground">{row.model}</span>}
                    {remote && <span className="rounded border px-1.5 py-0.5 text-ui-xs text-muted-foreground">Read-only remote</span>}
                  </div>
                  <div className="mt-1 flex flex-wrap gap-x-3 gap-y-1 text-ui-xs text-muted-foreground">
                    <span>elapsed {fmtElapsed(row.elapsedMs)}</span>
                    <span>{contextLabel(row)}</span>
                    <span>own in {fmtTokens(row.ownUsage.inputTokens)} / out {fmtTokens(row.ownUsage.outputTokens)}</span>
                    <span>subtree cost {fmtCost(row.subtreeUsage.costUsd)}</span>
                    {row.node.run.pendingPermissions > 0 && <span>{row.node.run.pendingPermissions} pending approvals</span>}
                    {pendingQuestions > 0 && <span>{pendingQuestions} pending question{pendingQuestions === 1 ? "" : "s"}</span>}
                  </div>
                  {(() => {
                    const edges = (treeQuery.data?.relations ?? []).filter((e) => e.fromTaskId === row.node.id);
                    if (edges.length === 0) return null;
                    return (
                      <div className="mt-2 flex flex-wrap items-center gap-1.5" data-testid="agent-row-relations">
                        {edges.map((edge, idx) => {
                          const canJump = typeof edge.toTaskId === "number" && edge.toTaskId > 0 && !edge.targetArchived && edge.type !== "remote";
                          const label = `${relationTypeLabel(edge)} ${edge.targetTitle || (edge.toTaskId ? `#${edge.toTaskId}` : "")}`;
                          const shortSha = edge.commitSha ? edge.commitSha.slice(0, 7) : "";
                          return canJump ? (
                            <button
                              key={`${edge.fromTaskId}-${edge.type}-${edge.toTaskId ?? idx}-${idx}`}
                              type="button"
                              data-testid="agent-relation-edge"
                              data-relation-type={edge.type}
                              onClick={() => onJumpToTask(edge.toTaskId!)}
                              className="inline-flex max-w-[18rem] items-center gap-1 rounded-full border border-border bg-surface px-2 py-0.5 text-ui-caption text-foreground transition-colors hover:bg-hover"
                            >
                              <span className="truncate">{label}</span>
                              {shortSha && <span className="font-mono text-muted-foreground">{shortSha}</span>}
                              {edge.state && (
                                <span className={cn("rounded border px-1", relationStateTone(edge.state))}>{edge.state}</span>
                              )}
                            </button>
                          ) : (
                            <span
                              key={`${edge.fromTaskId}-${edge.type}-${edge.remoteTaskId ?? idx}-${idx}`}
                              data-testid="agent-relation-edge"
                              data-relation-type={edge.type}
                              className="inline-flex max-w-[18rem] items-center gap-1 rounded-full border border-border bg-surface px-2 py-0.5 text-ui-caption text-foreground-muted"
                            >
                              <span className="truncate">{label}</span>
                              {edge.hostAlias && <span className="text-muted-foreground">({edge.hostAlias})</span>}
                              {edge.state && (
                                <span className={cn("rounded border px-1", relationStateTone(edge.state))}>{edge.state}</span>
                              )}
                            </span>
                          );
                        })}
                        {onOpenIssue &&
                          Array.from(new Set(edges.map((e) => e.issueNumber).filter((n): n is number => typeof n === "number" && n > 0))).map(
                            (issueNum) => (
                              <button
                                key={`edge-issue-${issueNum}`}
                                type="button"
                                data-testid="agent-relation-issue-link"
                                onClick={() => onOpenIssue(issueNum)}
                                className="inline-flex items-center gap-1 rounded-full border border-border bg-muted px-2 py-0.5 text-ui-caption font-medium text-foreground hover:bg-hover"
                              >
                                Issue #{issueNum}
                              </button>
                            ),
                          )}
                      </div>
                    );
                  })()}
                  {!remote && (
                    <div className="mt-2 flex gap-2">
                      <Button size="sm" variant="outline" onClick={() => onJumpToTask(row.node.id)}>
                        Open chat
                      </Button>
                      {canStop && runId && (
                        <Button size="sm" variant="outline" onClick={() => void stopRun(runId)}>
                          Stop
                        </Button>
                      )}
                    </div>
                  )}
                </div>
              );
            })}
          </div>
        )}
        </>}
      </div>
      <ArchiveFinishedDialog
        client={client as unknown as WsClient | null}
        task={task}
        open={archiveFinishedOpen}
        onOpenChange={setArchiveFinishedOpen}
        onArchived={() => {
          void queryClient.invalidateQueries({ queryKey: queryKeys.taskTree(task.ID) });
          void queryClient.invalidateQueries({ queryKey: queryKeys.runList() });
        }}
      />
    </div>
  );
}
