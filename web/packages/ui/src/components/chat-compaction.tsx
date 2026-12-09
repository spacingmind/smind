import { useState } from "react";

import { Button } from "@/components/ui/button";
import { NoticeAction, NoticeBanner } from "@/components/ui/notice-banner";
import type { ChatCompaction } from "@/lib/types";

const KEEP_DEFAULT = 6;

function formatWhen(iso: string): string {
  const d = new Date(iso);
  return Number.isNaN(d.getTime()) ? iso : d.toLocaleString(undefined, { month: "short", day: "numeric", hour: "2-digit", minute: "2-digit" });
}

function omissionText(c: ChatCompaction): string {
  const o = c.omitted;
  const calls = o.toolCalls ?? 0;
  const decisions = o.permissionDecisions ?? 0;
  if (calls === 0 && decisions === 0) return "No tool calls or permission decisions were summarized away.";
  return `Left out of the summary: ${calls} tool call(s) and their results (${o.toolFailures ?? 0} failed), ${decisions} permission decision(s).`;
}

/** The banner of a compacted chat (#1151): when, how many turns, the resulting size, and the summary on demand. */
export function CompactionBanner({
  compaction,
  history,
  busy,
  error,
  onExpand,
  onRestore,
}: {
  compaction: ChatCompaction;
  history: ChatCompaction[] | null;
  busy: boolean;
  error: string | null;
  onExpand: () => void;
  onRestore: () => void;
}) {
  const [open, setOpen] = useState(false);
  const canRestore = !compaction.delivered;
  return (
    <NoticeBanner
      tone="info"
      testId="chat-compaction-banner"
      actions={
        <>
          <NoticeAction
            variant="secondary"
            data-testid="chat-compaction-toggle"
            aria-expanded={open}
            onClick={() => {
              if (!open) onExpand();
              setOpen(!open);
            }}
          >
            {open ? "Hide summary" : "View summary"}
          </NoticeAction>
          <NoticeAction
            variant="secondary"
            data-testid="chat-compaction-restore"
            disabled={busy || !canRestore}
            title={canRestore ? "Undo the compaction: the agent keeps its own earlier session" : "A run already started from the compacted view; fork the chat or compact again instead"}
            onClick={onRestore}
          >
            Restore
          </NoticeAction>
        </>
      }
      footer={
        (open || error) && (
          <div className="flex flex-col gap-2 pb-1 pl-7 text-ui-sm text-foreground-muted">
            {error && (
              <p data-testid="chat-compaction-error" className="text-destructive">
                {error}
              </p>
            )}
            {open && (
              <>
                <p data-testid="chat-compaction-omitted">{omissionText(compaction)}</p>
                <pre data-testid="chat-compaction-summary" className="max-h-56 overflow-auto whitespace-pre-wrap break-words rounded-md border bg-background p-2 text-ui-sm text-foreground">
                  {compaction.summary || "(empty summary)"}
                </pre>
                {history && history.length > 1 && (
                  <ul data-testid="chat-compaction-history" className="flex flex-col gap-0.5">
                    {history.map((h) => (
                      <li key={h.id}>
                        {formatWhen(h.createdAt)} · {h.actor} · {h.turnsSummarised} summarized, {h.turnsKept} kept · ~{h.tokenEstimate} tokens ·{" "}
                        {h.active ? "active" : h.restoredAt ? "restored" : "replaced"}
                      </li>
                    ))}
                  </ul>
                )}
              </>
            )}
          </div>
        )
      }
    >
      <span data-testid="chat-compaction-facts">
        Compacted {formatWhen(compaction.createdAt)}{compaction.actor === "auto" ? " (automatic)" : ""}: {compaction.turnsSummarised} older turn
        {compaction.turnsSummarised === 1 ? "" : "s"} summarized, {compaction.turnsKept} kept verbatim, about {compaction.tokenEstimate} tokens. Full history stays
        stored.
      </span>
    </NoticeBanner>
  );
}

/** The compaction action's inline panel: how many recent turns to keep, then Compact. */
export function CompactPanel({
  busy,
  error,
  hasCompaction,
  onCompact,
  onClose,
}: {
  busy: boolean;
  error: string | null;
  hasCompaction: boolean;
  onCompact: (keepTurns: number) => Promise<boolean>;
  onClose: () => void;
}) {
  const [keep, setKeep] = useState(String(KEEP_DEFAULT));
  const n = Number.parseInt(keep, 10);
  const valid = Number.isInteger(n) && n >= 1 && n <= 200;
  return (
    <NoticeBanner
      tone={error ? "error" : "info"}
      testId="chat-compact-panel"
      onDismiss={onClose}
      dismissLabel="Close compaction"
      footer={
        error ? (
          <p data-testid="chat-compact-error" className="pb-1 pl-7 text-ui-sm text-destructive">
            {error}
          </p>
        ) : undefined
      }
      actions={
        <Button
          size="sm"
          className="rounded-full"
          data-testid="chat-compact-confirm"
          disabled={busy || !valid}
          onClick={async () => {
            if (await onCompact(n)) onClose();
          }}
        >
          {busy ? "Compacting…" : hasCompaction ? "Compact again" : "Compact"}
        </Button>
      }
    >
      <span className="flex flex-wrap items-center gap-x-2 gap-y-1">
        <span>Summarize older turns and start the next run from the summary; history stays stored. Keep the last</span>
        <input
          data-testid="chat-compact-keep"
          aria-label="Turns to keep verbatim"
          type="number"
          min={1}
          max={200}
          value={keep}
          onChange={(e) => setKeep(e.target.value)}
          className="h-7 w-16 rounded-md border border-input-border bg-input px-2 text-ui-base"
        />
        <span>turns verbatim.</span>
      </span>
    </NoticeBanner>
  );
}
