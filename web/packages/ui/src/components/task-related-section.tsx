import { useState } from "react";

import { HostChip } from "@/components/host-chip";
import { ArchiveFinishedDialog } from "@/components/tree-action-dialogs";
import { Button } from "@/components/ui/button";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import { Sheet, SheetContent, SheetHeader, SheetTitle, SheetTrigger } from "@/components/ui/sheet";
import { useIsMobile } from "@/hooks/use-mobile";
import { useRelatedBackStore } from "@/stores/related-back-store";
import { ICON_SIZE, Icons } from "@/lib/icons";
import { groupRelations, relationUrgency, type RelationGroup, type RelationRow } from "@/lib/task-relation-groups";
import type { Task, TaskRelation, TaskRelationEdge, TaskRelationType } from "@/lib/types";
import type { WsClient } from "@/lib/ws-client";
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

/** The pill's trailing text: status segments (`4 pass · 1 fail`, at most two), else the count. */
function pillSummary(group: RelationGroup): string {
  if (group.active.length === 0) return `${group.archived.length} archived`;
  if (group.segments.length === 0) return String(group.active.length);
  const shown = group.segments.slice(0, 2).join(" · ");
  return group.segments.length > 2 ? `${shown} · …` : shown;
}

function RelationRowView({
  row,
  onJumpToTask,
  onOpenIssue,
  onDone,
  origin,
}: {
  row: RelationRow;
  onJumpToTask?: (taskId: number) => void;
  onOpenIssue?: (issueNumber: number) => void;
  onDone: () => void;
  /** The task this panel belongs to: opening a row from it leaves a Back hop. */
  origin?: Task | null;
}) {
  const rel = row.relation;
  const title = rel ? rel.taskTitle || `Task #${rel.taskId}` : `Issue #${row.issueNumber}`;
  const subtitle = rel
    ? [
        rel.type === "validates" ? "" : relationTypeLabel(rel),
        rel.commitSha ? rel.commitSha.slice(0, 7) : "",
        row.archived ? "archived" : "",
      ].filter(Boolean)
    : ["Linked issue"];
  const jump = rel && typeof rel.taskId === "number" && rel.taskId > 0 && !rel.archived && rel.type !== "remote" ? onJumpToTask : undefined;
  const open = rel
    ? jump
      ? () => {
          if (origin) useRelatedBackStore.getState().push({ fromTaskId: origin.ID, fromTitle: origin.Title, toTaskId: rel.taskId! });
          jump(rel.taskId!);
        }
      : undefined : onOpenIssue ? () => onOpenIssue(row.issueNumber!) : undefined;

  const content = (
    <>
      {rel ? <RelationIcon type={rel.type} /> : <Icons.issue aria-hidden className={`${ICON_SIZE.xs} shrink-0`} />}
      <span className="flex min-w-0 flex-1 flex-col text-left">
        <span className="truncate text-ui-sm font-medium text-foreground">{title}</span>
        <span data-testid="task-related-subtitle" className="truncate font-mono text-ui-caption text-foreground-muted">
          {subtitle.join(" · ")}
        </span>
      </span>
      {rel?.hostAlias && <HostChip alias={rel.hostAlias} testId="task-related-host-chip" />}
      {row.state && (
        <span data-testid="task-related-state" className={cn("shrink-0 rounded border px-1 text-ui-caption", relationStateTone(row.state))}>
          {row.state}
        </span>
      )}
    </>
  );
  const baseClass = "flex w-full items-center gap-2 rounded-md px-2 py-1.5 text-ui-xs";
  const common = {
    "data-testid": "task-related-row",
    "data-relation-type": rel?.type ?? "issue",
    "data-target-task-id": rel?.taskId,
  };
  if (!open) {
    return (
      <li>
        <span {...common} data-readonly="true" className={cn(baseClass, "text-foreground-muted")}>
          {content}
        </span>
      </li>
    );
  }
  return (
    <li>
      <button
        type="button"
        {...common}
        onClick={() => {
          open();
          onDone();
        }}
        className={cn(baseClass, "transition-colors hover:bg-hover focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring")}
      >
        {content}
      </button>
    </li>
  );
}

