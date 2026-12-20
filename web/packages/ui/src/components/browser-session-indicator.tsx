import { Button } from "@/components/ui/button";
import { Icons } from "@/lib/icons";
import { useBrowserSettings, useStopBrowserSession } from "@/hooks/use-browser-settings";

/**
 * The task header's agent-browser indicator (ADR-0061 section 10, AC15): when
 * a run is using this workspace's browser session, the header says so, names
 * the ORIGIN the agent is on (the daemon answers with scheme, host and port
 * only, never a path, query or page text) and offers the person's stop
 * control. `browser.session.stop` is human-only and local-only, it ends the
 * session and changes no setting, and the agent's next call starts a fresh
 * session under the same rules. With no session live — the default — the
 * control is absent, and nothing is styled around it. There is no daemon
 * event for a session starting or ending, so the view is re-read on the same
 * poll the Settings page uses.
 */
export function BrowserSessionIndicator({ workspaceId }: { workspaceId: number }) {
  const view = useBrowserSettings(workspaceId);
  const stop = useStopBrowserSession(workspaceId);
  const data = view.data;
  if (!data?.sessionLive) return null;
  return (
    <span
      data-testid="browser-session-indicator"
      role="status"
      aria-live="polite"
      className="flex min-w-0 items-center gap-1.5 rounded-lg border px-2 py-0.5 text-ui-sm text-foreground-muted"
    >
      <Icons.web aria-hidden className="size-3 shrink-0" />
      <span className="flex min-w-0 flex-wrap gap-x-2">
        <span data-testid="browser-session-text">
          agent is controlling the browser
        </span>
        {data.taskId && <span>Task #{data.taskId}</span>}
        {data.runId && <span className="truncate" title={data.runId}>Run {data.runId}</span>}
        {data.currentURL && (
          <span className="truncate" data-testid="browser-session-origin" title={data.currentURL}>
            {data.currentURL}
          </span>
        )}
        {stop.isError && <span role="alert" className="text-destructive">Could not stop the browser. Try again.</span>}
      </span>
      <Button
        type="button"
        variant="ghost"
        size="xs"
        data-testid="browser-session-stop"
        disabled={stop.isPending}
        onClick={() => {
          stop.reset();
          stop.mutate();
        }}
      >
        Stop
      </Button>
    </span>
  );
}
