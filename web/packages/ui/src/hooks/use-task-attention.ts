import { useCallback, useEffect, useRef, useState } from "react";

import type { DaemonEvents } from "@/hooks/use-daemon-events";
import type { WsClientLike } from "@/lib/ws-client";
import { AUTH_EXPIRED, HUMAN_ACTION_KINDS, MODEL_NOT_IN_PLAN, TRANSIENT_429 } from "@/lib/failure-class";
import { isPlanLimitKind } from "@/lib/rate-limit";
import type { RunLogEvent, RunLogsResult, RunStatusValue, RunSummary } from "@/lib/types";

/** Why a task currently has the sidebar's attention marker. */
export type AttentionReason = "error" | "finished" | "permission";

/**
 * A terminal run only badges "finished" if it finished within this window.
 * The hook's seen-state lives in memory only, so without a recency bound
 * every reload resurrects every historic run as unseen and dots the whole
 * task list green. "error" is not bounded.
 */
export const FINISHED_ATTENTION_WINDOW_MS = 24 * 60 * 60 * 1000;

/** Task ids that currently warrant an attention dot, with the reasons why. */
export type TaskAttention = Map<number, Set<AttentionReason>>;

/** Stable "nothing known yet" value, so a client-less mount doesn't hand consumers a fresh object every render. */
const EMPTY_SIGNAL: TaskSignal = { loaded: false, attention: new Map(), runStatus: new Map(), rateLimit: new Map(), runningChatsByTask: new Map() };

/**
 * The status of each task's latest run -- "running" if any of the task's
 * runs is still going, otherwise the terminal status of the most recently
 * started one. Tasks that have never run are absent rather than carrying
 * a fifth "idle" value: "no run yet" is not a run state, and the sidebar
 * row draws no dot for it.
 */
export type TaskRunStatus = ReadonlyMap<number, RunStatusValue>;

/**
 * Tasks whose latest run failed on a provider quota (ADR-0041), with what the
 * daemon said about it. Separate from runStatus on purpose: such a task's
 * status stays "error", so every consumer that keys on "error" (sorting,
 * attention rollups, status groups) is unchanged; only the row's tone and
 * wording read this.
 */
export type TaskRateLimit = ReadonlyMap<number, { window?: string; resetAt?: string; resetInferred?: boolean; kind?: string; label?: string }>;

/** Both per-task signals this hook derives from the one run bookkeeping it keeps, plus ADR-0016 P3's per-task running-chats set (the concurrency banner's data source). */
export interface TaskSignal {
  /**
   * Whether the current client's first run.list resync has completed --
   * until it has, an empty runningChatsByTask means "not known yet", not
   * "0 running" (desktop-macos-app M5.2). Resets on a client change.
   */
  loaded: boolean;
  attention: TaskAttention;
  runStatus: TaskRunStatus;
  /** Tasks whose latest run is rate limited (ADR-0041); the task's runStatus is still "error". */
  rateLimit: TaskRateLimit;
  /** Which of each task's chats currently have a running run -- ADR-0016 P3's concurrency banner ("Another chat is running in this worktree") is "this chat's own id is in the set but the set has more than one member". Absent taskId means "no chat of it is running". */
  runningChatsByTask: ReadonlyMap<number, ReadonlySet<number>>;
}

/**
 * The run fields the badge logic needs -- what run.status payloads and
 * RunSummary share -- plus a recency `order`, higher being more recent, so
 * "the task's latest run" is answerable without StartedAt (which
 * run.status payloads don't carry). run.list returns newest-first
 * (internal/runs.Registry.List sorts StartedAt descending), so its rows
 * take order 0, -1, -2...; every live event afterwards takes a positive
 * counter, putting it above the whole snapshot.
 */
interface RunLike extends Pick<RunSummary, "ID" | "TaskID" | "ChatID" | "Status"> {
  order: number;
  /** Epoch-ms finish time; null when unknown, which a terminal run treats as recent (conservative). */
  finishedAtMs: number | null;
  /** ADR-0041: the rate-limit failure of an errored run, when the daemon classified one. */
  rateLimit?: { window?: string; resetAt?: string; resetInferred?: boolean; kind?: string; label?: string };
}

/**
 * The row signal of a failed run: a plan limit keeps its window/reset; auth_expired, model_not_in_plan, transient_429 and the
 * human-action classes (run failure classes) carry their class and the daemon's action label instead, so a row says what to do.
 * undefined for every other run.
 */
