import { useEffect, useState } from "react";

import {
  useRemoveAccount,
  useRenameAccount,
  useUpdateAccountCredential,
} from "@/hooks/use-accounts";
import type { SettingsSectionContext } from "@/components/settings/settings-registry";
import { removeWarning } from "@/lib/providers-groups";
import { Button } from "@/components/ui/button";
import { ConfirmDialog } from "@/components/ui/confirm-dialog";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { FormError } from "@/components/ui/form-error";
import { useConfirmAction } from "@/hooks/use-confirm-action";
import { Input } from "@/components/ui/input";
import type { Account, ProviderInfo, RunSummary } from "@/lib/types";

export function authTypeLabel(credentialType: string): string {
  return credentialType === "oauth" ? "OAuth" : "API key";
}

export type RowAction = { kind: "rename" | "credential" | "remove"; account: Account };

export function TestButton({
  providerId,
  testing,
  onTest,
}: {
  providerId: string;
  testing: boolean | undefined;
  onTest: (providerId: string) => void;
}) {
  return (
    <Button
      type="button"
      variant="outline"
      size="xs"
      disabled={testing}
      data-testid={`provider-test-${providerId}`}
      onClick={() => void onTest(providerId)}
    >
      {testing ? "Testing…" : "Test"}
    </Button>
  );
}

