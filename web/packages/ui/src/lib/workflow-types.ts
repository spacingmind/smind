/**
 * The `workflow.*` RPC shapes (issue #1294, docs/orchestration.md "Resumable workflows"). A workflow is a
 * Human-written linear pipeline saved per workspace; a run snapshots its definition and runs each step as a chat on
 * the run's one task. Every call is Human-only.
 */

/** A saved workflow (`workflow.list`): `definition` is the stored JSON, `steps` its step count. */
export interface WorkflowView {
  id: number;
  workspaceId: number;
  name: string;
  definition: string;
  steps: number;
  createdAt: string;
  updatedAt: string;
}

export type WorkflowRunStatus = "running" | "done" | "failed" | "stopped";

/** One run (`workflow.runs`). `currentStep` is the 0-based index of the step the run is on or stopped at. */
export interface WorkflowRun {
  id: number;
  workflowId?: number;
  workspaceId: number;
  name: string;
  definition: string;
  input: string;
  status: WorkflowRunStatus | string;
  currentStep: number;
  taskId: number;
  origin: string;
  automationAuditId?: number;
  error?: string;
  startedAt: string;
  endedAt?: string;
}

/** One attempt at one step (`workflow.run`). */
export interface WorkflowStepAttempt {
  id: number;
  runId: number;
  stepIndex: number;
  stepId: string;
  attempt: number;
  status: string;
  chatId: number;
  agentRunId: string;
  summary?: string;
  note?: string;
  startedAt: string;
  endedAt?: string;
}

/** `workflow.run` / `start` / `retry` / `stop`: the run with every step attempt. */
export interface WorkflowRunView {
  run: WorkflowRun;
  steps: WorkflowStepAttempt[];
}

/** How many runs the page lists (the RPC's default). */
export const WORKFLOW_RUNS_LIMIT = 50;

/** The step ids of a definition snapshot, in order; empty when the JSON can't be read. */
export function workflowStepIds(definition: string): string[] {
  try {
    const parsed = JSON.parse(definition) as { steps?: { id?: unknown }[] } | null;
    return (parsed?.steps ?? []).map((s, i) => (typeof s?.id === "string" && s.id !== "" ? s.id : `step ${i + 1}`));
  } catch {
    return [];
  }
}

/** "Step 2 of 3 (check)", or "" when the snapshot has no steps. */
export function workflowStepLabel(run: Pick<WorkflowRun, "definition" | "currentStep">): string {
  const ids = workflowStepIds(run.definition);
  if (ids.length === 0) return "";
  const index = Math.min(Math.max(run.currentStep, 0), ids.length - 1);
  return `Step ${index + 1} of ${ids.length} (${ids[index]})`;
}

/** A run that `workflow.retry` takes: one that failed or was stopped. */
export function workflowRunRetryable(status: string): boolean {
  return status === "failed" || status === "stopped";
}