/** Most terminal runs kept for attention (#1376); running runs are never dropped. */
export const MAX_TRACKED_RUNS = 500;

/**
 * Drops the oldest terminal runs (lowest `order`) once the list outgrows `max`, so a long session's
 * run.status stream cannot grow runsRef (and recompute's walk of it) until the next resync. In place.
 */
export function pruneTerminalRuns(runs: Array<{ Status: string; order: number }>, max = MAX_TRACKED_RUNS): void {
  if (runs.length <= max) return;
  const terminal = runs.filter((r) => r.Status !== "running").sort((a, b) => a.order - b.order);
  const drop = new Set(terminal.slice(0, Math.max(0, runs.length - max)));
  if (drop.size === 0) return;
  let w = 0;
  for (const r of runs) if (!drop.has(r)) runs[w++] = r;
  runs.length = w;
}

function failureSignal(
  kind: string | undefined | null,
  label: string | undefined,
  window: string | undefined,
  resetAt: string | null | undefined,
  resetInferred?: boolean | null,
): RunLike["rateLimit"] | undefined {
  if (isPlanLimitKind(kind)) return failureDetail(window, resetAt, resetInferred);
  if (kind === AUTH_EXPIRED || kind === MODEL_NOT_IN_PLAN || kind === TRANSIENT_429 || HUMAN_ACTION_KINDS.has(kind ?? "")) return { kind: kind as string, ...(label ? { label } : {}) };
  return undefined;
}

/** `{ rateLimit }` for a defined signal, `{}` otherwise (a spread-friendly optional key). */
function rateLimitOf(sig: RunLike["rateLimit"] | undefined): { rateLimit?: NonNullable<RunLike["rateLimit"]> } {
  return sig ? { rateLimit: sig } : {};
}

/** The window/reset of a rate-limit failure, with empty values dropped. */
function failureDetail(window: string | undefined, resetAt: string | null | undefined, resetInferred?: boolean | null): { window?: string; resetAt?: string; resetInferred?: boolean } {
  return { ...(window ? { window } : {}), ...(resetAt ? { resetAt } : {}), ...(resetAt && resetInferred ? { resetInferred: true } : {}) };
}

/**
 * True if events contain a permission_request whose requestId has no
 * later permission_resolved -- i.e. a permission somebody still has to
 * answer. Order-sensitive by construction: a resolved event only clears
 * a request that was already seen, matching the wire order the daemon
 * emits them in.
 */
function hasUnresolvedPermission(events: RunLogEvent[]): boolean {
  const pending = new Set<string>();
  for (const e of events) {
    if (e.type === "permission_request" && e.requestId) pending.add(e.requestId);
    else if (e.type === "permission_resolved" && e.requestId) pending.delete(e.requestId);
  }
  return pending.size > 0;
}

/**
 * Derives the sidebar's per-task attention badges from two paths:
 *
 * - Live (when `events` is non-null): run.status and permission.pending
 *   notifications update badges immediately, no refetch -- a run
 *   finishing while another task is selected badges its task on arrival.
 * - Resync (every client change): run.list for all runs, then run.logs
 *   for each still-running run to detect an unresolved permission
 *   request. Delivery is live-only (ADR 0005), so this pass is what
 *   re-derives truth after a reconnect.
 *
 * On selectedTaskId change: snapshot that task's terminal run ids as
 * "seen", which is what clears its error/finished badges -- the dot means
 * "something ended or needs you that you haven't looked at yet".
 */
