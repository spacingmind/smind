import { useEffect, useState } from "react";

import { usagePace, type UsagePace } from "@/lib/account-usage/pace";
import type { AccountUsage, UsageWindow } from "@/lib/account-usage/types";

/** The longest a single `setTimeout` can wait; a later edge re-arms after each wake-up. */
const MAX_TIMEOUT_MS = 2 ** 31 - 1;

/**
 * Each window's pace estimate (#1119), index for index, from the cached report only. One timeout
 * to the earliest estimate's end re-renders the card then, so an estimate whose window reset (or
 * whose forecast moment passed) disappears by itself: no polling, no fetch, no new rate. The age
 * label refreshes whenever the card re-renders for its own reasons.
 */
export function useUsagePaces(usage: AccountUsage, windows: UsageWindow[], gated: boolean): (UsagePace | null)[] {
  const [tick, setTick] = useState(0);
  const now = Date.now();
  const paces = windows.map((window) => {
    const result = usagePace(window, { fetchedAt: usage.report?.fetchedAt, stale: usage.stale === true, gated, now });
    return result.kind === "estimate" ? result : null;
  });
  const edges = paces.filter((pace): pace is UsagePace => pace !== null).map((pace) => pace.expiresAtMs);
  const nextEdge = edges.length > 0 ? Math.min(...edges) : null;

  useEffect(() => {
    if (nextEdge === null) return;
    const timer = setTimeout(() => setTick((n) => n + 1), Math.min(Math.max(nextEdge - Date.now(), 0), MAX_TIMEOUT_MS));
    return () => clearTimeout(timer);
    // `tick` re-arms the timer after each wake-up (a wait longer than MAX_TIMEOUT_MS).
  }, [nextEdge, tick]);

  return paces;
}
