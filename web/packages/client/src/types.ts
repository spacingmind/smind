export interface CallOptions {
  /**
   * Aborts this request by sending `task.cancel` for its request ID without
   * closing the underlying WebSocket connection.
   */
  signal?: AbortSignal;
}

/** Wire shape of `internal/store.WorkspacePolicy`. */
export interface WorkspacePolicy {
  dataClass: string;
  allowProfiles: number[];
  denyProfiles: number[];
  allowProviders: string[];
  denyProviders: string[];
  allowModels: string[];
  denyModels: string[];
  defaultProfileId?: number;
  defaultModel: string;
}

/** Wire shape of `internal/store.Workspace` (returned by `workspace.list`). */
export interface Workspace {
  ID: number;
  Path: string;
  Title: string;
  RoutingPolicy: string;
  vcs: string;
  HasSetupScript: boolean;
  HasTeardownScript: boolean;
  CreatedAt: string;
  UpdatedAt: string;
  DefaultBase: string;
  policy: WorkspacePolicy;
  createdByClient?: string;
}

export interface TaskCreateParams {
  workspaceId: number;
  title: string;
  spaceId?: number;
  parentTaskId?: number;
  baseRef?: string;
  branch?: string;
  prNumber?: number;
  worktree?: string;
  profileId?: number;
  profile?: string;
  seatClass?: string;
  budgetUsd?: number;
  size?: number;
  sshTarget?: string;
  sshClaude?: string;
}

export interface TaskListParams {
  workspaceId: number;
  parentTaskId?: number;
  archived?: boolean;
  withLatestRun?: boolean;
  withRelations?: boolean;
  issueNumber?: number;
}

export interface TaskArchiveParams {
  id: number;
  deleteBranch?: boolean;
  force?: boolean;
}

/**
 * Wire shape of `internal/store.Task` plus `internal/wsapi.taskView` additive
 * fields (returned by `task.create`, `task.list`, `task.archive`).
 */
export interface Task {
  ID: number;
  WorkspaceID: number;
  SpaceID: number | null;
  ParentTaskID: number | null;
  Title: string;
  Status: string;
  WorktreePath: string | null;
  Branch: string | null;
  inPlace: boolean;
  worktreeMode?: string;
  CreatedAt: string;
  UpdatedAt: string;
  ArchivedAt: string | null;
  SetupStatus: string;
  SetupError: string;
  SetupLog: string;
  Port: number | null;
  Kind: string;
  BaseRef: string;
  BaseSha: string;
  BranchOwned: boolean;
  PRForge: string;
  PRRepo: string;
  PRNumber: number;
  PRURL: string;
  PRHeadRef: string;
  UntrustedSource: boolean;
  BranchDeletedAt: string | null;
  budgetUsd?: number;
  size?: number;
  budgetSpentUsd?: number;
  budgetPartial?: boolean;
  budgetUnknownRuns?: number;
  overBudget?: boolean;
  latestRunProfileId?: number;
  latestRunProfileName?: string | null;
  automationId?: number;
  automationName?: string;
  headroom?: string;
  profileId?: number;
  profileName?: string;
  autoPickReason?: string;
  warnings?: string[];
}

export interface RunStartParams {
  taskId: number;
  chatId?: number;
  provider: string;
  prompt: string;
  permissionMode?: string;
  autoAccept?: boolean;
  thinkingLevel?: string;
  whenBusy?: "reject" | "queue" | "interrupt" | "steer";
  model?: string;
  source?: string;
  fromTaskId?: number;
  fromChatId?: number;
  notifyOnFinish?: boolean;
  profileId?: number | null;
  notBefore?: string;
  writeScope?: string[];
  switchProvider?: boolean;
}

/** Wire shape of `internal/wsapi.runStartResult`. */
export interface RunStartedResult {
  runId: string;
  model?: string;
  warnings?: string[];
  headroom?: string;
}

/** Wire shape of `internal/wsapi.runQueuedResult`. */
export interface RunQueuedResult {
  queued: true;
  queueItemId: number;
  model?: string;
  steerFallback?: string;
  steerFallbackReason?: string;
  steerId?: string;
  warnings?: string[];
  headroom?: string;
}

/** Wire shape of `internal/wsapi.runSteeredResult`. */
export interface RunSteeredResult {
  steered: true;
  runId: string;
  steerId: string;
  warnings?: string[];
  headroom?: string;
}

export type RunStartResult = RunStartedResult | RunQueuedResult | RunSteeredResult;

