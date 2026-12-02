// api.ts is the typed façade over RelayConnection the screens use: plain
// async functions + minimal wire-shaped types, kept out of the components
// so they can be unit-tested against a fake connection (the same fake-
// transport discipline Milestone 1's crypto tests used). Milestone 3's
// startRun joins it for Item 1's follow-up-prompt send.
//
// Field names match the daemon's JSON exactly: internal/store's structs
// carry no json tags, so Go field names are the wire keys verbatim (see
// store/types.go), and internal/runs.RunStatus likewise.

import type { QuestionAnswer } from './questionAnswer';
import { RelayConnection } from './relay/RelayConnection';

export interface Workspace {
  vcs?: 'git' | 'none';
  ID: number;
  Path: string;
  Title: string;
  CreatedAt: string;
  UpdatedAt: string;
}

export interface Space {
  ID: number;
  WorkspaceID: number;
  Title: string;
  CreatedAt: string;
  UpdatedAt: string;
}

export interface Task {
  inPlace?: boolean;
  ID: number;
  WorkspaceID: number;
  SpaceID: number | null;
  Title: string;
  Status: string;
  CreatedAt: string;
  UpdatedAt: string;
}

export interface RunSummary {
  ID: string;
  TaskID: number;
  Provider: string;
  Prompt: string;
  Status: 'running' | 'done' | 'error' | 'stopped' | 'interrupted';
  StartedAt: string;
  FinishedAt: string | null;
  /** The run's chat; run.list sends it. */
  ChatID?: number;
  /** Why the run stopped (e.g. max_tokens); derived by the daemon. */
  StopReason?: string;
  /** The daemon's derived disposition (ADR-0027 D13): "needs-continue" when the run ended done at a turn/token/budget cap. */
  Disposition?: string;
  /** The raw error text of a failed run ("<cause> (<transport chain>)"); show it through describeRunError. */
  Err?: string;
  /** ADR-0041: "rate_limited" when the run failed on a provider quota (Status stays "error"); absent/empty otherwise. */
  FailureKind?: string;
  /** The quota window that was hit ("5h", "weekly", ...); absent/empty when unknown. */
  FailureWindow?: string;
  /** When the limit lifts (RFC 3339 UTC); null/absent when unknown. */
  FailureResetAt?: string | null;
  /** True when the daemon assumed the reset's time zone, so the clock is approximate (shown as ≈); absent/false = stated. */
  FailureResetInferred?: boolean;
  /** The zone the reset's text was read in: "UTC+8", an IANA name or "daemon-local:<zone>"; absent = no note. */
  FailureResetZone?: string;
  /**
   * The daemon's next step for the failure (runs.RunStatus.FailureAction; the
   * outer key is the Go field name, the action's own keys are camelCase).
   * `summary` is the daemon's one plain sentence for the kind (R3a AC4);
   * absent on an older daemon.
   */
  FailureAction?: { kind: string; target?: string; label: string; summary?: string };
  /** ADR-0041: the id of the run this run continues (a failover successor); absent/empty otherwise. */
  FailoverOf?: string;
  /** The profile the run used; absent on older daemons. */
  ProfileID?: number;
  /** ADR-0038: metadata of the prompt's attachments (never the bytes); lowercase wire name. */
  attachments?: AttachmentMeta[];
}

/** One attachment of a run.start request, as the daemon takes it (data is base64). */
export interface AttachmentPayload {
  kind: 'image' | 'file';
  name: string;
  mimeType: string;
  data: string;
}

/** Metadata run.list carries for a sent prompt's attachments. */
export interface AttachmentMeta {
  id: string;
  kind: 'image' | 'file' | 'file_ref' | 'pr' | 'issue';
  name?: string;
  mimeType?: string;
  size?: number;
  width?: number;
  height?: number;
  path?: string;
  /** pr/issue kinds: the forge number and title. */
  number?: number;
  title?: string;
}

/** daemon.info's attachment limits and accepted kinds (absent on an older daemon). */
export interface AttachmentsInfo {
  maxCount: number;
  maxImageBytes: number;
  maxFileBytes: number;
  maxTotalBytes: number;
  maxMessageBytes: number;
  images: string[];
  kinds?: string[];
}

/** daemon.info: only the attachment limits are read here. */
export async function fetchDaemonInfo(conn: RelayConnection): Promise<{ attachments?: AttachmentsInfo }> {
  return (await conn.call('daemon.info')) as { attachments?: AttachmentsInfo };
}

