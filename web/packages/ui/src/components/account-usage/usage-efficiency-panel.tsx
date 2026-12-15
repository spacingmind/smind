import { useEffect, useMemo, useRef, useState } from "react";

import type { SettingsSectionContext } from "@/components/settings/settings-registry";
import { SettingsEmptyCard, SettingsGroup, SettingsStatStrip } from "@/components/settings/settings-layout";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { InlineSpinner } from "@/components/ui/inline-spinner";
import { StepGroup } from "@/components/ui/step-group";
import { useProviderCatalog } from "@/hooks/use-provider-catalog";
import {
  buildEfficiencyExportJson,
  formatEfficiencyBytes,
  formatEfficiencyFloat,
  formatEfficiencyInt,
  formatEfficiencyRatio,
  formatEfficiencyTTFT,
  summarizeEfficiencyReport,
} from "@/lib/account-usage/efficiency";
import { Icons } from "@/lib/icons";
import { providerLabel } from "@/lib/provider-catalog";
import type { EfficiencyAggregate, EfficiencyGroupBy, RunsEfficiencyReport, UsageRange } from "@/lib/types";
import { usageSince } from "@/lib/usage-format";

const GROUP_BY_OPTIONS: { value: EfficiencyGroupBy; label: string }[] = [
  { value: "profile", label: "Profile" },
  { value: "provider", label: "Provider" },
];

const RANGE_OPTIONS: { value: UsageRange; label: string }[] = [
  { value: "today", label: "Today" },
  { value: "7d", label: "7 days" },
  { value: "30d", label: "30 days" },
];

function isUnsupportedError(message: string): boolean {
  const lower = message.toLowerCase();
  return lower.includes("unknown method") || lower.includes("method not found");
}

function triggerJsonDownload(filename: string, contents: string): void {
  const blob = new Blob([contents], { type: "application/json;charset=utf-8" });
  const url = URL.createObjectURL(blob);
  const a = document.createElement("a");
  a.href = url;
  a.download = filename;
  document.body.appendChild(a);
  a.click();
  document.body.removeChild(a);
  URL.revokeObjectURL(url);
}

/**
 * Settings -> Usage -> Efficiency tab (issue #1171): per-profile and
 * per-provider efficiency aggregates computed from completed runs' stored
 * events and usage, with JSON export for A/B comparisons. Missing usage or
 * event data always reads "Unknown" and is never guessed as 0.
 */
