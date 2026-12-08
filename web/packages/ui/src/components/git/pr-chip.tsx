import { ForgeSettingsLink } from "@/components/git/forge-settings-link";
import { prChipModel } from "@/components/git/pr-chip-model";
import { PrWatchToggle } from "@/components/pr-watch/pr-watch-toggle";
import { HoverCard, HoverCardContent, HoverCardTrigger } from "@/components/ui/hover-card";
import { Icons } from "@/lib/icons";
import type { TaskGitPr } from "@/lib/types";

const CHIP_CLASS =
  "flex h-7 shrink-0 items-center gap-1.5 rounded-full border border-input-border bg-surface px-3 text-ui-sm text-foreground-muted";

/**
 * The task's pull request as one chip: `#42 · Open · ✓ checks`. Click opens the PR on the forge (https only).
 * `collapseInHeader` shortens it to `#42` while the app header (the `app-header` container) is narrow.
 */
export function PrChip({ pr, taskId, nowMs, collapseInHeader = false }: { pr: TaskGitPr; /** The owning task: with it the chip has a hover card holding the "Watch this PR" switch. */ taskId?: number; nowMs?: number; collapseInHeader?: boolean }) {
  const { label, tone, detail } = prChipModel(pr, nowMs ?? Date.now());
  const url = typeof pr.url === "string" ? pr.url : "";
  const openable = url.startsWith("https://");
  const chip = (
    <button
      type="button"
      data-testid="pr-chip"
      disabled={!openable}
      aria-label={`${label} — Open on GitHub`}
      title={taskId === undefined ? detail : undefined}
      onClick={() => {
        if (openable) window.open(url, "_blank", "noopener,noreferrer");
      }}
      className={`${CHIP_CLASS} transition-colors hover:bg-hover hover:text-foreground disabled:cursor-default disabled:hover:bg-surface${tone === "danger" ? " text-destructive" : ""}`}
    >
      <Icons.pullRequest aria-hidden className="size-3" />
      {collapseInHeader ? (
        <>
          {/* Narrow top bar: just `#42`; the full label is in the tooltip and the aria-label. */}
          <span data-testid="pr-chip-short" className="@min-[34rem]/app-header:hidden">
            #{pr.number}
          </span>
          <span data-testid="pr-chip-label" className="hidden @min-[34rem]/app-header:inline">
            {label}
          </span>
        </>
      ) : (
        <span>{label}</span>
      )}
    </button>
  );
  // The hover card (task chips only): the PR's one-line state and the watch switch. The PR panel header has the same switch for touch.
  const trigger =
    taskId === undefined ? (
      chip
    ) : (
      <HoverCard openDelay={400} closeDelay={150}>
        <HoverCardTrigger asChild>{chip}</HoverCardTrigger>
        <HoverCardContent data-testid="pr-chip-card" side="bottom" align="start" className="flex flex-col gap-2">
          <p className="min-w-0 break-words text-ui-sm text-foreground-muted">{detail}</p>
          <PrWatchToggle taskId={taskId} variant="card" />
        </HoverCardContent>
      </HoverCard>
    );
  // A tooltip can't hold a link: a snapshot stale because GitHub isn't signed in gets a quiet link beside the chip.
  if (pr.stale !== "unauthenticated") return trigger;
  return (
    <span className="flex shrink-0 items-center gap-2">
      {trigger}
      <ForgeSettingsLink label="Sign in" testId="pr-chip-settings-link" />
    </span>
  );
}
