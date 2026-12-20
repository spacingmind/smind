import { useState, type ReactNode } from "react";

import { SettingsEmptyCard } from "@/components/settings/settings-layout";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { ConfirmDialog } from "@/components/ui/confirm-dialog";
import { FormError } from "@/components/ui/form-error";
import { Input } from "@/components/ui/input";
import { LoadingRows } from "@/components/ui/loading-rows";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { StatusBadge, type StatusBadgeStatus } from "@/components/ui/status-badge";
import { useConfirmAction } from "@/hooks/use-confirm-action";
import { useLastDefined } from "@/hooks/use-last-defined";
import { useWorkflowActions, useWorkflowList, useWorkflowRun, useWorkflowRuns } from "@/hooks/use-workflows";
import { useWorkspaceTree } from "@/hooks/use-workspace-tree";
import { formatRelativeTime } from "@/lib/relative-time";
import { formatRoute } from "@/lib/route";
import { workflowRunRetryable, workflowStepLabel, type WorkflowRun, type WorkflowStepAttempt, type WorkflowView } from "@/lib/workflow-types";

/** A run or step state as a badge: running is live, done the one success, failed a danger, anything else quiet. */
const STATE_STATUS: Record<string, StatusBadgeStatus> = {
  running: "running",
  starting: "running",
  done: "success",
  failed: "danger",
  stopped: "warning",
};

const STATE_LABEL: Record<string, string> = {
  running: "Running",
  starting: "Starting",
  done: "Done",
  failed: "Failed",
  stopped: "Stopped",
};

function messageOf(err: unknown): string {
  return err instanceof Error ? err.message : String(err);
}

function StateBadge({ state, testId }: { state: string; testId: string }) {
  return (
    <StatusBadge status={STATE_STATUS[state] ?? "neutral"} data-testid={testId} data-state={state}>
      {STATE_LABEL[state] ?? state}
    </StatusBadge>
  );
}

/** A link into the app's hash route (the page covers the shell, so it closes first). */
function RouteLink({ href, testId, closeSettings, children }: { href: string; testId: string; closeSettings?: () => void; children: ReactNode }) {
  return (
    <a
      data-testid={testId}
      href={href}
      className="text-ui-sm text-foreground underline underline-offset-2 hover:text-foreground-muted"
      onClick={(e) => {
        e.preventDefault();
        window.location.hash = href;
        closeSettings?.();
      }}
    >
      {children}
    </a>
  );
}

/**
 * The Workflows part of the Automations page (#1294): start a workspace's saved workflow with an input, and follow
 * the newest runs with their current step and every step attempt, with Retry for a failed or stopped run and Stop for
 * a running one. Workflows are still written and saved with `smind workflow save`; every call here is Human-only, so
 * a relay session sees the daemon's refusal as the row's error.
 */
