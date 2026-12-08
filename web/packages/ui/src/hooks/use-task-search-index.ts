import { useQuery } from "@tanstack/react-query";
import { useCallback, useEffect } from "react";

import type { DaemonEvents } from "@/hooks/use-daemon-events";
import { queryKeys } from "@/lib/query-keys";
import type { RunStatusEventPayload, Task, TaskSearchIndexResult } from "@/lib/types";

export interface TaskSearchIndexState {
  /** null until task.searchIndex resolves for the first time. */
  paths: string[] | null;
  error: string | null;
  loading: boolean;
  refresh: () => void;
}

/**
 * The whole-worktree path list quick-open fuzzy-matches against
 * (ui-redesign-parity plan, Item 18), fetched once via `task.searchIndex`
 * rather than walked directory-by-directory over `file.list` -- see
 * `internal/workspace/search.go`'s doc comment for the measurement that
 * decided this.
 *
 * Keyed by taskId so a task switch never shows another task's paths, and
 * a terminal run.status refetch is deduped while one is already in flight.
 *
 * Refreshes on the same signal every other task-scoped fetch in this
 * plan uses: a *terminal* `run.status` for this task, since a new file
 * the agent just created should be quick-openable without a reload.
 */
export function useTaskSearchIndex(
  client: { call<T>(method: string, params?: unknown): Promise<T> } | null,
  task: Task | null,
  events?: DaemonEvents | null,
): TaskSearchIndexState {
  const taskId = task?.ID ?? null;

  const query = useQuery({
    queryKey: taskId !== null ? queryKeys.taskSearchIndex(taskId) : ["task.searchIndex", { taskId: "none" }],
    enabled: client !== null && taskId !== null,
    queryFn: async (): Promise<string[]> => {
      if (!client || taskId === null) return [];
      const result = await client.call<TaskSearchIndexResult>("task.searchIndex", { taskId });
      return result?.paths ?? [];
    },
  });

  const { refetch } = query;
  const refresh = useCallback(() => {
    void refetch();
  }, [refetch]);

  useEffect(() => {
    if (!events || taskId === null) return;
    return events.subscribe("run.status", (payload) => {
      const p = payload as Partial<RunStatusEventPayload>;
      if (p.taskId !== taskId) return;
      if (p.status !== "done" && p.status !== "error" && p.status !== "stopped") return;
      void refetch({ cancelRefetch: false });
    });
  }, [events, refetch, taskId]);

  const paths = taskId === null ? null : (query.data ?? null);
  const error = query.error ? (query.error instanceof Error ? query.error.message : String(query.error)) : null;

  return { paths, error, loading: query.isFetching, refresh };
}
