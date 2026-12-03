import type { AgentProfile, RunSummary } from "@/lib/types";
import type { TaskTreeNode, TaskTreeResult, TreeUsageTotals } from "@/lib/task-lineage";

export interface AgentMonitoringContext {
  used: number;
  limit: number;
  percent: number;
}

export type AgentMonitoringRun = Pick<
  RunSummary,
  "ID" | "TaskID" | "ChatID" | "Provider" | "Status" | "StartedAt" | "FinishedAt" | "Model" | "ProfileID" | "usage"
>;

export interface AgentTaskRow {
  kind: "task";
  key: string;
  node: TaskTreeNode;
  run: AgentMonitoringRun | null;
  profileName: string | null;
  model: string | null;
  elapsedMs: number | null;
  context: AgentMonitoringContext | null;
  progress: null;
  ownUsage: TreeUsageTotals;
  subtreeUsage: TreeUsageTotals;
  cachedShare: number | null;
  cachedShareScope: "run" | null;
}

export interface ProviderSubagentRow {
  kind: "provider-subagent";
  key: string;
  runId: string;
  parentToolUseId: string;
  // No fake live producer: reserved identity only.
}

export interface BackgroundWorkRow {
  kind: "background-work";
  key: string;
  // No live producer: reserved identity only.
}

export type AgentMonitoringRow = AgentTaskRow | ProviderSubagentRow | BackgroundWorkRow;

export interface AgentMonitoringResult {
  rows: AgentTaskRow[];
  truncated: boolean;
  ownerReport: null;
  backgroundWork: readonly BackgroundWorkRow[];
}

export interface BuildAgentMonitoringInput {
  tree: TaskTreeResult;
  runs: readonly RunSummary[];
  profiles: readonly AgentProfile[];
  now: number;
}

type RunStateLike = { state?: unknown; runningRunIds?: unknown };

function isRemoteNode(node: TaskTreeNode): boolean {
  return node.remote === true || node.id < 0;
}

function rowKey(node: TaskTreeNode): string {
  if (isRemoteNode(node)) {
    const gid = typeof node.globalId === "string" && node.globalId.length > 0 ? node.globalId : `remote:${node.id}`;
    return `task:${gid}`;
  }
  return `task:${node.id}`;
}

function parseTime(value: string | null | undefined): number | null {
  if (typeof value !== "string" || value.length === 0) return null;
  const ms = Date.parse(value);
  return Number.isFinite(ms) ? ms : null;
}

function isActiveReferencedRun(node: TaskTreeNode, run: RunSummary): boolean {
  const ids = Array.isArray((node.run as RunStateLike).runningRunIds)
    ? ((node.run as RunStateLike).runningRunIds as unknown[])
    : [];
  if (!ids.includes(run.ID)) return false;
  return run.Status === "running";
}

function compareRuns(a: RunSummary, b: RunSummary, node: TaskTreeNode): number {
  const aActive = isActiveReferencedRun(node, a);
  const bActive = isActiveReferencedRun(node, b);
  if (aActive !== bActive) return aActive ? -1 : 1;

  const aStart = parseTime(a.StartedAt);
  const bStart = parseTime(b.StartedAt);
  if (aStart !== null && bStart !== null && aStart !== bStart) return bStart - aStart;
  if (aStart !== null && bStart === null) return -1;
  if (aStart === null && bStart !== null) return 1;

  const aFinished = parseTime(a.FinishedAt);
  const bFinished = parseTime(b.FinishedAt);
  if (aFinished !== null && bFinished !== null && aFinished !== bFinished) return bFinished - aFinished;
  if (aFinished !== null && bFinished === null) return -1;
  if (aFinished === null && bFinished !== null) return 1;

  return a.ID.localeCompare(b.ID);
}

function pickRun(node: TaskTreeNode, runs: readonly RunSummary[]): RunSummary | null {
  if (isRemoteNode(node)) return null;
  const candidates = runs.filter((r) => r.TaskID === node.id);
  if (candidates.length === 0) return null;
  const sorted = [...candidates].sort((a, b) => compareRuns(a, b, node));
  return sorted[0] ?? null;
}

function sanitizeRun(run: RunSummary | null): AgentMonitoringRun | null {
  if (!run) return null;
  return {
    ID: run.ID,
    TaskID: run.TaskID,
    ChatID: run.ChatID,
    Provider: run.Provider,
    Status: run.Status,
    StartedAt: run.StartedAt,
    FinishedAt: run.FinishedAt,
    Model: run.Model,
    ProfileID: run.ProfileID,
    usage: run.usage,
  };
}

