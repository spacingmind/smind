import { useCallback, useRef, useState } from "react";

import { SummarySentCard, TimelineDivider } from "@/components/summary-sent-card";
import { providerBoundaryText, type ProviderBoundary as Boundary } from "@/lib/provider-boundary";

/**
 * The marker before a turn that ran on another provider than the turn before
 * it (#1147): a divider naming the new provider and how its session began,
 * and, when it was given a summary of the earlier turns, that summary behind
 * "Show the summary" (fetched on first open). Read-only and de-emphasised
 * like a fork's divider: no actions.
 */
export function ProviderBoundary({
  runId,
  boundary,
  providerLabel,
  loadSummary,
}: {
  runId: string;
  boundary: Boundary;
  /** The provider's display name (falls back to its id). */
  providerLabel?: string;
  /** run.carriedSummary for runId; omitted leaves the summary unloadable. */
  loadSummary?: (runId: string) => Promise<string>;
}) {
  const [summary, setSummary] = useState<string | null>(null);
  const [failed, setFailed] = useState(false);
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

  const label = providerBoundaryText(providerLabel || boundary.provider, boundary.carry);
  return (
    <li data-testid="provider-boundary" data-run-id={runId} data-carry={boundary.carry ?? ""} className="space-y-3 py-1">
      <TimelineDivider testId="provider-boundary-divider" label={label} />
      {boundary.carry === "summary" && (
        <SummarySentCard testId="provider-boundary-summary" errorTestId="provider-boundary-summary-error" summary={summary} failed={failed || !loadSummary} onOpen={open} />
      )}
    </li>
  );
}