/** run.attachment: one attachment's bytes (base64), fetched lazily for a timeline thumbnail. */
export async function fetchRunAttachment(
  conn: RelayConnection,
  runId: string,
  id: string,
): Promise<{ name: string; mimeType: string; size: number; data: string }> {
  return (await conn.call('run.attachment', { runId, id })) as { name: string; mimeType: string; size: number; data: string };
}

/** workspace.list: every workspace this daemon tracks. */
export async function listWorkspaces(conn: RelayConnection): Promise<Workspace[]> {
  return (await conn.call('workspace.list')) as Workspace[];
}

/** task.get: the daemon takes the task id as `id`. */
export async function getTask(conn: RelayConnection, taskId: number): Promise<Task> {
  return (await conn.call('task.get', { id: taskId })) as Task;
}

/** The spaces and tasks of one workspace, in one call each. */
export async function fetchOverview(
  conn: RelayConnection,
  workspaceId: number,
): Promise<{ spaces: Space[]; tasks: Task[] }> {
  const [spaces, tasks] = await Promise.all([
    conn.call('space.list', { workspaceId }) as Promise<Space[]>,
    conn.call('task.list', { workspaceId }) as Promise<Task[]>,
  ]);
  return { spaces, tasks };
}

/** run.list, filtered to one task; most recent first (the daemon's own ordering). */
export async function listRunsForTask(conn: RelayConnection, taskId: number, chatId?: number): Promise<RunSummary[]> {
  // With a chat the daemon filters (run.list {taskId, chatId}); a task has more than one chat, so "latest" is per chat.
  const all = (await conn.call('run.list', chatId === undefined ? undefined : { taskId, chatId })) as RunSummary[];
  return all.filter((r) => r.TaskID === taskId && (chatId === undefined || r.ChatID === chatId));
}

/**
 * run.start (Milestone 3 Item 1): start a run without implicitly
 * attaching -- unlike task.prompt, whose request-scoped cancellation
 * would stop the run. Caller follows up with its own run.attach, the
 * same detach-not-stop path the screen already uses for viewing a run.
 */
export async function startRun(
  conn: RelayConnection,
  taskId: number,
  provider: string,
  prompt: string,
  attachments?: AttachmentPayload[],
): Promise<string> {
  const params: Record<string, unknown> = { taskId, provider, prompt };
  if (attachments && attachments.length > 0) params.attachments = attachments;
  const result = (await conn.call('run.start', params)) as { runId: string };
  return result.runId;
}

/**
 * run.respondPermission (Milestone 3 Item 2): resolve runId's pending
 * permission request requestId with optionId, from this connection --
 * whatever connection answers first wins server-side. A deny may carry a
 * reason (denyReasonParam's cleaned text); without one the params are
 * exactly the old three keys.
 */
export async function respondPermission(
  conn: RelayConnection,
  runId: string,
  requestId: string,
  optionId: string,
  reason?: string,
): Promise<void> {
  const params: Record<string, unknown> = { runId, requestId, optionId };
  if (reason !== undefined) params.reason = reason;
  await conn.call('run.respondPermission', params);
}

/**
 * run.answerQuestion (ADR-0055): answer runId's pending agent question requestId, or decline it with an optional note.
 * Human-only on the daemon (no MCP tool reaches it); a rejected call leaves the question pending.
 */
export async function answerQuestion(conn: RelayConnection, runId: string, requestId: string, answer: QuestionAnswer): Promise<void> {
  const params: Record<string, unknown> = { runId, requestId, action: answer.action };
  if (answer.answers) params.answers = answer.answers;
  if (answer.note !== undefined) params.note = answer.note;
  await conn.call('run.answerQuestion', params);
}

/** One revealed heredoc body (wsapi heredoc_reveal.go's heredocRevealResult): already redacted, capped at 64 KiB. */
export interface HeredocReveal {
  index: number;
  bytes: number;
  text: string;
  redacted: boolean;
  truncated: boolean;
}

/** permission.revealHeredoc: one body of a PENDING permission, redacted server-side. */
export async function revealPermissionHeredoc(conn: RelayConnection, permissionId: string, index: number): Promise<HeredocReveal> {
  return (await conn.call('permission.revealHeredoc', { permissionId, index })) as HeredocReveal;
}

/** run.revealToolHeredoc: one body of any tool call (live run or the persisted log), redacted server-side. */
export async function revealToolHeredoc(conn: RelayConnection, runId: string, toolCallId: string, index: number): Promise<HeredocReveal> {
  return (await conn.call('run.revealToolHeredoc', { runId, toolCallId, index })) as HeredocReveal;
}

