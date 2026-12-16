import { useEffect, useMemo, useRef } from "react";

import type { QueryClient } from "@tanstack/react-query";

import { applyDaemonEvent } from "@/lib/query/event-bridge";
import { resumeStateOf, type ResyncInfo, type SubscribeAnswer } from "@/lib/query/resume";
import { queryKeys } from "@/lib/query-keys";
import type { DaemonNotification, WsClient } from "@/lib/ws-client";
import { LIFECYCLE_TOPICS } from "@/lib/workspace-tree";

/** ADR 0014's three agent-profile lifecycle topics -- not part of LIFECYCLE_TOPICS (workspace-tree.ts), since a profile isn't part of the workspace/space/task tree that constant describes. */
const PROFILE_TOPICS = ["profile.created", "profile.updated", "profile.deleted"];

/** ADR-0018's three MCP server registry lifecycle topics (Settings -> MCP servers reacts to these). */
const MCP_TOPICS = ["mcpServer.created", "mcpServer.updated", "mcpServer.deleted"];

/**
 * The topics the UI subscribes to -- ADR 0005's initial three, ADR 0009's
 * eight workspace/space/task lifecycle topics, and ADR 0014's three
 * profile.* topics -- in one events.subscribe per connection, covering
 * every consumer.
 *
 * `event.dropped` is deliberately not here: the daemon's per-connection
 * pump synthesises it on queue overflow rather than publishing it, and
 * `knownTopics` (internal/wsapi/events.go) would reject it as unknown.
 * It still arrives as an ordinary notification, so it dispatches to
 * `subscribe("event.dropped", ...)` listeners like any other topic.
 */
/** ADR-0016's three chat lifecycle topics (P3: chat tabs, rename, archive all react to these). */
const CHAT_TOPICS = ["chat.created", "chat.updated", "chat.archived", "chat.queueUpdated"];

/** ADR-0015/0028's account topics: a created/renamed/re-credentialed account, a removal, and a fetched usage report. */
const ACCOUNT_TOPICS = ["account.updated", "account.usage", "account.removed"];

/**
 * ADR-0026's self-learning topics: a new proposal, any skill/proposal change, and a reflect/curate job's status;
 * ADR-0037's probe lifecycle (started, an arm changed, finished, failed).
 */
const LEARNING_TOPICS = [
  "learnedSkill.proposed",
  "learnedSkill.changed",
  "learning.job",
  "learnedSkill.probe.started",
  "learnedSkill.probe.arm",
  "learnedSkill.probe.finished",
  "learnedSkill.probe.failed",
];

/** ADR-0039's task git state: the daemon's recomputed `{taskId, git}` snapshot (the bridge patches the caches). */
const GIT_TOPICS = ["task.git", "forge.status"];

/** `provider.updated` {id, defaultModel}: a provider's configured default model changed (U15); the bridge re-reads provider.list. */
const PROVIDER_TOPICS = ["provider.updated"];

/** `plugin.updated` {id, globalEnabled}: a plugin was installed, enabled, disabled, removed, updated or reloaded, or `plugins.enabled` flipped; the bridge re-reads the plugin commands and themes. `plugin.event` {pluginId, kind, panelId?}: a plugin-published change (a panel's "refresh"); the bridge re-reads that plugin's cached view documents. */
const PLUGIN_TOPICS = ["plugin.updated", "plugin.event"];

/** `automation.fired` {automationId, auditId, taskId?, decision}, `automation.paused` {automationId, reason}, `automation.updated` {automationId} (ADR-0044): the bridge re-reads the list and the audit pages. */
const AUTOMATION_TOPICS = ["automation.fired", "automation.paused", "automation.updated"];

/** The stalled-tree alert (`{taskId, title, minutes, since}`): the web notification fires on it and the task tree re-reads. */
const STALL_TOPICS = ["task.stalled"];

/** `inbox.changed` {} (ADR-0045): the inbox's visible set or state changed; the bridge re-reads the count and the list. */
const INBOX_TOPICS = ["inbox.changed"];

