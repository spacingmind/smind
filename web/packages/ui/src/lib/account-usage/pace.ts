import { usedPercent } from "./model";
import type { UsageWindow } from "./types";

/**
 * A plan window's pace estimate (#1119): at the report's sample time, the average rate the window
 * has been used at so far, carried forward to its reset. It reads only the cached report; the
 * clock can expire an estimate (the window reset, the forecast moment passed) but never feeds a
 * new rate. It is display-only: routing, gates and fetching never read it.
 */
export type UsagePaceVerdict = "on_track" | "tight" | "runs_out";

export interface UsagePace {
  kind: "estimate";
  verdict: UsagePaceVerdict;
  /** Used share projected at the reset at the sampled pace; 0 when nothing was used. */
  projectedPct: number;
  /** Epoch ms of the report's sample: the age the estimate is labelled with. */
  sampledAtMs: number;
  /** Epoch ms the sampled pace reaches 100%; set only for "runs_out", always before the reset. */
  runsOutAtMs: number | null;
  /** Epoch ms after which this estimate no longer stands (the reset, or `runsOutAtMs`). */
  expiresAtMs: number;
}

/** Why a window shows no estimate; tests read it, the UI shows nothing for any of them. */
export type UsagePaceNone =
  | "invalid" // a missing or unreadable duration, reset, percent or sample time
  | "early" // too little of the window had passed at the sample to read a pace
  | "stale" // the daemon marked the report stale
  | "expired" // the window reset, or the forecast moment passed, since the sample
  | "reached" // the limit is already reached: the real limit state speaks, not a forecast
  | "gated"; // a cooldown is in force: the real gate speaks, not a forecast

export type UsagePaceResult = UsagePace | { kind: "none"; reason: UsagePaceNone };

/** Below this share of the window elapsed at the sample, the pace is too noisy to read. */
export const PACE_MIN_ELAPSED_FRACTION = 0.1;
/** A projection above this (and at most 100%) reads as "tight". */
export const PACE_TIGHT_FROM_PCT = 90;

function none(reason: UsagePaceNone): UsagePaceResult {
  return { kind: "none", reason };
}

function parseMs(iso: unknown): number | null {
  if (typeof iso !== "string" || !iso) return null;
  const ms = Date.parse(iso);
  return Number.isFinite(ms) ? ms : null;
}

/**
 * The pace estimate for one window of a cached report. `fetchedAt` is the report's sample time,
 * `stale` the daemon's flag, `gated` whether a real cooldown is in force. The used/remaining
 * display preference is not an input: both read the same used share. Never throws.
 */
export function usagePace(
  window: UsageWindow,
  input: { fetchedAt: string | null | undefined; stale: boolean; gated: boolean; now?: number },
): UsagePaceResult {
  const now = input.now ?? Date.now();
  const used = usedPercent(window);
  const durationSeconds = window.durationSeconds;
  const resetMs = parseMs(window.resetsAt);
  const sampledAtMs = parseMs(input.fetchedAt);
  if (
    used == null ||
    typeof used !== "number" ||
    !Number.isFinite(used) ||
    used < 0 ||
    typeof durationSeconds !== "number" ||
    !Number.isFinite(durationSeconds) ||
    durationSeconds <= 0 ||
    resetMs === null ||
    sampledAtMs === null
  ) {
    return none("invalid");
  }
  if (input.gated) return none("gated");
  if (used >= 100 || window.status === "rejected") return none("reached");
  if (input.stale) return none("stale");
  if (now >= resetMs) return none("expired");

  const durationMs = durationSeconds * 1000;
  const startMs = resetMs - durationMs;
  // A sample from before this window began, or after it reset, describes another window.
  if (sampledAtMs < startMs || sampledAtMs >= resetMs) return none("invalid");
  const elapsedMs = sampledAtMs - startMs;
  if (elapsedMs < durationMs * PACE_MIN_ELAPSED_FRACTION) return none("early");

  if (used === 0) {
    return { kind: "estimate", verdict: "on_track", projectedPct: 0, sampledAtMs, runsOutAtMs: null, expiresAtMs: resetMs };
  }
  const projectedPct = (used * durationMs) / elapsedMs;
  if (projectedPct > 100) {
    const runsOutAtMs = Math.round(sampledAtMs + ((100 - used) * elapsedMs) / used);
    if (now >= runsOutAtMs) return none("expired");
    return { kind: "estimate", verdict: "runs_out", projectedPct, sampledAtMs, runsOutAtMs, expiresAtMs: runsOutAtMs };
  }
  const verdict: UsagePaceVerdict = projectedPct > PACE_TIGHT_FROM_PCT ? "tight" : "on_track";
  return { kind: "estimate", verdict, projectedPct, sampledAtMs, runsOutAtMs: null, expiresAtMs: resetMs };
}
