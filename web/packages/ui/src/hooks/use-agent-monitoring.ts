import { useEffect, useMemo, useRef, useState } from "react";
import { skipToken, useQuery, useQueryClient, queryOptions, type QueryClient } from "@tanstack/react-query";
import type { DaemonEvents } from "@/hooks/use-daemon-events";
import { useProfileList } from "@/hooks/use-profiles";
import { eventParentTaskId, eventTaskId } from "@/lib/event-scope";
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
      const tree = await client.call<TaskTreeResult>("task.tree", { taskId }, { signal });
      signal.throwIfAborted();
      return tree;
    },
    enabled: !!client && taskId > 0,
  });
}

const REFRESH_DEBOUNCE_MS = 150;
// The rail and the Agents tab both mount the hook for one task: one debounce timer per (client, task), so N mounts
// still cost one cancel + one refetch per burst of events.
const pendingRefresh = new WeakMap<QueryClient, Map<number, ReturnType<typeof setTimeout>>>();

function scheduleRefresh(queryClient: QueryClient, taskId: number, getTreeTaskIds: () => readonly number[]) {
  let timers = pendingRefresh.get(queryClient);
  if (!timers) pendingRefresh.set(queryClient, (timers = new Map()));
  clearTimeout(timers.get(taskId));
  // Cancel an older snapshot before scheduling its replacement. Even a
  // transport that cannot cancel RPCs cannot commit that old answer.
  const runIds = getTreeTaskIds();
  void queryClient.cancelQueries({ queryKey: queryKeys.taskTree(taskId) });
  if (runIds.length > 0) {
    void queryClient.cancelQueries({ queryKey: queryKeys.runListForTasks(runIds), exact: true });
  }
  const map = timers;
  map.set(
    taskId,
    setTimeout(() => {
      map.delete(taskId);
      void queryClient.invalidateQueries({ queryKey: queryKeys.taskTree(taskId) });
      const currentRunIds = getTreeTaskIds();
      if (currentRunIds.length > 0) {
        void queryClient.invalidateQueries({ queryKey: queryKeys.runListForTasks(currentRunIds), exact: true });
      }
      // Same burst, same timer: the Agents board overview refreshes here, not on its own interval.
      void queryClient.invalidateQueries({ queryKey: queryKeys.treeOverview(taskId) });
    }, REFRESH_DEBOUNCE_MS),
  );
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
  // Only the shown tree's runs (`run.list {taskIds}`), not every run in the registry; waits for the tree.
  const treeTaskIds = useMemo(
    () => (treeQuery.data?.nodes ?? []).map((n) => n.id).sort((a, b) => a - b),
    [treeQuery.data],
  );
  const runsQuery = useQuery({
    queryKey: queryKeys.runListForTasks(treeTaskIds),
    queryFn: async ({ signal }) => {
      if (!client) throw new Error("Not connected");
      const runs = await client.call<RunSummary[]>("run.list", { taskIds: treeTaskIds }, { signal });
      signal.throwIfAborted();
      return runs ?? [];
    },
    enabled: !!client && treeTaskIds.length > 0,
  });
  // Task ids of the shown tree: an event for any other task cannot change this view.
  const treeIds = useRef<Set<number>>(new Set());
  treeIds.current = new Set(treeQuery.data?.nodes?.map((n) => n.id) ?? []);
  const treeTaskIdsRef = useRef<readonly number[]>(treeTaskIds);
  treeTaskIdsRef.current = treeTaskIds;
  useEffect(() => {
    if (!events) return;
    const refresh = () => scheduleRefresh(queryClient, taskId, () => treeTaskIdsRef.current);
    const scoped = (payload: unknown) => {
      const id = eventTaskId(payload);
      const parentId = eventParentTaskId(payload);
      if (id !== null && id !== taskId && !treeIds.current.has(id)) {
        if (parentId === null || (parentId !== taskId && !treeIds.current.has(parentId))) return;
      }
      refresh();
    };
    const offs = [
      "task.created",
      "task.updated",
      "task.archived",
      "task.deleted",
      "run.status",
      "permission.pending",
      "question.pending",
    ].map((topic) => events.subscribe(topic, scoped));
    offs.push(events.subscribe("event.dropped", refresh));
    offs.push(
      events.subscribe("connection.closed", () => {
        setStaleAt(Date.now());
        void queryClient.cancelQueries({
          queryKey: queryKeys.taskTree(taskId),
        });
      }),
    );
    offs.push(events.subscribe("connection.ready", refresh));
    return () => {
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
