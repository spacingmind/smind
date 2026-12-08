// The PR watch wire (internal/wsapi/pr_watch.go, #1385): `pr.watch`, `pr.unwatch`, `pr.watches` and the `watch.pr`
// bus topic. The daemon polls a PR on its own budget lane and journals six changes; the UI only toggles and reads.

import { useCallback, useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";

import { useDaemonConnection } from "@/lib/query/daemon-query-provider";
import { queryKeys } from "@/lib/query-keys";

export type PrWatchStatus = "active" | "completed" | "ended" | string;

/** `prWatchView`: one watch of one task's pull request. */
export interface PrWatch {
  id: number;
  taskId: number;
  repo: string;
  prNumber: number;
  status: PrWatchStatus;
  /** "auto" (the task opened the PR), "human", "relay[:device]" or "run:<id>". */
  createdBy: string;
  pollMinutes: number;
  /** RFC 3339. */
  lastPolledAt?: string;
  nextPollAt?: string;
  lastErrorCode?: string;
  failures?: number;
}

export interface PrWatchesResult {
  watches: PrWatch[];
  /** The cap on active watches (20). */
  max: number;
}

export const PR_WATCH_MAX_DEFAULT = 20;

/** The events a watch journals (`watch.pr` payload); a follow-up may select any of them. */
export const PR_WATCH_EVENTS = ["check_failed", "check_passed", "review", "comment", "conflict", "merged", "closed"] as const;
export type PrWatchEvent = (typeof PR_WATCH_EVENTS)[number];

export const PR_EVENT_LABELS: Record<PrWatchEvent, string> = {
  check_failed: "Checks failed",
  check_passed: "Checks passed",
  review: "Review",
  comment: "Comment",
  conflict: "Merge conflict",
  merged: "Merged",
  closed: "Closed",
};

/** The events a follow-up fires on unless the Human picks others (internal/automation defaultPREvents). */
export const PR_FOLLOW_UP_DEFAULT_EVENTS: PrWatchEvent[] = ["check_failed", "review", "comment", "conflict"];

/** The placeholders a follow-up prompt may use (signal text is data, never instructions). */
export const PR_SIGNAL_PLACEHOLDERS = ["signal.prNumber", "signal.prUrl", "signal.event", "signal.checks", "signal.reviewState", "signal.repo", "signal.headSha"] as const;

/** `watch.pr` payload. */
export interface PrWatchEventPayload {
  watchId: number;
  taskId: number;
  prNumber: number;
  events: { id: string; event: PrWatchEvent | string; headSha: string }[];
}

/**
 * What the toggle and the panel show:
 *  off       no watch was ever started for this PR
 *  watching  an active watch (cadence and next poll are on the row)
 *  completed the PR merged or closed and the watch finished by itself
 *  ended     the Human (or an archive) ended it
 */
export type PrWatchPhase = "off" | "watching" | "completed" | "ended";

export function prWatchPhase(watch: PrWatch | undefined): PrWatchPhase {
  if (!watch) return "off";
  if (watch.status === "active") return "watching";
  if (watch.status === "completed") return "completed";
  return "ended";
}

/** "every 5 min" / "every hour"; a nonsense value reads as nothing. */
export function cadenceLabel(pollMinutes: number): string {
  if (!Number.isFinite(pollMinutes) || pollMinutes <= 0) return "";
  if (pollMinutes === 60) return "every hour";
  if (pollMinutes % 60 === 0) return `every ${pollMinutes / 60} h`;
  return `every ${pollMinutes} min`;
}

/** "next check in 3 min" / "next check shortly" / "" when the daemon gave no time. */
export function nextPollLabel(watch: Pick<PrWatch, "nextPollAt">, now: number = Date.now()): string {
  const at = watch.nextPollAt ? Date.parse(watch.nextPollAt) : NaN;
  if (Number.isNaN(at)) return "";
  const minutes = Math.round((at - now) / 60_000);
  if (minutes <= 0) return "next check shortly";
  if (minutes < 60) return `next check in ${minutes} min`;
  const hours = Math.round(minutes / 60);
  return `next check in ${hours} h`;
}

/** "Watching · every 5 min · next check in 3 min". */
export function watchingSummary(watch: PrWatch, now: number = Date.now()): string {
  return ["Watching", cadenceLabel(watch.pollMinutes), nextPollLabel(watch, now)].filter(Boolean).join(" · ");
}

/** True when the watch could not poll (the daemon backs off and keeps retrying). */
export function watchIsFailing(watch: PrWatch): boolean {
  return watch.status === "active" && (watch.failures ?? 0) > 0 && !!watch.lastErrorCode;
}

/** A refusal in the Human's words: the cap and a PR-less task have their own wording. */
export function describeWatchError(err: unknown): string {
  const code = (err as { code?: string } | null)?.code;
  const message = err instanceof Error ? err.message : String(err);
  if (code === "conflict") return `Too many pull requests are being watched (the limit is ${PR_WATCH_MAX_DEFAULT}). Stop watching another one first.`;
  return message.replace(/^pr\.(un)?watch: /, "");
}

/**
 * One task's PR watch (`pr.watches {taskId}`): the active one, else the newest finished one (so the panel can say it
 * completed or ended). ONE cache entry per task, refetched by the event bridge on `watch.pr` and on a mount once it is 10 s old. A relay session may read it.
 */
export function usePrWatch(taskId: number | null, enabled = true) {
  const { client } = useDaemonConnection();
  return useQuery({
    queryKey: queryKeys.prWatch(taskId ?? -1),
    enabled: client !== null && enabled && taskId !== null,
    // The daemon publishes `watch.pr` for a change on the PR, not for a toggle made in another window, so a short
    // staleness lets the next hover card or panel open pick that toggle up.
    staleTime: 10_000,
    retry: false,
    queryFn: async (): Promise<{ watch: PrWatch | undefined; max: number }> => {
      if (!client || taskId === null) throw new Error("no daemon connection");
      const answer = await client.call<PrWatchesResult>("pr.watches", { taskId });
      return { watch: answer?.watches?.[0], max: answer?.max ?? PR_WATCH_MAX_DEFAULT };
    },
  });
}

/**
 * Start / stop watching. `pending` is true while a call is in flight (the toggle rests, never doubles up); `error` is the
 * last refusal in plain words until the next attempt. The cache entry is refetched after either call (the daemon also
 * publishes `watch.pr` only for a PR change, not for the toggle itself).
 */
export function usePrWatchActions(taskId: number) {
  const { client } = useDaemonConnection();
  const queryClient = useQueryClient();
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const run = useCallback(
    async (method: "pr.watch" | "pr.unwatch") => {
      if (!client) throw new Error("no daemon connection");
      setPending(true);
      setError(null);
      try {
        await client.call(method, { taskId });
      } catch (err) {
        setError(describeWatchError(err));
      } finally {
        setPending(false);
        void queryClient.invalidateQueries({ queryKey: queryKeys.prWatch(taskId) });
        void queryClient.invalidateQueries({ queryKey: queryKeys.inboxAll() });
      }
    },
    [client, queryClient, taskId],
  );
  return {
    pending,
    error,
    clearError: useCallback(() => setError(null), []),
    watch: useCallback(() => run("pr.watch"), [run]),
    unwatch: useCallback(() => run("pr.unwatch"), [run]),
  };
}
