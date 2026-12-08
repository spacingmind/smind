import { useEffect, useState } from "react";

import { usePageActive } from "@/hooks/use-page-active";

// One timer per interval length shared by every ticking component (a transcript of N finished runs
// would otherwise own N intervals, #1376). The timer exists only while someone listens.
const listeners = new Map<number, { set: Set<() => void>; id: ReturnType<typeof setInterval> }>();

function subscribeTick(intervalMs: number, fn: () => void): () => void {
  let entry = listeners.get(intervalMs);
  if (!entry) {
    const set = new Set<() => void>();
    entry = { set, id: setInterval(() => set.forEach((f) => f()), intervalMs) };
    listeners.set(intervalMs, entry);
  }
  entry.set.add(fn);
  return () => {
    const e = listeners.get(intervalMs);
    if (!e) return;
    e.set.delete(fn);
    if (e.set.size === 0) {
      clearInterval(e.id);
      listeners.delete(intervalMs);
    }
  };
}

/** Test seam: how many shared timers are alive. */
export function activeTickerCount(): number {
  return listeners.size;
}

/**
 * Re-renders every `intervalMs` while mounted (null = off): the shared
 * tick behind every label that ages (a running run's elapsed time, a
 * finished run's relative age, a rate-limit reset). Pauses while the
 * window is hidden or unfocused and re-renders once on return.
 */
export function useTicker(intervalMs: number | null): void {
  const [, setTick] = useState(0);
  const active = usePageActive();
  useEffect(() => {
    if (intervalMs === null || !active) return;
    return subscribeTick(intervalMs, () => setTick((n) => n + 1));
  }, [intervalMs, active]);
}
