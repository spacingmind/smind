import type { RunSummary, UsageSummaryRow } from "@/lib/types";

/**
 * Usage history (issue #1131): the pure part of Settings -> Usage -> History. Everything here reads data the
 * client already has or asks for with existing reads -- `usage.summary` per day (since/until) and the shared
 * `run.list` entry -- and never fetches prompt text, run logs or plan usage.
 *
 * The data rule of ADR-0020 holds throughout: an unreported count is unavailable (null), never 0, and a total
 * that only some sources reported is marked partial.
 */

/** The chart window: the last seven local days, today included. One `usage.summary` call per day. */
export const HISTORY_DAYS = 7;
/** The most chats the recent-sessions table lists. */
export const RECENT_SESSION_LIMIT = 10;
/** Mirrors internal/runs finishedRetentionCap: how many finished runs the daemon keeps in memory for run.list. */
export const RUN_RETENTION_CAP = 200;
/** The provider selection that means every provider. */
export const ALL_PROVIDERS = "all";

export interface HistoryDay {
  /** Local midnight that starts the day (inclusive). */
  start: Date;
  /** Local midnight that starts the next day (exclusive). */
  end: Date;
  /** YYYY-MM-DD in the viewer's timezone. */
  key: string;
  /** True for the day in progress: its total can still grow. */
  today: boolean;
}

function pad(n: number): string {
  return n < 10 ? `0${n}` : String(n);
}

