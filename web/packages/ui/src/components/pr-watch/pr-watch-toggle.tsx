import { useId } from "react";

import { FormError } from "@/components/ui/form-error";
import { Switch } from "@/components/ui/switch";
import { useNow } from "@/hooks/use-now";
import { Icons } from "@/lib/icons";
import { prWatchPhase, usePrWatch, usePrWatchActions, watchIsFailing, watchingSummary } from "@/lib/pr-watch";
import { cn } from "@/lib/utils";

/**
 * The one-line state under the switch: what the Human is getting, or how the watch ended. A finished watch has no
 * switch position of its own (it is off) but says why, so "off" is never a mystery.
 */
export function watchStateText(phase: ReturnType<typeof prWatchPhase>, summary: string): string {
  if (phase === "watching") return summary;
  if (phase === "completed") return "Finished: the pull request merged or closed.";
  if (phase === "ended") return "Stopped watching.";
  return "Get told when checks fail, someone reviews or comments, or it merges.";
}

/**
 * "Watch this PR" (#1385): a switch that starts and stops the daemon's poll of this task's pull request. Used in the
 * PR chip's hover card (`variant="card"`) and the PR panel header (`variant="panel"`). Reads the shared `pr.watches`
 * cache entry (live through `watch.pr`), so both places agree. `children` renders after the state line (the follow-up
 * entry point). Nothing here needs a direct connection: a relay session may watch and unwatch.
 */
export function PrWatchToggle({ taskId, variant = "panel", children }: { taskId: number; variant?: "card" | "panel"; children?: (state: { watching: boolean }) => React.ReactNode }) {
  const query = usePrWatch(taskId);
  const actions = usePrWatchActions(taskId);
  const now = useNow(30_000);
  const labelId = useId();
  const watch = query.data?.watch;
  const phase = prWatchPhase(watch);
  const watching = phase === "watching";
  const loading = query.isPending;
  const busy = actions.pending;
  const failing = watch ? watchIsFailing(watch) : false;
  const detail = failing ? "GitHub could not be reached; trying again shortly." : watch ? watchStateText(phase, watchingSummary(watch, now)) : watchStateText("off", "");
  const loadFailed = query.isError && !query.data;
  return (
    <div data-testid={`pr-watch-${variant}`} data-phase={phase} className="flex min-w-0 flex-col gap-1.5">
      <div className="flex min-w-0 items-center gap-2">
        <Icons.watch aria-hidden className={cn("size-3.5 shrink-0", watching ? "text-primary" : "text-foreground-muted")} />
        <span id={labelId} className="min-w-0 flex-1 text-ui-sm font-medium text-foreground">
          Watch this PR
        </span>
        {busy && <Icons.spinner aria-hidden className="size-3.5 shrink-0 animate-spin text-foreground-muted motion-reduce:animate-none" data-testid="pr-watch-spinner" />}
        <Switch
          aria-label="Watch this PR"
          data-testid="pr-watch-switch"
          checked={watching}
          disabled={loading || busy || loadFailed}
          aria-busy={busy || undefined}
          onCheckedChange={(on) => void (on ? actions.watch() : actions.unwatch())}
        />
      </div>
      <p data-testid="pr-watch-state" className={cn("text-ui-sm", failing ? "text-warning-text" : "text-foreground-muted")}>
        {loadFailed ? "Could not read the watch state." : detail}
      </p>
      <FormError message={actions.error} size="sm" testId="pr-watch-error" />
      {children?.({ watching })}
    </div>
  );
}
