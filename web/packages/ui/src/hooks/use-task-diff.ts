import { taskHasGit, isNotTracked } from "@/lib/vcs";
import { useQuery } from "@tanstack/react-query";
import { useCallback, useEffect, useMemo } from "react";

import type { DaemonEvents } from "@/hooks/use-daemon-events";
import { EMPTY_DIFF_STAT, parseDiffStat, type DiffStat } from "@/lib/diff-stat";
import { queryKeys } from "@/lib/query-keys";
import type { RunStatusEventPayload, Task, TaskDiffResult } from "@/lib/types";

export interface TaskDiffState {
  /** The task's whole base→worktree diff, or null until task.diff resolves. "" for a task with no changes. */
  diff: string | null;
  /** files / +lines / −lines, derived from `diff` -- all zeroes until it lands. */
  stat: DiffStat;
  error: string | null;
  loading: boolean;
  refresh: () => void;
}

/**
 * The task's whole diff plus its stat (ui-redesign-parity plan, Item 19).
 *
 * One fetch serves both of the item's needs: the whole-diff view renders
 * `diff`, and the stat the item asks to surface *outside* the pane is
 * derived from the same text -- so the sidebar (Item 12) or the composer
 * can consume this hook without the diff pane being mounted at all, and
 * without a new daemon RPC.
 *
 * Keyed by taskId so a task switch never shows another task's diff, and a
 * terminal run.status refetch is deduped while one is already in flight.
 */
export function useTaskDiff(
  client: { call<T>(method: string, params?: unknown): Promise<T> } | null,
  task: Task | null,
  events?: DaemonEvents | null,
): TaskDiffState {
  const taskId = task && taskHasGit(task) ? task.ID : null;

  const query = useQuery({
    queryKey: taskId !== null ? queryKeys.taskDiff(taskId) : ["task.diff", { taskId: "none" }],
    enabled: client !== null && taskId !== null,
    queryFn: async (): Promise<string> => {
      if (!client || taskId === null) return "";
      try {
        const result = await client.call<TaskDiffResult>("task.diff", { taskId });
        return result?.diff ?? "";
      } catch (err) {
        if (isNotTracked(err)) return "";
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

  const diff = taskId === null ? null : (query.data ?? null);
  // Re-parsing a large diff on every unrelated render (a keystroke in the
  // commit box, say) is the one part of this that isn't free.
  const stat = useMemo(() => (diff === null ? EMPTY_DIFF_STAT : parseDiffStat(diff)), [diff]);
  const error = query.error ? (query.error instanceof Error ? query.error.message : String(query.error)) : null;

  return { diff, stat, error, loading: query.isFetching, refresh };
}