/** YYYY-MM-DD of a date in the viewer's timezone. */
export function localDateKey(date: Date): string {
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}`;
}

/**
 * The last `count` local days, oldest first, each a half-open [start, end) between two local midnights. Built
 * from calendar fields, not by adding 24h, so a daylight-saving day is 23 or 25 hours long, as it really is.
 */
export function historyDays(now: Date = new Date(), count: number = HISTORY_DAYS): HistoryDay[] {
  const days: HistoryDay[] = [];
  for (let back = count - 1; back >= 0; back--) {
    const start = new Date(now.getFullYear(), now.getMonth(), now.getDate() - back);
    const end = new Date(now.getFullYear(), now.getMonth(), now.getDate() - back + 1);
    days.push({ start, end, key: localDateKey(start), today: back === 0 });
  }
  return days;
}

/** The viewer's IANA timezone name, or a plain fallback when the runtime does not say. */
export function viewerTimeZone(): string {
  try {
    return Intl.DateTimeFormat().resolvedOptions().timeZone || "your local time";
  } catch {
    return "your local time";
  }
}

/** A summed token count: null when no source reported it; partial when only some did (or a run is still going). */
export interface TokenValue {
  value: number | null;
  partial: boolean;
}

export type TokenField = "inputTokens" | "outputTokens" | "cacheReadTokens" | "cacheWriteTokens";

/** Sums one field over summary rows: rows that list it as unreported are skipped and make the total partial. */
export function combineSummaryField(rows: readonly UsageSummaryRow[], field: TokenField): TokenValue {
  let total = 0;
  let reported = 0;
  for (const row of rows) {
    const value = row[field];
    if (row.unreported?.includes(field) || typeof value !== "number") continue;
    total += value;
    reported += 1;
  }
  if (reported === 0) return { value: null, partial: false };
  return { value: total, partial: reported < rows.length };
}

/**
 * One day's point. `recorded`: smind recorded usage that day. `none`: the day was read and holds no recorded
 * runs, a known zero. `unavailable`: the day's read failed, so nothing is known about it.
 */
export type DayStatus = "recorded" | "none" | "unavailable";

export interface DailyPoint {
  day: HistoryDay;
  status: DayStatus;
  /** Runs with a usage row that day; 0 for `none`, null for `unavailable`. */
  runs: number | null;
  inputTokens: TokenValue;
  outputTokens: TokenValue;
  cacheReadTokens: TokenValue;
  cacheWriteTokens: TokenValue;
}

const UNKNOWN: TokenValue = { value: null, partial: false };
const ZERO: TokenValue = { value: 0, partial: false };

/** Whether a runs-scope summary row (grouped by provider) belongs to the selection. */
function inSelection(row: UsageSummaryRow, provider: string): boolean {
  if (row.scope !== "runs") return false;
  return provider === ALL_PROVIDERS || row.key === provider;
}

/**
 * The chart's points for one provider selection. `results[i]` is day i's `usage.summary` answer (scope runs,
 * groupBy provider), or null when that day's read failed. Switching provider re-slices these same answers, so
 * every pane shows the same range from the same reads.
 */
export function dailyPoints(days: readonly HistoryDay[], results: readonly (UsageSummaryRow[] | null)[], provider: string): DailyPoint[] {
  return days.map((day, i) => {
    const rows = results[i];
    if (rows == null) {
      return { day, status: "unavailable", runs: null, inputTokens: UNKNOWN, outputTokens: UNKNOWN, cacheReadTokens: UNKNOWN, cacheWriteTokens: UNKNOWN };
    }
    const picked = rows.filter((row) => inSelection(row, provider));
    if (picked.length === 0) {
      return { day, status: "none", runs: 0, inputTokens: ZERO, outputTokens: ZERO, cacheReadTokens: ZERO, cacheWriteTokens: ZERO };
    }
    return {
      day,
      status: "recorded",
      runs: picked.reduce((n, row) => n + row.count, 0),
      inputTokens: combineSummaryField(picked, "inputTokens"),
      outputTokens: combineSummaryField(picked, "outputTokens"),
      cacheReadTokens: combineSummaryField(picked, "cacheReadTokens"),
      cacheWriteTokens: combineSummaryField(picked, "cacheWriteTokens"),
    };
  });
}

/** The distinct providers the day answers name, for the provider navigation. */
export function providersInResults(results: readonly (UsageSummaryRow[] | null)[]): string[] {
  const ids = new Set<string>();
  for (const rows of results) for (const row of rows ?? []) if (row.scope === "runs" && row.key !== "") ids.add(row.key);
  return [...ids].sort();
}

/**
 * Cache share in smind's normalized semantics (docs/providers.md, the wake meter's rule): cache reads over
 * prompt tokens, input + cache read + cache write. An unknown cache write adds nothing, as in the wake meter.
 * Unavailable when input or cache reads are unknown, or when the denominator is 0 -- never a false 0%.
 */
export type CacheShare =
  | { kind: "known"; percent: number; partial: boolean }
  | { kind: "unavailable"; reason: "unknown" | "zero" };

export function cacheShare(input: TokenValue, cacheRead: TokenValue, cacheWrite: TokenValue): CacheShare {
  if (input.value === null || cacheRead.value === null) return { kind: "unavailable", reason: "unknown" };
  const denominator = input.value + cacheRead.value + (cacheWrite.value ?? 0);
  if (!(denominator > 0)) return { kind: "unavailable", reason: "zero" };
  return {
    kind: "known",
    percent: (cacheRead.value * 100) / denominator,
    partial: input.partial || cacheRead.partial,
  };
}

export interface RecentSession {
  chatId: number;
  taskId: number;
  /** Epoch ms of the chat's latest run end (or start, while it runs). */
  lastActivityMs: number;
  runs: number;
  /** Distinct known models, sorted. More than one is a mixed-model chat. */
  models: string[];
  /** True when some run's model is unknown (none reported and none requested). */
  modelUnknown: boolean;
  providers: string[];
  /** True while one of the chat's runs is still running: its totals can still grow. */
  inProgress: boolean;
  inputTokens: TokenValue;
  outputTokens: TokenValue;
  cacheReadTokens: TokenValue;
  cacheWriteTokens: TokenValue;
  cacheShare: CacheShare;
}

export interface RecentSessionsResult {
  sessions: RecentSession[];
  /** Chats with a run in range before the row limit. */
  totalChats: number;
  /** True when the registry may hold fewer runs than the range had (it is at its retention cap). */
  sampleCapped: boolean;
}

const RUN_FIELDS: Record<TokenField, "inputTokens" | "outputTokens" | "cachedInputTokens" | "cacheWriteTokens"> = {
  inputTokens: "inputTokens",
  outputTokens: "outputTokens",
  cacheReadTokens: "cachedInputTokens",
  cacheWriteTokens: "cacheWriteTokens",
};

function sumRunField(runs: readonly RunSummary[], field: TokenField, inProgress: boolean): TokenValue {
  let total = 0;
  let reported = 0;
  for (const run of runs) {
    const value = run.usage?.[RUN_FIELDS[field]];
    if (typeof value !== "number" || !Number.isFinite(value)) continue;
    total += value;
    reported += 1;
  }
  if (reported === 0) return { value: null, partial: false };
  return { value: total, partial: reported < runs.length || inProgress };
}

function parseMs(value: string | null | undefined): number | null {
  if (!value) return null;
  const ms = Date.parse(value);
  return Number.isNaN(ms) ? null : ms;
}

/**
 * Recent sessions: the runs the daemon still holds (the shared `run.list` answer) started in [since, until)
 * for the provider selection, grouped once by chat id -- the declared session grouping. A run listed twice
 * (a repeated snapshot) counts once by its id; each run carries one usage row (the daemon upserts it per run),
 * so a retry is its own run and never a second copy of another's usage. Reads ids, times, provider, model and
 * the usage numbers only; the prompt field is never read.
 */
export function recentSessions(
  runs: readonly RunSummary[] | null | undefined,
  { since, until, provider, limit = RECENT_SESSION_LIMIT }: { since: Date; until: Date; provider: string; limit?: number },
): RecentSessionsResult {
  const unique = new Map<string, RunSummary>();
  for (const run of runs ?? []) if (run && typeof run.ID === "string" && !unique.has(run.ID)) unique.set(run.ID, run);
  const finished = [...unique.values()].filter((r) => r.Status !== "running").length;
  const sampleCapped = finished >= RUN_RETENTION_CAP;

  const fromMs = since.getTime();
  const toMs = until.getTime();
  const byChat = new Map<number, RunSummary[]>();
  for (const run of unique.values()) {
    const started = parseMs(run.StartedAt);
    if (started === null || started < fromMs || started >= toMs) continue;
    if (provider !== ALL_PROVIDERS && run.Provider !== provider) continue;
    if (typeof run.ChatID !== "number" || run.ChatID <= 0) continue;
    const list = byChat.get(run.ChatID);
    if (list) list.push(run);
    else byChat.set(run.ChatID, [run]);
  }

  const sessions: RecentSession[] = [...byChat].map(([chatId, chatRuns]) => {
    const inProgress = chatRuns.some((r) => r.Status === "running");
    let lastActivityMs = 0;
    const models = new Set<string>();
    let modelUnknown = false;
    for (const run of chatRuns) {
      const at = parseMs(run.FinishedAt) ?? parseMs(run.StartedAt) ?? 0;
      if (at > lastActivityMs) lastActivityMs = at;
      const model = run.usage?.model || run.Model || "";
      if (model) models.add(model);
      else modelUnknown = true;
    }
    const inputTokens = sumRunField(chatRuns, "inputTokens", inProgress);
    const outputTokens = sumRunField(chatRuns, "outputTokens", inProgress);
    const cacheReadTokens = sumRunField(chatRuns, "cacheReadTokens", inProgress);
    const cacheWriteTokens = sumRunField(chatRuns, "cacheWriteTokens", inProgress);
    const newest = chatRuns.reduce((a, b) => ((parseMs(b.StartedAt) ?? 0) > (parseMs(a.StartedAt) ?? 0) ? b : a));
    return {
      chatId,
      taskId: newest.TaskID,
      lastActivityMs,
      runs: chatRuns.length,
      models: [...models].sort(),
      modelUnknown,
      providers: [...new Set(chatRuns.map((r) => r.Provider))].sort(),
      inProgress,
      inputTokens,
      outputTokens,
      cacheReadTokens,
      cacheWriteTokens,
      cacheShare: cacheShare(inputTokens, cacheReadTokens, cacheWriteTokens),
    };
  });
  sessions.sort((a, b) => b.lastActivityMs - a.lastActivityMs || b.chatId - a.chatId);
  return { sessions: sessions.slice(0, limit), totalChats: sessions.length, sampleCapped };
}

/** The distinct providers of runs started in [since, until), for the provider navigation. */
export function providersInRuns(runs: readonly RunSummary[] | null | undefined, since: Date, until: Date): string[] {
  const ids = new Set<string>();
  for (const run of runs ?? []) {
    const started = parseMs(run?.StartedAt);
    if (started === null || started < since.getTime() || started >= until.getTime()) continue;
    if (run.Provider) ids.add(run.Provider);
  }
  return [...ids].sort();
}

/** "Mixed models (2)", the one model, or "Unknown model"; a known model beside an unknown one is still mixed. */
export function modelLabel(session: Pick<RecentSession, "models" | "modelUnknown">): { text: string; mixed: boolean; title?: string } {
  const count = session.models.length + (session.modelUnknown ? 1 : 0);
  if (count > 1) {
    const names = [...session.models, ...(session.modelUnknown ? ["unknown"] : [])];
    return { text: `Mixed models (${count})`, mixed: true, title: names.join(", ") };
  }
  if (session.models.length === 1) return { text: session.models[0], mixed: false };
  return { text: "Unknown model", mixed: false };
}

/** "62%", "<1%" for a small non-zero share, "Unavailable" otherwise; partial shares say so. */
export function formatCacheShare(share: CacheShare): { text: string; title: string } {
  if (share.kind === "unavailable") {
    return {
      text: "Unavailable",
      title: share.reason === "zero" ? "No prompt tokens were recorded, so there is no share to show" : "Input or cache reads were not reported",
    };
  }
  const rounded = Math.round(share.percent);
  const text = share.percent > 0 && rounded === 0 ? "<1%" : `${rounded}%`;
  return {
    text: share.partial ? `${text} (partial)` : text,
    title: "Cache reads ÷ (input + cache reads + cache writes)" + (share.partial ? "; some runs did not report every count" : ""),
  };
}
