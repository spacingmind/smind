import { useEffect, useState } from "react";

import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { FormError } from "@/components/ui/form-error";
import type { UndoResult } from "@/hooks/use-undo-turn";

/** Shown whenever a real undo is offered. The chat, git history, and the world outside the worktree stay as they are. */
export const UNDO_FILES_CONFIRM =
  "This restores the files this turn changed. It does not change the chat, it does not commit, and it does not undo anything outside the worktree.";

function refusalText(reason: string | undefined): string {
  switch (reason) {
    case "changed_since":
      return "A file changed after this turn. Nothing was restored.";
    case "secret_path":
      return "This turn changed a credential file. Nothing was restored.";
    case "no_record":
      return "Changes can't be undone yet.";
    case "too_large":
      return "This turn changed too much to undo.";
    case "run_active":
      return "A run is still going in this task.";
    case "head_moved":
      return "The branch moved after this turn. Nothing was restored.";
    case "turn_committed":
      return "This turn committed. Nothing was restored.";
    case "already_undone":
      return "These files were already undone.";
    case "shared_worktree":
      return "Another chat used this worktree during this turn.";
    case "partially_undone":
      return "A previous undo stopped part way. This finishes the files that still match.";
    default:
      return "Nothing was restored.";
  }
}

/**
 * Dry-runs turn.undo when it opens, lists the paths, and confirms a real
 * undo only when the dry run can still restore something. A refusal other
 * than a shared worktree has no confirm button.
 */
export function UndoFilesDialog({
  open,
  onOpenChange,
  runId,
  onUndo,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  runId: string;
  onUndo: (opts: { dryRun?: boolean; confirmShared?: boolean }) => Promise<UndoResult>;
}) {
  const [result, setResult] = useState<UndoResult | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [pending, setPending] = useState(false);

  useEffect(() => {
    if (!open) {
      setResult(null);
      setError(null);
      return;
    }
    let cancelled = false;
    setPending(true);
    onUndo({ dryRun: true })
      .then((res) => {
        if (!cancelled) setResult(res);
      })
      .catch((err: unknown) => {
        if (!cancelled) setError(err instanceof Error ? err.message : String(err));
      })
      .finally(() => {
        if (!cancelled) setPending(false);
      });
    return () => {
      cancelled = true;
    };
  }, [open, runId, onUndo]);

  const shared = result?.reason === "shared_worktree";
  const canConfirm = result?.outcome === "dry_run" || shared;

  const confirm = async () => {
    setPending(true);
    setError(null);
    try {
      const res = await onUndo({ confirmShared: shared });
      if (res.outcome === "refused") {
        setResult(res);
        return;
      }
      onOpenChange(false);
    } catch (err: unknown) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setPending(false);
    }
  };

  return (
    <Dialog open={open} onOpenChange={(next) => !pending && onOpenChange(next)}>
      <DialogContent data-testid="dialog-undo-files">
        <DialogHeader className="text-left">
          <DialogTitle>Undo files from this turn</DialogTitle>
          <DialogDescription>
            {pending && !result ? "Checking which files this turn changed…" : result ? refusalText(result.reason) : "Checking which files this turn changed…"}
          </DialogDescription>
        </DialogHeader>
        {result?.paths && result.paths.length > 0 && (
          <ul className="max-h-48 overflow-auto text-ui-sm" data-testid="undo-files-paths">
            {result.paths.map((p) => (
              <li key={p.path}>
                {p.path}
                {p.action ? ` · ${p.action}` : ""}
                {p.reason ? ` · ${p.reason}` : ""}
              </li>
            ))}
          </ul>
        )}
        {canConfirm && (
          <p className="text-ui-sm text-foreground-muted" data-testid="undo-files-confirm-copy">
            {UNDO_FILES_CONFIRM}
          </p>
        )}
        <FormError message={error} testId="dialog-undo-files-error" />
        <DialogFooter>
          <Button type="button" variant="outline" data-testid="dialog-undo-files-cancel" onClick={() => onOpenChange(false)} disabled={pending}>
            Close
          </Button>
          {canConfirm && (
            <Button type="button" data-testid="dialog-undo-files-confirm" disabled={pending} onClick={() => void confirm()}>
              {pending ? "Undoing…" : "Undo files"}
            </Button>
          )}
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
