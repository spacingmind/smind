import { memo } from "react";
import { Icons } from "@/lib/icons";

import { permissionResolutionLabel } from "@/components/timeline/permission-reason";
import { PlanCard } from "@/components/timeline/plan-card";
import { TimelineMarkdown } from "@/components/timeline/timeline-markdown";
import { ToolCall } from "@/components/timeline/tool-call";
import { StatusBadge, type StatusBadgeStatus } from "@/components/ui/status-badge";
import type { TimelineItem, TimelinePermissionItem, TimelineQuestionItem } from "@/hooks/use-run-timeline";

/**
 * The file-opening context a tool-call card needs. Both must be stable
 * across renders or TimelineRow's memo stops bailing out -- TaskDetailPane
 * pins `onOpenFile` through a ref for exactly that reason.
 */
export interface TimelineRowContext {
  /** The task's worktree root, used to turn an absolute tool-call path into the relative wire path a file tab wants. */
  worktreePath?: string;
  onOpenFile?: (path: string) => void;
}

/**
 * One transcript row, dispatched by item kind.
 *
 * Memoized on the item's object identity, which is the whole point of the
 * reducer in use-run-timeline.ts keeping untouched items' references
 * stable: a streamed chunk rebuilds only the tail item, so React
 * re-renders exactly one row no matter how long the run is. Item 8's
 * "appending a chunk must not re-render the whole transcript" is this
 * `memo` plus that reducer, and nothing else.
 */
export const TimelineRow = memo(function TimelineRow({
  item,
  worktreePath,
  onOpenFile,
}: { item: TimelineItem } & TimelineRowContext) {
  switch (item.kind) {
    case "user":
      return (
        <li data-testid="timeline-user" data-item-kind="user" className="flex justify-end">
          <div
            data-chat-find-text="true"
            className="max-w-(--transcript-bubble-max) rounded-lg bg-secondary px-4 py-3 text-ui-base break-words whitespace-pre-wrap"
          >
            {item.text}
          </div>
        </li>
      );

    case "assistant":
      return (
        <li data-testid="timeline-assistant" data-item-kind="assistant">
          <TimelineMarkdown content={item.text} />
        </li>
      );

    case "thinking":
      return (
        <li data-testid="timeline-thinking" data-item-kind="thinking">
          {/* Collapsed by default (Item 8): reasoning is available, not in the way. */}
          <details className="group/details">
            <summary className="-mx-2 flex cursor-pointer items-center gap-2 rounded-md px-2 py-1 text-ui-sm text-foreground-muted select-none hover:bg-hover [&::-webkit-details-marker]:hidden">
              <Icons.chevronRight className="size-3 shrink-0 transition-transform group-open/details:rotate-90" />
              <Icons.thinking className="size-3 shrink-0" />
              Thinking
            </summary>
            <div
              data-chat-find-text="true"
              className="py-1 pl-7 text-ui-sm whitespace-pre-wrap text-foreground-muted"
            >
              {item.text}
            </div>
          </details>
        </li>
      );

    case "tool_call":
      return (
        <li data-item-kind="tool_call">
          <ToolCall item={item} worktreePath={worktreePath} onOpenFile={onOpenFile} />
        </li>
      );

    case "permission":
      return (
        <li data-testid="timeline-permission" data-item-kind="permission">
          <PermissionRow item={item} />
        </li>
      );

    case "question":
      return (
        <li data-testid="timeline-question" data-item-kind="question">
          <QuestionRow item={item} />
        </li>
      );

    case "plan":
      return (
        <li data-testid="timeline-plan-row" data-item-kind="plan">
          <PlanCard items={item.entries} />
        </li>
      );

    case "steer":
      return (
        <li data-testid="timeline-steer" data-item-kind="steer">
          <p className="py-1 text-ui-sm text-foreground-muted">{item.text}</p>
        </li>
      );

    default:
      // An event type this build has never heard of. The daemon's enum is
      // append-only (ADR 0008), so this is a supported state: say what
      // arrived and keep the rest of the transcript intact.
      //
      // A "raw" event (ADR 0010) has a `rawKind` -- the ACP session-update
      // kind the daemon's normalizer didn't recognize (e.g. "plan") -- which
      // is far more informative than the wire `type` itself (always "raw").
      // Shown with the same collapsed-details pattern as "thinking" above,
      // since the payload is a debugging aid, not something to read by
      // default.
      return (
        <li data-testid="timeline-unknown" data-item-kind="unknown">
          {item.rawKind ? (
            <details className="group/details">
              <summary className="-mx-2 flex cursor-pointer items-center gap-2 rounded-md px-2 py-1 text-ui-sm text-foreground-muted select-none hover:bg-hover [&::-webkit-details-marker]:hidden">
                <Icons.chevronRight className="size-3 shrink-0 transition-transform group-open/details:rotate-90" />
                <Icons.question className="size-3 shrink-0" />
                Event: {item.rawKind}
              </summary>
              <pre className="mt-1 ml-7 overflow-x-auto rounded-lg bg-surface px-2.5 py-1.5 text-ui-sm whitespace-pre-wrap text-foreground-muted">
                {JSON.stringify(item.rawPayload, null, 2)}
              </pre>
            </details>
          ) : (
            <p className="flex items-center gap-2 py-1 text-ui-sm text-foreground-muted">
              <Icons.question className="size-3 shrink-0" />
              Event: {item.eventType}
            </p>
          )}
        </li>
      );
  }
});