/** Wire shape of `internal/wsapi.taskPromptResult` (terminal result of `run.attach`). */
export interface RunWaitResult {
  runId: string;
  stopReason: string;
  disposition?: string;
}

/** One streamed event frame emitted by `run.attach`. */
export interface RunEvent {
  event: string;
  params: unknown;
}

/** Wire shape of `internal/runs.ModelSuggestParams`. */
export interface ModelSuggestParams {
  kind: "quick" | "default" | "deep";
  workspaceId?: number;
  allowFree?: boolean;
  limit?: number;
}

/** Wire shape of `internal/runs.ModelSuggestion`. */
export interface ModelSuggestion {
  provider: string;
  model: string;
  profileId?: number;
  profile?: string;
  score: number;
  free: boolean;
  remainingPct?: number;
  resetsAt?: string;
  reason: string;
}

/** Wire shape of `internal/runs.SkippedModel`. */
export interface SkippedModel {
  provider: string;
  model: string;
  reason: string;
  resetsAt?: string;
}

/** Wire shape of `internal/runs.ModelSuggestions` (returned by `model.suggest`). */
export interface ModelSuggestions {
  suggestions: ModelSuggestion[];
  skipped: SkippedModel[];
}

export interface ProviderListParams {
  includeInactive?: boolean;
}

/** Wire shape of `internal/taskrunner.ModeInfo`. */
export interface ModeInfo {
  id: string;
  label: string;
  description?: string;
  autoApproves?: boolean;
  disabled?: boolean;
  disabledReason?: string;
}

/** Wire shape of `internal/taskrunner.EffortInfo`. */
export interface EffortInfo {
  id: string;
  label?: string;
}

/** Wire shape of `internal/taskrunner.ModelInfo`. */
export interface ModelInfo {
  id: string;
  label: string;
  description?: string;
  default?: boolean;
  efforts?: EffortInfo[];
  defaultEffort?: string;
  source?: string;
}

/** Wire shape of `internal/gate.Gate`. */
export interface ProviderGate {
  reason: string;
  until?: string;
  action?: { label: string; target: string };
  accountId?: number;
  advisory?: boolean;
}

/** Wire shape of `internal/wsapi.providerListEntry` (embedding `taskrunner.ProviderInfo`). */
export interface ProviderEntry {
  id: string;
  label?: string;
  kind?: string;
  credentialKind?: string;
  accountProvider?: string;
  images?: string;
  modes?: ModeInfo[];
  defaultMode?: string;
  modesDiscovered?: boolean;
  models?: ModelInfo[];
  defaultModel?: string;
  modelsDiscovered?: boolean;
  supportsAutoAccept?: boolean;
  liveModeSwitch?: boolean;
  supportsSteer?: boolean;
  supportsInterrupt?: boolean;
  perModelThinkingOptions?: boolean;
  trainsOnData?: boolean;
  runner?: string;
  extends?: string;
  custom?: boolean;
  harness?: string;
  recipe?: string;
  endpointKind?: string;
  thinking?: string;
  notes?: string[];
  unverified?: boolean;
  vendor?: string;
  plugin?: string;
  icon?: string;
  inactive?: boolean;
  pluginState?: string;
  cooldownUntil?: string;
  gate?: ProviderGate;
  modelGates?: Record<string, ProviderGate>;
}

/** Wire shape of `internal/wsapi.providerListResult` (returned by `provider.list`). */
export interface ProviderListResult {
  providers: ProviderEntry[];
}

export interface SmindClient {
  readonly workspaces: {
    list(options?: CallOptions): Promise<Workspace[]>;
  };
  readonly tasks: {
    create(params: TaskCreateParams, options?: CallOptions): Promise<Task>;
    list(params: TaskListParams, options?: CallOptions): Promise<Task[]>;
    archive(params: TaskArchiveParams | number, options?: CallOptions): Promise<Task>;
  };
  readonly runs: {
    start(params: RunStartParams, options?: CallOptions): Promise<RunStartResult>;
    stop(runId: string, options?: CallOptions): Promise<void>;
    wait(runId: string, options?: CallOptions): Promise<RunWaitResult>;
    events(runId: string, options?: CallOptions): AsyncIterable<RunEvent>;
  };
  readonly models: {
    suggest(params: ModelSuggestParams, options?: CallOptions): Promise<ModelSuggestions>;
  };
  readonly providers: {
    list(params?: ProviderListParams, options?: CallOptions): Promise<ProviderListResult>;
  };
  call<TResult = unknown>(method: string, params?: unknown, options?: CallOptions): Promise<TResult>;
  close(): void;
}