export function useTaskAttention(
  client: WsClientLike | null,
  selectedTaskId: number | null,
  events: DaemonEvents | null,
): TaskSignal {
  const [signal, setSignal] = useState<TaskSignal>(EMPTY_SIGNAL);

  // Latest-known run summaries and permission-pending task ids, kept in
  // refs so the selection-change effect can re-derive badges without
  // refetching.
  const runsRef = useRef<RunLike[] | null>(null);
  const pendingPermissionTasksRef = useRef<Set<number>>(new Set());
  /** Per task, the terminal run ids already observed at selection time. */
  const seenRef = useRef<Map<number, Set<string>>>(new Map());
  /** Monotonic counter handing every live run.status an `order` above the whole run.list snapshot's. */
  const orderRef = useRef(0);
  const loadedRef = useRef(false);

  const recompute = useCallback(() => {
    const runs = runsRef.current;
    if (!runs) return;

    const attention: TaskAttention = new Map();
    const add = (taskId: number, reason: AttentionReason) => {
      const set = attention.get(taskId) ?? new Set<AttentionReason>();
      set.add(reason);
      attention.set(taskId, set);
    };

    // Latest run per task, for the sidebar's run-status dot: a run still
    // going always wins, so a task with one run finished and another
    // still in flight reads as running; otherwise the most recent by
    // `order`.
    const latest = new Map<number, RunLike>();
    const runningChatsByTask = new Map<number, Set<number>>();

    for (const run of runs) {
      if (run.Status !== "running") {
        const seen = seenRef.current.get(run.TaskID);
        if (!seen?.has(run.ID)) {
          if (run.Status === "error") add(run.TaskID, "error");
          else if (run.finishedAtMs === null || Date.now() - run.finishedAtMs <= FINISHED_ATTENTION_WINDOW_MS) add(run.TaskID, "finished");
        }
      } else {
        const chats = runningChatsByTask.get(run.TaskID) ?? new Set<number>();
        chats.add(run.ChatID);
        runningChatsByTask.set(run.TaskID, chats);
      }
      const held = latest.get(run.TaskID);
      if (!held || (held.Status !== "running" && (run.Status === "running" || run.order > held.order))) {
        latest.set(run.TaskID, run);
      }
    }
    for (const taskId of pendingPermissionTasksRef.current) {
      add(taskId, "permission");
    }

    setSignal({
      loaded: loadedRef.current,
      attention,
      runStatus: new Map([...latest].map(([taskId, run]) => [taskId, run.Status])),
      rateLimit: new Map([...latest].filter(([, run]) => run.Status === "error" && run.rateLimit).map(([taskId, run]) => [taskId, run.rateLimit!])),
      runningChatsByTask,
    });
  }, []);

  /**
   * The run.list + run.logs resync pass: replaces the ref-held run
   * bookkeeping wholesale from what the daemon currently reports, same as
   * a fresh mount. Called on client change (a genuine reconnect) and on
   * `event.dropped` (ADR 0005: the queue is per-connection, so a drop can
   * just as well have swallowed a run.status or permission.pending this
   * hook would otherwise never correct) -- both are "this connection's
   * live view may have missed something, re-derive truth from the RPCs".
   */
  const resync = useCallback(
    (activeClient: WsClientLike, isStale: () => boolean) => {
      activeClient
        .call<RunSummary[]>("run.list")
        .then(async (rawRuns) => {
          if (isStale()) return;
          // Newest-first from the daemon, so index 0 is the most recent:
          // order 0, -1, -2... leaves every later live event above it.
          const runs: RunLike[] = (rawRuns ?? []).map((r, index) => {
            // A terminal run the daemon recorded no finish time for (e.g. one
            // swept after a crash) ages from when it started instead.
            const parsed = Date.parse(r.FinishedAt ?? r.StartedAt);
            return {
              ID: r.ID,
              TaskID: r.TaskID,
              ChatID: r.ChatID,
              Status: r.Status,
              order: -index,
              finishedAtMs: Number.isNaN(parsed) ? null : parsed,
              ...rateLimitOf(failureSignal(r.FailureKind, r.FailureAction?.label, r.FailureWindow, r.FailureResetAt, r.FailureResetInferred)),
            };
          });
          runsRef.current = runs;
          orderRef.current = 0;

          const pending = new Set<number>();
          await Promise.all(
            runs
              .filter((r) => r.Status === "running")
              .map((r) =>
                activeClient
                  .call<RunLogsResult>("run.logs", { runId: r.ID })
                  .then((logs) => {
                    if (!isStale() && hasUnresolvedPermission(logs.events)) pending.add(r.TaskID);
                  })
                  .catch(() => {
                    // Best-effort detection -- a failed run.logs just means
                    // no permission badge from this pass, not an error state.
                  }),
              ),
          );
          if (isStale()) return;
          pendingPermissionTasksRef.current = pending;
          loadedRef.current = true;
          recompute();
        })
        .catch(() => {
          // No run data -> no badges; the next resync (reconnect or
          // event.dropped) tries again.
        });
    },
    [recompute],
  );

  useEffect(() => {
    if (!client) {
      runsRef.current = null;
      loadedRef.current = false;
      pendingPermissionTasksRef.current = new Set();
      orderRef.current = 0;
      setSignal(EMPTY_SIGNAL);
      return;
    }

    loadedRef.current = false;
    setSignal((prev) => ({ ...prev, loaded: false }));
    let cancelled = false;
    resync(client, () => cancelled);

    return () => {
      cancelled = true;
    };
  }, [client, resync]);

  useEffect(() => {
    if (!client || !events) return;
    let cancelled = false;
    const off = events.subscribe("event.dropped", () => resync(client, () => cancelled));
    return () => {
      cancelled = true;
      off();
    };
  }, [client, events, resync]);

  // Live path: badge (or clear) as run.status / permission.pending
  // notifications arrive -- no refetch, the notification IS the state
  // transition. Patch the ref-held run list in place; recompute turns
  // it into badges. A terminal run arriving while its task is selected
  // is marked seen directly (the user is watching it), so it never
  // badges; a terminal run for any other task stays unseen and badges.
  useEffect(() => {
    if (!events) return;

    const offRunStatus = events.subscribe("run.status", (payload) => {
      if (typeof payload !== "object" || payload === null) return;
      const p = payload as { runId?: unknown; taskId?: unknown; chatId?: unknown; status?: unknown; failureKind?: unknown; window?: unknown; resetAt?: unknown; resetInferred?: unknown; action?: { label?: string } };
      if (typeof p.runId !== "string" || typeof p.taskId !== "number" || typeof p.status !== "string") return;
      // chatId is ADR-0016 P1.4 -- absent only for a payload from a daemon
      // that predates it, which the concurrency banner then just can't
      // place on a specific chat (0 is never a real chat id).
      const chatId = typeof p.chatId === "number" ? p.chatId : 0;

      const runs = runsRef.current ?? (runsRef.current = []);
      const idx = runs.findIndex((r) => r.ID === p.runId);
      const order = ++orderRef.current;
      // run.status payloads carry no timestamp; a live terminal event is
      // "just now" by construction, which keeps it inside the window.
      const finishedAtMs = p.status === "running" ? null : Date.now();
      // A run.status carries the failure fields (ADR-0041) on its terminal event; any later status for the run replaces them.
      const rateLimit = failureSignal(
        typeof p.failureKind === "string" ? p.failureKind : undefined,
        p.action?.label,
        typeof p.window === "string" ? p.window : undefined,
        typeof p.resetAt === "string" ? p.resetAt : undefined,
        p.resetInferred === true,
      );
      if (idx >= 0) {
        const next: RunLike = { ...runs[idx], TaskID: p.taskId, ChatID: chatId, Status: p.status as RunLike["Status"], order, finishedAtMs };
        if (rateLimit) next.rateLimit = rateLimit;
        else delete next.rateLimit;
        runs[idx] = next;
      } else runs.push({ ID: p.runId, TaskID: p.taskId, ChatID: chatId, Status: p.status as RunLike["Status"], order, finishedAtMs, ...(rateLimit ? { rateLimit } : {}) });
      pruneTerminalRuns(runs);

      if (p.status === "running") {
        // A (re)started run un-terminalizes: clear its seen marker and
        // any stale permission badge for the task.
        seenRef.current.get(p.taskId)?.delete(p.runId);
        pendingPermissionTasksRef.current.delete(p.taskId);
      } else if (selectedTaskId === p.taskId) {
        let seen = seenRef.current.get(p.taskId);
        if (!seen) {
          seen = new Set();
          seenRef.current.set(p.taskId, seen);
        }
        seen.add(p.runId);
      }
      recompute();
    });

    const offPermission = events.subscribe("permission.pending", (payload) => {
      if (typeof payload !== "object" || payload === null) return;
      const p = payload as { taskId?: unknown };
      if (typeof p.taskId !== "number") return;
      pendingPermissionTasksRef.current.add(p.taskId);
      recompute();
    });

    return () => {
      offRunStatus();
      offPermission();
    };
  }, [events, selectedTaskId, recompute]);

  useEffect(() => {
    if (selectedTaskId === null) return;
    const runs = runsRef.current ?? [];
    const terminal = new Set(runs.filter((r) => r.TaskID === selectedTaskId && r.Status !== "running").map((r) => r.ID));
    seenRef.current.set(selectedTaskId, terminal);
    recompute();
  }, [selectedTaskId, recompute]);

  return signal;
}