/** The daemon-side per-chat prompt queue (ADR-0021 §9): one pending item, wire shape as the Go field names. */
export interface ChatQueueItem {
  ID: number;
  ChatID: number;
  Prompt: string;
  RunConfig: string;
  Source: string;
  FromTaskID: number | null;
  FromChatID: number | null;
  Priority: number;
  Status: 'queued' | 'delivered' | 'cancelled';
  RunID: string | null;
  CancelReason: string;
  CancelKind: string;
  /** A human-only hold (ADR-0041): the daemon delivers the item no earlier than this (RFC 3339); null/absent when not held. */
  NotBefore?: string | null;
  CreatedAt: string;
  UpdatedAt: string;
}

/** ADR-0021 §2's busy-chat delivery mode for run.start. */
export type WhenBusy = 'queue' | 'interrupt' | 'steer';

/** run.start's outcomes with whenBusy set: the run started, the text was steered into the live turn, or the prompt was parked in the chat's queue. */
export type RunStartResult =
  | { kind: 'started'; runId: string }
  | { kind: 'steered'; runId: string; steerId: string }
  | { kind: 'queued'; queueItemId: number; steerFallback?: string; steerFallbackReason?: string; steerId?: string };

/** run.start with whenBusy. A steered result has both steered and runId: check steered before treating runId as a new run. */
export async function startRunWhenBusy(
  conn: RelayConnection,
  p: { taskId: number; chatId?: number; provider: string; prompt: string; whenBusy: WhenBusy; model?: string; permissionMode?: string; thinkingLevel?: string; attachments?: AttachmentPayload[] },
): Promise<RunStartResult> {
  const params: Record<string, unknown> = { taskId: p.taskId, provider: p.provider, prompt: p.prompt, whenBusy: p.whenBusy };
  if (p.chatId !== undefined) params.chatId = p.chatId;
  if (p.model) params.model = p.model;
  if (p.permissionMode) params.permissionMode = p.permissionMode;
  if (p.thinkingLevel) params.thinkingLevel = p.thinkingLevel;
  if (p.attachments && p.attachments.length > 0) params.attachments = p.attachments;
  const result = (await conn.call('run.start', params)) as {
    runId?: string;
    queued?: boolean;
    queueItemId?: number;
    steered?: boolean;
    steerId?: string;
    steerFallback?: string;
    steerFallbackReason?: string;
  };
  if (result.steered && result.runId) return { kind: 'steered', runId: result.runId, steerId: result.steerId ?? '' };
  if (result.queued) {
    return {
      kind: 'queued',
      queueItemId: result.queueItemId!,
      ...(result.steerFallback ? { steerFallback: result.steerFallback } : {}),
      ...(result.steerFallbackReason ? { steerFallbackReason: result.steerFallbackReason } : {}),
      ...(result.steerId ? { steerId: result.steerId } : {}),
    };
  }
  return { kind: 'started', runId: result.runId! };
}

/** The task's default chat (internal/workspace's DefaultChat): chat.list's first entry. */
export async function defaultChatId(conn: RelayConnection, taskId: number): Promise<number> {
  const chats = (await conn.call('chat.list', { taskId, includeArchived: true })) as Array<{ ID: number }>;
  if (chats.length === 0) throw new Error('task has no chat');
  return chats[0].ID;
}

/** chat.list/chat.get's additive `fork` field (ADR-0057 PR1 AC8): where a forked chat came from. */
export interface ChatForkInfo {
  parentChatId: number;
  forkedAtRunId: string;
  kind: string;
  mode: 'native' | 'seeded';
  lossy: boolean;
}

/** One chat of a task, wire field names verbatim (chat.list's entries). */
export interface ChatInfo {
  ID: number;
  TaskID: number;
  Title: string;
  ArchivedAt: string | null;
  /** Present only for a forked chat; absent for every other. */
  fork?: ChatForkInfo;
}

/** chat.list with archived included (the banner's "another chat" needs the parent even when archived). */
export async function listChats(conn: RelayConnection, taskId: number): Promise<ChatInfo[]> {
  return (await conn.call('chat.list', { taskId, includeArchived: true })) as ChatInfo[];
}

/** chat.fork: fork chatId at runId (a finished turn); native branches the agent session, seeded starts fresh with a summary seed. */
export async function forkChat(conn: RelayConnection, chatId: number, runId: string, mode: 'native' | 'seeded'): Promise<ChatInfo> {
  return (await conn.call('chat.fork', { chatId, atRunId: runId, mode })) as ChatInfo;
}

/** One path in a turn.undo result. The daemon never includes file contents. */
export interface TurnUndoPath {
  path: string;
  action?: string;
  reason?: string;
}

