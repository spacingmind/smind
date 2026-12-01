import { useEffect, useState, type ReactNode } from "react";

import { SettingsRow } from "@/components/settings/settings-layout";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { ConfirmDialog } from "@/components/ui/confirm-dialog";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { FormError } from "@/components/ui/form-error";
import { Input } from "@/components/ui/input";
import { Switch } from "@/components/ui/switch";
import { useDaemonSetPassword, useTailscaleSet, useTailscaleStatus } from "@/hooks/use-tailscale";
import { daemonSentence } from "@/lib/daemon-sentence";
import { Icons } from "@/lib/icons";

const DOWNLOAD_URL = "https://tailscale.com/download";

function messageOf(error: unknown): string {
  return daemonSentence(error instanceof Error ? error.message : String(error));
}

/** The RPC error an older daemon answers for a method it predates: that daemon cannot manage Tailscale for this client. */
function isUnknownMethod(error: unknown): boolean {
  return error instanceof Error && /method not found|unknown method/i.test(error.message);
}

/**
 * The Tailscale row of Settings -> Daemon (issue 1084): one switch over `server.tailscale.enabled`, everything else the
 * daemon's own answer (`daemon.tailscale.get`/`daemon.tailscale.set`). Config-switch-row's discipline (ADR-0062):
 * no optimistic state -- while the mutation is pending the switch shows where it is going, every refusal is the
 * daemon's sentence, and the re-read restores the true value. The status is polled, because the state changes
 * behind the UI (waiting -> on once the tailnet address appears).
 */
