import { useEffect } from "react";

import { syncAppearanceOnConnect, watchAppearanceChanges } from "@/lib/appearance-sync";
import type { WsClientLike } from "@/lib/ws-client";

/** Applies the daemon's synced appearance groups on each connection and publishes local changes to them (#1300). */
export function useAppearanceSync(client: WsClientLike | null): void {
  useEffect(() => {
    if (!client) return;
    let stop: (() => void) | undefined;
    let cancelled = false;
    void syncAppearanceOnConnect(client).then(() => {
      if (!cancelled) stop = watchAppearanceChanges(client);
    });
    return () => {
      cancelled = true;
      stop?.();
    };
  }, [client]);
}
