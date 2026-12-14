import { useQuery } from "@tanstack/react-query";
import { useEffect, useMemo, useRef, useState, type ReactNode } from "react";

import { ProviderPlanUsage } from "@/components/account-usage/provider-plan-usage";
import { UsageMessage } from "@/components/account-usage/usage-body";
import { UsageList } from "@/components/account-usage/usage-list";
import { useUsageSurface } from "@/components/account-usage/use-usage-surface";
import { SettingsEmptyCard, SettingsGroup } from "@/components/settings/settings-layout";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { InlineSpinner } from "@/components/ui/inline-spinner";
import { StepGroup } from "@/components/ui/step-group";
import { runListQueryOptions } from "@/hooks/use-observed-model";
import { useProviderCatalog } from "@/hooks/use-provider-catalog";
import { useProviderUsage } from "@/hooks/use-provider-usage";
import { useWorkspaceTree } from "@/hooks/use-workspace-tree";
import {
  ALL_PROVIDERS,
  HISTORY_DAYS,
  RECENT_SESSION_LIMIT,
  RUN_RETENTION_CAP,
  dailyPoints,
  formatCacheShare,
  historyDays,
  modelLabel,
  providersInResults,
  providersInRuns,
  recentSessions,
  viewerTimeZone,
  type DailyPoint,
  type HistoryDay,
  type RecentSession,
  type TokenValue,
} from "@/lib/account-usage/history";
import { isUnknownMethod } from "@/lib/account-usage/query";
import { Icons } from "@/lib/icons";
import { providerIdentity, providerLabel, type ServedProvider } from "@/lib/provider-catalog";
import type { UsageSummaryRow } from "@/lib/types";
import { formatTokens } from "@/lib/usage-format";
import { cn } from "@/lib/utils";
import type { WsClient } from "@/lib/ws-client";

/** The three charted series. Reasoning is not one: some providers count it inside output. */
const SERIES: { field: "inputTokens" | "cacheReadTokens" | "outputTokens"; label: string; swatch: string }[] = [
  { field: "inputTokens", label: "Input", swatch: "bg-foreground" },
  { field: "cacheReadTokens", label: "Cache reads", swatch: "bg-foreground-muted" },
  { field: "outputTokens", label: "Output", swatch: "bg-primary" },
];

/** The day reads of one load: the window they cover, each day's answer (null = that day failed) and when. */
interface DailyData {
  days: HistoryDay[];
  results: (UsageSummaryRow[] | null)[];
  loadedAt: number;
}

interface DailyState {
  /** The last good answer, kept on screen while a refresh runs or after it fails. */
  data: DailyData | null;
  loading: boolean;
  error: string | null;
  unsupported: boolean;
}

const INITIAL_DAILY: DailyState = { data: null, loading: true, error: null, unsupported: false };

function errorText(err: unknown): string {
  return err instanceof Error ? err.message : String(err);
}

/**
 * The window's day reads: one `usage.summary` (scope runs, groupBy provider, since/until a local day) per day,
 * so HISTORY_DAYS calls per load or Refresh and none on a provider switch -- every pane slices the same
 * answers. A late answer from an earlier load (or another daemon) never replaces a newer one.
 */
