import { useEffect, useMemo, useState } from "react";
import { skipToken, useQuery, useQueryClient, queryOptions } from "@tanstack/react-query";
import type { DaemonEvents } from "@/hooks/use-daemon-events";
import { useProfileList } from "@/hooks/use-profiles";
import { buildAgentMonitoring } from "@/lib/agent-monitoring";
import { queryKeys } from "@/lib/query-keys";
import type { TaskTreeResult } from "@/lib/task-lineage";
import type { TrackCategory } from "@/lib/chat-tracks";
import type { RunSummary } from "@/lib/types";
import type { WsClientLike } from "@/lib/ws-client";

export function agentTreeQueryOptions(client: Pick<WsClientLike, "call"> | null, taskId: number) {
  return queryOptions({
    queryKey: queryKeys.taskTree(taskId),
    queryFn: async ({ signal }) => {
      if (!client) throw new Error("Not connected");
      const tree = await client.call<TaskTreeResult>("task.tree", { taskId });
      signal.throwIfAborted();
      return tree;
    },
    enabled: !!client && taskId > 0,
  });
}

/** Shared by the rail and Agents. DaemonQueryProvider owns the daemon boundary;
 * task.tree owns the task boundary. Never use placeholderData from another task. */
export function useAgentMonitoring(
  client: Pick<WsClientLike, "call"> | null,
  taskId: number,
  events?: DaemonEvents | null,
) {
  const queryClient = useQueryClient();
  const profiles = useProfileList();
  const [staleAt, setStaleAt] = useState(0);
  const treeQuery = useQuery(agentTreeQueryOptions(client, taskId));
  const runsQuery = useQuery({
    queryKey: queryKeys.runList(),
    queryFn: async ({ signal }) => {
      if (!client) throw new Error("Not connected");
      const runs = await client.call<RunSummary[]>("run.list", undefined, {
        signal,
      });
      signal.throwIfAborted();
      return runs ?? [];
    },
    enabled: !!client,
  });
  useEffect(() => {
    if (!events) return;
    let timer: ReturnType<typeof setTimeout> | undefined;
    const refresh = () => {
      clearTimeout(timer);
      // Cancel an older snapshot before scheduling its replacement. Even a
      // transport that cannot cancel RPCs cannot commit that old answer.
      void queryClient.cancelQueries({ queryKey: queryKeys.taskTree(taskId) });
      void queryClient.cancelQueries({ queryKey: queryKeys.runList() });
      timer = setTimeout(() => {
        void queryClient.invalidateQueries({
          queryKey: queryKeys.taskTree(taskId),
        });
        void queryClient.invalidateQueries({ queryKey: queryKeys.runList() });
      }, 150);
    };
    const offs = [
      "run.status",
      "task.created",
      "task.updated",
      "task.archived",
      "task.deleted",
      "permission.pending",
      "question.pending",
      "event.dropped",
    ].map((topic) => events.subscribe(topic, refresh));
    offs.push(
      events.subscribe("connection.closed", () => {
        setStaleAt(Date.now());
        clearTimeout(timer);
        void queryClient.cancelQueries({
          queryKey: queryKeys.taskTree(taskId),
        });
      }),
    );
    offs.push(
      events.subscribe("connection.ready", () => {
        refresh();
      }),
    );
    return () => {
      clearTimeout(timer);
      offs.forEach((off) => off());
    };
  }, [events, taskId, queryClient]);
  const model = useMemo(
    () =>
      treeQuery.data?.nodes
        ? buildAgentMonitoring({
            tree: treeQuery.data,
            runs: runsQuery.data ?? [],
            profiles,
            now: Date.now(),
          })
        : null,
    [treeQuery.data, runsQuery.data, profiles],
  );
  const refresh = () => {
    void treeQuery.refetch();
    void runsQuery.refetch();
  };
  return {
    model,
    treeQuery,
    runsQuery,
    refresh,
    stale:
      !client ||
      (staleAt > 0 && treeQuery.dataUpdatedAt <= staleAt) ||
      (treeQuery.isStale && treeQuery.isFetching),
    error: treeQuery.error ?? runsQuery.error,
  };
}

/** Layout selection only; it never writes to the task or provider. */
export function useAgentTrackFocus(taskId: number) {
  const queryClient = useQueryClient();
  const { data = "children" } = useQuery<TrackCategory>({
    queryKey: queryKeys.agentTrackFocus(taskId),
    initialData: "children",
    queryFn: skipToken,
    enabled: false,
  });
  return [
    data,
    (category: TrackCategory) =>
      queryClient.setQueryData(queryKeys.agentTrackFocus(taskId), category),
  ] as const;
}