export function UsageEfficiencyPanel({
  client,
  onExportJson,
}: Pick<SettingsSectionContext, "client"> & {
  /** Test seam / custom download hook; defaults to a browser JSON download. */
  onExportJson?: (json: string, filename: string) => void;
}) {
  const [groupBy, setGroupBy] = useState<EfficiencyGroupBy>("profile");
  const [range, setRange] = useState<UsageRange>("7d");
  const [report, setReport] = useState<RunsEfficiencyReport | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [loading, setLoading] = useState(true);
  const [refreshTick, setRefreshTick] = useState(0);
  const reqSeq = useRef(0);

  const { providers: providerList } = useProviderCatalog();

  useEffect(() => {
    if (!client) {
      setLoading(false);
      return;
    }
    const seq = ++reqSeq.current;
    setLoading(true);
    setError(null);
    client
      .call<RunsEfficiencyReport>("runs.efficiency", {
        groupBy,
        since: usageSince(range),
      })
      .then((res) => {
        if (seq !== reqSeq.current) return;
        setReport(res ?? { groupBy, aggregates: [], runs: [] });
        setLoading(false);
      })
      .catch((err) => {
        if (seq !== reqSeq.current) return;
        setError(err instanceof Error ? err.message : String(err));
        setLoading(false);
      });
  }, [client, groupBy, range, refreshTick]);

  const aggregates = report?.aggregates ?? [];
  const overview = useMemo(() => (report ? summarizeEfficiencyReport(report) : null), [report]);

  function groupLabel(row: EfficiencyAggregate): string {
    if (groupBy === "provider") return providerLabel(row.key, providerList);
    return row.label;
  }

  function handleExport() {
    if (!report) return;
    const json = buildEfficiencyExportJson(report);
    const filename = `smind-efficiency-${groupBy}-${range}.json`;
    if (onExportJson) {
      onExportJson(json, filename);
      return;
    }
    triggerJsonDownload(filename, json);
  }

  return (
    <div className="flex flex-col gap-6" data-testid="usage-efficiency-panel">
      <SettingsGroup
        title="Run efficiency"
        description="Turns, time to first token, tool fragmentation and cache misses after >60s gaps across completed runs"
        actions={
          <div className="flex items-center gap-1.5">
            <Button
              type="button"
              variant="outline"
              size="sm"
              data-testid="efficiency-export-json"
              disabled={!report || aggregates.length === 0}
              onClick={handleExport}
            >
              <Icons.download aria-hidden className="size-3.5" /> Export JSON
            </Button>
            <Button
              type="button"
              variant="ghost"
              size="sm"
              data-testid="efficiency-refresh"
              onClick={() => setRefreshTick((n) => n + 1)}
            >
              <Icons.refresh aria-hidden className="size-3.5" /> Refresh
            </Button>
          </div>
        }
        testId="settings-run-efficiency"
      >
        <div className="flex flex-wrap items-end gap-4 px-4 py-3">
          <div className="flex flex-col gap-1">
            <span className="text-ui-sm text-muted-foreground">Group by</span>
            <StepGroup
              groupLabel="efficiency-group-by"
              options={GROUP_BY_OPTIONS}
              value={groupBy}
              onChange={setGroupBy}
            />
          </div>
          <div className="flex flex-col gap-1">
            <span className="text-ui-sm text-muted-foreground">Range</span>
            <StepGroup
              groupLabel="efficiency-range"
              options={RANGE_OPTIONS}
              value={range}
              onChange={setRange}
            />
          </div>
        </div>

        {!loading && !error && overview && aggregates.length > 0 && (
          <>
            <SettingsStatStrip
              testId="efficiency-stat-strip"
              stats={[
                { label: "Completed runs", value: overview.runs.toLocaleString("en-US") },
                { label: "Avg turns", value: formatEfficiencyFloat(overview.avgTurns, 1) },
                {
                  label: overview.ttftEstimated ? "TTFT (est.)" : "TTFT",
                  value: formatEfficiencyTTFT(overview.ttftMedianMs, overview.ttftP90Ms, overview.ttftEstimated),
                },
                { label: "Cache hit", value: formatEfficiencyRatio(overview.cacheHitRatio) },
                { label: "Gap misses", value: formatEfficiencyInt(overview.gapCacheMisses) },
              ]}
            />

            {/* Desktop table (1280px+) */}
            <div className="hidden overflow-x-auto md:block" data-testid="efficiency-table-wrap">
              <table className="w-full text-ui-sm">
                <thead>
                  <tr className="text-left text-muted-foreground">
                    <th className="px-3 py-2 font-normal">{groupBy === "profile" ? "Profile" : "Provider"}</th>
                    <th className="px-3 py-2 text-right font-normal">Runs</th>
                    <th className="px-3 py-2 text-right font-normal">Avg turns</th>
                    <th className="px-3 py-2 text-right font-normal">TTFT (p50 / p90)</th>
                    <th className="px-3 py-2 text-right font-normal">Tools / turn</th>
                    <th className="px-3 py-2 text-right font-normal">Edit splits</th>
                    <th className="px-3 py-2 text-right font-normal">Shell searches</th>
                    <th className="px-3 py-2 text-right font-normal">Read bytes</th>
                    <th className="px-3 py-2 text-right font-normal">Cache hit</th>
                    <th className="px-3 py-2 text-right font-normal">Gap misses</th>
                  </tr>
                </thead>
                <tbody>
                  {aggregates.map((row) => (
                    <tr
                      key={`${row.groupBy}-${row.key}`}
                      data-testid={`efficiency-row-${row.key}`}
                      className="border-t border-border"
                    >
                      <td className="px-3 py-2 text-foreground">
                        <div className="font-medium">{groupLabel(row)}</div>
                        {row.runsWithUsage < row.runs && (
                          <div className="text-ui-xs text-muted-foreground">
                            {row.runsWithUsage}/{row.runs} with usage
                          </div>
                        )}
                      </td>
                      <td className="px-3 py-2 text-right tabular-nums text-foreground">
                        {row.runs.toLocaleString("en-US")}
                      </td>
                      <td className="px-3 py-2 text-right tabular-nums text-foreground">
                        {formatEfficiencyFloat(row.avgTurns, 1)}
                      </td>
                      <td
                        data-testid={`efficiency-ttft-${row.key}`}
                        className="px-3 py-2 text-right tabular-nums text-foreground whitespace-nowrap"
                      >
                        {formatEfficiencyTTFT(row.ttftMedianMs, row.ttftP90Ms, row.ttftEstimated)}
                      </td>
                      <td className="px-3 py-2 text-right tabular-nums text-foreground">
                        {formatEfficiencyFloat(row.avgToolCallsPerTurn, 2)}
                      </td>
                      <td className="px-3 py-2 text-right tabular-nums text-foreground">
                        {formatEfficiencyInt(row.sameFileEditSplits)}
                      </td>
                      <td className="px-3 py-2 text-right tabular-nums text-foreground">
                        {formatEfficiencyInt(row.readOnlyShellSearches)}
                      </td>
                      <td className="px-3 py-2 text-right tabular-nums text-foreground whitespace-nowrap">
                        {formatEfficiencyBytes(row.readBytes)}
                      </td>
                      <td
                        data-testid={`efficiency-cache-${row.key}`}
                        className="px-3 py-2 text-right tabular-nums text-foreground"
                      >
                        {formatEfficiencyRatio(row.cacheHitRatio)}
                      </td>
                      <td
                        data-testid={`efficiency-gap-misses-${row.key}`}
                        className="px-3 py-2 text-right tabular-nums text-foreground"
                      >
                        {formatEfficiencyInt(row.gapCacheMisses)}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>

            {/* Compact mobile cards (390px) — zero horizontal overflow */}
            <div className="flex flex-col divide-y divide-border md:hidden" data-testid="efficiency-cards-wrap">
              {aggregates.map((row) => (
                <div
                  key={`card-${row.groupBy}-${row.key}`}
                  data-testid={`efficiency-card-${row.key}`}
                  className="flex flex-col gap-2 px-4 py-3 text-ui-sm"
                >
                  <div className="flex items-baseline justify-between gap-2">
                    <span className="font-medium text-foreground truncate">{groupLabel(row)}</span>
                    <span className="shrink-0 tabular-nums text-ui-xs text-muted-foreground">
                      {row.runs.toLocaleString("en-US")} {row.runs === 1 ? "run" : "runs"}
                    </span>
                  </div>
                  <dl className="grid grid-cols-2 gap-x-4 gap-y-1.5 text-ui-xs">
                    <MetricPair label="Avg turns" value={formatEfficiencyFloat(row.avgTurns, 1)} />
                    <MetricPair label="Tools / turn" value={formatEfficiencyFloat(row.avgToolCallsPerTurn, 2)} />
                    <MetricPair
                      label="TTFT (p50/p90)"
                      value={formatEfficiencyTTFT(row.ttftMedianMs, row.ttftP90Ms, row.ttftEstimated)}
                    />
                    <MetricPair label="Cache hit" value={formatEfficiencyRatio(row.cacheHitRatio)} />
                    <MetricPair label="Edit splits" value={formatEfficiencyInt(row.sameFileEditSplits)} />
                    <MetricPair label="Shell searches" value={formatEfficiencyInt(row.readOnlyShellSearches)} />
                    <MetricPair label="Read bytes" value={formatEfficiencyBytes(row.readBytes)} />
                    <MetricPair label="Gap misses" value={formatEfficiencyInt(row.gapCacheMisses)} />
                  </dl>
                </div>
              ))}
            </div>

            {report?.truncated && (
              <p className="border-t border-border px-4 py-2 text-ui-xs text-muted-foreground" data-testid="efficiency-truncated">
                Showing the {report.runs.length.toLocaleString("en-US")} most recent completed runs in this range.
              </p>
            )}
          </>
        )}
      </SettingsGroup>

      {!client ? (
        <SettingsEmptyCard
          testId="efficiency-disconnected"
          title="Host disconnected"
          description="Connect to a daemon to inspect run efficiency."
        />
      ) : loading ? (
        <InlineSpinner label="Loading run efficiency…" />
      ) : error ? (
        <Alert
          variant={isUnsupportedError(error) ? "warning" : "error"}
          testId="efficiency-error"
          description={
            isUnsupportedError(error)
              ? "This daemon version does not report run efficiency yet."
              : error
          }
        />
      ) : aggregates.length === 0 ? (
        <SettingsEmptyCard
          testId="efficiency-empty"
          title="No completed runs in this range"
          description="Efficiency metrics appear after runs finish; try a longer range."
        />
      ) : null}
    </div>
  );
}

function MetricPair({ label, value }: { label: string; value: string }) {
  return (
    <div className="flex items-baseline justify-between gap-2">
      <dt className="text-muted-foreground">{label}</dt>
      <dd className="tabular-nums text-foreground text-right">{value}</dd>
    </div>
  );
}
