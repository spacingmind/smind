import { HostChip } from "@/components/host-chip";
import { ICON_SIZE, Icons } from "@/lib/icons";
import type { TaskRelation, TaskRelationEdge, TaskRelationType } from "@/lib/types";
import { cn } from "@/lib/utils";

/** Human-readable label for a relation type and direction (#1175). */
export function relationTypeLabel(rel: Pick<TaskRelation | TaskRelationEdge, "type" | "direction" | "issueNumber" | "prNumber">): string {
  switch (rel.type) {
    case "handoff":
      return rel.direction === "incoming" ? "Handoff from" : "Handoff to";
    case "validates":
      return rel.direction === "incoming" ? "Validated by" : "Validates";
    case "continues":
      return rel.direction === "incoming" ? "Continued by" : "Continues";
    case "same-issue":
      return rel.issueNumber ? `Same issue #${rel.issueNumber}` : "Same issue";
    case "same-pr":
      return rel.prNumber ? `Same PR #${rel.prNumber}` : "Same PR";
    case "remote":
      return "Remote";
  }
}

/** Semantic tone classes for a relation's state badge (no hardcoded colors). */
export function relationStateTone(state?: string): string {
  const s = (state ?? "").toLowerCase();
  if (s === "accepted" || s === "pass" || s === "done" || s === "merged" || s === "delivered") {
    return "bg-success/10 text-success border-success/30";
  }
  if (s === "rejected" || s === "fail" || s === "blocked" || s === "error") {
    return "bg-destructive/10 text-destructive border-destructive/30";
  }
  if (s === "running" || s === "pending" || s === "reopen_request" || s === "dependency_request" || s === "open") {
    return "bg-warning/10 text-warning-text border-warning/30";
  }
  return "bg-muted text-muted-foreground border-border";
}

function RelationIcon({ type }: { type: TaskRelationType }) {
  switch (type) {
    case "handoff":
      return <Icons.arrowRight aria-hidden className={`${ICON_SIZE.xs} shrink-0`} />;
    case "validates":
      return <Icons.permission aria-hidden className={`${ICON_SIZE.xs} shrink-0`} />;
    case "continues":
      return <Icons.fork aria-hidden className={`${ICON_SIZE.xs} shrink-0`} />;
    case "same-issue":
      return <Icons.issue aria-hidden className={`${ICON_SIZE.xs} shrink-0`} />;
    case "same-pr":
      return <Icons.pullRequest aria-hidden className={`${ICON_SIZE.xs} shrink-0`} />;
    case "remote":
      return <Icons.web aria-hidden className={`${ICON_SIZE.xs} shrink-0`} />;
  }
}

function relationKey(rel: TaskRelation, idx: number): string {
  return `${rel.type}-${rel.direction}-${rel.taskId ?? rel.remoteTaskId ?? idx}-${rel.validationId ?? rel.runId ?? rel.issueNumber ?? rel.prNumber ?? idx}`;
}

/**
 * The task view's "Related" strip (#1175): shows derived and persisted
 * relations (handoff, validates, continues, same-issue, same-pr, remote) as
 * scannable chips with state, plus issue chips that open the issue-centred
 * view. Renders nothing when a task has no relations and no linked issues.
 */
export function TaskRelatedSection({
  relations,
  issueNumbers = [],
  onJumpToTask,
  onOpenIssue,
  className,
}: {
  relations: ReadonlyArray<TaskRelation>;
  issueNumbers?: ReadonlyArray<number>;
  onJumpToTask?: (taskId: number) => void;
  onOpenIssue?: (issueNumber: number) => void;
  className?: string;
}) {
  if (relations.length === 0 && issueNumbers.length === 0) return null;

  return (
    <section
      data-testid="task-related-section"
      aria-label="Related tasks"
      className={cn(
        "flex flex-wrap items-center gap-1.5 border-b border-border bg-surface/50 px-4 py-1.5 text-ui-xs text-foreground-muted",
        className,
      )}
    >
      <span className="shrink-0 font-medium text-foreground-muted">Related</span>

      {issueNumbers.map((num) => (
        <button
          key={`issue-${num}`}
          type="button"
          data-testid="task-related-issue-chip"
          data-issue-number={num}
          onClick={() => onOpenIssue?.(num)}
          className="inline-flex max-w-full items-center gap-1 rounded-full border border-border bg-surface px-2 py-0.5 text-ui-xs font-medium text-foreground transition-colors hover:bg-hover focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
        >
          <Icons.issue aria-hidden className={`${ICON_SIZE.xs} shrink-0 text-foreground-muted`} />
          <span>Issue #{num}</span>
        </button>
      ))}

      {relations.map((rel, idx) => {
        const label = relationTypeLabel(rel);
        const shortSha = rel.commitSha ? rel.commitSha.slice(0, 7) : "";
        const isJumpable = typeof rel.taskId === "number" && rel.taskId > 0 && !rel.archived && rel.type !== "remote" && !!onJumpToTask;

        const content = (
          <>
            <RelationIcon type={rel.type} />
            <span className="shrink-0 text-foreground-muted">{label}</span>
            <span className="min-w-0 truncate font-medium text-foreground">{rel.taskTitle || `Task #${rel.taskId}`}</span>
            {shortSha && (
              <span data-testid="task-related-commit" className="shrink-0 font-mono text-ui-caption text-muted-foreground">
                {shortSha}
              </span>
            )}
            {rel.hostAlias && <HostChip alias={rel.hostAlias} testId="task-related-host-chip" />}
            {rel.state && (
              <span
                data-testid="task-related-state"
                className={cn("shrink-0 rounded border px-1 py-0 text-ui-caption", relationStateTone(rel.state))}
              >
                {rel.state}
              </span>
            )}
            {rel.archived && <span className="shrink-0 text-ui-caption text-muted-foreground">(archived)</span>}
          </>
        );

        const baseChipClass =
          "inline-flex max-w-[20rem] items-center gap-1.5 rounded-full border border-border bg-surface px-2 py-0.5 text-ui-xs";

        if (isJumpable) {
          return (
            <button
              key={relationKey(rel, idx)}
              type="button"
              data-testid="task-related-chip"
              data-relation-type={rel.type}
              data-relation-direction={rel.direction}
              data-target-task-id={rel.taskId}
              onClick={() => onJumpToTask(rel.taskId!)}
              className={cn(
                baseChipClass,
                "transition-colors hover:bg-hover hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring",
              )}
            >
              {content}
            </button>
          );
        }

        return (
          <span
            key={relationKey(rel, idx)}
            data-testid="task-related-chip"
            data-relation-type={rel.type}
            data-relation-direction={rel.direction}
            data-target-task-id={rel.taskId}
            data-readonly="true"
            className={baseChipClass}
          >
            {content}
          </span>
        );
      })}
    </section>
  );
}
