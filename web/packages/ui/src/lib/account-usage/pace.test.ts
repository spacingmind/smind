import { describe, expect, it } from "vitest";

import { usageCopy } from "./copy";
import { displayPercent } from "./model";
import { usagePace, type UsagePace, type UsagePaceResult } from "./pace";
import type { UsageWindow } from "./types";

// Local noon, so the "around 13:10" copy reads the same in every test time zone.
const NOW = new Date(2026, 9, 12, 12, 0).getTime();
const MIN = 60_000;
const HOUR = 60 * MIN;
const iso = (ms: number) => new Date(ms).toISOString();

/** A 5-hour window that began 3 h ago (resets in 2 h), sampled 30 min ago: 2.5 h of it elapsed at the sample. */
const START = NOW - 3 * HOUR;
const RESET = START + 5 * HOUR;
const SAMPLED = NOW - 30 * MIN;

const win = (over: Partial<UsageWindow> = {}): UsageWindow => ({
  id: "five_hour",
  label: "5-hour",
  usedPct: 40,
  resetsAt: iso(RESET),
  durationSeconds: 5 * 3600,
  ...over,
});

const pace = (window: UsageWindow, over: { fetchedAt?: string | null; stale?: boolean; gated?: boolean; now?: number } = {}) =>
  usagePace(window, { fetchedAt: iso(SAMPLED), stale: false, gated: false, now: NOW, ...over });

function estimate(result: UsagePaceResult): UsagePace {
  if (result.kind !== "estimate") throw new Error(`expected an estimate, got none (${result.reason})`);
  return result;
}

