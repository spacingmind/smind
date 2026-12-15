import { useCallback, useRef, useState } from "react";

import { SummarySentCard, TimelineDivider } from "@/components/summary-sent-card";
import { Button } from "@/components/ui/button";
import { providerBoundaryText, type ProviderBoundary as Boundary } from "@/lib/provider-boundary";

/**
 * The marker before a turn that ran on another provider than the turn before
 * it (#1147, #1295): a divider naming the new provider and how its session
 * began, and, when it was given a summary of the earlier turns, that summary
 * behind "Show the summary" (fetched on first open). When `boundary.id` and
 * `onRewind` are supplied, offers a rewind action to retire turns from this
 * boundary onward without deleting history; without `onRewind`, stays
 * read-only with no buttons.
 */
export function ProviderBoundary({
  runId,
  boundary,
  providerLabel,
  loadSummary,
  onRewind,
  rewindDisabled = false,
}: {
  runId: string;
  boundary: Boundary;
  /** The provider's display name (falls back to its id). */
  providerLabel?: string;
  /** run.carriedSummary for runId; omitted leaves the summary unloadable. */
  loadSummary?: (runId: string) => Promise<string>;
  /** chat.rewind for boundary.id (#1295); omitted keeps the marker read-only. */
  onRewind?: (boundaryId: number) => Promise<void> | void;
  /** Disables the rewind button while a run is active or a rewind is in flight. */
  rewindDisabled?: boolean;
}) {
  const [summary, setSummary] = useState<string | null>(null);
  const [failed, setFailed] = useState(false);
  const [rewinding, setRewinding] = useState(false);
  const asked = useRef(false);
  const open = useCallback(() => {
    if (asked.current || !loadSummary) return;
    asked.current = true;
    setFailed(false);
    loadSummary(runId)
      .then((text) => setSummary(text))
      .catch(() => {
        // Say so: an empty summary would misstate what the agent received.
        // The next open tries again.
        asked.current = false;
        setFailed(true);
      });
  }, [loadSummary, runId]);

  const handleRewind = useCallback(() => {
    if (boundary.id === undefined || !onRewind || rewinding) return;
    setRewinding(true);
    Promise.resolve(onRewind(boundary.id)).finally(() => setRewinding(false));
  }, [boundary.id, onRewind, rewinding]);

  const label = providerBoundaryText(providerLabel || boundary.provider, boundary.carry, boundary.reason);
  const showRewind = boundary.id !== undefined && onRewind !== undefined;
  return (
    <li
      data-testid="provider-boundary"
      data-run-id={runId}
      data-carry={boundary.carry ?? ""}
      data-boundary-id={boundary.id !== undefined ? String(boundary.id) : ""}
      data-reason={boundary.reason ?? ""}
      className="space-y-3 py-1"
    >
      <div className="flex items-center gap-2">
        <div className="min-w-0 flex-1">
          <TimelineDivider testId="provider-boundary-divider" label={label} />
        </div>
        {showRewind && (
          <Button
            type="button"
            variant="ghost"
            size="sm"
            data-testid="provider-boundary-rewind"
            className="h-auto shrink-0 px-2 py-0.5 text-ui-xs text-foreground-muted hover:text-foreground"
            disabled={rewindDisabled || rewinding}
            onClick={handleRewind}
          >
            {rewinding ? "Rewinding…" : "Rewind to here"}
          </Button>
        )}
      </div>
      {boundary.carry === "summary" && (
        <SummarySentCard testId="provider-boundary-summary" errorTestId="provider-boundary-summary-error" summary={summary} failed={failed || !loadSummary} onOpen={open} />
      )}
    </li>
  );
}
