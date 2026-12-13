import { useState } from "react";

import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { buildChatHtml, chatHtmlDownloadName } from "@/lib/chat-html-export";
import { saveBlob } from "@/lib/download-file";
import type { RunEntry } from "@/hooks/use-run-timeline";

export function ChatHtmlExportDialog({
  open,
  onOpenChange,
  title,
  runs,
  providerLabels,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  title: string;
  runs: RunEntry[];
  /** Provider display names by id, for the export's provider boundary dividers (#1147). */
  providerLabels?: Record<string, string>;
}) {
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const runCount = runs.length;
  const turnCount = runs.reduce((n, r) => n + r.items.length, 0);
  const attachmentCount = runs.reduce((n, r) => n + (r.attachments?.length ?? 0), 0);
  const hasOmitted = runs.some((r) => r.history?.source === "skeleton");

  const download = () => {
    setPending(true);
    setError(null);
    try {
      const html = buildChatHtml({ title, runs, exportedAt: new Date(), providerLabels });
      saveBlob(new Blob([html], { type: "text/html;charset=utf-8" }), chatHtmlDownloadName(title));
      onOpenChange(false);
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setPending(false);
    }
  };

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent data-testid="chat-html-export-dialog">
        <DialogHeader>
          <DialogTitle>Export chat as HTML</DialogTitle>
          <DialogDescription>One self-contained UTF-8 page. Selected transcript content may itself be sensitive.</DialogDescription>
        </DialogHeader>
        <div data-testid="chat-html-export-preview" className="flex flex-col gap-2 text-ui-sm">
          <p data-testid="chat-html-export-summary">
            {runCount} run{runCount === 1 ? "" : "s"}, {turnCount} timeline item{turnCount === 1 ? "" : "s"}, {attachmentCount} attachment{attachmentCount === 1 ? "" : "s"}.
          </p>
          {hasOmitted && <p className="text-foreground-muted">Some runs are pruned or summarized; load full history before exporting to include more.</p>}
          <p className="text-foreground-muted">Pruned, missing or truncated sections are marked in the file.</p>
          {error && <p role="alert" className="text-destructive">{error}</p>}
        </div>
        <DialogFooter>
          <Button type="button" variant="outline" data-testid="chat-html-export-cancel" onClick={() => onOpenChange(false)} disabled={pending}>
            Cancel
          </Button>
          <Button type="button" data-testid="chat-html-export-download" onClick={download} disabled={pending}>
            {pending ? "Exporting…" : "Download HTML"}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