/** turn.undo's result: restored, dry_run, or refused. */
export interface TurnUndoResult {
  outcome: string;
  reason?: string;
  dryRun?: boolean;
  partial?: boolean;
  paths?: TurnUndoPath[];
}

/** turn.undo: restore the files one turn changed. Humans only. A dry run writes nothing. */
export async function turnUndo(
  conn: RelayConnection,
  runId: string,
  opts?: { dryRun?: boolean; confirmShared?: boolean },
): Promise<TurnUndoResult> {
  return (await conn.call('turn.undo', {
    runId,
    dryRun: opts?.dryRun === true,
    confirmShared: opts?.confirmShared === true,
  })) as TurnUndoResult;
}

/** chat.forkSeed: the seed a seeded fork was given; "" for any other chat. */
export async function forkSeed(conn: RelayConnection, chatId: number): Promise<string> {
  const result = (await conn.call('chat.forkSeed', { chatId })) as { seed?: string };
  return result.seed ?? '';
}

/** chat.queueList: the chat's queue snapshot (queued, delivered, cancelled). */
export async function listChatQueue(conn: RelayConnection, chatId: number): Promise<ChatQueueItem[]> {
  const result = (await conn.call('chat.queueList', { chatId })) as { items?: ChatQueueItem[] };
  return result.items ?? [];
}

/** chat.queueCancel: cancel one queued item. */
export async function cancelQueuedPrompt(conn: RelayConnection, itemId: number): Promise<void> {
  await conn.call('chat.queueCancel', { itemId });
}

/**
 * run.stop (mobile Stop control): stop the run runId from this -- or any
 * -- connection; the daemon (internal/wsapi handleRunStop) treats stopping
 * an already-finished run as success, so the wrapper never errors for that.
 */
export async function stopRun(conn: RelayConnection, runId: string): Promise<void> {
  await conn.call('run.stop', { runId });
}

// --- Create-a-task-from-the-phone (M6) additions; existing functions above
// are unchanged. The wire shapes follow internal/wsapi handleTaskCreate /
// handleRunStart / handleProviderList and internal/taskrunner ProviderInfo.

export interface ModeInfo {
  id: string;
  label: string;
  description?: string;
  autoApproves?: boolean;
  /** Set when the catalog lists the mode but a caller may not start it (#1061 AC16). */
  disabled?: boolean;
  disabledReason?: string;
}

export interface ModelInfo {
  id: string;
  label: string;
  description?: string;
  default?: boolean;
  /** Reasoning efforts this model lists. Codex: the thinkingLevel ids. Claude: the effort ids beside off/standard/extended (#1061 AC12); absent = thinking words only. */
  efforts?: { id: string; description?: string }[];
  defaultEffort?: string;
}

/** The picker gate (see web lib/types.ts ProviderGate): a client renders an unknown reason as its action label. */
export interface ProviderGate {
  reason: string;
  until?: string;
  action?: { kind: string; target?: string; label: string; models?: string[] };
  accountId?: number;
  advisory?: boolean;
}

export interface ProviderInfo {
  /** A string, not a closed set: the four built-ins plus every providers.custom entry (ADR-0042). */
  id: string;
  label?: string;
  /** Plugin ownership and read-only manifest slot metadata (AD21). */
  plugin?: string;
  pluginState?: 'disabled' | 'global_off';
  inactive?: boolean;
  secretSlots?: { name: string; label?: string; required?: boolean }[];
  /** Which runner executes it; an instance (`extends`) runs through its base's. */
  runner?: 'claude-native' | 'codex-native' | 'acp';
  /** Instances only: the built-in this one is a second login of. */
  extends?: string;
  /** True for a providers.custom entry (an instance or an ACP provider). */
  custom?: boolean;
  modes?: ModeInfo[];
  defaultMode?: string;
  models?: ModelInfo[];
  modelsDiscovered?: boolean;
  /** id of the recipe an instance was made from */
  recipe?: string;
  vendor?: 'zai' | 'anthropic' | 'openai' | 'generic';
  /** the recipe row was never verified against a live endpoint */
  unverified?: boolean;
  thinking?: 'supported' | 'hidden';
  /** fingerprint only, never a value */
  secrets?: { name: string; env: string; set: boolean; fingerprint?: string }[];
  /** Why the provider cannot run now and the way out (daemon-computed); absent when nothing blocks it. */
  gate?: ProviderGate;
  /** True when a running turn accepts injected text (whenBusy steer). */
  supportsSteer?: boolean;
  /** Per-model gates that differ from `gate`. */
  modelGates?: Record<string, ProviderGate>;
}