export function TailscaleRow() {
  const status = useTailscaleStatus();
  const set = useTailscaleSet();
  const password = useDaemonSetPassword();
  const [confirmingOff, setConfirmingOff] = useState(false);
  const [copied, setCopied] = useState(false);
  const [passwordOpen, setPasswordOpen] = useState(false);
  const [nextPassword, setNextPassword] = useState("");
  const [confirmPassword, setConfirmPassword] = useState("");
  const [passwordError, setPasswordError] = useState<string | null>(null);

  const data = status.data ?? null;
  const addressHost = data?.address ?? null;
  useEffect(() => setCopied(false), [addressHost]);

  if (status.isPending && !data) {
    return (
      <SettingsRow
        label="Tailscale"
        description="Let devices in your tailnet reach this daemon directly, without the relay."
        control={<div aria-hidden data-testid="tailscale-loading" className="h-5 w-9 animate-pulse rounded-full bg-muted" />}
      />
    );
  }

  if (status.isError) {
    if (isUnknownMethod(status.error)) {
      return (
        <SettingsRow
          label="Tailscale"
          description="The connected daemon is older than this feature: update it to manage Tailscale here."
          control={<span data-testid="tailscale-update" className="text-ui-sm text-foreground-muted">Update daemon</span>}
        />
      );
    }
    return (
      <SettingsRow label="Tailscale" description="Let devices in your tailnet reach this daemon directly, without the relay.">
        <p data-testid="tailscale-load-error" className="text-ui-sm text-foreground-muted">
          {`Could not read this setting: ${messageOf(status.error)}`}
        </p>
      </SettingsRow>
    );
  }
  if (!data) return null;

  const on = data.enabled;
  const busy = set.isPending;
  const lockedMain = data.locked === "main";
  // No optimistic state: while the mutation is pending the switch shows where it is going; afterwards the re-read wins.
  const checked = lockedMain || (busy ? set.variables?.enabled === true : on);
  const disabled = busy || !data.canSet || lockedMain;

  async function send(next: boolean, confirmed?: boolean): Promise<boolean> {
    try {
      const result = await set.mutateAsync({ enabled: next, confirmed });
      if (!next && !confirmed && result?.confirmationRequired) setConfirmingOff(true);
      return !result?.confirmationRequired;
    } catch {
      return false; // the mutation's error shows below; the query re-read puts the real value back
    }
  }

  function onToggle(next: boolean) {
    set.reset();
    void send(next);
  }

  /** Opening wipes the fields: the typed password never survives a closed dialog. */
  function openPasswordDialog() {
    password.reset();
    setNextPassword("");
    setConfirmPassword("");
    setPasswordError(null);
    setPasswordOpen(true);
  }

  function submitPassword() {
    if (nextPassword === "") {
      setPasswordError("Enter a password.");
      return;
    }
    if (nextPassword !== confirmPassword) {
      setPasswordError("The two passwords do not match.");
      return;
    }
    setPasswordError(null);
    password.mutate(nextPassword, {
      onSuccess: () => {
        password.reset();
        setPasswordOpen(false);
        setNextPassword("");
        setConfirmPassword("");
      },
    });
  }

  const passwordFormError = passwordError ?? (password.error ? messageOf(password.error) : null);

  async function copyAddress() {
    if (!addressHost) return;
    try {
      await navigator.clipboard.writeText(`http://${addressHost}`);
      setCopied(true);
    } catch {
      // The address itself is selectable text; a failed clipboard write has nothing to add.
    }
  }

  let description: ReactNode;
  if (lockedMain) {
    description = "The daemon already listens on all interfaces, so tailnet devices can reach it directly.";
  } else if (data.state === "unavailable") {
    description = data.installed ? (
      "Tailscale is not running on this machine."
    ) : (
      <>
        Tailscale is not installed on this machine.{" "}
        <a
          href={DOWNLOAD_URL}
          target="_blank"
          rel="noreferrer noopener"
          data-testid="tailscale-install"
          className="inline-flex items-center gap-1 text-primary outline-none hover:underline focus-visible:ring-2 focus-visible:ring-ring/50"
        >
          Install Tailscale <Icons.externalLink aria-hidden className="size-3" />
        </a>
      </>
    );
  } else if (data.state === "waiting") {
    description = "Waiting for the Tailscale address…";
  } else if (data.state === "on") {
    description = "Devices in your tailnet can reach this daemon directly at the address below.";
  } else {
    description = "Turning this on lets devices in your tailnet reach this daemon directly, without the relay.";
  }

  const stateWord = data.state === "unavailable" ? (data.installed ? "Not running" : "Not installed") : null;
  const address = data.state === "on" && addressHost !== null ? `http://${addressHost}` : null;
  const noPassword = data.state === "on" && !data.hasPassword;
  const showError = set.error && !confirmingOff;

  return (
    <div data-testid="tailscale-wrap">
      <SettingsRow
        label="Tailscale"
        description={description}
        control={
          <div className="flex items-center gap-2">
            {stateWord && (
              <span data-testid="tailscale-state" className="text-ui-sm text-foreground-muted">
                {stateWord}
              </span>
            )}
            {data.state === "waiting" && (
              <Button
                type="button"
                variant="ghost"
                size="sm"
                data-testid="tailscale-refresh"
                onClick={() => void status.refetch()}
              >
                <Icons.refresh aria-hidden className={status.isFetching ? "size-3.5 animate-spin motion-reduce:animate-none" : "size-3.5"} /> Refresh
              </Button>
            )}
            <Switch
              data-testid="tailscale-switch"
              aria-label="Tailscale"
              checked={checked}
              disabled={disabled}
              aria-busy={busy}
              onCheckedChange={onToggle}
            />
          </div>
        }
      />
      {address !== null && (
        <div className="flex flex-wrap items-center justify-between gap-2 border-t border-border px-4 py-3">
          <span data-testid="tailscale-address" className="min-w-0 font-mono text-ui-sm break-all text-foreground-muted">
            {address}
          </span>
          <Button type="button" variant="ghost" size="sm" data-testid="tailscale-copy" onClick={() => void copyAddress()}>
            {copied ? "Copied" : "Copy"}
          </Button>
        </div>
      )}
      {(!data.canSet || noPassword || showError) && (
        <div className="flex flex-col gap-1 px-4 pb-3">
          {!data.canSet && (
            <p data-testid="tailscale-read-only" className="text-ui-sm text-foreground-muted">
              Change this on the daemon&apos;s machine.
            </p>
          )}
          {noPassword && (
            <Alert
              variant="warning"
              testId="tailscale-password-warning"
              description="No password is set: any device in your tailnet can connect and use this daemon."
            >
              <Button type="button" variant="outline" size="sm" data-testid="tailscale-set-password" onClick={openPasswordDialog}>
                Set a password…
              </Button>
            </Alert>
          )}
          {showError && <Alert variant="error" testId="tailscale-error" description={messageOf(set.error)} />}
        </div>
      )}
      <ConfirmDialog
        open={confirmingOff}
        onOpenChange={(open) => {
          setConfirmingOff(open);
          if (!open) set.reset();
        }}
        title="Turn off Tailscale?"
        description={
          set.data?.confirmationRequired
            ? `${set.data.connections} ${
                set.data.connections === 1 ? "connection is" : "connections are"
              } riding the Tailscale listener; turning it off will disconnect ${set.data.connections === 1 ? "it" : "them"}.`
            : ""
        }
        confirmLabel="Turn off"
        pending={busy}
        error={set.error ? messageOf(set.error) : null}
        destructive
        testId="tailscale-off-dialog"
        confirmTestId="tailscale-off-confirm"
        cancelTestId="tailscale-off-cancel"
        onConfirm={() => {
          void send(false, true).then((ok) => {
            if (ok) setConfirmingOff(false);
          });
        }}
      />

      <Dialog
        open={passwordOpen}
        onOpenChange={(open) => {
          if (!open) setPasswordOpen(false);
        }}
      >
        <DialogContent data-testid="tailscale-password-dialog">
          <DialogHeader className="text-left">
            <DialogTitle>Set a password</DialogTitle>
            <DialogDescription>
              Devices in your tailnet will need this password to connect. It is the daemon&apos;s own login, the same one{" "}
              <code className="font-mono text-ui-sm">smind set-password</code> sets.
            </DialogDescription>
          </DialogHeader>
          <div className="grid gap-3">
            <label htmlFor="tailscale-password" className="flex flex-col gap-1 text-ui-sm font-medium">
              Password
              <Input
                id="tailscale-password"
                data-testid="tailscale-password-input"
                type="password"
                autoComplete="new-password"
                value={nextPassword}
                onChange={(e) => setNextPassword(e.target.value)}
                disabled={password.isPending}
              />
            </label>
            <label htmlFor="tailscale-password-confirm" className="flex flex-col gap-1 text-ui-sm font-medium">
              Confirm password
              <Input
                id="tailscale-password-confirm"
                data-testid="tailscale-password-confirm-input"
                type="password"
                autoComplete="new-password"
                value={confirmPassword}
                onChange={(e) => setConfirmPassword(e.target.value)}
                disabled={password.isPending}
              />
            </label>
          </div>
          <FormError message={passwordFormError} testId="tailscale-password-error" />
          <DialogFooter>
            <Button type="button" variant="outline" size="sm" data-testid="tailscale-password-cancel" disabled={password.isPending} onClick={() => setPasswordOpen(false)}>
              Cancel
            </Button>
            <Button type="button" size="sm" data-testid="tailscale-password-save" disabled={password.isPending} onClick={submitPassword}>
              {password.isPending ? "Saving…" : "Set password"}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  );
}
