import type { QueryClient } from "@tanstack/react-query";

import { queryKeys } from "@/lib/query-keys";

/**
 * Client resume (E2, #1273). The daemon stamps journaled events with a journal
 * seq (events.busFromJournal); a client that keeps the last one it applied
 * reconnects with `events.subscribe {afterSeq}` and the daemon answers with ONE
 * `resume` notification naming what changed by id (payloads are rebuilt from the
 * tables, not replayed), or `resync` when it cannot (seq below the retention
 * floor). The cache then refetches only the keys those ids touch.
 *
 * In-stream seq holes are normal (rows the bus filters or coalesces never reach
 * a connection), so a hole is not a loss signal. Loss is signalled by `resync`
 * (queue overflow) and by a reconnect; both resume from the last applied seq.
 */

/** What a client keeps per daemon (per QueryClient): whether seqs are journal seqs, and the last one applied. */
export interface ResumeState {
  /** The daemon's last events.subscribe answered `journal: true`. */
  journal: boolean;
  /** The last journal seq applied; 0 before the first journal-mode subscribe. */
  lastSeq: number;
}

const states = new WeakMap<QueryClient, ResumeState>();

/** The resume state of the daemon this QueryClient belongs to (one QueryClient per daemon identity). */
export function resumeStateOf(queryClient: QueryClient): ResumeState {
  let state = states.get(queryClient);
  if (!state) {
    state = { journal: false, lastSeq: 0 };
    states.set(queryClient, state);
  }
  return state;
}

/** The answer of events.subscribe: `journal` and `seq` are absent from an older daemon. */
export interface SubscribeAnswer {
  topics?: string[];
  journal?: boolean;
  seq?: number;
}

/** One entry of a `resume` payload: the wsapi topic of the changed journal kind and the ids on its row. */
export interface ResumeChange {
  topic: string;
  workspaceId?: number;
  taskId?: number;
  runId?: string;
  chatId?: number;
  spaceId?: number;
}

export interface ResumePayload {
  fromSeq: number;
  seq: number;
  changes: ResumeChange[];
}

/** The daemon's `resync` payload carried on `event.dropped`: reason is empty for a queue overflow. */
export interface ResyncInfo {
  seq: number;
  reason?: string;
}

/**
 * The keys whose topics are not journaled yet (profile, account, plugin, inbox, ...: `seq: 0`, live-only until
 * E4), so a resume cannot say whether they changed: each re-reads its own keys. A prefix key refetches only
 * the queries a screen has mounted; the rest are marked stale and re-read on their next mount.
 */
function liveOnlyKeys(): ReadonlyArray<readonly unknown[]> {
  return [
    queryKeys.profileList(),
    queryKeys.accountList(),
    queryKeys.accountUsage(),
    queryKeys.providerList(),
    queryKeys.pluginList(),
    queryKeys.automationList(),
    queryKeys.inboxAll(),
    queryKeys.validationListAll(),
    queryKeys.stewardAll(),
    queryKeys.configGet(),
    queryKeys.fleetHosts(),
    queryKeys.forgeStatus(),
    queryKeys.taskGitAll(),
    queryKeys.workspaceTaskGitAll(),
    queryKeys.learningStatus(),
  ];
}

/** The keys one journaled change touches; a topic the cache does not hold anything for maps to none. */
function keysOfChange(c: ResumeChange): Array<readonly unknown[]> {
  switch (c.topic) {
    case "run.status": {
      const keys: Array<readonly unknown[]> = [queryKeys.runList(), queryKeys.taskBudgetAll(), queryKeys.taskTreeAll()];
      if (typeof c.taskId === "number") keys.push(queryKeys.taskSearchIndex(c.taskId));
      return keys;
    }
    case "run.failover":
      return [queryKeys.runList()];
    case "task.status":
    case "task.created":
    case "task.updated":
    case "task.archived":
    case "task.deleted":
      return [queryKeys.workspaceTree(), queryKeys.archivedTasksAll(), queryKeys.taskTreeAll()];
    case "workspace.created":
    case "workspace.deleted":
    case "space.created":
    case "space.deleted":
      return [queryKeys.workspaceTree()];
    default:
      // chat.*: the chat views are local state that re-reads with the connection, nothing sits in the cache.
      return [];
  }
}

function invalidateDistinct(queryClient: QueryClient, keys: ReadonlyArray<readonly unknown[]>): void {
  const seen = new Set<string>();
  for (const key of keys) {
    const id = JSON.stringify(key);
    if (seen.has(id)) continue;
    seen.add(id);
    void queryClient.invalidateQueries({ queryKey: key });
  }
}

/** A `resume` notification: refetch the keys the changed ids touch, plus the live-only keys. Never a blanket invalidate. */
export function applyResume(queryClient: QueryClient, payload: unknown): void {
  const p = payload as Partial<ResumePayload> | null;
  const changes = Array.isArray(p?.changes) ? (p.changes as ResumeChange[]) : [];
  invalidateDistinct(queryClient, [...changes.flatMap(keysOfChange), ...liveOnlyKeys()]);
}

/**
 * A `resync` the daemon answered a resuming subscribe with (seq below the floor, or too many rows to list): it
 * cannot say what changed, so every key a journaled topic feeds is re-read, still not the whole cache.
 */
export function applyResync(queryClient: QueryClient): void {
  invalidateDistinct(queryClient, [
    queryKeys.workspaceTree(),
    queryKeys.archivedTasksAll(),
    queryKeys.taskTreeAll(),
    queryKeys.taskBudgetAll(),
    queryKeys.runList(),
    queryKeys.taskSearchIndexAll(),
    ...liveOnlyKeys(),
  ]);
}
