import { useCallback, useEffect, useMemo, useState } from "react";

import { buildAgentMonitoring, type AgentTaskRow } from "@/lib/agent-monitoring";
import type { DaemonEvents } from "@/hooks/use-daemon-events";
import { useProfileList } from "@/hooks/use-profiles";
import { useTaskLineage } from "@/hooks/use-task-lineage";
import type { RunSummary, Task } from "@/lib/types";
import type { WsClientLike } from "@/lib/ws-client";
import { cn } from "@/lib/utils";
import { Button } from "@/components/ui/button";
import { EmptyState } from "@/components/ui/empty-state";
import { InlineSpinner } from "@/components/ui/inline-spinner";

const REFETCH_DEBOUNCE_MS = 150;

function stateLabel(row: AgentTaskRow): string {
  const s = row.node.run.state as string;
  if (s === "waiting_permission") return "waiting permission";
  if (s === "waiting_question") return "waiting question";
  if (s === "running") return "running";
  if (s === "error") return "failed";
  if (s === "done") return "done";
  if (s === "idle") return "idle";
  if (s === "stopped") return "stopped";
  return s;
}

function stateClass(row: AgentTaskRow): string {
  const s = row.node.run.state as string;
  if (s === "error") return "bg-destructive/10 text-destructive border-destructive/30";
  if (s === "running") return "bg-primary/10 text-primary border-primary/30";
  if (s === "waiting_permission" || s === "waiting_question") return "bg-amber-500/10 text-amber-700 dark:text-amber-300 border-amber-500/30";
  if (s === "done") return "bg-emerald-500/10 text-emerald-700 dark:text-emerald-300 border-emerald-500/30";
  return "bg-muted text-muted-foreground border-border";
}

function fmtTokens(n: number | null | undefined): string {
  if (typeof n !== "number" || !Number.isFinite(n)) return "unknown";
  if (n >= 1_000_000) return `${(n / 1_000_000).toFixed(1)}M`;
  if (n >= 1_000) return `${(n / 1_000).toFixed(1)}k`;
  return String(Math.round(n));
}

function fmtCost(n: number | null | undefined): string {
  if (typeof n !== "number" || !Number.isFinite(n)) return "unknown";
  return `$${n.toFixed(4)}`;
}

function fmtElapsed(ms: number | null): string {
  if (ms === null) return "unknown";
  const totalSec = Math.max(0, Math.floor(ms / 1000));
  const m = Math.floor(totalSec / 60);
  const s = totalSec % 60;
  if (m >= 60) {
    const h = Math.floor(m / 60);
    return `${h}h ${m % 60}m`;
  }
  if (m > 0) return `${m}m ${s}s`;
  return `${s}s`;
}