describe("usagePace", () => {
  it("usage_pace_valid_sample", () => {
    // 40% in 2.5 h of 5 h projects to 80%: on track until the reset.
    const onTrack = estimate(pace(win({ usedPct: 40 })));
    expect(onTrack).toEqual({
      kind: "estimate",
      verdict: "on_track",
      projectedPct: 80,
      sampledAtMs: SAMPLED,
      runsOutAtMs: null,
      expiresAtMs: RESET,
    });
    expect(usageCopy.pace(onTrack, NOW)).toBe("Estimate: on track · sampled 30m ago");

    // 46% projects to 92%: tight.
    const tight = estimate(pace(win({ usedPct: 46 })));
    expect(tight.verdict).toBe("tight");
    expect(usageCopy.pace(tight, NOW)).toBe("Estimate: tight by reset · sampled 30m ago");

    // 60% projects to 120%: the last 40% lasts 1 h 40 min at that pace, so it runs out at 13:10, before the 14:00 reset.
    const out = estimate(pace(win({ usedPct: 60 })));
    expect(out.verdict).toBe("runs_out");
    expect(out.projectedPct).toBeCloseTo(120);
    expect(out.runsOutAtMs).toBe(SAMPLED + 100 * MIN);
    expect(out.expiresAtMs).toBe(out.runsOutAtMs);
    expect(usageCopy.pace(out, NOW, "en-GB")).toBe("Estimate: may run out around 13:10 · sampled 30m ago");

    // Deterministic: the same report gives the same estimate, and a later clock only ages the label.
    expect(pace(win({ usedPct: 60 }))).toEqual(out);
    expect(pace(win({ usedPct: 60 }), { now: NOW + 20 * MIN })).toEqual(out);
    expect(usageCopy.pace(out, NOW + 20 * MIN, "en-GB")).toBe("Estimate: may run out around 13:10 · sampled 50m ago");
  });

  it("usage_pace_missing_or_invalid_fields", () => {
    const invalid = { kind: "none", reason: "invalid" };
    expect(pace(win({ usedPct: null, remainingPct: null }))).toEqual(invalid);
    expect(pace(win({ usedPct: Number.NaN }))).toEqual(invalid);
    expect(pace(win({ usedPct: -1 }))).toEqual(invalid);
    expect(pace(win({ durationSeconds: undefined }))).toEqual(invalid);
    expect(pace(win({ durationSeconds: 0 }))).toEqual(invalid);
    expect(pace(win({ durationSeconds: -3600 }))).toEqual(invalid);
    expect(pace(win({ durationSeconds: Number.POSITIVE_INFINITY }))).toEqual(invalid);
    expect(pace(win({ durationSeconds: "18000" as unknown as number }))).toEqual(invalid);
    expect(pace(win({ resetsAt: null }))).toEqual(invalid);
    expect(pace(win({ resetsAt: "soon" }))).toEqual(invalid);
    expect(pace(win(), { fetchedAt: null })).toEqual(invalid);
    expect(pace(win(), { fetchedAt: "" })).toEqual(invalid);
    expect(pace(win(), { fetchedAt: "yesterday" })).toEqual(invalid);
    // A sample from before this window began describes the previous window.
    expect(pace(win(), { fetchedAt: iso(START - MIN) })).toEqual(invalid);
  });

  it("usage_pace_early_sample_and_zero_use", () => {
    // Under a tenth of the window elapsed at the sample: too early to read a pace.
    const early = iso(START + 29 * MIN);
    expect(pace(win({ usedPct: 20 }), { fetchedAt: early })).toEqual({ kind: "none", reason: "early" });
    expect(pace(win({ usedPct: 0 }), { fetchedAt: early })).toEqual({ kind: "none", reason: "early" });
    expect(estimate(pace(win({ usedPct: 3 }), { fetchedAt: iso(START + 30 * MIN) })).verdict).toBe("on_track");

    // Zero use is on track with nothing projected, never a division into a forecast.
    expect(estimate(pace(win({ usedPct: 0 })))).toEqual({
      kind: "estimate",
      verdict: "on_track",
      projectedPct: 0,
      sampledAtMs: SAMPLED,
      runsOutAtMs: null,
      expiresAtMs: RESET,
    });

    // A reached limit shows no forecast: the real limit state speaks.
    expect(pace(win({ usedPct: 100 }))).toEqual({ kind: "none", reason: "reached" });
    expect(pace(win({ usedPct: 104 }))).toEqual({ kind: "none", reason: "reached" });
    expect(pace(win({ usedPct: null, remainingPct: 0 }))).toEqual({ kind: "none", reason: "reached" });
    expect(pace(win({ usedPct: 80, status: "rejected" }))).toEqual({ kind: "none", reason: "reached" });
  });

  it("usage_pace_stale_and_reset_expiry", () => {
    expect(pace(win(), { stale: true })).toEqual({ kind: "none", reason: "stale" });
    // The window reset since the sample: the old pace says nothing about the new window.
    expect(pace(win(), { now: RESET })).toEqual({ kind: "none", reason: "expired" });
    expect(pace(win(), { now: RESET + HOUR })).toEqual({ kind: "none", reason: "expired" });
    // A "runs out at 13:10" forecast expires at 13:10 rather than pointing into the past.
    expect(pace(win({ usedPct: 60 }), { now: SAMPLED + 100 * MIN - 1 }).kind).toBe("estimate");
    expect(pace(win({ usedPct: 60 }), { now: SAMPLED + 100 * MIN })).toEqual({ kind: "none", reason: "expired" });
    // A sample taken at or after the reset belongs to another window.
    expect(pace(win(), { fetchedAt: iso(RESET), now: RESET - MIN })).toEqual({ kind: "none", reason: "invalid" });
  });

  it("usage_pace_used_remaining_equivalence", () => {
    const fromUsed = pace(win({ usedPct: 46, remainingPct: undefined }));
    const fromRemaining = pace(win({ usedPct: undefined, remainingPct: 54 }));
    const fromBoth = pace(win({ usedPct: 46, remainingPct: 54 }));
    expect(fromRemaining).toEqual(fromUsed);
    expect(fromBoth).toEqual(fromUsed);
    // The display preference changes the percent shown, never the estimate or its words.
    const w = win({ usedPct: 46, remainingPct: 54 });
    expect(displayPercent(w, "used")).not.toBe(displayPercent(w, "remaining"));
    expect(usageCopy.pace(estimate(fromUsed), NOW)).toBe(usageCopy.pace(estimate(fromRemaining), NOW));
  });

  it("a real cooldown hides the forecast", () => {
    expect(pace(win({ usedPct: 60 }), { gated: true })).toEqual({ kind: "none", reason: "gated" });
  });
});
