import { useCallback, useEffect, useRef, useState } from "react";

import { Button } from "@/components/ui/button";
import { NoticeAction, NoticeBanner } from "@/components/ui/notice-banner";
import { useCopyFeedback } from "@/components/timeline/message-actions";
import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from "@/components/ui/tooltip";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { dismissNotice, isNoticeDismissed, managedByLabel, noticeToken, updateCommands, type UpdateCommand } from "@/lib/daemon-version";
import { useConnectedDaemonVersion } from "@/hooks/use-connected-daemon-version";
import { Icons } from "@/lib/icons";
import { CONNECTION_CHANGED_EVENT } from "@/lib/local-paths";
import { desktop, isDesktop, type DaemonProgress } from "@/lib/platform";
import type { WsClient } from "@/lib/ws-client";

/**
 * ADR-0013 part D2's "daemon vX is older than this app (vY)" banner. Only
 * the local, app-managed daemon gets an actionable "Update & restart"
 * button -- a local-but-unmanaged daemon (the user's own `smind serve`)
 * and every remote/url/relay connection get the same text as a plain,
 * non-actionable notice instead (AC3's "never touch a daemon we don't
 * manage" rule applies here too, not just on the Rust side).
 *
 * desktop-macos-app M5: for the managed local daemon the update decision
 * lives here, not in Rust, because only the UI knows whether agent runs
 * are in flight (a restart marks them interrupted). Idle -> update
 * automatically, at most once per (connection id, daemon version) per
 * app session; busy -> defer while armed, or ask via a confirm dialog.
 *
 * `connectionVersion` (not `daemonStatus`) is what drives *this*
 * component even for the local connection, since it's the one primitive
 * that works for every connection kind (the loopback proxy doesn't
 * forward `/healthz`, so a non-local connection's version can only be
 * read this way); `daemonStatus` is asked separately, only when the
 * current connection is local, purely to learn whether it's managed.
 *
 * ADR-0031 P10: a daemon the app does not manage (a url/relay connection, a
 * service-managed or hand-started local daemon) gets a dismissible notice
 * with the command that updates it, copyable, instead of an action. A relay
 * connection has no `/healthz`, so its version is read over the connection
 * itself (`daemon.info` on `client`); a relay daemon too old to answer shows
 * "version unknown" and the installer commands, never "up to date".
 */