/** The rename step as a small dialog (issue 1080 B2): names the account it renames, saves via account.rename. */
export function RenameForm({
  account,
  onSaved,
  onCancel,
}: {
  account: Account;
  onSaved: () => void;
  onCancel: () => void;
}) {
  // The edit still targets the real account.label; the usage report's
  // displayName wins for display (AC58) but is not what this form changes.
  const rename = useRenameAccount();
  const [label, setLabel] = useState(account.label);
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<string | null>(null);

  async function save() {
    if (!label.trim()) return;
    setPending(true);
    setError(null);
    try {
      await rename.mutateAsync({ id: account.id, label: label.trim() });
      onSaved();
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setPending(false);
    }
  }

  return (
    <Dialog
      open
      onOpenChange={(open) => {
        // A save in flight keeps the dialog open: closing it would hide a failure the user is waiting on.
        if (!open && !pending) onCancel();
      }}
    >
      <DialogContent data-testid={`provider-rename-dialog-${account.id}`}>
        <DialogHeader className="text-left">
          <DialogTitle>Rename account</DialogTitle>
          <DialogDescription asChild>
            <div>
              Renaming <span className="font-medium text-foreground">{account.label}</span> — the label
              shown in lists and diagnostics.
            </div>
          </DialogDescription>
        </DialogHeader>
        <div className="flex flex-col gap-1" data-testid={`provider-rename-form-${account.id}`}>
          <Input
            autoFocus
            aria-label="Account label"
            value={label}
            onChange={(e) => setLabel(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "Enter") void save();
              if (e.key === "Escape") onCancel();
            }}
            data-testid={`provider-rename-input-${account.id}`}
          />
          {error && <FormError message={error} size="sm" />}
        </div>
        <DialogFooter>
          <Button
            variant="outline"
            disabled={pending}
            data-testid={`provider-rename-cancel-${account.id}`}
            onClick={onCancel}
          >
            Cancel
          </Button>
          <Button
            disabled={pending || !label.trim()}
            data-testid={`provider-rename-save-${account.id}`}
            onClick={() => void save()}
          >
            {pending ? "Saving…" : "Save"}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

/**
 * The credential-swap form: the same credential textarea (JSON blob or
 * bare API key) and optional base_url account.add's manual form uses --
 * pasted into a row's ⋯ menu instead of a new-account dialog. Sent
 * verbatim via account.updateCredential; the daemon parses it exactly
 * like account.add (ADR-0015), and the response never contains the
 * credential back.
 */
export function UpdateCredentialForm({
  account,
  onSaved,
  onCancel,
}: {
  account: Account;
  onSaved: () => void;
  onCancel: () => void;
}) {
  const updateCredential = useUpdateAccountCredential();
  const [credential, setCredential] = useState("");
  const [baseUrl, setBaseUrl] = useState("");
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<string | null>(null);

  async function save() {
    if (!credential.trim()) return;
    setPending(true);
    setError(null);
    try {
      await updateCredential.mutateAsync({
        id: account.id,
        credential: credential.trim(),
        ...(baseUrl.trim() ? { baseUrl: baseUrl.trim() } : {}),
      });
      onSaved();
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setPending(false);
    }
  }

  return (
    <div className="flex flex-col gap-1.5 pl-3.5" data-testid={`provider-credential-form-${account.id}`}>
      <textarea
        aria-label="New credential"
        placeholder="Paste the new credential JSON (or API key) — replaces the current one"
        value={credential}
        onChange={(e) => setCredential(e.target.value)}
        className="h-16 w-full resize-none rounded-lg border border-input-border bg-input px-2.5 py-1 font-mono text-ui-base outline-none focus-visible:border-input-border-focused focus-visible:bg-input-focused"
        data-testid={`provider-credential-input-${account.id}`}
      />
      <div className="flex items-center gap-2">
        <Input
          aria-label="Base URL (optional)"
          placeholder="Base URL (optional, api-key only)"
          value={baseUrl}
          onChange={(e) => setBaseUrl(e.target.value)}
          className="h-6"
          data-testid={`provider-credential-base-url-${account.id}`}
        />
        <Button
          size="xs"
          disabled={pending || !credential.trim()}
          data-testid={`provider-credential-save-${account.id}`}
          onClick={() => void save()}
        >
          {pending ? "Saving…" : "Save"}
        </Button>
        <Button
          variant="ghost"
          size="xs"
          disabled={pending}
          data-testid={`provider-credential-cancel-${account.id}`}
          onClick={onCancel}
        >
          Cancel
        </Button>
      </div>
      {error && <FormError message={error} size="sm" />}
    </div>
  );
}

/**
 * The Remove confirmation (ADR-0015's accepted condition 1): not a
 * generic confirm -- it states what happens to runs currently on the
 * account's runtime provider, computed per the plan's Decision 4 from
 * run.list (fetched when the dialog opens; provider.list/account.list
 * are already in hand).
 */
export function RemoveAccountDialog({
  client,
  account,
  providers,
  accounts,
  usesCliLogin,
  onRemoved,
  onOpenChange,
}: {
  client: SettingsSectionContext["client"];
  // eslint-disable-next-line
  account: Account;
  providers: ProviderInfo[];
  accounts: Account[];
  /** Runs on this provider use the CLI's own login, not an smind account (computed by the caller from the catalog). */
  usesCliLogin: boolean;
  onRemoved: () => void;
  onOpenChange: (open: boolean) => void;
}) {
  const [runs, setRuns] = useState<RunSummary[] | null>(null);
  const action = useConfirmAction();
  const remove = useRemoveAccount();

  useEffect(() => {
    if (!client) return;
    let cancelled = false;
    client
      .call<RunSummary[]>("run.list")
      .then((list) => {
        if (!cancelled) setRuns(list ?? []);
      })
      .catch((err) => {
        if (!cancelled) setRuns([]);
        console.error("run.list failed, showing the remove warning without a run count", err);
      });
    return () => {
      cancelled = true;
    };
  }, [client]);

  const warning =
    runs === null ? null : removeWarning(account, providers, accounts, runs);

  return (
    <ConfirmDialog
      open
      onOpenChange={onOpenChange}
      title="Remove account?"
      description={
        <div className="flex flex-col gap-1">
          <span>
            Removes <span className="font-medium text-foreground">{account.label}</span> and
            its routing affinity, quota history, and workspace links.
          </span>
          {warning === null ? (
            <span>Checking running tasks…</span>
          ) : warning.lastAccount ? (
            <span data-testid={`provider-remove-fallback-${account.id}`}>
              {usesCliLogin
                ? "After removing it, the next run uses the CLI login."
                : "After removing it, runs on this provider have no account."}
            </span>
          ) : null}
          {warning === null ? null : warning.runningCount > 0 ? (
            warning.lastAccount ? (
              <span className="text-warning-text" data-testid={`provider-remove-warning-${account.id}`}>
                {warning.runningCount} running {warning.runningCount === 1 ? "task" : "tasks"} will
                fail: this is the last {warning.providerLabel} account
              </span>
            ) : (
              <span data-testid={`provider-remove-warning-${account.id}`}>
                {warning.runningCount} running {warning.runningCount === 1 ? "task" : "tasks"} will
                switch to another account
              </span>
            )
          ) : (
            <span>No running tasks use this account.</span>
          )}
        </div>
      }
      confirmLabel="Remove"
      pendingLabel="Removing…"
      pending={action.pending}
      error={action.error}
      testId={`provider-remove-dialog-${account.id}`}
      confirmTestId={`provider-remove-confirm-${account.id}`}
      onConfirm={async () => {
        // On success the parent unmounts this dialog (onRemoved), so nothing else to reset.
        if (await action.run(() => remove.mutateAsync(account.id))) onRemoved();
      }}
    />
  );
}
