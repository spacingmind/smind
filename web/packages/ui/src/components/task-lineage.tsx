import { HostChip } from "@/components/host-chip";
import { StatusDot } from "@/components/ui/status-dot";
import { Icons, ICON_SIZE } from "@/lib/icons";
import { pillStatusWithSubtree, rateLimitHint, stalledHint, statusSummary, usageChipText } from "@/lib/task-lineage";
import type { TaskLineage } from "@/hooks/use-task-lineage";

/**
 * The task's hierarchy chips (task-hierarchy-tiers PR-U2): the subtree usage
 * total (labelled "Task", so it reads apart from the chat's own usage pill
 * beside it), a status summary for
 * the subtree, and one status pill per live child, each jumping to that
 * child. A fragment of chips with no row chrome of its own, so the chat pane
 * can put them in its single meta row (chat-pane-single-meta-row); renders
 * nothing for a task with neither children nor usage. The "Spawned by"
 * breadcrumb to the parent is `TaskSpawnedBy`, placed directly above the
 * composer.
 */
export function TaskLineageChips({
  lineage,
  onJumpToTask,
}: {
  lineage: TaskLineage;
  onJumpToTask?: (taskId: number) => void;
}) {
  const { node, children, nodes } = lineage;
  const localChildren = children.filter((c) => !c.remote);
  const remoteChildren = children.filter((c) => c.remote);
  const summary = node ? statusSummary(node.counts) : "";
  const usage = node ? usageChipText(node.usage.subtree) : null;
  // This task's own rate limit is not repeated here: the run footer under the failed run states the reset once (with its actions); only a child's limit is hinted, on its pill.
  const stalled = node ? stalledHint(node, new Date()) : null;
  if (children.length === 0 && !summary && !usage && !stalled) return null;

  return (
    <>
      {usage && node && (
        <span
          data-testid="task-tree-usage"
          title={`Task total (this task and its subtree) -- own: ${usageChipText(node.usage.own) ?? "—"} · tree: ${usageChipText(node.usage.subtree) ?? "—"}`}
          className="min-w-0 truncate rounded-full border px-2 py-0.5"
        >
          Task {usage}
        </span>
      )}
      {summary && (
        <span data-testid="task-tree-summary" className="truncate">
          {summary}
        </span>
      )}
      {stalled && (
        <span data-testid="task-stalled" title={stalled} className="flex shrink-0 items-center gap-1 text-warning-text">
          <Icons.stalled className={ICON_SIZE.xs} aria-hidden />
          stalled
        </span>
      )}
      {/* Below sm the local children are one tap away in the sidebar tree; keeping their pills would turn the meta row into a column. */}
      {localChildren.length > 0 && (
        <span className="flex min-w-0 flex-wrap items-center gap-1 max-sm:hidden">
          {localChildren.map((child) => {
            const childHint = rateLimitHint(child, new Date());
            const childStalled = stalledHint(child, new Date());
            return (
              <button
                key={child.id}
                type="button"
                data-testid="task-child-pill"
                data-child-id={child.id}
                data-child-state={child.run.state}
                data-child-urgency={pillStatusWithSubtree(child, nodes)}
                data-child-rate-limited={childHint ? "true" : undefined}
                data-child-stalled={childStalled ? "true" : undefined}
                title={childHint ?? childStalled ?? undefined}
                onClick={() => onJumpToTask?.(child.id)}
                className="flex max-w-[12rem] items-center gap-1.5 truncate rounded-full border px-2 py-0.5 transition-colors hover:bg-hover hover:text-foreground"
              >
                <StatusDot status={pillStatusWithSubtree(child, nodes)} />
                <span className="truncate">{child.title}</span>
                {child.tier && <span className="shrink-0">{child.tier}</span>}
                {childStalled && <Icons.stalled className={`${ICON_SIZE.xs} shrink-0 text-warning`} aria-label="stalled" />}
              </button>
            );
          })}
        </span>
      )}
      {/* Remote children have no sidebar entry to fall back on, so their pills (with the host chip) stay visible at every width. */}
      {remoteChildren.length > 0 && (
        <span className="flex min-w-0 flex-wrap items-center gap-1">
          {remoteChildren.map((child) => (
            // A node mirrored from another host: read-only, never navigated by id (its id is negative and not a real task).
            <span
              key={child.globalId ?? `remote-${child.id}`}
              data-testid="task-child-pill"
              data-remote="true"
              data-child-state={child.run.state}
              data-child-urgency={pillStatusWithSubtree(child, nodes)}
              title={`${child.globalId} (read only: owned by ${child.host})`}
              className="flex max-w-[12rem] items-center gap-1.5 truncate rounded-full border px-2 py-0.5"
            >
              <StatusDot status={pillStatusWithSubtree(child, nodes)} />
              <span className="truncate">{child.title}</span>
              <HostChip alias={child.host ?? ""} testId="task-child-host-chip" />
            </span>
          ))}
        </span>
      )}
    </>
  );
}

/** The chips as their own bordered strip (kept for callers that want a standalone row). */
export function TaskLineageHeader({
  lineage,
  onJumpToTask,
}: {
  lineage: TaskLineage;
  onJumpToTask?: (taskId: number) => void;
}) {
  const { parent, node, children } = lineage;
  const summary = node ? statusSummary(node.counts) : "";
  const usage = node ? usageChipText(node.usage.subtree) : null;
  if (!parent && children.length === 0 && !summary && !usage) return null;
  return (
    <div data-testid="task-lineage-header" className="flex flex-wrap items-center gap-x-3 gap-y-1 border-b px-4 py-1.5 text-ui-sm text-foreground-muted">
      <TaskSpawnedBy lineage={lineage} onJumpToTask={onJumpToTask} />
      <TaskLineageChips lineage={lineage} onJumpToTask={onJumpToTask} />
    </div>
  );
}

/**
 * The "Spawned by" breadcrumb back to the parent task, shown directly above
 * the composer so the way back sits next to where the user types. An
 * archived parent can't be selected, so it renders as inert muted text, not a
 * dead-looking button. Renders nothing for a root task.
 */
export function TaskSpawnedBy({
  lineage,
  onJumpToTask,
  className = "",
}: {
  lineage: TaskLineage;
  onJumpToTask?: (taskId: number) => void;
  className?: string;
}) {
  const { parent } = lineage;
  if (!parent) return null;
  return (
    <div data-testid="task-spawned-by-row" className={`flex min-w-0 items-center text-ui-sm text-foreground-muted ${className}`}>
      {parent.archived ? (
        <span data-testid="task-spawned-by" className="truncate">
          {parent.task.Title} (archived)
        </span>
      ) : (
        <button
          type="button"
          data-testid="task-spawned-by"
          onClick={() => onJumpToTask?.(parent.task.ID)}
          className="flex min-w-0 items-center gap-1 truncate rounded-full border px-2 py-0.5 transition-colors hover:bg-hover hover:text-foreground"
        >
          <Icons.back aria-hidden className={`${ICON_SIZE.xs} shrink-0`} />
          <span className="truncate">Spawned by {parent.task.Title}</span>
        </button>
      )}
    </div>
  );
}
