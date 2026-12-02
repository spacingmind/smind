import { useCallback } from "react";

import type { WsClientLike } from "@/lib/ws-client";

/** One path in a turn.undo result. The daemon never includes file contents. */
export interface UndoPath {
  path: string;
  action?: string;
  reason?: string;
}

/** turn.undo's result: restored, dry_run, or refused. */
export interface UndoResult {
  outcome: string;
  reason?: string;
  dryRun?: boolean;
  partial?: boolean;
  paths?: UndoPath[];
}

/**
 * turn.undo behind "Undo files". A dry run lists the paths. The real call
 * restores them. The chat row is never written.
 */
export function useUndoTurn(client: WsClientLike | null) {
  const undo = useCallback(
    (runId: string, opts?: { dryRun?: boolean; confirmShared?: boolean }): Promise<UndoResult> => {
      if (!client) return Promise.reject(new Error("no daemon connection"));
      return client.call<UndoResult>("turn.undo", {
        runId,
        dryRun: opts?.dryRun === true,
        confirmShared: opts?.confirmShared === true,
      });
    },
    [client],
  );
  return { undo };
}