function RelationPill({
  group,
  onJumpToTask,
  onOpenIssue,
  task,
  client,
}: {
  group: RelationGroup;
  onJumpToTask?: (taskId: number) => void;
  onOpenIssue?: (issueNumber: number) => void;
  task?: Task | null;
  client?: WsClient | null;
}) {
  const mobile = useIsMobile();
  const [open, setOpen] = useState(false);
  const [showArchived, setShowArchived] = useState(false);
  const [archiveOpen, setArchiveOpen] = useState(false);
  const rows = showArchived ? [...group.active, ...group.archived] : group.active;
  const canArchive =
    group.kind === "validations" && !!task && !!client && group.active.some((r) => r.urgency === "done" || relationUrgency(r.state) === "fail");

  const trigger = (
    <button
      type="button"
      data-testid="task-related-pill"
      data-kind={group.kind}
      data-attention={group.attention || undefined}
      aria-label={`${group.label}: ${pillSummary(group)}`}
      className={cn(
        "inline-flex h-6 shrink-0 items-center gap-1.5 whitespace-nowrap rounded-full border border-input-border px-2.5 text-ui-xs transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring",
        open ? "border-transparent bg-selected text-foreground" : "bg-surface text-foreground-muted hover:bg-hover hover:text-foreground",
        group.active.length === 0 && "opacity-70",
      )}
    >
      {group.attention && <span aria-hidden className="size-1.5 shrink-0 rounded-full bg-warning" />}
      <span className="font-medium text-foreground">{group.label}</span>
      <span data-testid="task-related-pill-summary">{pillSummary(group)}</span>
    </button>
  );
  const panel = (
    <div data-testid="task-related-panel" data-kind={group.kind}>
      {rows.length === 0 ? (
        <p className="px-2 py-1.5 text-ui-sm text-foreground-muted">Nothing active.</p>
      ) : (
        <ul className="flex flex-col">
          {rows.map((row) => (
            <RelationRowView key={row.key} row={row} onJumpToTask={onJumpToTask} onOpenIssue={onOpenIssue} onDone={() => setOpen(false)} origin={task} />
          ))}
        </ul>
      )}
      {(group.archived.length > 0 || canArchive) && (
        <div className="mt-1 flex items-center justify-between gap-2 border-t px-1 pt-1.5">
          {group.archived.length > 0 ? (
            <Button
              type="button"
              variant="ghost"
              size="xs"
              data-testid="task-related-archived-toggle"
              aria-pressed={showArchived}
              onClick={() => setShowArchived((v) => !v)}
            >
              {showArchived ? "Hide archived" : "Show archived"} ({group.archived.length})
            </Button>
          ) : (
            <span />
          )}
          {canArchive && (
            <Button type="button" variant="ghost" size="xs" data-testid="task-related-archive-finished" onClick={() => setArchiveOpen(true)}>
              Archive finished…
            </Button>
          )}
        </div>
      )}
    </div>
  );
  return (
    <>
      {mobile ? (
        <Sheet open={open} onOpenChange={setOpen}>
          <SheetTrigger asChild>{trigger}</SheetTrigger>
          <SheetContent side="bottom" style={{ maxHeight: "75dvh" }} className="overflow-y-auto">
            <SheetHeader>
              <SheetTitle>{group.label}</SheetTitle>
            </SheetHeader>
            <div className="px-4 pb-4">{panel}</div>
          </SheetContent>
        </Sheet>
      ) : (
        <Popover open={open} onOpenChange={setOpen}>
          <PopoverTrigger asChild>{trigger}</PopoverTrigger>
          <PopoverContent align="start" aria-label={group.label} className="max-h-[65dvh] w-[min(22.5rem,calc(100vw-2rem))] overflow-y-auto p-2">
            <h2 className="px-2 pb-1 text-ui-sm font-medium">{group.label}</h2>
            {panel}
          </PopoverContent>
        </Popover>
      )}
      {canArchive && (
        <ArchiveFinishedDialog client={client ?? null} task={task ?? null} open={archiveOpen} onOpenChange={setArchiveOpen} onArchived={() => setOpen(false)} />
      )}
    </>
  );
}

/**
 * The task header's "Related" line (#1175, reworked in #1355 item 8): relations and linked issues grouped by kind into
 * one pill each (count and status segments), on one line that scrolls sideways and never wraps, so the transcript keeps
 * its height whatever the number of relations. A pill opens a panel (popover on desktop, bottom sheet below 768 px) with
 * its rows: live and failed first, archived hidden behind a toggle, each row opens the task. Renders nothing for a task
 * without relations and linked issues.
 */
export function TaskRelatedSection({
  relations,
  issueNumbers = [],
  onJumpToTask,
  onOpenIssue,
  task,
  client,
  className,
}: {
  relations: ReadonlyArray<TaskRelation>;
  issueNumbers?: ReadonlyArray<number>;
  onJumpToTask?: (taskId: number) => void;
  onOpenIssue?: (issueNumber: number) => void;
  /** With a client, the Validations panel offers "Archive finished…" for this task's tree. */
  task?: Task | null;
  client?: WsClient | null;
  className?: string;
}) {
  const groups = groupRelations(relations, issueNumbers);
  const hop = useRelatedBackStore((s) => s.hops.at(-1));
  const back = hop && task && hop.toTaskId === task.ID && onJumpToTask ? hop : null;
  if (groups.length === 0 && !back) return null;

  return (
    <section
      data-testid="task-related-section"
      aria-label="Related tasks"
      className={cn(
        "flex flex-nowrap items-center gap-1.5 overflow-x-auto border-b border-border bg-surface/50 px-4 py-1.5 text-ui-xs text-foreground-muted [scrollbar-width:none] [&::-webkit-scrollbar]:hidden",
        className,
      )}
    >
      {back && (
        <button
          type="button"
          data-testid="task-related-back"
          title={`Back to ${back.fromTitle}`}
          className="inline-flex h-6 max-w-[14rem] shrink-0 items-center gap-1 rounded-md px-1.5 text-ui-xs text-foreground transition-colors hover:bg-hover focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
          onClick={() => {
            useRelatedBackStore.getState().pop();
            onJumpToTask?.(back.fromTaskId);
          }}
        >
          <Icons.back aria-hidden className={`${ICON_SIZE.xs} shrink-0`} />
          <span className="min-w-0 truncate">Back to {back.fromTitle}</span>
        </button>
      )}
      {groups.length > 0 && <span className="shrink-0 font-medium text-foreground-muted">Related</span>}
      {groups.map((group) => (
        <RelationPill key={group.kind} group={group} onJumpToTask={onJumpToTask} onOpenIssue={onOpenIssue} task={task} client={client} />
      ))}
    </section>
  );
}
