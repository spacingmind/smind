import type { EfficiencyAggregate, RunEfficiency, RunsEfficiencyReport } from "@/lib/types";

export const UNKNOWN_LABEL = "Unknown";

export function formatEfficiencyInt(value: number | null | undefined): string {
  if (value == null || !Number.isFinite(value)) return UNKNOWN_LABEL;
  return value.toLocaleString("en-US");
}

export function formatEfficiencyFloat(value: number | null | undefined, digits = 1): string {
  if (value == null || !Number.isFinite(value)) return UNKNOWN_LABEL;
  return value.toFixed(digits);
}

export function formatEfficiencyMs(value: number | null | undefined): string {
  if (value == null || !Number.isFinite(value)) return UNKNOWN_LABEL;
  if (value < 1000) return `${Math.round(value)}ms`;
  return `${(value / 1000).toFixed(1)}s`;
}

export function formatEfficiencyTTFT(
  medianMs: number | null | undefined,
  p90Ms: number | null | undefined,
  estimated: boolean,
): string {
  if (medianMs == null || !Number.isFinite(medianMs)) return UNKNOWN_LABEL;
  const base =
    p90Ms != null && Number.isFinite(p90Ms)
      ? `${formatEfficiencyMs(medianMs)} / ${formatEfficiencyMs(p90Ms)}`
      : formatEfficiencyMs(medianMs);
  return estimated ? `${base} (est.)` : base;
}

export function formatEfficiencyRatio(ratio: number | null | undefined): string {
  if (ratio == null || !Number.isFinite(ratio)) return UNKNOWN_LABEL;
  return `${(ratio * 100).toFixed(1)}%`;
}

export function formatEfficiencyBytes(bytes: number | null | undefined): string {
  if (bytes == null || !Number.isFinite(bytes)) return UNKNOWN_LABEL;
  if (bytes >= 1024 * 1024) return `${(bytes / (1024 * 1024)).toFixed(1)} MiB`;
  if (bytes >= 1024) return `${(bytes / 1024).toFixed(1)} KiB`;
  return `${Math.round(bytes)} B`;
}

export interface EfficiencyOverviewStats {
  runs: number;
  avgTurns: number | null;
  ttftMedianMs: number | null;
  ttftP90Ms: number | null;
  ttftEstimated: boolean;
  cacheHitRatio: number | null;
  gapCacheMisses: number | null;
}

/**
 * Rolls a report's per-run rows (or aggregates when runs are omitted) into
 * top-level strip stats. Missing metrics stay null and render as "Unknown".
 */
export function summarizeEfficiencyReport(report: RunsEfficiencyReport): EfficiencyOverviewStats {
  const runs = report.runs ?? [];
  const aggs = report.aggregates ?? [];

  if (runs.length > 0) {
    return summarizeRuns(runs);
  }
  return summarizeAggregates(aggs);
}

function summarizeRuns(runs: RunEfficiency[]): EfficiencyOverviewStats {
  let turnsSum = 0;
  let turnsCount = 0;
  const ttftMeds: number[] = [];
  const ttftP90s: number[] = [];
  let ttftEstimated = false;
  let ratioSum = 0;
  let ratioCount = 0;
  let gapMissSum = 0;
  let gapMissKnown = 0;

  for (const r of runs) {
    if (r.turns != null) {
      turnsSum += r.turns;
      turnsCount++;
    }
    if (r.ttftMedianMs != null) {
      ttftMeds.push(r.ttftMedianMs);
      if (r.ttftEstimated) ttftEstimated = true;
    }
    if (r.ttftP90Ms != null) {
      ttftP90s.push(r.ttftP90Ms);
    }
    if (r.cacheHitRatio != null) {
      ratioSum += r.cacheHitRatio;
      ratioCount++;
    }
    if (r.gapCacheMisses != null) {
      gapMissSum += r.gapCacheMisses;
      gapMissKnown++;
    }
  }

  return {
    runs: runs.length,
    avgTurns: turnsCount > 0 ? turnsSum / turnsCount : null,
    ttftMedianMs: median(ttftMeds),
    ttftP90Ms: percentile90(ttftP90s),
    ttftEstimated,
    cacheHitRatio: ratioCount > 0 ? ratioSum / ratioCount : null,
    gapCacheMisses: gapMissKnown > 0 ? gapMissSum : null,
  };
}

function summarizeAggregates(aggs: EfficiencyAggregate[]): EfficiencyOverviewStats {
  let totalRuns = 0;
  let turnsWeighted = 0;
  let turnsRuns = 0;
  const ttftMeds: number[] = [];
  const ttftP90s: number[] = [];
  let ttftEstimated = false;
  let ratioWeighted = 0;
  let ratioWeight = 0;
  let gapMissSum = 0;
  let gapMissKnown = 0;

  for (const a of aggs) {
    totalRuns += a.runs;
    if (a.avgTurns != null && a.runsWithEvents > 0) {
      turnsWeighted += a.avgTurns * a.runsWithEvents;
      turnsRuns += a.runsWithEvents;
    }
    if (a.ttftMedianMs != null) {
      ttftMeds.push(a.ttftMedianMs);
      if (a.ttftEstimated) ttftEstimated = true;
    }
    if (a.ttftP90Ms != null) {
      ttftP90s.push(a.ttftP90Ms);
    }
    if (a.cacheHitRatio != null && a.runsWithUsage > 0) {
      ratioWeighted += a.cacheHitRatio * a.runsWithUsage;
      ratioWeight += a.runsWithUsage;
    }
    if (a.gapCacheMisses != null) {
      gapMissSum += a.gapCacheMisses;
      gapMissKnown++;
    }
  }

  return {
    runs: totalRuns,
    avgTurns: turnsRuns > 0 ? turnsWeighted / turnsRuns : null,
    ttftMedianMs: median(ttftMeds),
    ttftP90Ms: percentile90(ttftP90s),
    ttftEstimated,
    cacheHitRatio: ratioWeight > 0 ? ratioWeighted / ratioWeight : null,
    gapCacheMisses: gapMissKnown > 0 ? gapMissSum : null,
  };
}

function median(values: number[]): number | null {
  if (values.length === 0) return null;
  const sorted = [...values].sort((a, b) => a - b);
  const mid = Math.floor(sorted.length / 2);
  return sorted.length % 2 === 1 ? sorted[mid]! : Math.round((sorted[mid - 1]! + sorted[mid]!) / 2);
}

function percentile90(values: number[]): number | null {
  if (values.length === 0) return null;
  const sorted = [...values].sort((a, b) => a - b);
  const idx = Math.max(0, Math.min(sorted.length - 1, Math.ceil(0.9 * sorted.length) - 1));
  return sorted[idx]!;
}

/** Formats a report (or single run) as stable indented JSON for A/B comparisons. */
export function buildEfficiencyExportJson(payload: RunsEfficiencyReport | RunEfficiency): string {
  return JSON.stringify(payload, null, 2);
}
