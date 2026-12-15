import { useState } from "react";

import { MessageAction } from "@/components/timeline/message-actions";
import { Button } from "@/components/ui/button";
import { InlineSpinner } from "@/components/ui/inline-spinner";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import {
  buildEfficiencyExportJson,
  formatEfficiencyBytes,
  formatEfficiencyFloat,
  formatEfficiencyInt,
  formatEfficiencyRatio,
  formatEfficiencyTTFT,
} from "@/lib/account-usage/efficiency";
import { Icons } from "@/lib/icons";
import type { RunEfficiency } from "@/lib/types";

/**
 * Per-run efficiency popover attached to a completed run's footer action bar
 * (issue #1171). Lazily loads `runs.efficiency` on open so timeline rendering
 * adds zero RPCs. Missing fields read "Unknown", never 0.
 */
export function RunEfficiencyPopover({
  runId,
  onLoadEfficiency,
}: {
  runId: string;
  onLoadEfficiency: (runId: string) => Promise<RunEfficiency>;
}) {
  const [open, setOpen] = useState(false);
  const [data, setData] = useState<RunEfficiency | null>(null);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [copied, setCopied] = useState(false);

  function handleOpenChange(next: boolean) {
    setOpen(next);
    if (next && !data && !loading) {
      setLoading(true);
      setError(null);
      onLoadEfficiency(runId)
        .then((res) => {
          setData(res);
          setLoading(false);
        })
        .catch((err) => {
          setError(err instanceof Error ? err.message : String(err));
          setLoading(false);
        });
    }
  }

  function handleCopyJson() {
    if (!data || !navigator.clipboard?.writeText) return;
    navigator.clipboard
      .writeText(buildEfficiencyExportJson(data))
      .then(() => {
        setCopied(true);
        setTimeout(() => setCopied(false), 1500);
      })
      .catch(() => {});
  }

  return (
    <Popover open={open} onOpenChange={handleOpenChange}>
      <PopoverTrigger asChild>
        <MessageAction
          label="Run efficiency"
          icon={<Icons.usage aria-hidden />}
          data-testid="run-efficiency-trigger"
          onClick={() => {}}
        />
      </PopoverTrigger>
      <PopoverContent align="end" aria-label="Run efficiency" className="w-72 p-3 text-ui-sm" data-testid="run-efficiency-popover">
        <div className="mb-2 flex items-center justify-between gap-2">
          <span className="font-medium text-foreground">Run efficiency</span>
          {data && (
            <Button
              type="button"
              variant="ghost"
              size="xs"
              data-testid="run-efficiency-copy-json"
              onClick={handleCopyJson}
            >
              <Icons.copy aria-hidden className="size-3" /> {copied ? "Copied" : "JSON"}
            </Button>
          )}
        </div>
        {loading ? (
          <InlineSpinner label="Loading…" />
        ) : error ? (
          <p className="text-ui-xs text-destructive" data-testid="run-efficiency-error">
            {error}
          </p>
        ) : data ? (
          <dl className="flex flex-col gap-1 text-ui-xs">
            <Row label="Turns" value={formatEfficiencyInt(data.turns)} />
            <Row
              label="TTFT (p50 / p90)"
              value={formatEfficiencyTTFT(data.ttftMedianMs, data.ttftP90Ms, data.ttftEstimated)}
            />
            <Row
              label="Tools / turn"
              value={
                data.toolCalls == null
                  ? "Unknown"
                  : `${formatEfficiencyInt(data.toolCalls)} (${formatEfficiencyFloat(data.toolCallsPerTurn, 2)}/turn)`
              }
            />
            <Row label="Same-file edit splits" value={formatEfficiencyInt(data.sameFileEditSplits)} />
            <Row label="Read-only shell searches" value={formatEfficiencyInt(data.readOnlyShellSearches)} />
            <Row label="Read bytes" value={formatEfficiencyBytes(data.readBytes)} />
            <Row label="Cache hit" value={formatEfficiencyRatio(data.cacheHitRatio)} />
            <Row label="Long gaps (>60s)" value={formatEfficiencyInt(data.longGaps)} />
            <Row label="Gap cache misses" value={formatEfficiencyInt(data.gapCacheMisses)} />
            {data.historyPruned && (
              <p className="mt-1 text-muted-foreground">Run history was pruned; event metrics are unknown.</p>
            )}
          </dl>
        ) : null}
      </PopoverContent>
    </Popover>
  );
}

function Row({ label, value }: { label: string; value: string }) {
  return (
    <div className="flex items-baseline justify-between gap-2">
      <dt className="text-muted-foreground">{label}</dt>
      <dd className="tabular-nums text-foreground text-right">{value}</dd>
    </div>
  );
}
