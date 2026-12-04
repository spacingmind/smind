import { useCallback, useEffect, useMemo, useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";

import { ArchiveFinishedDialog } from "@/components/tree-action-dialogs";
import { Button } from "@/components/ui/button";
import { EmptyState } from "@/components/ui/empty-state";
import { InlineSpinner } from "@/components/ui/inline-spinner";
import { useProfileList } from "@/hooks/use-profiles";
import { buildAgentMonitoring, type AgentTaskRow } from "@/lib/agent-monitoring";
import type { DaemonEvents } from "@/hooks/use-daemon-events";
import { queryKeys } from "@/lib/query-keys";
import type { TaskTreeResult } from "@/lib/task-lineage";
import type { RunSummary, Task } from "@/lib/types";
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
}: {
  client: WsClientLike | null;
  task: Task;
  events: DaemonEvents | null | undefined;
  onJumpToTask: (taskId: number) => void;
}) {
  const queryClient = useQueryClient();
  const profiles = useProfileList();
  const [stale, setStale] = useState(false);
  const [archiveFinishedOpen, setArchiveFinishedOpen] = useState(false);

  const treeQuery = useQuery({
    queryKey: queryKeys.taskTree(task.ID),
    queryFn: async () => {
      if (!client) throw new Error("not connected");
      const res = await client.call("task.tree", { taskId: task.ID }) as TaskTreeResult;
      return res;
    },
    enabled: !!client && Number.isFinite(task.ID) && task.ID > 0,
  });

  const runsQuery = useQuery({
    queryKey: queryKeys.runList(),
    queryFn: async () => {
      if (!client) throw new Error("not connected");
      const raw = await client.call("run.list") as RunSummary[];
      return raw ?? [];
    },
    enabled: !!client,
  });

  useEffect(() => {
    if (!events) return;
    let timer: ReturnType<typeof setTimeout> | null = null;
    const schedule = () => {
      if (timer) clearTimeout(timer);
      timer = setTimeout(() => {
        timer = null;
        void queryClient.invalidateQueries({ queryKey: queryKeys.taskTree(task.ID) });
        void queryClient.invalidateQueries({ queryKey: queryKeys.runList() });
        setStale(false);
      }, 200);
    };
    const markStale = () => setStale(true);
    const offs = [
      "run.status",
      "task.created",
      "task.updated",
      "task.archived",
      "task.deleted",
      "permission.pending",
      "event.dropped",
    ].map((t) => events.subscribe(t, schedule));
    offs.push(events.subscribe("connection.closed", markStale));
    offs.push(
      events.subscribe("connection.ready", () => {
        setStale(false);
        schedule();
      }),
    );
    return () => {
      if (timer) clearTimeout(timer);
      for (const off of offs) off();
    };
  }, [events, queryClient, task.ID]);

  const now = Date.now();
  const model = useMemo(() => {
    const tree = treeQuery.data;
    if (!tree?.nodes) return null;
    return buildAgentMonitoring({
      tree: { nodes: tree.nodes, truncated: tree.truncated },
      runs: runsQuery.data ?? [],
      profiles,
      now,
    });
  }, [treeQuery.data, runsQuery.data, profiles, now]);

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

  if (!client) {
    return <EmptyState title="Not connected" description="Connect to a daemon to view agents." />;
  }

  if (treeQuery.isLoading || !model) {
    return (
      <div className="flex h-full items-center justify-center p-6">
        <InlineSpinner label="Loading agents…" />
      </div>
    );
  }

  const treeError = treeQuery.error ?? runsQuery.error;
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
            {treeError && <span className="rounded border border-destructive/30 px-2 py-0.5 text-destructive">Refresh error</span>}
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
      <div className="min-h-0 flex-1 overflow-auto p-2">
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
