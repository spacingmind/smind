import { describe, expect, it } from "vitest";

import {
  ALL_PROVIDERS,
  RUN_RETENTION_CAP,
  cacheShare,
  combineSummaryField,
  dailyPoints,
  formatCacheShare,
  historyDays,
  localDateKey,
  modelLabel,
  providersInResults,
  recentSessions,
} from "@/lib/account-usage/history";
import type { RunSummary, UsageSummaryRow } from "@/lib/types";

function summaryRow(overrides: Partial<UsageSummaryRow> = {}): UsageSummaryRow {
  return {
    scope: "runs",
    key: "claude-native",
    count: 2,
    inputTokens: 100,
    outputTokens: 50,
    cacheReadTokens: 300,
    cacheWriteTokens: 20,
    reasoningTokens: 40,
    costUsd: 0.5,
    ...overrides,
  };
}

function run(overrides: Partial<RunSummary> = {}): RunSummary {
  return {
    ID: "r1",
    TaskID: 11,
    ChatID: 7,
    Provider: "claude-native",
    Prompt: "secret prompt text",
    Status: "done",
    StartedAt: "2026-12-10T10:00:00Z",
    FinishedAt: "2026-12-10T10:05:00Z",
    StopReason: "",
    Err: "",
    PermissionMode: "",
    AutoAccept: false,
    ThinkingLevel: "",
    usage: { inputTokens: 100, cachedInputTokens: 300, cacheWriteTokens: 0, outputTokens: 50, model: "claude-opus", source: "claude_result" },
    ...overrides,
  } as RunSummary;
}

const SINCE = new Date("2026-12-08T00:00:00Z");
const UNTIL = new Date("2026-12-15T00:00:00Z");