function contextLabel(row: AgentTaskRow): string {
  if (!row.context) return "context unavailable";
  return `${Math.round(row.context.percent)}% (${fmtTokens(row.context.used)}/${fmtTokens(row.context.limit)})`;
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
  const lineage = useTaskLineage(client, task, events);
  const profiles = useProfileList();
  const [runs, setRuns] = useState<RunSummary[]>([]);
  const [runsError, setRunsError] = useState<string | null>(null);
  const [stale, setStale] = useState(false);

  const fetchRuns = useCallback(() => {
    if (!client) return;
    client
      .call<RunSummary[]>("run.list")
      .then((raw) => {
        setRuns(raw ?? []);
        setRunsError(null);
        setStale(false);
      })
      .catch((err) => {
        console.error("run.list failed", err);
        setRunsError(err instanceof Error ? err.message : String(err));
        setStale(true);
      });
  }, [client]);

  useEffect(() => {
    fetchRuns();
    if (!events) return;
    let timer: ReturnType<typeof setTimeout> | null = null;
    const schedule = () => {
      if (timer) clearTimeout(timer);
      timer = setTimeout(() => {
        timer = null;
        fetchRuns();
      }, REFETCH_DEBOUNCE_MS);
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
    return () => {
      if (timer) clearTimeout(timer);
      for (const off of offs) off();
    };
  }, [events, fetchRuns]);

  const now = Date.now();
  const model = useMemo(() => {
    if (!lineage.nodes) return null;
    return buildAgentMonitoring({
      tree: { nodes: lineage.nodes, truncated: false },
      runs,
      profiles,
      now,
    });
  }, [lineage.nodes, runs, profiles, now]);

  const stopRun = useCallback(
    async (runId: string) => {
      if (!client) return;
      try {
        await client.call("run.stop", { runId });
      } catch (err) {
        console.error("run.stop failed", err);
      }
    },
    [client],
  );

  if (!client) {
    return <EmptyState title="Not connected" description="Connect to a daemon to view agents." />;
  }

  if (!model) {
    return (
      <div className="flex h-full items-center justify-center p-6">
        <InlineSpinner label="Loading agents…" />
      </div>
    );
  }

  return (
    <div className="flex h-full min-h-0 flex-col" data-testid="agents-panel">
      <div className="border-b px-4 py-3">
        <div className="flex items-center justify-between gap-2">
          <div>
            <h2 className="text-sm font-medium">Agents</h2>
            <p className="text-xs text-muted-foreground">Live task tree for this work item.</p>
          </div>
          <div className="flex items-center gap-2 text-xs">
            {stale && <span className="rounded border px-2 py-0.5 text-muted-foreground">Stale</span>}
            {runsError && <span className="rounded border border-destructive/30 px-2 py-0.5 text-destructive">Refresh error</span>}
          </div>
        </div>
        <div className="mt-2 flex flex-wrap gap-x-4 gap-y-1 text-xs text-muted-foreground">
          <span>Owner phase: {model.ownerReport ? String((model.ownerReport as any).phase ?? "reported") : "not reported"}</span>
          <span>Accepted/planned: {model.ownerReport ? "reported" : "not reported"}</span>
          <span>No native subagent feed</span>
          <span>No watched background jobs</span>
        </div>
      </div>
      <div className="min-h-0 flex-1 overflow-auto p-2">
        {model.rows.length === 0 ? (
          <EmptyState title="No agents" description="No tasks in this tree." />
        ) : (
          <div className="space-y-1" role="tree" aria-label="Agent task tree">
            {model.rows.map((row) => {
              const runId = row.run?.ID;
              const canStop = !!runId && (row.node.run.state as string) === "running";
              const pendingQuestions = (row.node.run as unknown as { pendingQuestions?: number }).pendingQuestions ?? 0;
              return (
                <div
                  key={row.key}
                  role="treeitem"
                  tabIndex={0}
                  className={cn(
                    "rounded-md border px-3 py-2 text-sm focus:outline-none focus:ring-2 focus:ring-ring",
                    (row.node.run.state as string) === "error" && "border-destructive/40",
                  )}
                  style={{ marginLeft: `${Math.min(row.node.depth, 6) * 16}px` }}
                  data-testid="agent-row"
                  data-task-id={row.node.id}
                >
                  <div className="flex flex-wrap items-center gap-2">
                    <span className="font-medium">{row.node.title || `Task ${row.node.id}`}</span>
                    <span className={cn("inline-flex items-center rounded border px-1.5 py-0.5 text-[11px]", stateClass(row))}>
                      {stateLabel(row)}
                    </span>
                    {row.profileName && <span className="rounded border px-1.5 py-0.5 text-[11px] text-muted-foreground">{row.profileName}</span>}
                    {row.model && <span className="text-xs text-muted-foreground">{row.model}</span>}
                  </div>
                  <div className="mt-1 flex flex-wrap gap-x-3 gap-y-1 text-xs text-muted-foreground">
                    <span>elapsed {fmtElapsed(row.elapsedMs)}</span>
                    <span>{contextLabel(row)}</span>
                    <span>own in {fmtTokens(row.ownUsage.inputTokens)} / out {fmtTokens(row.ownUsage.outputTokens)}</span>
                    <span>subtree cost {fmtCost(row.subtreeUsage.costUsd)}</span>
                    {row.node.run.pendingPermissions > 0 && <span>{row.node.run.pendingPermissions} pending approvals</span>}
                    {pendingQuestions > 0 && <span>{pendingQuestions} pending questions</span>}
                  </div>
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
                </div>
              );
            })}
          </div>
        )}
      </div>
    </div>
  );
}
