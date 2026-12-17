import { useEffect, useState } from "react";

import { InlineSpinner } from "@/components/ui/inline-spinner";
import { Switch } from "@/components/ui/switch";
import type { WorkspaceAutoEnqueue } from "@/lib/types";
import { getWorkspaceAutoEnqueue, setWorkspaceAutoEnqueue } from "@/lib/worktree-setup";
import type { WsClientLike } from "@/lib/ws-client";

/**
 * "Auto-enqueue" (#1420, #1647): whether the daemon queues this workspace's
 * pull requests by itself once their head is validated. The switch saves at
 * once; on a refused save it shows the error and goes back to the stored value.
 */
export function AutoEnqueuePanel({ client, workspaceId }: { client: WsClientLike | null; workspaceId: number }) {
  const [state, setState] = useState<WorkspaceAutoEnqueue | null>(null);
  const [loading, setLoading] = useState(true);
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    if (!client) return;
    let cancelled = false;
    setLoading(true);
    setError(null);
    getWorkspaceAutoEnqueue(client, workspaceId)
      .then((res) => {
        if (cancelled) return;
        setState(res);
        setLoading(false);
      })
      .catch((err) => {
        if (cancelled) return;
        setError(err instanceof Error ? err.message : String(err));
        setLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, [client, workspaceId]);

  const toggle = (next: boolean) => {
    if (!client || !state) return;
    const before = state;
    setError(null);
    setPending(true);
    setState({ ...state, setting: { ...state.setting, enabled: next } });
    setWorkspaceAutoEnqueue(client, workspaceId, next)
      .then((res) => setState(res))
      .catch((err) => {
        setState(before);
        setError(err instanceof Error ? err.message : String(err));
      })
      .finally(() => setPending(false));
  };

  const enabled = state?.setting.enabled ?? false;
  const branch = state?.integrationBranch;
  const note = !state
    ? "Queues a pull request by itself once its head passes validation."
    : `${enabled ? "On" : "Off"}${state.setting.set ? "" : " (default)"}. ${
        enabled
          ? `A validated pull request${branch ? ` into ${branch}` : ""} is queued by itself.`
          : "Pull requests wait for you to queue them."
      }`;

  return (
    <section className="grid min-w-0 gap-2" aria-label="Auto-enqueue" data-testid="auto-enqueue-panel">
      <div className="flex items-center justify-between gap-2">
        <div className="min-w-0">
          <h3 className="text-ui-base font-medium">Auto-enqueue</h3>
          <p className="text-ui-sm text-muted-foreground" data-testid="auto-enqueue-note">
            {note}
          </p>
        </div>
        {state && (
          <Switch
            aria-label="Auto-enqueue"
            data-testid="auto-enqueue-switch"
            className="shrink-0"
            checked={enabled}
            disabled={!client || pending}
            onCheckedChange={toggle}
          />
        )}
      </div>
      {loading && !state && <InlineSpinner label="Loading…" />}
      {error && (
        <p role="alert" data-testid="auto-enqueue-error" className="text-ui-base text-destructive">
          {error}
        </p>
      )}
    </section>
  );
}
