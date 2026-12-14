import type { ReactNode } from "react";
import { useTicker } from "@/hooks/use-ticker";

import { RunProvenance, provenanceSha } from "@/components/timeline/run-provenance";
import { Button } from "@/components/ui/button";
import { StatusDot } from "@/components/ui/status-dot";
import {
  describeRunFooter,
  resolveRunModelLabel,
  type RunModelLabels,
  type RunFooterRun,
} from "@/components/timeline/run-footer-model";
import { RunFailoverButtons, RunFailoverNotes, hasFailoverActions, type RunFailover } from "@/components/timeline/run-failover-actions";
import { hasFutureReset, isRateLimitedRun } from "@/lib/rate-limit";
import { cn } from "@/lib/utils";

/**
 * A run footer that reads like a sentence (readable run footers): the
 * status word, provider id and token counts are gone; what stays is a
 * human duration, the model's human label, the compact cost, and -- for
 * an abnormal ending -- the sentence and a Continue/Retry button. All
 * wording is decided by describeRunFooter (see run-footer-model.ts); this
 * component only renders it, plus the relative-age and rate-limit tickers
 * a pure view model can't own. A live run renders nothing here -- its
 * state lives in the one run-state line under the composer
 * (chat-surface-ui decision 1).
 */
export function RunFooter<T extends RunFooterRun>({
  run,
  providerLabels,
  modelLabels,
  isLatest = false,
  onContinue,
  onRerun,
  failover,
  children,
}: {
  run: T;
  /** provider.list's id→label map ("label ?? id", run-config IA). */
  providerLabels?: Record<string, string>;
  /** `${provider}/${modelId}` → human label; `${provider}/` → that provider's default-model label. */
  modelLabels?: RunModelLabels;
  /** Continue/Retry are offered on the chat's latest run only. */
  isLatest?: boolean;
  /** Continue: re-submits with the prompt "Continue" on the run's own config (task-detail wires it). */
  onContinue?: (run: T) => void;
  /** Retry: the existing Re-run path, offered on a failed latest run. */
  onRerun?: (run: T) => void;
  /** ADR-0041 F2: the rate-limited footer's Retry-on-fallback / Wait actions and the continued-on links; omitted hides them all. */
  failover?: RunFailover<T>;
  /** The hover action bar (copy / re-run) -- rendered as-is at the end of the line. */
  children?: ReactNode;
}) {
  const running = run.status === "running";
  // The tickers only force a re-render; `now` is read fresh each render so an
  // unrelated re-render never works from a stale tick. An age label needs
  // 30 s only in its first hour, then 5 min, and stops for good once it has
  // become a plain date.
  const ageMs = run.finishedAt ? Date.now() - Date.parse(run.finishedAt) : NaN;
  useTicker(!running && ageMs >= 0 && ageMs < AGE_TICK_STOPS_MS ? (ageMs < HOUR_MS ? 30_000 : 300_000) : null);
  // A rate-limited footer with a reset still ahead re-evaluates once a minute (the sentence flips to "limit has reset"); no other footer owns this timer.
  useTicker(isRateLimitedRun(run) && hasFutureReset(run.failureResetAt, new Date()) ? MINUTE_TICK_MS : null);
  const now = new Date();

  // The live run's "Working…" line lives under the composer; the transcript footer only states how a run ended.
  if (running) return null;

  const modelLabel = resolveRunModelLabel(run, modelLabels, providerLabels?.[run.provider]);
  const view = describeRunFooter(run, { now, modelLabel });
  // With failover actions the buttons get their own row under the sentence (see below), so a wrapped line never starts with a segment dot.
  const failoverRow = view.action === "retry" && isLatest && failover !== undefined && hasFailoverActions(run, failover, now);

  return (
    <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-ui-sm text-foreground-muted" data-testid="run-footer">
      <div
        role="group"
        aria-label={view.ariaLabel}
        className={cn(
          "flex min-w-0 flex-wrap items-center gap-x-3 gap-y-1 sm:gap-x-2 transition-opacity",
          view.kind === "done" &&
            "opacity-70 group-has-[:focus-visible]/answer:opacity-100 group-hover/answer:opacity-100 [@media(hover:none)]:opacity-100",
        )}
        data-testid="run-meta"
        data-transcript-meta={view.kind === "done" ? "routine" : undefined}
        data-status={run.status}
        data-disposition={run.disposition}
        data-failure-kind={run.failureKind}
      >
        {view.sentence !== undefined && (
          <span
            className={cn(SEGMENT, "gap-1.5", view.tone === "warning" && "text-warning-text", view.tone === "danger" && "text-destructive")}
          >
            {view.tone !== "neutral" && <StatusDot status={view.tone === "danger" ? "danger" : "warning"} />}
            <span data-testid="run-stop-reason" data-tone={view.tone}>
              {view.sentence}
            </span>
            {view.action === "continue" && isLatest && onContinue && (
              <Button
                type="button"
                variant="outline"
                size="xs"
                data-testid="run-continue"
                className="ml-1"
                onClick={() => onContinue(run)}
              >
                Continue
              </Button>
            )}
            {view.action === "retry" && isLatest && onRerun && !failoverRow && (
              <Button
                type="button"
                variant="outline"
                size="xs"
                data-testid="run-retry"
                className="ml-1"
                onClick={() => onRerun(run)}
              >
                Retry
              </Button>
            )}
          </span>
        )}
        {failover && <RunFailoverNotes run={run} failover={failover} segmentClass={SEGMENT} providerLabels={providerLabels} />}
        {view.model && (
          <span data-testid="run-model" title={modelTitle(run)} className={cn(SEGMENT, "min-w-0")}>
            <span className="truncate">{view.model}</span>
          </span>
        )}
        {run.appliedEffort && (
          <span data-testid="run-effort" className={SEGMENT}>
            {run.effortUnconfirmed ? `effort ${run.appliedEffort} (requested)` : `effort ${run.appliedEffort}`}
          </span>
        )}
        {view.duration && (
          <span data-testid="run-elapsed" title={view.durationTitle ?? undefined} className={SEGMENT}>
            {view.duration}
          </span>
        )}
        {provenanceSha(run.status, run.baseSha, run.headSha) !== undefined && (
          <span className={SEGMENT}>
            <RunProvenance baseSha={run.baseSha} headSha={run.headSha} dirty={run.dirty} status={run.status} />
          </span>
        )}
        {view.age && (
          <time data-testid="run-age" dateTime={run.finishedAt} title={view.age.title} className={cn(SEGMENT, "shrink-0")}>
            {view.age.label}
          </time>
        )}
        {run.traceId && (
          <span data-testid="run-trace-id" title={run.traceId} className={SEGMENT}>
            trace {run.traceId.slice(0, 12)}
          </span>
        )}
      </div>
      {failoverRow && failover && (
        // order-last + basis-full: a full-width row under the meta line. The hover actions (children) live in this row, so the
        // footer is the meta line plus one action row instead of the icons floating on a row of their own.
        <div className="order-last flex basis-full flex-wrap items-center gap-1" data-testid="run-failover-actions">
          {onRerun && (
            <Button type="button" variant="outline" size="xs" data-testid="run-retry" onClick={() => onRerun(run)}>
              Retry
            </Button>
          )}
          <RunFailoverButtons run={run} failover={failover} now={now} />
          {children}
        </div>
      )}
      {!(failoverRow && failover) && children}
    </div>
  );
}

/** One footer segment: from `sm` up a middle dot before every segment but the first (a pseudo-element, so assistive tech skips it); below `sm` a wrapped line would start with a stray dot, so plain gaps do the separating. */
const HOUR_MS = 3_600_000;
const MINUTE_TICK_MS = 60_000;
const AGE_TICK_STOPS_MS = 7 * 24 * HOUR_MS;

/** ADR-0025: the exact model id stays one hover away, now that the footer shows the catalog label. */
function modelTitle(run: RunFooterRun): string | undefined {
  if (run.model) return `Requested model: ${run.model}`;
  if (run.usage?.model) return `Reported model: ${run.usage.model}`;
  return undefined;
}

const SEGMENT =
  "flex items-center sm:before:mr-2 sm:before:text-foreground-subtle sm:before:content-['·'] sm:first:before:content-none";