/** `steward.updated` {taskId, reviewId, status} (ADR-0047): a review changed; the review reads and the inbox rows re-read. */
const STEWARD_TOPICS = ["steward.updated"];

/** `fleet.hosts.changed` {} (ADR-0048): a host was added, approved, revoked or removed, or a link or grant changed; the bridge re-reads the host list. */
const FLEET_TOPICS = ["fleet.hosts.changed"];

/** `config.updated` {key} (ADR-0062): a global config key was changed by `config.set`; the bridge re-reads config.get and the screens that key governs. */
const CONFIG_TOPICS = ["config.updated"];

/** `watch.pr` {watchId, taskId, prNumber, events:[{id, event, headSha}]} (#1385): a watched PR changed; the bridge re-reads the watch state and the inbox. */
const PR_WATCH_TOPICS = ["watch.pr"];

/** `memory.changed` {id, workspaceId, taskId?, op, version, status, kind, scope} (#1293): a memory entry was written, approved or deleted; the bridge re-reads Settings -> Memory. */
const MEMORY_TOPICS = ["memory.changed"];

const TOPICS = [
  "task.status",
  "run.status",
  "permission.pending",
  ...LIFECYCLE_TOPICS,
  ...PROFILE_TOPICS,
  ...MCP_TOPICS,
  ...CHAT_TOPICS,
  ...ACCOUNT_TOPICS,
  ...LEARNING_TOPICS,
  ...GIT_TOPICS,
  ...PROVIDER_TOPICS,
  ...PLUGIN_TOPICS,
  ...AUTOMATION_TOPICS,
  ...STALL_TOPICS,
  ...INBOX_TOPICS,
  ...STEWARD_TOPICS,
  ...FLEET_TOPICS,
  ...CONFIG_TOPICS,
  ...PR_WATCH_TOPICS,
  ...MEMORY_TOPICS,
];

/**
 * One events.subscribe for every topic. A daemon older than this UI answers `unknown topic "X"` for
 * a topic it has not shipped yet and rejects the WHOLE call, which would leave the connection with no
 * live events at all (a stale list, runs that never appear). So on that specific error the named topic
 * is dropped and the subscribe retried: the happy path stays a single call (ADR 0005), and a newer UI
 * against an older daemon keeps every event the daemon does know. Any other failure just means no live
 * events this connection (the caller's re-read is the source of truth).
 */
export async function subscribeTolerant(client: WsClient, topics: string[], afterSeq?: number): Promise<SubscribeAnswer | undefined> {
  let rest = topics;
  while (rest.length > 0) {
    try {
      const answer = await client.call<SubscribeAnswer | null>("events.subscribe", afterSeq === undefined ? { topics: rest } : { topics: rest, afterSeq });
      return answer ?? undefined;
    } catch (err) {
      const unknown = /unknown topic "([^"]+)"/.exec(err instanceof Error ? err.message : String(err))?.[1];
      if (!unknown || !rest.includes(unknown)) return undefined;
      rest = rest.filter((t) => t !== unknown);
    }
  }
  return undefined;
}

/** Registration surface returned by useDaemonEvents -- topic-filtered, with per-listener try/catch isolation. */
export interface DaemonEvents {
  subscribe(topic: string, listener: (payload: unknown) => void): () => void;
}

/**
 * Owns the app's single events.subscribe per connection (ADR 0005): on
 * every client change (initial connect and each reconnect -- delivery is
 * live-only, so a fresh connection must re-subscribe) it issues ONE
 * events.subscribe for all three topics, whatever the number of
 * consumers. Consumers register topic listeners on the returned stable
 * surface instead of touching the client's onNotification directly, so
 * two components listening to run.status never cause a second daemon
 * subscription, and unregistering on unmount is purely local.
 *
 * Returned from App.tsx once and passed down as a prop -- the stream
 * follows the client's lifecycle by construction (a reconnect swaps the
 * client, this effect re-runs, listeners re-register via their own
 * client-keyed effects upstream).
 */
