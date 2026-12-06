import { Button } from "@/components/ui/button";
import { EmptyState } from "@/components/ui/empty-state";
import { InlineSpinner } from "@/components/ui/inline-spinner";
import { relationStateTone, relationTypeLabel } from "@/components/task-related-section";
import type { DaemonEvents } from "@/hooks/use-daemon-events";
import { useIssueTasks } from "@/hooks/use-task-relations";
import { ICON_SIZE, Icons } from "@/lib/icons";
import type { Task, TaskPRSummary, TaskValidationSummary } from "@/lib/types";
import { cn } from "@/lib/utils";
import type { WsClientLike } from "@/lib/ws-client";

interface FlattenedValidation extends TaskValidationSummary {
  taskTitle: string;
}

interface FlattenedPR extends TaskPRSummary {
  tasks: Array<{ id: number; title: string; archived: boolean }>;
}

/**
 * Issue-centred view (#1175): shows every task, validation and pull request
 * associated with one GitHub issue in a workspace. Pure presentation component
 * so unit tests and the connected screen share the exact same layout.
 */
export function IssueCentredView({
  issueNumber,
  workspaceTitle,
  tasks,
  isLoading = false,
  error = null,
  onBack,
  onJumpToTask,
  onRetry,
}: {
  issueNumber: number;
  workspaceTitle?: string;
  tasks: ReadonlyArray<Task>;
  isLoading?: boolean;
  error?: unknown;
  onBack?: () => void;
  onJumpToTask?: (taskId: number) => void;
  onRetry?: () => void;
}) {
  const validations: FlattenedValidation[] = [];
  const prMap = new Map<string, FlattenedPR>();

  for (const t of tasks) {
    if (t.validations) {
      for (const v of t.validations) {
        validations.push({ ...v, taskTitle: t.Title });
      }
    }
    const pr = t.prSummary ?? (t.PRNumber ? { number: t.PRNumber, repo: t.PRRepo } : null);
    if (pr && pr.number > 0) {
      const key = `${(pr.repo ?? "").toLowerCase()}#${pr.number}`;
      const existing = prMap.get(key);
      if (existing) {
        existing.tasks.push({ id: t.ID, title: t.Title, archived: Boolean(t.ArchivedAt) });
        if (!existing.title && pr.title) existing.title = pr.title;
        if (!existing.state && pr.state) existing.state = pr.state;
        if (!existing.url && pr.url) existing.url = pr.url;
      } else {
        prMap.set(key, {
          ...pr,
          tasks: [{ id: t.ID, title: t.Title, archived: Boolean(t.ArchivedAt) }],
        });
      }
    }
  }
  const prs = Array.from(prMap.values()).sort((a, b) => a.number - b.number);

  return (
    <div data-testid="issue-centred-view" className="flex h-full min-h-0 flex-col bg-background text-foreground">
      <header className="flex shrink-0 flex-wrap items-center justify-between gap-2 border-b border-border px-4 py-3">
        <div className="flex min-w-0 items-center gap-2">
          {onBack && (
            <Button type="button" variant="ghost" size="sm" data-testid="issue-view-back" onClick={onBack}>
              <Icons.back aria-hidden className={ICON_SIZE.sm} />
              <span>Back</span>
            </Button>
          )}
          <div className="flex min-w-0 items-center gap-2">
            <Icons.issue aria-hidden className="size-4 shrink-0 text-foreground-muted" />
            <h1 data-testid="issue-view-title" className="truncate text-ui-base font-semibold text-foreground">
              Issue #{issueNumber}
            </h1>
            {workspaceTitle && (
              <span className="hidden rounded border border-border bg-muted px-1.5 py-0.5 text-ui-xs text-muted-foreground sm:inline">
                {workspaceTitle}
              </span>
            )}
          </div>
        </div>
        <div data-testid="issue-view-counts" className="flex flex-wrap items-center gap-3 text-ui-xs text-muted-foreground">
          <span>
            {tasks.length} {tasks.length === 1 ? "task" : "tasks"}
          </span>
          <span>
            {validations.length} {validations.length === 1 ? "validation" : "validations"}
          </span>
          <span>
            {prs.length} {prs.length === 1 ? "PR" : "PRs"}
          </span>
        </div>
      </header>

      <div className="min-h-0 flex-1 overflow-y-auto">
        {isLoading ? (
          <div className="flex h-full items-center justify-center p-6">
            <InlineSpinner label={`Loading issue #${issueNumber}…`} />
          </div>
        ) : error ? (
          <div className="mx-auto max-w-4xl p-4 text-ui-sm">
            <p className="text-destructive">Could not load tasks for issue #{issueNumber}.</p>
            {onRetry && (
              <Button type="button" size="sm" variant="outline" className="mt-2" onClick={onRetry}>
                Retry
              </Button>
            )}
          </div>
        ) : tasks.length === 0 ? (
          <div className="flex h-full items-center justify-center p-6">
            <EmptyState
              title={`No tasks for #${issueNumber}`}
              description="Tasks whose title, branch, or pull request references this issue appear here."
            />
          </div>
        ) : (
          <div className="mx-auto max-w-4xl space-y-6 p-4">
            {/* Tasks */}
            <section data-testid="issue-view-tasks" aria-label="Tasks">
              <h2 className="mb-2 text-ui-sm font-medium text-foreground">Tasks ({tasks.length})</h2>
              <ul className="space-y-2">
                {tasks.map((t) => {
                  const archived = Boolean(t.ArchivedAt);
                  return (
                    <li
                      key={t.ID}
                      data-testid="issue-view-task-row"
                      data-task-id={t.ID}
                      className="rounded-md border border-border bg-surface p-3"
                    >
                      <div className="flex flex-wrap items-center justify-between gap-2">
                        <div className="flex min-w-0 flex-wrap items-center gap-2">
                          <span className="truncate text-ui-sm font-medium text-foreground">{t.Title}</span>
                          <span className={cn("rounded border px-1.5 py-0.5 text-ui-xs", relationStateTone(t.Status))}>
                            {t.Status}
                          </span>
                          {archived && (
                            <span className="rounded border border-border bg-muted px-1.5 py-0.5 text-ui-xs text-muted-foreground">
                              archived
                            </span>
                          )}
                        </div>
                        {onJumpToTask && !archived && (
                          <Button
                            type="button"
                            size="xs"
                            variant="outline"
                            data-testid="issue-view-open-task"
                            onClick={() => onJumpToTask(t.ID)}
                          >
                            Open task
                          </Button>
                        )}
                      </div>
                      {t.Branch && (
                        <p className="mt-1 flex items-center gap-1 truncate font-mono text-ui-xs text-muted-foreground">
                          <Icons.branch aria-hidden className={`${ICON_SIZE.xs} shrink-0`} />
                          <span className="truncate">{t.Branch}</span>
                        </p>
                      )}
                      {t.relations && t.relations.length > 0 && (
                        <div className="mt-2 flex flex-wrap gap-1.5">
                          {t.relations.map((rel, idx) => (
                            <span
                              key={`${t.ID}-${rel.type}-${rel.taskId ?? idx}-${idx}`}
                              className="inline-flex max-w-full items-center gap-1 rounded-full border border-border bg-background px-2 py-0.5 text-ui-caption text-foreground-muted"
                            >
                              <span className="shrink-0">{relationTypeLabel(rel)}</span>
                              <span className="min-w-0 truncate font-medium text-foreground">{rel.taskTitle}</span>
                              {rel.state && (
                                <span className={cn("shrink-0 rounded border px-1", relationStateTone(rel.state))}>{rel.state}</span>
                              )}
                            </span>
                          ))}
                        </div>
                      )}
                    </li>
                  );
                })}
              </ul>
            </section>

            {/* Validations */}
            <section data-testid="issue-view-validations" aria-label="Validations">
              <h2 className="mb-2 text-ui-sm font-medium text-foreground">Validations ({validations.length})</h2>
              {validations.length === 0 ? (
                <p className="text-ui-xs text-muted-foreground">No validations recorded for this issue yet.</p>
              ) : (
                <ul className="space-y-2">
                  {validations.map((v) => (
                    <li
                      key={v.id}
                      data-testid="issue-view-validation-row"
                      data-validation-id={v.id}
                      className="flex flex-wrap items-center justify-between gap-2 rounded-md border border-border bg-surface p-3 text-ui-sm"
                    >
                      <div className="flex min-w-0 flex-wrap items-center gap-2">
                        <Icons.permission aria-hidden className={`${ICON_SIZE.sm} shrink-0 text-foreground-muted`} />
                        <span className="font-medium text-foreground">{v.taskTitle}</span>
                        <span className="font-mono text-ui-xs text-muted-foreground">{v.commitSha.slice(0, 7)}</span>
                        {v.validatorProfile && (
                          <span className="rounded border border-border bg-muted px-1.5 py-0.5 text-ui-xs text-muted-foreground">
                            {v.validatorProfile}
                          </span>
                        )}
                        <span className={cn("rounded border px-1.5 py-0.5 text-ui-xs", relationStateTone(v.status))}>
                          {v.status}
                        </span>
                      </div>
                      <div className="flex items-center gap-1.5">
                        {onJumpToTask && v.validatorTaskId && (
                          <Button
                            type="button"
                            size="xs"
                            variant="ghost"
                            onClick={() => onJumpToTask(v.validatorTaskId!)}
                          >
                            Validator task
                          </Button>
                        )}
                        {onJumpToTask && (
                          <Button type="button" size="xs" variant="outline" onClick={() => onJumpToTask(v.taskId)}>
                            Task
                          </Button>
                        )}
                      </div>
                    </li>
                  ))}
                </ul>
              )}
            </section>

            {/* Pull requests */}
            <section data-testid="issue-view-prs" aria-label="Pull requests">
              <h2 className="mb-2 text-ui-sm font-medium text-foreground">Pull requests ({prs.length})</h2>
              {prs.length === 0 ? (
                <p className="text-ui-xs text-muted-foreground">No pull requests linked to this issue yet.</p>
              ) : (
                <ul className="space-y-2">
                  {prs.map((pr) => {
                    const openable = typeof pr.url === "string" && pr.url.startsWith("https://");
                    return (
                      <li
                        key={`${pr.repo ?? ""}#${pr.number}`}
                        data-testid="issue-view-pr-row"
                        data-pr-number={pr.number}
                        className="flex flex-wrap items-center justify-between gap-2 rounded-md border border-border bg-surface p-3 text-ui-sm"
                      >
                        <div className="flex min-w-0 flex-wrap items-center gap-2">
                          <Icons.pullRequest aria-hidden className={`${ICON_SIZE.sm} shrink-0 text-foreground-muted`} />
                          <span className="font-mono text-ui-xs font-medium text-foreground">#{pr.number}</span>
                          {pr.title && <span className="truncate font-medium text-foreground">{pr.title}</span>}
                          {pr.state && (
                            <span className={cn("rounded border px-1.5 py-0.5 text-ui-xs", relationStateTone(pr.state))}>
                              {pr.state}
                            </span>
                          )}
                          {pr.repo && <span className="text-ui-xs text-muted-foreground">{pr.repo}</span>}
                        </div>
                        <div className="flex flex-wrap items-center gap-1.5">
                          {openable && (
                            <a
                              href={pr.url}
                              target="_blank"
                              rel="noopener noreferrer"
                              className="inline-flex items-center gap-1 rounded border border-border px-2 py-0.5 text-ui-xs text-foreground transition-colors hover:bg-hover"
                            >
                              <span>GitHub</span>
                              <Icons.link aria-hidden className={ICON_SIZE.xs} />
                            </a>
                          )}
                        </div>
                      </li>
                    );
                  })}
                </ul>
              )}
            </section>
          </div>
        )}
      </div>
    </div>
  );
}

/** Connected wrapper that fetches `task.list { workspaceId, issueNumber }` live. */
export function ConnectedIssueCentredView({
  client,
  workspaceId,
  workspaceTitle,
  issueNumber,
  events,
  onBack,
  onJumpToTask,
}: {
  client: WsClientLike | null;
  workspaceId: number;
  workspaceTitle?: string;
  issueNumber: number;
  events?: DaemonEvents | null;
  onBack: () => void;
  onJumpToTask: (taskId: number) => void;
}) {
  const { tasks, isLoading, error, refetch } = useIssueTasks(client, workspaceId, issueNumber, events);
  return (
    <IssueCentredView
      issueNumber={issueNumber}
      workspaceTitle={workspaceTitle}
      tasks={tasks}
      isLoading={isLoading}
      error={error}
      onBack={onBack}
      onJumpToTask={onJumpToTask}
      onRetry={refetch}
    />
  );
}