export function WorkflowsSection({ closeSettings }: { closeSettings?: () => void }) {
  const runsQuery = useWorkflowRuns();
  const actions = useWorkflowActions();
  const { workspaces } = useWorkspaceTree();
  const [chosenWorkspace, setChosenWorkspace] = useState<number | null>(null);
  const workspaceId = chosenWorkspace ?? workspaces?.[0]?.ID ?? null;
  const workflows = useWorkflowList(workspaceId);
  const runs = runsQuery.data ?? null;

  const [openRun, setOpenRun] = useState<number | null>(null);
  const [busy, setBusy] = useState<string | null>(null);
  const [rowError, setRowError] = useState<{ key: string; message: string } | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [inputs, setInputs] = useState<Record<number, string>>({});

  const [stopId, setStopId] = useState<number | null>(null);
  const stopAction = useConfirmAction(stopId !== null);
  const stopTarget = useLastDefined(runs?.find((r) => r.id === stopId) ?? null);

  async function act(key: string, run: () => Promise<string>) {
    setBusy(key);
    setRowError(null);
    setNotice(null);
    try {
      setNotice(await run());
    } catch (err) {
      setRowError({ key, message: messageOf(err) });
    } finally {
      setBusy(null);
    }
  }

  function startWorkflow(wf: WorkflowView) {
    void act(`wf-${wf.id}`, async () => {
      const view = await actions.start(wf.id, inputs[wf.id] ?? "");
      setInputs((held) => ({ ...held, [wf.id]: "" }));
      setOpenRun(view.run.id);
      return `Started ${wf.name} as run #${view.run.id}.`;
    });
  }

  return (
    <section className="flex flex-col gap-3" data-testid="workflows-section" aria-labelledby="workflows-heading">
      <div className="flex flex-col gap-0.5">
        <h2 id="workflows-heading" className="text-ui-base font-medium text-foreground">
          Workflows
        </h2>
        <p className="text-ui-sm text-muted-foreground">
          A workflow runs its steps one after another on one task. Write and save one with <code>smind workflow save</code>, then start it here.
        </p>
      </div>

      {notice && <Alert variant="success" testId="workflows-notice" description={notice} />}

      <div className="flex flex-col gap-2 rounded-xl border bg-card p-3" data-testid="workflows-start">
        <div className="flex items-center gap-2">
          <span className="text-ui-sm text-muted-foreground">Workspace</span>
          <Select value={workspaceId === null ? "" : String(workspaceId)} onValueChange={(v) => setChosenWorkspace(Number(v))}>
            <SelectTrigger data-testid="workflows-workspace" aria-label="Workflows workspace" className="w-56">
              <SelectValue placeholder="Choose a workspace…" />
            </SelectTrigger>
            <SelectContent>
              {(workspaces ?? []).map((w) => (
                <SelectItem key={w.ID} value={String(w.ID)}>
                  {w.Title}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>
        {workspaceId === null ? null : workflows.isError ? (
          <FormError message={messageOf(workflows.error)} size="sm" testId="workflows-list-error" />
        ) : workflows.data === undefined ? (
          <LoadingRows />
        ) : workflows.data.length === 0 ? (
          <p className="text-ui-sm text-muted-foreground" data-testid="workflows-empty">
            No saved workflows in this workspace.
          </p>
        ) : (
          <ul className="flex flex-col gap-1" data-testid="workflows-list">
            {workflows.data.map((wf) => {
              const key = `wf-${wf.id}`;
              return (
                <li key={wf.id} data-testid={`workflow-row-${wf.id}`} className="flex flex-col gap-1 rounded-lg px-2 py-1.5 hover:bg-hover">
                  <div className="flex flex-wrap items-center gap-2">
                    <span className="min-w-0 truncate text-ui-base font-medium text-foreground">{wf.name}</span>
                    <span className="text-ui-sm text-muted-foreground">{wf.steps === 1 ? "1 step" : `${wf.steps} steps`}</span>
                    <Input
                      aria-label={`Input for ${wf.name}`}
                      data-testid={`workflow-input-${wf.id}`}
                      placeholder="Input (optional)"
                      className="ml-auto h-8 w-64"
                      autoComplete="off"
                      value={inputs[wf.id] ?? ""}
                      onChange={(e) => setInputs((held) => ({ ...held, [wf.id]: e.target.value }))}
                    />
                    <Button type="button" size="sm" data-testid={`workflow-start-${wf.id}`} disabled={busy !== null} onClick={() => startWorkflow(wf)}>
                      Start
                    </Button>
                  </div>
                  {rowError?.key === key && <FormError message={rowError.message} size="sm" testId={`workflow-error-${wf.id}`} />}
                </li>
              );
            })}
          </ul>
        )}
      </div>

      {runs === null ? (
        runsQuery.isError ? (
          <div className="flex items-center gap-2">
            <Alert variant="error" testId="workflow-runs-error" description={messageOf(runsQuery.error)} />
            <Button type="button" variant="ghost" size="sm" data-testid="workflow-runs-retry" onClick={() => void runsQuery.refetch()}>
              Retry
            </Button>
          </div>
        ) : (
          <LoadingRows />
        )
      ) : runs.length === 0 ? (
        <SettingsEmptyCard testId="workflow-runs-empty" title="No workflow runs" description="Runs show here with their current step once a workflow starts." />
      ) : (
        <ul className="flex flex-col gap-1 rounded-xl border bg-card p-3" data-testid="workflow-runs">
          {runs.map((r) => (
            <RunRow
              key={r.id}
              run={r}
              open={openRun === r.id}
              busy={busy === `run-${r.id}`}
              anyBusy={busy !== null}
              error={rowError?.key === `run-${r.id}` ? rowError.message : null}
              closeSettings={closeSettings}
              onToggle={() => setOpenRun(openRun === r.id ? null : r.id)}
              onRetry={() =>
                void act(`run-${r.id}`, async () => {
                  await actions.retry(r.id);
                  setOpenRun(r.id);
                  return `Retrying run #${r.id} from the step that stopped it.`;
                })
              }
              onStop={() => {
                stopAction.reset();
                setStopId(r.id);
              }}
            />
          ))}
        </ul>
      )}

      <ConfirmDialog
        open={stopId !== null}
        onOpenChange={(open) => {
          if (open) return;
          setStopId(null);
          stopAction.reset();
        }}
        title={`Stop ${stopTarget?.name ?? "the run"} #${stopTarget?.id ?? ""}?`}
        description="Stops the step that is running. You can retry the run later from that step."
        confirmLabel="Stop run"
        pendingLabel="Stopping…"
        pending={stopAction.pending}
        error={stopAction.error}
        testId="workflow-stop-dialog"
        onConfirm={() => {
          if (!stopTarget) return;
          const id = stopTarget.id;
          void stopAction
            .run(() => actions.stop(id))
            .then((done) => {
              if (done) setStopId(null);
            });
        }}
      />
    </section>
  );
}

function RunRow({
  run: r,
  open,
  busy,
  anyBusy,
  error,
  closeSettings,
  onToggle,
  onRetry,
  onStop,
}: {
  run: WorkflowRun;
  open: boolean;
  busy: boolean;
  anyBusy: boolean;
  error: string | null;
  closeSettings?: () => void;
  onToggle: () => void;
  onRetry: () => void;
  onStop: () => void;
}) {
  const step = workflowStepLabel(r);
  return (
    <li data-testid={`workflow-run-${r.id}`} data-state={r.status} className="flex flex-col gap-2 rounded-lg px-2 py-2 hover:bg-hover">
      <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
        <span className="min-w-0 truncate text-ui-base font-medium text-foreground">
          {r.name} #{r.id}
        </span>
        <StateBadge state={r.status} testId={`workflow-run-status-${r.id}`} />
        {step && (
          <span className="text-ui-sm text-muted-foreground" data-testid={`workflow-run-step-${r.id}`}>
            {step}
          </span>
        )}
      </div>
      <span className="text-ui-sm text-muted-foreground" data-testid={`workflow-run-times-${r.id}`}>
        Started {formatRelativeTime(r.startedAt)}
        {r.origin === "automation" ? " by an automation" : r.origin === "agent" ? " by an agent" : ""}
        {r.endedAt ? ` · ended ${formatRelativeTime(r.endedAt)}` : ""}
        {r.taskId > 0 && (
          <>
            {" · "}
            <RouteLink href={formatRoute({ workspaceId: r.workspaceId, taskId: r.taskId, tab: { kind: "files" } })} testId={`workflow-run-task-${r.id}`} closeSettings={closeSettings}>
              Task #{r.taskId}
            </RouteLink>
          </>
        )}
      </span>
      {r.error && (
        <span className="break-words text-ui-sm text-destructive" data-testid={`workflow-run-reason-${r.id}`}>
          {r.error}
        </span>
      )}
      {error && <FormError message={error} size="sm" testId={`workflow-run-error-${r.id}`} />}
      <div className="flex flex-wrap items-center gap-1">
        <Button type="button" variant="ghost" size="sm" aria-expanded={open} data-testid={`workflow-run-toggle-${r.id}`} onClick={onToggle}>
          {open ? "Hide steps" : "Steps"}
        </Button>
        {workflowRunRetryable(r.status) && (
          <Button type="button" variant="outline" size="sm" data-testid={`workflow-run-retry-${r.id}`} disabled={anyBusy} onClick={onRetry}>
            {busy ? "Retrying…" : "Retry"}
          </Button>
        )}
        {r.status === "running" && (
          <Button type="button" variant="ghost" size="sm" data-testid={`workflow-run-stop-${r.id}`} disabled={anyBusy} onClick={onStop}>
            Stop
          </Button>
        )}
      </div>
      {open && <RunSteps run={r} closeSettings={closeSettings} />}
    </li>
  );
}

/** Every attempt of every step of one run, oldest first, each linked to its chat. */
function RunSteps({ run, closeSettings }: { run: WorkflowRun; closeSettings?: () => void }) {
  const query = useWorkflowRun(run.id, true);
  if (query.isError) return <FormError message={messageOf(query.error)} size="sm" testId={`workflow-run-steps-error-${run.id}`} />;
  if (!query.data) return <LoadingRows />;
  const steps = query.data.steps;
  if (steps.length === 0) {
    return (
      <p className="text-ui-sm text-muted-foreground" data-testid={`workflow-run-steps-${run.id}`}>
        No step has started yet.
      </p>
    );
  }
  return (
    <ol className="flex flex-col gap-1 border-l pl-3" data-testid={`workflow-run-steps-${run.id}`}>
      {steps.map((s) => (
        <StepRow key={s.id} step={s} run={run} closeSettings={closeSettings} />
      ))}
    </ol>
  );
}

function StepRow({ step: s, run, closeSettings }: { step: WorkflowStepAttempt; run: WorkflowRun; closeSettings?: () => void }) {
  const text = s.summary || s.note;
  return (
    <li className="flex flex-col gap-0.5" data-testid={`workflow-step-${s.id}`} data-state={s.status}>
      <span className="flex flex-wrap items-center gap-2">
        <span className="text-ui-sm font-medium text-foreground">
          {s.stepIndex + 1}. {s.stepId}
          {s.attempt > 1 ? ` (attempt ${s.attempt})` : ""}
        </span>
        <StateBadge state={s.status} testId={`workflow-step-status-${s.id}`} />
        {s.chatId > 0 && run.taskId > 0 && (
          <RouteLink
            href={formatRoute({ workspaceId: run.workspaceId, taskId: run.taskId, tab: { kind: "chat", chatId: s.chatId } })}
            testId={`workflow-step-chat-${s.id}`}
            closeSettings={closeSettings}
          >
            Open chat
          </RouteLink>
        )}
      </span>
      {text && <span className="break-words text-ui-sm text-muted-foreground">{text}</span>}
    </li>
  );
}