function useDailyHistory(client: WsClient | null, refreshTick: number): DailyState {
  const [state, setState] = useState<DailyState>(INITIAL_DAILY);
  const seq = useRef(0);
  const lastClient = useRef<WsClient | null>(client);

  useEffect(() => {
    const seqNow = ++seq.current;
    // Another daemon's history is not this one's: drop it rather than show it as "last good".
    const switched = lastClient.current !== client;
    lastClient.current = client;
    if (!client) {
      setState({ data: null, loading: false, error: null, unsupported: false });
      return;
    }
    setState((prev) => ({ data: switched ? null : prev.data, loading: true, error: null, unsupported: false }));
    const days = historyDays(new Date());
    void Promise.allSettled(
      days.map((day) =>
        client.call<UsageSummaryRow[] | null>("usage.summary", {
          scope: "runs",
          groupBy: "provider",
          since: day.start.toISOString(),
          until: day.end.toISOString(),
        }),
      ),
    ).then((settled) => {
      if (seqNow !== seq.current) return;
      const failures = settled.flatMap((s) => (s.status === "rejected" ? [s.reason as unknown] : []));
      if (failures.some(isUnknownMethod)) {
        setState({ data: null, loading: false, error: null, unsupported: true });
        return;
      }
      if (failures.length === settled.length) {
        setState((prev) => ({ ...prev, loading: false, error: errorText(failures[0]) }));
        return;
      }
      setState({
        data: {
          days,
          results: settled.map((s) => (s.status === "fulfilled" ? (s.value ?? []) : null)),
          loadedAt: Date.now(),
        },
        loading: false,
        error: null,
        unsupported: false,
      });
    });
  }, [client, refreshTick]);

  return state;
}

/** The runtime provider id an account-vocabulary provider (anthropic, openai, ...) runs as. */
function runtimeIdOf(accountProvider: string, providers: readonly ServedProvider[]): string {
  return providers.find((p) => p.accountProvider === accountProvider)?.id ?? providerIdentity(accountProvider)?.runtimeId ?? accountProvider;
}

/** The account-vocabulary id of a runtime provider, when it has one. */
function accountProviderOf(runtimeId: string, providers: readonly ServedProvider[]): string | undefined {
  return providers.find((p) => p.id === runtimeId)?.accountProvider ?? providerIdentity(runtimeId)?.accountProvider;
}

function formatDay(day: HistoryDay): string {
  const label = day.start.toLocaleDateString(undefined, { weekday: "short", month: "short", day: "numeric" });
  return day.today ? `${label} (today, so far)` : label;
}

function formatClock(ms: number): string {
  return new Date(ms).toLocaleTimeString(undefined, { hour: "numeric", minute: "2-digit" });
}

function formatActivity(ms: number): string {
  return new Date(ms).toLocaleString(undefined, { month: "short", day: "numeric", hour: "numeric", minute: "2-digit" });
}

/** A token cell: compact value with the exact one as its title, "Unavailable" when unreported, "(partial)" when incomplete. */
function TokenCell({ value, testId }: { value: TokenValue; testId?: string }) {
  if (value.value === null) {
    return (
      <span data-testid={testId} title="Not reported" className="text-foreground-muted">
        Unavailable
      </span>
    );
  }
  return (
    <span data-testid={testId} title={formatTokens(value.value, "full") + (value.partial ? " (partial: not every run reported it)" : "")}>
      {formatTokens(value.value, "compact")}
      {value.partial && <span className="text-foreground-muted"> (partial)</span>}
    </span>
  );
}

function dayStatusText(point: DailyPoint): string {
  if (point.status === "unavailable") return "Unavailable: this day could not be read";
  if (point.status === "none") return point.day.today ? "No recorded usage yet" : "No recorded usage";
  const partial = [point.inputTokens, point.outputTokens, point.cacheReadTokens, point.cacheWriteTokens].some((v) => v.partial || v.value === null);
  if (point.day.today) return partial ? "In progress, partial" : "In progress";
  return partial ? "Partial: some counts were not reported" : "Recorded";
}