export function useDaemonEvents(client: WsClient | null, queryClient?: QueryClient): DaemonEvents | null {
  const listenersRef = useRef(new Map<string, Set<(payload: unknown) => void>>());
  const lastClient = useRef<WsClient | null>(null);

  useEffect(() => {
    if (!client) return;
    // A new client after an earlier one is a reconnect: the cache outlived the transport and missed
    // every event in the gap. When the daemon journals its events and we hold the last seq we applied,
    // the subscribe carries `afterSeq` and the daemon answers with a `resume` (or `resync`) notification
    // that the bridge turns into a refetch of only the affected keys (E2). Otherwise (an older daemon, the
    // journal bus off, nothing applied yet) everything is invalidated as before -- but only once the new
    // subscription is in place, or an event between the re-read and the subscribe would be lost for good.
    const reconnected = lastClient.current !== null && lastClient.current !== client;
    lastClient.current = client;
    const resume = queryClient ? resumeStateOf(queryClient) : null;
    const afterSeq = reconnected && resume?.journal && resume.lastSeq > 0 ? resume.lastSeq : undefined;
    // Seqs that arrive before the subscribe answer says whether they are journal seqs.
    let seenSeq = 0;
    // A failed subscribe just means no live events this connection; the invalidation still runs
    // (the re-read is the source of truth), and nothing here surfaces as an error state.
    subscribeTolerant(client, TOPICS, afterSeq).then((answer) => {
      if (resume) {
        resume.journal = answer?.journal === true;
        resume.lastSeq = resume.journal ? Math.max(Number(answer?.seq) || 0, seenSeq) : 0;
      }
      if (reconnected && queryClient) {
        // The daemon may have restarted with a fixed PATH or credential: its health answers are
        // re-tested (the footer's ensure() notices the gap).
        queryClient.removeQueries({ queryKey: queryKeys.providerTestAll() });
        if (afterSeq === undefined || answer?.journal !== true) void queryClient.invalidateQueries();
      }
    });

    const off = client.onNotification((n: DaemonNotification) => {
      if (n.seq > 0 && n.topic !== "event.dropped") {
        seenSeq = Math.max(seenSeq, n.seq);
        if (resume?.journal) resume.lastSeq = Math.max(resume.lastSeq, n.seq);
      }
      // A queue overflow: resume from the last seq written to this connection, so the daemon names what the
      // dropped events were about instead of the cache re-reading everything. A resync the daemon answered a
      // subscribe with carries a reason and is not resubscribed (that would loop).
      const resync = (n.payload as { resync?: ResyncInfo } | null)?.resync;
      if (n.topic === "event.dropped" && resync && resync.reason === undefined && resume?.journal) {
        void subscribeTolerant(client, TOPICS, Math.min(resync.seq, resume.lastSeq));
      }
      // ADR-0032: this is the single event -> query-cache bridge; it runs before listeners so a
      // listener that reads the cache sees the event applied.
      if (queryClient) {
        try {
          applyDaemonEvent(queryClient, n.topic, n.payload);
        } catch (err) {
          console.error("useDaemonEvents: query bridge threw", err);
        }
      }
      const set = listenersRef.current.get(n.topic);
      if (!set) return;
      for (const fn of set) {
        try {
          fn(n.payload);
        } catch (err) {
          console.error("useDaemonEvents: listener threw", err);
        }
      }
    });

    return () => {
      off();
    };
  }, [client, queryClient]);

  return useMemo(
    () =>
      client
        ? {
            subscribe(topic: string, listener: (payload: unknown) => void): () => void {
              let set = listenersRef.current.get(topic);
              if (!set) {
                set = new Set();
                listenersRef.current.set(topic, set);
              }
              set.add(listener);
              return () => {
                set!.delete(listener);
              };
            },
          }
        : null,
    [client],
  );
}
