import { taskHasGit, isNotTracked } from "@/lib/vcs";
import { useQuery } from "@tanstack/react-query";
import { useCallback, useEffect } from "react";

import type { DaemonEvents } from "@/hooks/use-daemon-events";
import { queryKeys } from "@/lib/query-keys";
import type { RunStatusEventPayload, Task, TaskFile, TaskFilesResult } from "@/lib/types";

export interface TaskFileStatusState {
  /** null until the first task.files call resolves; [] for a task with no changes. */
  files: TaskFile[] | null;
  /** Worktree-relative path -> that file's change kind, for O(1) lookup while rendering a tree row. */
  statusByPath: Map<string, TaskFile["status"]>;
  error: string | null;
  loading: boolean;
  refresh: () => void;
}

/**
 * The task's changed-file list (task.files), shared by every surface that
 * needs to decorate a path with its git status -- the explorer tree's
 * status markers (ui-redesign-parity plan, Item 17) today, the diff stat
 * later (Item 19). Refetches on the same signal diff-viewer-pane.tsx
 * already uses: a *terminal* run.status for this task, meaning the agent
 * just stopped changing files.
 *
 * Keyed by taskId so a task switch never shows another task's files, and
 * a terminal run.status refetch is deduped while one is already in flight.
 *
 * Deliberately read-only -- it owns no staged/viewed state, so
 * diff-viewer-pane keeps owning its own list (which it mutates in place on
 * stage/unstage) rather than being refactored onto this.
 */
export function useTaskFileStatus(
  client: { call<T>(method: string, params?: unknown): Promise<T> } | null,
  task: Task | null,
  events?: DaemonEvents | null,
): TaskFileStatusState {
  const taskId = task && taskHasGit(task) ? task.ID : null;

  const query = useQuery({
    queryKey: taskId !== null ? queryKeys.taskFiles(taskId) : ["task.files", { taskId: "none" }],
    enabled: client !== null && taskId !== null,
    queryFn: async (): Promise<TaskFile[]> => {
      if (!client || taskId === null) return [];
      try {
        const result = await client.call<TaskFilesResult>("task.files", { taskId });
        return result?.files ?? [];
      } catch (err) {
        if (isNotTracked(err)) return [];
        throw err;
      }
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

  const files = taskId === null ? null : (query.data ?? null);
  const statusByPath = new Map<string, TaskFile["status"]>();
  for (const f of files ?? []) statusByPath.set(f.path, f.status);
  const error = query.error ? (query.error instanceof Error ? query.error.message : String(query.error)) : null;

  return { files, statusByPath, error, loading: query.isFetching, refresh };
}