describe("usage history", () => {
  it("usage_history_daily_timezone_and_day_edges: seven contiguous half-open local days ending today", () => {
    const now = new Date(2026, 11, 14, 15, 30);
    const days = historyDays(now);
    expect(days).toHaveLength(7);
    for (let i = 0; i < days.length; i++) {
      expect(days[i].start.getHours()).toBe(0);
      expect(days[i].start.getMinutes()).toBe(0);
      if (i > 0) expect(days[i].start.getTime()).toBe(days[i - 1].end.getTime());
      expect(days[i].today).toBe(i === days.length - 1);
    }
    expect(days[6].key).toBe("2026-12-14");
    expect(days[0].key).toBe("2026-12-08");
    expect(days[6].start.getTime()).toBeLessThanOrEqual(now.getTime());
    expect(days[6].end.getTime()).toBeGreaterThan(now.getTime());
    // Local midnight exactly belongs to the day it starts, not the one before.
    expect(localDateKey(new Date(2026, 11, 14, 0, 0))).toBe("2026-12-14");
  });

  it("usage_history_daily_timezone_and_day_edges: a month boundary rolls over by calendar, not by 24h steps", () => {
    const days = historyDays(new Date(2026, 2, 2, 1, 0));
    expect(days.map((d) => d.key)).toEqual(["2026-02-24", "2026-02-25", "2026-02-26", "2026-02-27", "2026-02-28", "2026-03-01", "2026-03-02"]);
    for (const day of days) {
      expect(day.end.getDate()).toBe(new Date(day.start.getFullYear(), day.start.getMonth(), day.start.getDate() + 1).getDate());
    }
  });

  it("usage_history_cache_normalization_no_double_count: each series is its own field and reasoning is never added", () => {
    const days = historyDays(new Date(2026, 11, 14, 12));
    const results = days.map(() => [summaryRow()]);
    const [point] = dailyPoints(days, results, ALL_PROVIDERS);
    expect(point.inputTokens.value).toBe(100);
    expect(point.cacheReadTokens.value).toBe(300);
    expect(point.cacheWriteTokens.value).toBe(20);
    // Output is the reported output, without reasoning folded in (some providers already include it).
    expect(point.outputTokens.value).toBe(50);
  });

  it("usage_history_provider_range_and_scope_consistency: provider panes slice the same day answers", () => {
    const days = historyDays(new Date(2026, 11, 14, 12));
    const results = days.map(() => [summaryRow(), summaryRow({ key: "codex-native", inputTokens: 7, cacheReadTokens: 3, outputTokens: 1, cacheWriteTokens: 0 })]);
    const all = dailyPoints(days, results, ALL_PROVIDERS);
    const claude = dailyPoints(days, results, "claude-native");
    const codex = dailyPoints(days, results, "codex-native");
    expect(all.map((p) => p.day.key)).toEqual(claude.map((p) => p.day.key));
    expect(all[0].inputTokens.value).toBe((claude[0].inputTokens.value ?? 0) + (codex[0].inputTokens.value ?? 0));
    expect(all[0].inputTokens.value).toBe(107);
    expect(all[0].runs).toBe(4);
    expect(dailyPoints(days, results, "kimi")[0].status).toBe("none");
    expect(providersInResults(results)).toEqual(["claude-native", "codex-native"]);
  });

  it("usage_history_unknown_cache_share_and_partial_tokens: zero days, failed days and unreported fields differ", () => {
    const days = historyDays(new Date(2026, 11, 14, 12)).slice(0, 3);
    const points = dailyPoints(days, [[], null, [summaryRow({ unreported: ["cacheReadTokens"] }), summaryRow({ key: "codex-native" })]], ALL_PROVIDERS);
    expect(points[0].status).toBe("none");
    expect(points[0].inputTokens).toEqual({ value: 0, partial: false });
    expect(points[1].status).toBe("unavailable");
    expect(points[1].inputTokens.value).toBeNull();
    expect(points[1].runs).toBeNull();
    expect(points[2].status).toBe("recorded");
    expect(points[2].cacheReadTokens).toEqual({ value: 300, partial: true });
    expect(points[2].inputTokens).toEqual({ value: 200, partial: false });

    expect(combineSummaryField([summaryRow({ unreported: ["inputTokens"] })], "inputTokens")).toEqual({ value: null, partial: false });

    expect(cacheShare({ value: null, partial: false }, { value: 5, partial: false }, { value: 0, partial: false })).toEqual({ kind: "unavailable", reason: "unknown" });
    expect(cacheShare({ value: 5, partial: false }, { value: null, partial: false }, { value: 0, partial: false })).toEqual({ kind: "unavailable", reason: "unknown" });
    expect(cacheShare({ value: 0, partial: false }, { value: 0, partial: false }, { value: null, partial: false })).toEqual({ kind: "unavailable", reason: "zero" });
    const share = cacheShare({ value: 100, partial: false }, { value: 300, partial: true }, { value: 100, partial: false });
    expect(share).toEqual({ kind: "known", percent: 60, partial: true });
    expect(formatCacheShare(share).text).toBe("60% (partial)");
    expect(formatCacheShare({ kind: "unavailable", reason: "zero" }).text).toBe("Unavailable");
    expect(formatCacheShare({ kind: "known", percent: 0.2, partial: false }).text).toBe("<1%");
  });

  it("usage_history_recent_chat_sessions_deduplicated: runs of one chat combine once, repeats count once", () => {
    const runs = [
      run({ ID: "a", StartedAt: "2026-12-10T10:00:00Z", FinishedAt: "2026-12-10T10:05:00Z" }),
      run({ ID: "a", StartedAt: "2026-12-10T10:00:00Z", FinishedAt: "2026-12-10T10:05:00Z" }),
      run({ ID: "b", StartedAt: "2026-12-11T09:00:00Z", FinishedAt: "2026-12-11T09:30:00Z", usage: { inputTokens: 10, cachedInputTokens: 0, outputTokens: 5, model: "claude-sonnet", source: "claude_result" } }),
      run({ ID: "c", ChatID: 8, TaskID: 12, StartedAt: "2026-12-12T09:00:00Z", FinishedAt: "2026-12-12T09:10:00Z", Provider: "codex-native", usage: undefined, Model: "" }),
      run({ ID: "old", ChatID: 9, StartedAt: "2026-12-01T09:00:00Z" }),
    ];
    const result = recentSessions(runs, { since: SINCE, until: UNTIL, provider: ALL_PROVIDERS });
    expect(result.totalChats).toBe(2);
    expect(result.sessions.map((s) => s.chatId)).toEqual([8, 7]);
    const chat7 = result.sessions[1];
    expect(chat7.runs).toBe(2);
    expect(chat7.inputTokens).toEqual({ value: 110, partial: false });
    expect(chat7.outputTokens).toEqual({ value: 55, partial: false });
    expect(chat7.cacheReadTokens).toEqual({ value: 300, partial: false });
    // cacheWriteTokens: one run reported 0, the other none -> partial.
    expect(chat7.cacheWriteTokens).toEqual({ value: 0, partial: true });
    expect(chat7.lastActivityMs).toBe(Date.parse("2026-12-11T09:30:00Z"));
    expect(modelLabel(chat7)).toMatchObject({ text: "Mixed models (2)", mixed: true });
    const chat8 = result.sessions[0];
    expect(chat8.inputTokens.value).toBeNull();
    expect(chat8.cacheShare).toEqual({ kind: "unavailable", reason: "unknown" });
    expect(modelLabel(chat8).text).toBe("Unknown model");

    const codexOnly = recentSessions(runs, { since: SINCE, until: UNTIL, provider: "codex-native" });
    expect(codexOnly.sessions.map((s) => s.chatId)).toEqual([8]);
  });

  it("usage_history_recent_chat_sessions_deduplicated: the range is half-open on run start", () => {
    const runs = [run({ ID: "edge-start", StartedAt: SINCE.toISOString() }), run({ ID: "edge-end", ChatID: 99, StartedAt: UNTIL.toISOString() })];
    const result = recentSessions(runs, { since: SINCE, until: UNTIL, provider: ALL_PROVIDERS });
    expect(result.sessions.map((s) => s.chatId)).toEqual([7]);
  });

  it("usage_history_unknown_cache_share_and_partial_tokens: a running chat's totals are partial", () => {
    const result = recentSessions([run({ ID: "live", Status: "running", FinishedAt: null })], { since: SINCE, until: UNTIL, provider: ALL_PROVIDERS });
    expect(result.sessions[0].inProgress).toBe(true);
    expect(result.sessions[0].inputTokens.partial).toBe(true);
  });

  it("usage_history_retention_cap_not_complete_history: a registry at its cap is flagged as a capped sample", () => {
    const many = Array.from({ length: RUN_RETENTION_CAP }, (_, i) => run({ ID: `r${i}`, ChatID: i + 1 }));
    const capped = recentSessions(many, { since: SINCE, until: UNTIL, provider: ALL_PROVIDERS, limit: 10 });
    expect(capped.sampleCapped).toBe(true);
    expect(capped.sessions).toHaveLength(10);
    expect(capped.totalChats).toBe(RUN_RETENTION_CAP);
    expect(recentSessions(many.slice(0, 5), { since: SINCE, until: UNTIL, provider: ALL_PROVIDERS }).sampleCapped).toBe(false);
  });
});