/** The daily bars: three side-by-side series per day (never stacked, so no total adds inclusive fields twice). */
function DailyChart({ points, timeZone }: { points: DailyPoint[]; timeZone: string }) {
  const max = Math.max(1, ...points.flatMap((p) => SERIES.map((s) => p[s.field].value ?? 0)));
  const summary = `Daily tokens for the last ${points.length} days in ${timeZone}: ${points
    .map((p) => `${formatDay(p.day)}, ${dayStatusText(p).toLowerCase()}`)
    .join("; ")}. The table below lists every value.`;
  return (
    <div className="flex flex-col gap-2">
      <ul className="flex flex-wrap gap-3 text-ui-sm text-foreground-muted" aria-label="Chart legend">
        {SERIES.map((s) => (
          <li key={s.field} className="inline-flex items-center gap-1.5">
            <span aria-hidden className={cn("inline-block size-2.5 rounded-sm", s.swatch)} />
            {s.label}
          </li>
        ))}
      </ul>
      <div role="img" aria-label={summary} data-testid="usage-history-chart" className="grid grid-cols-7 gap-1 sm:gap-2">
        {points.map((point) => (
          <div key={point.day.key} data-testid={`usage-history-day-${point.day.key}`} data-status={point.status} className="flex min-w-0 flex-col items-center gap-1">
            <div
              aria-hidden
              className={cn(
                "flex h-28 w-full items-end justify-center gap-0.5 rounded-md px-0.5",
                point.status === "unavailable" && "border border-dashed border-border",
              )}
            >
              {point.status === "unavailable" ? (
                <span className="self-center text-ui-sm text-foreground-muted">n/a</span>
              ) : (
                SERIES.map((s) => {
                  const value = point[s.field].value;
                  const height = value === null ? 0 : Math.max(value > 0 ? 2 : 0, Math.round((value / max) * 100));
                  return (
                    <div
                      key={s.field}
                      className={cn(
                        "w-full max-w-3 rounded-t-sm",
                        value === null ? "h-full border border-dashed border-border" : s.swatch,
                        point[s.field].partial && "opacity-60",
                      )}
                      style={value === null ? undefined : { height: `${height}%` }}
                    />
                  );
                })
              )}
            </div>
            <span aria-hidden className={cn("truncate text-ui-sm text-foreground-muted", point.day.today && "text-foreground")}>
              {point.day.start.toLocaleDateString(undefined, { weekday: "short" })}
            </span>
          </div>
        ))}
      </div>
    </div>
  );
}