export function DesktopDaemonBanner({
  runsLoaded = false,
  runningRuns = 0,
  client = null,
}: {
  runsLoaded?: boolean;
  runningRuns?: number;
  client?: WsClient | null;
}) {
  const { current, info, daemonVersion, managedBy, comparison, versionUnknown, actionable, refresh } =
    useConnectedDaemonVersion(client);
  const [busy, setBusy] = useState(false);
  const [stageMessage, setStageMessage] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [armed, setArmed] = useState(true);
  const [confirmOpen, setConfirmOpen] = useState(false);
  const [dismissedToken, setDismissedToken] = useState<string | null>(null);

  /** (connection id, daemon version) pairs already auto-updated this app session, so a failure never loops. */
  const autoFiredRef = useRef<Set<string>>(new Set());

  // Switching connections clears the local dismissal/error state; the shared version hook refreshes itself.
  useEffect(() => {
    const onChanged = () => {
      setDismissedToken(null);
      setError(null);
    };
    window.addEventListener(CONNECTION_CHANGED_EVENT, onChanged);
    return () => window.removeEventListener(CONNECTION_CHANGED_EVENT, onChanged);
  }, []);

  useEffect(() => {
    if (!isDesktop) return;
    return desktop.onDaemonProgress((p: DaemonProgress) => setStageMessage(p.message));
  }, []);

  const runUpdate = useCallback(async () => {
    setError(null);
    setBusy(true);
    setStageMessage(null);
    try {
      await desktop.daemonUpdate();
      refresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setBusy(false);
      setStageMessage(null);
    }
  }, [refresh]);

  const older = comparison === "older";
  const token = info ? noticeToken(daemonVersion, info.appVersion) : "";
  const dismissed = current !== null && (dismissedToken === token || isNoticeDismissed(current.id, token));

  // Idle and armed -> update without a click. Not before runsLoaded: an
  // empty run map before the first run.list means "not known yet", not
  // "0 running".
  useEffect(() => {
    if (!actionable || !older || dismissed || !runsLoaded || runningRuns > 0 || !armed || busy) return;
    const key = `${current!.id}:${info!.daemonVersion}`;
    if (autoFiredRef.current.has(key)) return;
    autoFiredRef.current.add(key);
    runUpdate();
  }, [actionable, older, dismissed, runsLoaded, runningRuns, armed, busy, current, info, runUpdate]);

  if (!isDesktop || !current || !info || !(older || versionUnknown) || dismissed) {
    return null;
  }

  function handleManualUpdate() {
    // Until the run snapshot is loaded, "0 running" is unknown, not idle --
    // ask first rather than risk interrupting work we can't see yet.
    if (!runsLoaded || runningRuns > 0) setConfirmOpen(true);
    else void runUpdate();
  }

  const deferring = actionable && runningRuns > 0;
  const commands = actionable ? [] : updateCommands(daemonVersion);

  return (
    <NoticeBanner
      tone="warning"
      testId="desktop-daemon-banner"
      onDismiss={() => {
        dismissNotice(current.id, token);
        setDismissedToken(token);
      }}
      dismissTitle="Dismiss until the daemon or app version changes"
      dismissTestId="desktop-daemon-banner-dismiss"
      dismissDisabled={busy}
      actions={
        <>
          {error && (
            <>
              <span role="alert" data-testid="desktop-daemon-banner-error" className="text-destructive">
                {error}
              </span>
              <NoticeAction variant="secondary" data-testid="desktop-daemon-banner-retry" onClick={() => void runUpdate()} disabled={busy}>
                Retry
              </NoticeAction>
            </>
          )}
          {actionable && deferring && armed && (
            <NoticeAction variant="secondary" data-testid="desktop-daemon-banner-update-now" onClick={() => setConfirmOpen(true)} disabled={busy}>
              Update now
            </NoticeAction>
          )}
          {actionable && deferring && armed && !busy && !error && (
            <NoticeAction variant="secondary" data-testid="desktop-daemon-banner-not-now" onClick={() => setArmed(false)}>
              Not now
            </NoticeAction>
          )}
          {actionable && (!deferring || !armed) && (
            <NoticeAction data-testid="desktop-daemon-banner-update" onClick={handleManualUpdate} disabled={busy}>
              {busy ? "Updating…" : "Update & restart"}
            </NoticeAction>
          )}
        </>
      }
      footer={
        <>
          {commands.length > 0 && (
            <div className="flex flex-col gap-1" data-testid="desktop-daemon-banner-commands">
              <span className="text-ui-sm text-muted-foreground">{commands.length === 1 ? "Update it by running:" : "Update it by running, on that machine:"}</span>
              {/* One grid, so the command chips share the width of the longest. */}
              <div
                className="grid items-center gap-x-3 gap-y-1"
                style={{ gridTemplateColumns: commands.some((c) => c.label) ? "max-content max-content" : "max-content" }}
              >
                {commands.map((c) => (
                  <CommandRow key={c.command} command={c} />
                ))}
              </div>
            </div>
          )}
          <Dialog open={confirmOpen} onOpenChange={setConfirmOpen}>
            <DialogContent data-testid="desktop-daemon-banner-confirm">
              <DialogHeader>
                <DialogTitle>Update daemon now?</DialogTitle>
                <DialogDescription>
                  {runsLoaded
                    ? `Running agent work will be interrupted — ${runningRuns} ${runningRuns === 1 ? "agent is" : "agents are"} currently running.`
                    : "Running agent work will be interrupted. Agent status is still loading, so some agents may be running."}
                </DialogDescription>
              </DialogHeader>
              <DialogFooter>
                <Button variant="ghost" onClick={() => setConfirmOpen(false)}>
                  Cancel
                </Button>
                <Button
                  variant="destructive"
                  data-testid="desktop-daemon-banner-confirm-update"
                  onClick={() => {
                    setConfirmOpen(false);
                    void runUpdate();
                  }}
                >
                  Update & restart
                </Button>
              </DialogFooter>
            </DialogContent>
          </Dialog>
        </>
      }
    >
      {versionUnknown
        ? `Daemon version unknown — it may be older than this app (v${info.appVersion})`
        : `Daemon v${daemonVersion} is older than this app (v${info.appVersion})`}
      {!actionable && managedBy ? ` · managed by ${managedByLabel(managedBy)}` : null}
      {busy
        ? ` — Updating daemon…${stageMessage ? ` — ${stageMessage}` : ""}`
        : deferring && armed
          ? ` · ${runningRuns} ${runningRuns === 1 ? "agent" : "agents"} running — will update when ${runningRuns === 1 ? "it" : "they"} finish`
          : null}
    </NoticeBanner>
  );
}

/**
 * One copyable command: the code in a chip with a small icon-only copy button
 * inside its right edge (Paseo's code-block copy, highlighted-code-block.tsx:
 * 167-250: a muted Copy icon that darkens on hover and becomes a Check for
 * 1.5 s). Copies exactly the displayed text. A label cell comes first when the
 * command is for a particular machine.
 */
function CommandRow({ command }: { command: UpdateCommand }) {
  const { copied, copy } = useCopyFeedback();
  const label = copied ? "Copied" : "Copy";
  return (
    <>
      {command.label && <span className="text-ui-sm text-muted-foreground">{command.label}</span>}
      <div className="flex min-w-0 items-center rounded-md border border-border bg-background">
        <code data-testid="desktop-daemon-banner-command" className="min-w-0 flex-1 select-all break-all py-0.5 pl-2 pr-3 font-mono text-ui-sm text-foreground">
          {command.command}
        </code>
        <TooltipProvider>
          <Tooltip>
            <TooltipTrigger asChild>
              <Button
                type="button"
                variant="ghost"
                size="icon-xs"
                aria-label={label}
                data-testid="desktop-daemon-banner-copy"
                className="mr-0.5 size-5 shrink-0 text-foreground-muted hover:text-foreground"
                onClick={() => void copy(command.command)}
              >
                {copied ? <Icons.check aria-hidden /> : <Icons.copy aria-hidden />}
              </Button>
            </TooltipTrigger>
            <TooltipContent side="bottom">{label}</TooltipContent>
          </Tooltip>
        </TooltipProvider>
      </div>
    </>
  );
}
