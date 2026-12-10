import { useEffect, useState } from "react";

import type { DaemonEvents } from "@/hooks/use-daemon-events";
import { buildFailoverIndex, EMPTY_FAILOVER_INDEX, type FailoverIndex, type FailoverRow } from "@/lib/run-failover";
import type { WsClientLike } from "@/lib/ws-client";

/**
 * The task's failover index (see lib/run-failover.ts), from one task-wide
 * run.list (only while `enabled`: the pane asks only for a chat that shows a rate-limited or failed-over run), refetched when a run of the task changes status (a successor
 * starting is a run.status in another chat) or events were dropped.
 */
export function useRunFailoverIndex(client: WsClientLike | null, taskId: number | null, events: DaemonEvents | null = null, enabled = true): FailoverIndex {
  const [index, setIndex] = useState<FailoverIndex>(EMPTY_FAILOVER_INDEX);

  useEffect(() => {
    setIndex(EMPTY_FAILOVER_INDEX);
    if (!client || taskId === null || !enabled) return;
    let cancelled = false;
    let seq = 0;
    let controller: AbortController | null = null;
    const load = () => {
      // Latest request wins: abort the superseded one and ignore any answer that still arrives late.
      controller?.abort();
      controller = new AbortController();
      const mine = ++seq;
      client
        .call<FailoverRow[]>("run.list", { taskId }, { signal: controller.signal })
        .then((rows) => {
          if (!cancelled && mine === seq) setIndex(buildFailoverIndex(rows ?? []));
        })
        .catch(() => {});
    };
    load();
    const offStatus = events?.subscribe("run.status", (payload) => {
      const p = payload as { taskId?: number; status?: string; failoverOf?: string } | null;
      if (p?.taskId !== taskId) return;
      const terminal = p.status === "done" || p.status === "error" || p.status === "stopped";
      if (!terminal && !p.failoverOf) return;
      load();
    });
    const offDropped = events?.subscribe("event.dropped", load);
    return () => {
      cancelled = true;
      controller?.abort();
      offStatus?.();
      offDropped?.();
    };
  }, [client, taskId, events, enabled]);

  return index;
}