/** The chart's text alternative: every day's numbers and status, in a native disclosure (keyboard and touch). */
function DailyTable({ points }: { points: DailyPoint[] }) {
  return (
    <details className="rounded-xl border border-border bg-card" data-testid="usage-history-daily-table">
      <summary className="cursor-pointer px-4 py-2 text-ui-sm text-foreground">Daily values as a table</summary>
      <div className="overflow-x-auto">
        <table className="w-full text-ui-sm">
          <caption className="sr-only">Daily recorded tokens</caption>
          <thead>
            <tr className="text-left text-muted-foreground">
              <th scope="col" className="px-3 py-2 font-normal">Day</th>
              <th scope="col" className="px-3 py-2 text-right font-normal">Runs</th>
              <th scope="col" className="px-3 py-2 text-right font-normal">Input</th>
              <th scope="col" className="px-3 py-2 text-right font-normal">Cache reads</th>
              <th scope="col" className="px-3 py-2 text-right font-normal">Cache writes</th>
              <th scope="col" className="px-3 py-2 text-right font-normal">Output</th>
              <th scope="col" className="px-3 py-2 font-normal">Status</th>
            </tr>
          </thead>
          <tbody>
            {points.map((point) => (
              <tr key={point.day.key} className="border-t" data-testid={`usage-history-row-${point.day.key}`}>
                <th scope="row" className="px-3 py-2 text-left font-normal text-foreground">{formatDay(point.day)}</th>
                <td className="px-3 py-2 text-right tabular-nums">{point.runs === null ? "Unavailable" : point.runs.toLocaleString("en-US")}</td>
                {point.status === "unavailable" ? (
                  <td colSpan={4} className="px-3 py-2 text-right text-foreground-muted">Unavailable</td>
                ) : (
                  <>
                    <td className="px-3 py-2 text-right tabular-nums"><TokenCell value={point.inputTokens} /></td>
                    <td className="px-3 py-2 text-right tabular-nums"><TokenCell value={point.cacheReadTokens} /></td>
                    <td className="px-3 py-2 text-right tabular-nums"><TokenCell value={point.cacheWriteTokens} /></td>
                    <td className="px-3 py-2 text-right tabular-nums"><TokenCell value={point.outputTokens} /></td>
                  </>
                )}
                <td className="px-3 py-2 text-foreground-muted" data-testid="usage-history-day-status">{dayStatusText(point)}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </details>
  );
}

/** A section heading with its loading/refreshing line, so the structure stays put while data arrives. */
function HistorySection({ title, status, testId, children }: { title: string; status?: ReactNode; testId: string; children: ReactNode }) {
  return (
    <section className="flex flex-col gap-2" data-testid={testId} aria-label={title}>
      <div className="flex flex-wrap items-baseline justify-between gap-2">
        <h3 className="text-ui-base font-medium text-foreground">{title}</h3>
        {status}
      </div>
      {children}
    </section>
  );
}

/** Reserves the final height of a section while its first answer is pending. */
function Placeholder({ label, testId }: { label: string; testId: string }) {
  return (
    <div data-testid={testId} aria-busy="true" className="flex h-40 items-center justify-center rounded-xl border border-dashed border-border">
      <InlineSpinner label={label} />
    </div>
  );
}

/** A provider pane's plan cards: the existing account and provider-instance cards, read from the cache only. */
function ProviderPlanCards({ provider, providers }: { provider: string; providers: readonly ServedProvider[] }) {
  // touch: false -- the history pane is not a touching surface: it shows what the cache holds and adds no
  // upstream usage call. Refresh on a card still goes through the daemon's own refresh budget.
  const surface = useUsageSurface({ touch: false });
  const providerUsage = useProviderUsage({ touch: false });
  const accountProvider = accountProviderOf(provider, providers);
  const accounts = surface.snapshot.reports.filter((r) => r.provider === provider || (accountProvider !== undefined && r.provider === accountProvider));
  const hasInstance = providerUsage.supports && providerUsage.enabled && providerUsage.reports.some((r) => r.instanceId === provider);
  if (accounts.length === 0 && !hasInstance) {
    if (surface.snapshot.phase === "loading") {
      return <InlineSpinner label="Loading plan usage…" />;
    }
    if (surface.snapshot.phase === "error") {
      // The cached read failed: its own remedy is the surface's retry, which re-lists as `cached` (no upstream call).
      return (
        <Alert variant="error" testId="usage-history-plan-error" title="Couldn't load plan usage" description={surface.snapshot.error ?? undefined}>
          <Button type="button" variant="outline" size="sm" onClick={surface.retry}>
            Try again
          </Button>
        </Alert>
      );
    }
    return <UsageMessage testId="usage-history-no-plan">No plan usage is reported for this provider. Plan usage lists every account.</UsageMessage>;
  }
  return (
    <div className="flex flex-col gap-3" data-testid="usage-history-plan">
      {accounts.length > 0 && (
        <UsageList
          reports={accounts}
          displayAs={surface.displayAs}
          refreshing={surface.snapshot.refreshing}
          failed={surface.snapshot.failed}
          pressedAt={surface.snapshot.pressedAt}
          onRefreshOne={surface.refreshOne}
        />
      )}
      {hasInstance && <ProviderPlanUsage instanceId={provider} />}
    </div>
  );
}

function SessionsTable({ sessions, taskName }: { sessions: RecentSession[]; taskName: (taskId: number) => string }) {
  return (
    <div className="overflow-x-auto rounded-xl border border-border bg-card">
      <table className="w-full text-ui-sm" data-testid="usage-history-sessions">
        <caption className="sr-only">Recent sessions, grouped by chat</caption>
        <thead>
          <tr className="text-left text-muted-foreground">
            <th scope="col" className="px-3 py-2 font-normal">Chat</th>
            <th scope="col" className="px-3 py-2 font-normal">Last activity</th>
            <th scope="col" className="px-3 py-2 font-normal">Model</th>
            <th scope="col" className="px-3 py-2 text-right font-normal">Input</th>
            <th scope="col" className="px-3 py-2 text-right font-normal">Output</th>
            <th scope="col" className="px-3 py-2 text-right font-normal">Cache reads</th>
            <th scope="col" className="px-3 py-2 text-right font-normal">Cache share</th>
          </tr>
        </thead>
        <tbody>
          {sessions.map((s) => {
            const model = modelLabel(s);
            const share = formatCacheShare(s.cacheShare);
            return (
              <tr key={s.chatId} className="border-t" data-testid={`usage-history-session-${s.chatId}`}>
                <th scope="row" className="px-3 py-2 text-left font-normal text-foreground">
                  <span className="block">{taskName(s.taskId)}</span>
                  <span className="block text-foreground-muted">
                    Chat #{s.chatId} · {s.runs === 1 ? "1 run" : `${s.runs} runs`}
                    {s.inProgress && " · running"}
                  </span>
                </th>
                <td className="whitespace-nowrap px-3 py-2 text-foreground">{formatActivity(s.lastActivityMs)}</td>
                <td className="px-3 py-2 text-foreground" title={model.title} data-testid="usage-history-session-model">
                  {model.text}
                </td>
                <td className="px-3 py-2 text-right tabular-nums"><TokenCell value={s.inputTokens} testId="usage-history-session-input" /></td>
                <td className="px-3 py-2 text-right tabular-nums"><TokenCell value={s.outputTokens} testId="usage-history-session-output" /></td>
                <td className="px-3 py-2 text-right tabular-nums"><TokenCell value={s.cacheReadTokens} testId="usage-history-session-cache" /></td>
                <td className="px-3 py-2 text-right tabular-nums" title={share.title} data-testid="usage-history-session-share">
                  {share.text}
                </td>
              </tr>
            );
          })}
        </tbody>
      </table>
    </div>
  );
}

/**
 * Settings -> Usage -> History (issue #1131): All providers or one provider's pane over one fixed window --
 * the last HISTORY_DAYS local days -- and one source, smind's recorded runs. A provider pane adds that
 * provider's existing plan cards (read from the cache; this tab adds no plan usage call). Daily tokens come
 * from `usage.summary` per day; recent sessions from the shared `run.list` entry, a capped in-memory sample.
 * No cost is shown here: estimates stay in Token usage, with their caveat.
 */
export function UsageHistoryBlock({ client }: { client: WsClient | null }) {
  const [provider, setProvider] = useState<string>(ALL_PROVIDERS);
  const [refreshTick, setRefreshTick] = useState(0);
  const daily = useDailyHistory(client, refreshTick);
  const runsQuery = useQuery(runListQueryOptions(client));
  const { providers: providerList } = useProviderCatalog();
  const usageSurface = useUsageSurface({ touch: false });
  const providerUsage = useProviderUsage({ touch: false });
  const { workspaces } = useWorkspaceTree();
  const timeZone = useMemo(() => viewerTimeZone(), []);

  // The window every section shows: the loaded day reads' own, else today's (before the first answer).
  const days = useMemo(() => daily.data?.days ?? historyDays(new Date()), [daily.data]);
  const since = days[0].start;
  const until = days[days.length - 1].end;

  const providerOptions = useMemo(() => {
    const ids = new Set<string>([
      ...providersInResults(daily.data?.results ?? []),
      ...providersInRuns(runsQuery.data, since, until),
      ...providerUsage.reports.map((r) => r.instanceId),
      ...usageSurface.snapshot.reports.map((r) => runtimeIdOf(r.provider, providerList)),
    ]);
    // A selected provider that drops out (no history after a refresh) stays selectable instead of jumping.
    if (provider !== ALL_PROVIDERS) ids.add(provider);
    const sorted = [...ids].filter((id) => id !== "").sort((a, b) => providerLabel(a, providerList).localeCompare(providerLabel(b, providerList)));
    return [{ value: ALL_PROVIDERS, label: "All providers" }, ...sorted.map((id) => ({ value: id, label: providerLabel(id, providerList) }))];
  }, [daily.data, runsQuery.data, since, until, providerUsage.reports, usageSurface.snapshot.reports, providerList, provider]);

  const points = useMemo(() => (daily.data ? dailyPoints(daily.data.days, daily.data.results, provider) : null), [daily.data, provider]);
  const sessions = useMemo(
    () => (runsQuery.data ? recentSessions(runsQuery.data, { since, until, provider }) : null),
    [runsQuery.data, provider, since, until],
  );

  const taskNames = useMemo(() => {
    const names = new Map<number, string>();
    for (const w of workspaces ?? []) {
      for (const t of [...w.ungroupedTasks, ...w.spaces.flatMap((sp) => sp.tasks)]) {
        names.set(t.ID, `${t.Title || `Task #${t.ID}`} · ${w.Title || `Workspace #${w.ID}`}`);
      }
    }
    return names;
  }, [workspaces]);

  const refresh = () => {
    setRefreshTick((n) => n + 1);
    void runsQuery.refetch();
  };
  const refreshing = daily.loading || runsQuery.isFetching;
  const providerName = provider === ALL_PROVIDERS ? "all providers" : providerLabel(provider, providerList);
  const rangeText = `${formatDay(days[0]).replace(/ \(today, so far\)$/, "")} – ${days[days.length - 1].start.toLocaleDateString(undefined, { month: "short", day: "numeric" })}`;
  const anyPartial = (points ?? []).some((p) => p.status === "recorded" && [p.inputTokens, p.outputTokens, p.cacheReadTokens].some((v) => v.partial || v.value === null));
  const anyUnavailable = (points ?? []).some((p) => p.status === "unavailable");
  const dailyEmpty = points !== null && points.every((p) => p.status === "none");

  if (!client) {
    return (
      <SettingsGroup title="History" description="Recorded smind activity per provider" testId="settings-usage-history">
        <SettingsEmptyCard
          testId="usage-history-disconnected"
          title="Not connected to a host"
          description="History is read from the host's own records. It loads again when the connection is back."
        />
      </SettingsGroup>
    );
  }

  return (
    <SettingsGroup
      title="History"
      description="Recorded smind activity per provider"
      actions={
        <Button type="button" variant="ghost" size="sm" data-testid="usage-history-refresh" onClick={refresh} aria-busy={refreshing}>
          <Icons.refresh aria-hidden className="size-3.5" /> Refresh
        </Button>
      }
      testId="settings-usage-history"
    >
      <div className="flex flex-col gap-5 px-4 py-3">
        <div className="flex flex-col gap-2">
          <StepGroup wrap groupLabel="usage-history-provider" options={providerOptions} value={provider} onChange={setProvider} />
          <p className="text-ui-sm text-foreground-muted" data-testid="usage-history-scope">
            Showing {providerName}, last {HISTORY_DAYS} days ({rangeText}). Days run midnight to midnight in {timeZone}. Source:
            runs smind recorded, bucketed by when each run started; work outside smind is not included.
          </p>
        </div>

        {provider !== ALL_PROVIDERS && (
          <HistorySection title="Plan usage" testId="usage-history-plan-section">
            <ProviderPlanCards provider={provider} providers={providerList} />
          </HistorySection>
        )}

        <HistorySection
          title="Daily tokens"
          testId="usage-history-daily"
          status={
            daily.data && daily.loading ? (
              <InlineSpinner label="Refreshing…" />
            ) : daily.data ? (
              <span className="text-ui-sm text-foreground-muted" data-testid="usage-history-daily-freshness">
                Loaded {formatClock(daily.data.loadedAt)}
              </span>
            ) : null
          }
        >
          {daily.unsupported ? (
            <UsageMessage testId="usage-history-unsupported">This host cannot report usage history. Update smind on the host to see it.</UsageMessage>
          ) : daily.error && !daily.data ? (
            <Alert variant="error" testId="usage-history-daily-error" title="Couldn't load daily usage" description={daily.error}>
              <Button type="button" variant="outline" size="sm" onClick={refresh}>
                Try again
              </Button>
            </Alert>
          ) : !points ? (
            <Placeholder label="Loading daily usage…" testId="usage-history-daily-loading" />
          ) : (
            <>
              {daily.error && (
                <Alert variant="warning" testId="usage-history-daily-stale" title="Refresh failed; showing the last loaded days" description={daily.error}>
                  <Button type="button" variant="outline" size="sm" onClick={refresh}>
                    Try again
                  </Button>
                </Alert>
              )}
              {anyUnavailable && (
                <Alert variant="warning" testId="usage-history-daily-partial-failure" title="Some days could not be read" description="Those days show as unavailable, not as zero.">
                  <Button type="button" variant="outline" size="sm" onClick={refresh}>
                    Try again
                  </Button>
                </Alert>
              )}
              {dailyEmpty ? (
                <SettingsEmptyCard
                  testId="usage-history-daily-empty"
                  title="No recorded usage in these days"
                  description="Every day was read and holds no recorded runs for this selection."
                />
              ) : (
                <DailyChart points={points} timeZone={timeZone} />
              )}
              <DailyTable points={points} />
              <p className="text-ui-sm text-foreground-muted">
                Series sit side by side and are never added together: some providers count cache reads inside input or reasoning inside
                output. {anyPartial && <span data-testid="usage-history-daily-partial-note">Faded bars and “partial” values are incomplete: a provider did not report that count for every run.</span>}
              </p>
            </>
          )}
        </HistorySection>

        <HistorySection
          title="Recent sessions"
          testId="usage-history-recent"
          status={runsQuery.data && runsQuery.isFetching ? <InlineSpinner label="Refreshing…" /> : null}
        >
          {runsQuery.error && !runsQuery.data ? (
            <Alert variant="error" testId="usage-history-sessions-error" title="Couldn't load recent sessions" description={errorText(runsQuery.error)}>
              <Button type="button" variant="outline" size="sm" onClick={refresh}>
                Try again
              </Button>
            </Alert>
          ) : !sessions ? (
            <Placeholder label="Loading recent sessions…" testId="usage-history-sessions-loading" />
          ) : sessions.sessions.length === 0 ? (
            <SettingsEmptyCard
              testId="usage-history-sessions-empty"
              title="No recent sessions in these days"
              description={`The host's recent runs hold no chat for this selection. It keeps up to ${RUN_RETENTION_CAP} finished runs in memory, so older chats are not listed here.`}
            />
          ) : (
            <>
              <SessionsTable sessions={sessions.sessions} taskName={(id) => taskNames.get(id) ?? `Task #${id}`} />
              <p className="text-ui-sm text-foreground-muted" data-testid="usage-history-sessions-note">
                {sessions.totalChats > sessions.sessions.length
                  ? `The ${sessions.sessions.length} most recent of ${sessions.totalChats} chats. `
                  : `${sessions.totalChats === 1 ? "1 chat" : `${sessions.totalChats} chats`}. `}
                Grouped by chat; each run counts once. A recent sample from the runs the host keeps in memory (up to {RUN_RETENTION_CAP}{" "}
                finished runs), not complete history{sessions.sampleCapped ? ": the host is at that limit, so older chats in these days are missing" : ""}.
                Cache share is cache reads ÷ (input + cache reads + cache writes). Totals per day are in Daily tokens; cost estimates are in
                Token usage. At most {RECENT_SESSION_LIMIT} chats are listed.
              </p>
            </>
          )}
        </HistorySection>
      </div>
    </SettingsGroup>
  );
}