/**
 * A resolved permission's inline trace: unobtrusive text plus a
 * `StatusBadge` for the reason, not a new card -- a dogfood run's trust
 * question is "how was this decided", answered in one line, not a whole
 * component of its own weight (ui-redesign-parity.md's Validation note).
 * No badge at all when `reason` is absent or unrecognised, rather than a
 * misleading default -- an older server's payload (or a future reason
 * this build has never heard of) still renders, just without that detail.
 */
function PermissionRow({ item }: { item: TimelinePermissionItem }) {
  const resolution = permissionResolutionLabel(item);
  return (
    <p className="flex items-center gap-2 text-ui-sm text-foreground-muted">
      <Icons.permission className="size-3 shrink-0" />
      Permission resolved
      {resolution && <StatusBadge status={resolution.status}>{resolution.label}</StatusBadge>}
    </p>
  );
}

/**
 * How a resolved question's `reason` (ADR-0055) reads inline: same
 * one-line trace shape as PERMISSION_REASON_LABEL. `human` is the calm
 * expected case; `declined` a person's own refusal; `timeout` nobody
 * answered in time; `refused_secret` the daemon refusing to collect a
 * secret for the agent (secrets are never collected here); the four
 * automatic refusals (repeat / profile_decline / no_human /
 * refused_unsupported) share one plain label, and the two
 * not-actually-answered ends (provider_cancellation / run_ended) read as
 * cancelled. A reason this build has never heard of renders as its raw
 * text in the neutral tone, never a crash.
 */
export const QUESTION_REASON_LABEL: Record<string, { label: string; status: StatusBadgeStatus }> = {
  human: { label: "answered", status: "success" },
  declined: { label: "declined", status: "warning" },
  timeout: { label: "no answer (timed out)", status: "warning" },
  refused_secret: { label: "refused: secrets are not collected here", status: "warning" },
  repeat: { label: "declined automatically", status: "neutral" },
  profile_decline: { label: "declined automatically", status: "neutral" },
  no_human: { label: "declined automatically", status: "neutral" },
  refused_unsupported: { label: "declined automatically", status: "neutral" },
  provider_cancellation: { label: "cancelled", status: "warning" },
  run_ended: { label: "cancelled", status: "warning" },
  daemon_restart: { label: "cancelled (daemon restarted)", status: "warning" },
};

/** A resolved question's marker row: the summary plus how it ended, with no badge when the reason is absent/unknown. */
function QuestionRow({ item }: { item: TimelineQuestionItem }) {
  const resolution = item.reason ? (QUESTION_REASON_LABEL[item.reason] ?? { label: item.reason, status: "neutral" as const }) : undefined;
  return (
    <p className="flex items-center gap-2 text-ui-sm text-foreground-muted">
      <span className="whitespace-pre-wrap break-words">{item.summary}</span>
      {resolution && <StatusBadge status={resolution.status}>{resolution.label}</StatusBadge>}
    </p>
  );
}