function resolveProfileName(run: RunSummary | null, profiles: readonly AgentProfile[]): string | null {
  const id = run?.ProfileID;
  if (typeof id !== "number" || !Number.isFinite(id) || id <= 0) return null;
  const profile = profiles.find((p) => p.ID === id);
  return typeof profile?.Name === "string" && profile.Name.length > 0 ? profile.Name : null;
}

function resolveModel(run: RunSummary | null): string | null {
  const reported = run?.usage?.model;
  if (typeof reported === "string" && reported.length > 0) return reported;
  const requested = run?.Model;
  return typeof requested === "string" && requested.length > 0 ? requested : null;
}

function computeElapsedMs(run: RunSummary | null, now: number): number | null {
  if (!run) return null;
  const started = parseTime(run.StartedAt);
  if (started === null) return null;
  if (run.Status === "running") {
    const elapsed = now - started;
    return Number.isFinite(elapsed) && elapsed >= 0 ? elapsed : null;
  }
  // Ended runs: duration is known only from FinishedAt. Never fabricate a growing timer.
  const finished = parseTime(run.FinishedAt);
  if (finished === null) return null;
  const elapsed = finished - started;
  return Number.isFinite(elapsed) && elapsed >= 0 ? elapsed : null;
}

function computeContext(run: RunSummary | null): AgentMonitoringContext | null {
  const usage = run?.usage;
  const used = usage?.contextUsed;
  const limit = usage?.contextSize;
  if (typeof used !== "number" || !Number.isFinite(used) || used < 0) return null;
  if (typeof limit !== "number" || !Number.isFinite(limit) || limit <= 0) return null;
  const rawPercent = (used / limit) * 100;
  const percent = Math.max(0, Math.min(100, rawPercent));
  return { used, limit, percent };
}

function validNonNegative(n: unknown): n is number {
  return typeof n === "number" && Number.isFinite(n) && n >= 0;
}

function computeCachedShare(run: RunSummary | null): { cachedShare: number | null; cachedShareScope: "run" | null } {
  const usage = run?.usage;
  if (!usage) return { cachedShare: null, cachedShareScope: null };
  const source = usage.source;
  const input = usage.inputTokens;
  const cached = usage.cachedInputTokens;
  const cacheWrite = usage.cacheWriteTokens;

  if (source === "codex_token_usage") {
    // Codex diffed totals keep input as total input including cached.
    if (!validNonNegative(input) || !validNonNegative(cached)) return { cachedShare: null, cachedShareScope: null };
    if (input <= 0 || cached > input) return { cachedShare: null, cachedShareScope: null };
    return { cachedShare: cached / input, cachedShareScope: "run" };
  }

  if (source === "claude_result" || source === "grok_result") {
    // Claude/Grok input excludes cached; cacheWrite is separate. All three required.
    if (!validNonNegative(input) || !validNonNegative(cached) || !validNonNegative(cacheWrite)) {
      return { cachedShare: null, cachedShareScope: null };
    }
    const denom = input + cached + cacheWrite;
    if (denom <= 0) return { cachedShare: null, cachedShareScope: null };
    return { cachedShare: cached / denom, cachedShareScope: "run" };
  }

  // acp_* / unknown sources: no safe aggregate/provenance semantics.
  return { cachedShare: null, cachedShareScope: null };
}

export function buildAgentMonitoring(input: BuildAgentMonitoringInput): AgentMonitoringResult {
  const { tree, runs, profiles, now } = input;
  const rows: AgentTaskRow[] = tree.nodes.map((node) => {
    const selectedRun = pickRun(node, runs);
    const ownUsage = node.usage.own;
    const subtreeUsage = node.usage.subtree;
    const { cachedShare, cachedShareScope } = computeCachedShare(selectedRun);
    return {
      kind: "task",
      key: rowKey(node),
      node,
      run: sanitizeRun(selectedRun),
      profileName: resolveProfileName(selectedRun, profiles),
      model: resolveModel(selectedRun),
      elapsedMs: computeElapsedMs(selectedRun, now),
      context: computeContext(selectedRun),
      progress: null,
      ownUsage,
      subtreeUsage,
      cachedShare,
      cachedShareScope,
    };
  });

  return {
    rows,
    truncated: tree.truncated,
    ownerReport: null,
    backgroundWork: [],
  };
}
