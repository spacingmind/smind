import { useEffect } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";

import type { DaemonEvents } from "@/hooks/use-daemon-events";
import { eventParentTaskId, eventTaskId } from "@/lib/event-scope";
import { queryKeys } from "@/lib/query-keys";
import type { Task } from "@/lib/types";
import type { WsClientLike } from "@/lib/ws-client";

const RELATION_TOPICS = [
  "task.created",
  "task.updated",
  "task.archived",
  "task.deleted",
  "task.git",
  "validation.updated",
  "run.status",
  "connection.ready",
] as const;

export function useTaskRelations(
  client: Pick<WsClientLike, "call"> | null,
  taskId: number,
  events?: DaemonEvents | null,
) {
  const queryClient = useQueryClient();
  const query = useQuery<Task>({
    queryKey: queryKeys.taskRelations(taskId),
    queryFn: async ({ signal }) => {
      if (!client) throw new Error("not connected");
      return await client.call<Task>("task.get", { id: taskId }, { signal });
    },
    enabled: !!client && Number.isFinite(taskId) && taskId > 0,
  });

  useEffect(() => {
    if (!events || !taskId) return;
    let timer: ReturnType<typeof setTimeout> | undefined;
    const refresh = (payload?: unknown) => {
      const id = eventTaskId(payload);
      const parentId = eventParentTaskId(payload);
      // task.*/task.git/run.status/validation.updated fire for any task: only the shown task (or its direct child) matters.
      if (id !== null && id !== taskId && parentId !== taskId) return;
      clearTimeout(timer);
      timer = setTimeout(() => {
        void queryClient.invalidateQueries({ queryKey: queryKeys.taskRelations(taskId) });
      }, 200);
    };
    const offs = RELATION_TOPICS.map((topic) => events.subscribe(topic, refresh));
    return () => {
      clearTimeout(timer);
      offs.forEach((off) => off());
    };
  }, [events, taskId, queryClient]);

  return {
    relations: query.data?.relations ?? [],
    issueNumbers: query.data?.issueNumbers ?? [],
    validations: query.data?.validations ?? [],
    prSummary: query.data?.prSummary ?? null,
    isLoading: query.isLoading,
    error: query.error,
  };
}

export function useIssueTasks(
  client: Pick<WsClientLike, "call"> | null,
  workspaceId: number,
  issueNumber: number,
  events?: DaemonEvents | null,
) {
  const queryClient = useQueryClient();
  const query = useQuery<Task[]>({
    queryKey: queryKeys.issueTasks(workspaceId, issueNumber),
    queryFn: async () => {
      if (!client) throw new Error("not connected");
      const raw = await client.call<Task[]>("task.list", { workspaceId, issueNumber });
      return Array.isArray(raw) ? raw : [];
    },
    enabled: !!client && workspaceId > 0 && issueNumber > 0,
  });

  useEffect(() => {
    if (!events || workspaceId <= 0 || issueNumber <= 0) return;
    let timer: ReturnType<typeof setTimeout> | undefined;
    const refresh = () => {
      clearTimeout(timer);
      timer = setTimeout(() => {
        void queryClient.invalidateQueries({ queryKey: queryKeys.issueTasks(workspaceId, issueNumber) });
      }, 200);
    };
    const offs = RELATION_TOPICS.map((topic) => events.subscribe(topic, refresh));
    return () => {
      clearTimeout(timer);
      offs.forEach((off) => off());
    };
  }, [events, workspaceId, issueNumber, queryClient]);

  return {
    tasks: query.data ?? [],
    isLoading: query.isLoading,
    error: query.error,
    refetch: () => void query.refetch(),
  };
}
