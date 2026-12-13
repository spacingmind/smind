import { useEffect, useRef, useState } from "react";

import {
  buildClientView,
  clientViewParams,
  layoutsFromClientView,
  openTaskOfClientView,
  type ClientView,
  type ClientViewGetResult,
} from "@/lib/client-view";
import type { TaskLayout } from "@/lib/split-tree";
import type { WsClientLike } from "@/lib/ws-client";

/** How long the layout must sit still before it is sent to the daemon. */
export const CLIENT_VIEW_SAVE_DELAY_MS = 800;

export interface UseClientViewSyncOptions {
  /** The live connection; a new instance is a reconnect. */
  client: WsClientLike | null;
  tabsByTask: ReadonlyMap<number, TaskLayout>;
  selected: { workspaceId: number; taskId: number } | null;
  /** The tree's live task ids, or null until its first load (nothing is restored or saved before it). */
  liveTaskIds: ReadonlySet<number> | null;
  replaceLayouts: (layouts: ReadonlyMap<number, TaskLayout>) => void;
  /** Called at most once per page load, on the first restore, with the view's open task when nothing is open yet. */
  onRestoreOpenTask?: (taskId: number) => void;
}

type Fetched = { client: WsClientLike; view: ClientView | null; supported: boolean };

/**
 * Keeps this client's view on the daemon (#1143). On every connection it reads the stored view; once the tree has
 * loaded it restores it -- replacing, never merging, each named task's layout, so a reconnect cannot duplicate a tab --
 * and from then on sends the layout back, debounced. Changes made while disconnected win: when the layout differs from
 * what was last stored, the reconnect sends it instead of restoring over it. A daemon without client.view.* (older)
 * leaves the local behaviour exactly as before.
 */
export function useClientViewSync({ client, tabsByTask, selected, liveTaskIds, replaceLayouts, onRestoreOpenTask }: UseClientViewSyncOptions): void {
  const [fetched, setFetched] = useState<Fetched | null>(null);
  const restoredFor = useRef<WsClientLike | null>(null);
  // The JSON of the view the daemon holds for us, as far as this page knows; null before the first exchange.
  const stored = useRef<string | null>(null);
  const openTaskRestored = useRef(false);
  const onRestoreRef = useRef(onRestoreOpenTask);
  onRestoreRef.current = onRestoreOpenTask;
  const replaceRef = useRef(replaceLayouts);
  replaceRef.current = replaceLayouts;

  useEffect(() => {
    if (!client) return;
    let cancelled = false;
    client
      .call<ClientViewGetResult>("client.view.get", clientViewParams())
      .then((res) => {
        if (!cancelled) setFetched({ client, view: res?.view ?? null, supported: true });
      })
      .catch(() => {
        if (!cancelled) setFetched({ client, view: null, supported: false });
      });
    return () => {
      cancelled = true;
    };
  }, [client]);

  const current = liveTaskIds ? JSON.stringify(buildClientView(tabsByTask, selected, liveTaskIds)) : null;

  // Restore once per connection, after the tree has loaded.
  useEffect(() => {
    if (!fetched || fetched.client !== client || !liveTaskIds || restoredFor.current === client) return;
    restoredFor.current = client;
    if (!fetched.supported) return;
    const dirty = stored.current !== null && current !== stored.current;
    if (!fetched.view || dirty) return;
    replaceRef.current(layoutsFromClientView(fetched.view, liveTaskIds));
    if (!openTaskRestored.current) {
      openTaskRestored.current = true;
      const taskId = openTaskOfClientView(fetched.view, liveTaskIds);
      if (taskId !== null && !selected) onRestoreRef.current?.(taskId);
    }
    // The restored layouts (and anything the daemon pruned) are sent back by the save effect below.
    stored.current = JSON.stringify(fetched.view);
  }, [fetched, client, liveTaskIds, current, selected]);

  // Save, debounced, whenever the view differs from what the daemon holds.
  useEffect(() => {
    if (!client || !fetched || fetched.client !== client || !fetched.supported || restoredFor.current !== client) return;
    if (current === null || current === stored.current) return;
    const timer = window.setTimeout(() => {
      const view = JSON.parse(current) as ClientView;
      client
        .call("client.view.set", { ...clientViewParams(), view })
        .then(() => {
          stored.current = current;
        })
        .catch(() => {
          // Offline or refused: the next change, or the next reconnect, sends it again.
        });
    }, CLIENT_VIEW_SAVE_DELAY_MS);
    return () => window.clearTimeout(timer);
  }, [client, fetched, current]);
}