/** provider.list: {providers: [...]} unwrapped. */
export async function listProviders(conn: RelayConnection): Promise<ProviderInfo[]> {
  const result = (await conn.call('provider.list', { includeInactive: true })) as { providers?: ProviderInfo[] };
  return result.providers ?? [];
}

/** provider.clearCooldown: the human's "I reset my quota" (a relay device is a human session). Resolves once cleared. */
export async function clearProviderCooldown(conn: RelayConnection, provider: string): Promise<void> {
  await conn.call('provider.clearCooldown', { provider });
}

/** Where a new task starts. HEAD is the daemon default (all three omitted); G4 (ADR-0039) adds variants. */
export type StartMode =
  | { kind: 'head' }
  | { kind: 'baseRef'; ref: string }
  | { kind: 'branch'; name: string }
  | { kind: 'pr'; number: number };

/** HEAD sends nothing; the variants map to task.create's baseRef / branch / prNumber. */
export function startModeParams(start: StartMode): { baseRef?: string; branch?: string; prNumber?: number } {
  switch (start.kind) {
    case 'head':
      return {};
    case 'baseRef':
      return { baseRef: start.ref };
    case 'branch':
      return { branch: start.name };
    case 'pr':
      return { prNumber: start.number };
  }
}

/** task.create; only the documented fields go out. */
export async function createTask(
  conn: RelayConnection,
  p: { workspaceId: number; spaceId?: number | null; title: string; start?: StartMode; vcs?: 'git' | 'none' },
): Promise<Task> {
  const params: Record<string, unknown> = { workspaceId: p.workspaceId, title: p.title, ...(p.vcs === 'none' ? {} : startModeParams(p.start ?? { kind: 'head' })) };
  if (p.spaceId !== null && p.spaceId !== undefined) params.spaceId = p.spaceId;
  return (await conn.call('task.create', params)) as Task;
}

/**
 * run.start for a task's first prompt. ADR-0024 §2: while the workspace's
 * setup script runs the task is busy and unset whenBusy errors naming the
 * setup, so the first prompt always goes with whenBusy 'queue' -- it starts
 * at once, or is parked in the daemon queue until setup ends (both fine).
 */
export function startFirstRun(
  conn: RelayConnection,
  p: { taskId: number; provider: string; prompt: string; model?: string; permissionMode?: string; thinkingLevel?: string },
): Promise<RunStartResult> {
  return startRunWhenBusy(conn, { ...p, whenBusy: 'queue' });
}

/** One usage rollup of a task.tree node; null means unknown, never 0 (ADR-0020). */
export interface TaskTreeUsage {
  runs: number;
  inputTokens: number | null;
  outputTokens: number | null;
  cacheReadTokens: number | null;
  cacheWriteTokens: number | null;
  reasoningTokens: number | null;
  costUsd: number | null;
}

/** One entry of the task.tree flat pre-order list (internal/tasktree Node). */
export interface TaskTreeNode {
  id: number;
  parentId: number | null;
  workspaceId: number;
  title: string;
  depth: number;
  taskStatus: string;
  tier: 'supervisor' | 'leader' | 'coder' | null;
  childCount: number;
  /** F4: a node owned by another host; id is negative and never a real task. */
  host?: string;
  hostId?: string;
  remote?: boolean;
  globalId?: string;
  /** ADR-0041 A5 tree budget, on a ROOT node only; omitted for an unbudgeted tree. */
  budgetUsd?: number | null;
  budgetSpentUsd?: number | null;
  budgetPartial?: boolean;
  budgetUnknownRuns?: number;
  overBudget?: boolean;
  /** Stalled-tree alert: both present only while this seat's tree is idle past the threshold (RFC 3339 UTC). */
  stalled?: boolean;
  stalledSince?: string;
  run: {
    state: string;
    runningRunIds: string[];
    pendingPermissions: number;
    disposition?: string;
    failureKind?: string;
    window?: string;
    resetAt?: string;
    resetInferred?: boolean;
  };
  counts: { running: number; waitingPermission: number; failed: number; done: number; idle: number };
  usage: { own: TaskTreeUsage; subtree: TaskTreeUsage; archivedDescendants: number };
}

export interface TaskTreeResult {
  nodes: TaskTreeNode[];
  truncated: boolean;
}

/** task.tree for a task: it and its live descendants, depth-first pre-order. */
export async function fetchTaskTree(conn: RelayConnection, taskId: number): Promise<TaskTreeResult> {
  const result = (await conn.call('task.tree', { taskId })) as Partial<TaskTreeResult> | null;
  return { nodes: result?.nodes ?? [], truncated: result?.truncated === true };
}
