import { SummarySentCard, TimelineDivider } from "@/components/summary-sent-card";
import { RunTimeline } from "@/components/timeline/run-timeline";
import { Button } from "@/components/ui/button";
import { InlineSpinner } from "@/components/ui/inline-spinner";
import type { RunEntry } from "@/hooks/use-run-timeline";
import type { Chat } from "@/lib/types";

/**
 * What a forked chat shows before its own first turn (ADR-0057): for a
 * native fork, the parent's turns up to the fork point (the agent session
 * branched, so those turns are still real history this chat continues
 * from); for a seeded fork, the summary the daemon gave the agent instead
 * of its own memory. Either way a divider marks where this chat starts.
 * Read-only: the inherited rows get none of the hover actions, so nothing
 * here can re-run or fork the parent's turns from this chat.
 */
export function ForkContext({
  chat,
  parentTitle,
  inherited,
  seed,
  seedFailed = false,
  loading,
  worktreePath,
  earlierTurns = 0,
  onLoadEarlier,
}: {
  chat: Chat;
  /** The parent chat's title, for the inherited block's label. */
  parentTitle: string;
  /** useForkSource's inherited runs (the parent's turns up to the fork point). */
  inherited: RunEntry[] | null;
  /** useForkSource's seed text; shown only for a seeded fork. */
  seed: string | null;
  /** The seed could not be fetched. */
  seedFailed?: boolean;
  loading: boolean;
  worktreePath?: string;
  /** Inherited runs whose transcript is not loaded yet (#1371); 0 hides the button. */
  earlierTurns?: number;
  /** Loads the next page of inherited turns' transcripts. */
  onLoadEarlier?: () => void;
}) {
  const fork = chat.fork;
  if (!fork) return null;
  const label = fork.kind === "retry" ? "Retry starts here" : "Forked here";

  return (
    <div className="space-y-4 pb-4">
      {loading ? (
        <InlineSpinner label="Loading earlier turns…" />
      ) : fork.mode === "native" ? (
        <section data-testid="fork-inherited" aria-label={`Earlier turns from ${parentTitle}`}>
          {earlierTurns > 0 && onLoadEarlier && (
            // #1371: only the newest page of the parent's turns is
            // backfilled; this fetches the next page.
            <div className="flex justify-center pb-3">
              <Button type="button" variant="outline" size="sm" data-testid="fork-load-earlier" onClick={onLoadEarlier}>
                Show earlier turns ({earlierTurns})
              </Button>
            </div>
          )}
          <div className="select-text opacity-60">
            <ul className="space-y-4">
              {(earlierTurns > 0 ? (inherited ?? []).slice(earlierTurns) : (inherited ?? [])).map((run) => (
                <RunTimeline key={run.id} run={run} detailLevel="overview" worktreePath={worktreePath} />
              ))}
            </ul>
          </div>
        </section>
      ) : (
        <SummarySentCard testId="fork-seed" errorTestId="fork-seed-error" summary={seed} failed={seedFailed} />
      )}
      <TimelineDivider testId="fork-divider" label={label} />
    </div>
  );
}
