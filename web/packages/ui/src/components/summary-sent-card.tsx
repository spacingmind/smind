/**
 * The read-only pieces a chat timeline shows where its turns do not follow on
 * from the agent's own memory: a seeded fork (ADR-0057) and a provider
 * boundary (#1147). Both are de-emphasised and carry no actions.
 */

/** A labelled rule across the timeline ("Forked here", "Continued on GLM · ..."). */
export function TimelineDivider({ label, testId }: { label: string; testId: string }) {
  return (
    <div data-testid={testId} role="separator" aria-label={label} className="flex items-center gap-3 py-1">
      <span aria-hidden className="h-px min-w-4 flex-1 bg-border" />
      <span className="text-center text-ui-sm text-foreground-muted">{label}</span>
      <span aria-hidden className="h-px min-w-4 flex-1 bg-border" />
    </div>
  );
}

/**
 * The summary the daemon gave the agent instead of its own memory of the
 * earlier turns, collapsed behind "Show the summary". summary null while it
 * is not loaded; onOpen (optional) fires each time the block is expanded, so
 * a caller can fetch it on first open.
 */
export function SummarySentCard({
  testId,
  summary,
  failed = false,
  errorTestId,
  onOpen,
}: {
  testId: string;
  summary: string | null;
  failed?: boolean;
  errorTestId?: string;
  onOpen?: () => void;
}) {
  return (
    <section data-testid={testId} aria-label="Summary sent to the agent">
      <div className="space-y-2 rounded-lg border border-border bg-muted/20 p-3 select-text opacity-60">
        <h3 className="text-ui-sm font-medium text-foreground">Summary sent to the agent</h3>
        <p className="text-ui-sm text-foreground-muted">
          The agent was given this account of the earlier turns instead of its own memory of them; it does not remember
          tool calls or reasoning.
        </p>
        <details onToggle={(e) => onOpen && (e.currentTarget as HTMLDetailsElement).open && onOpen()}>
          <summary className="cursor-pointer text-ui-sm text-foreground-muted">Show the summary</summary>
          <div className="mt-2 rounded-lg border border-border bg-background p-3">
            {failed ? (
              <p className="text-ui-sm" data-testid={errorTestId}>
                The summary could not be loaded.
              </p>
            ) : summary === null ? (
              <p className="text-ui-sm text-foreground-muted">Loading the summary…</p>
            ) : (
              <pre className="whitespace-pre-wrap text-ui-sm">{summary}</pre>
            )}
          </div>
        </details>
      </div>
    </section>
  );
}
