import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { useActiveInterval } from "@/hooks/use-page-active";
import { useDaemonConnection } from "@/lib/query/daemon-query-provider";
import type { DaemonSetPasswordResult, TailscaleSetResult, TailscaleStatus } from "@/lib/types";

/**
 * The Tailscale listener's status (`daemon.tailscale.get`, issue 1084). Polled every 3s while the row is mounted: the
 * state changes behind the UI (waiting -> on once the tailnet address appears, off when it is turned off elsewhere)
 * and no event carries it. A failure stays a failure -- an older daemon's "method not found" IS the answer (the
 * row's update-daemon state), so nothing retries.
 */
/** `daemon.tailscale.get`'s query key; kept here, not in query-keys.ts, so the lazy row's code stays out of the first-paint bundle. */
const tailscaleStatusKey = () => ["daemon.tailscale.get"] as const;

export function useTailscaleStatus() {
  const { client } = useDaemonConnection();
  const pollMs = useActiveInterval(3000);
  return useQuery({
    queryKey: tailscaleStatusKey(),
    enabled: client !== null,
    retry: false,
    staleTime: 0,
    refetchInterval: pollMs,
    queryFn: (): Promise<TailscaleStatus> => {
      if (!client) throw new Error("no daemon connection");
      return client.call<TailscaleStatus>("daemon.tailscale.get", {});
    },
  });
}

/**
 * `daemon.tailscale.set` {enabled, confirmed?}: the answer carries the status after the change, or
 * `confirmationRequired` true plus the unchanged status when disabling while connections ride the listener.
 * Every outcome re-reads the status query (ADR-0062's discipline): the switch never keeps a guess.
 */
export function useTailscaleSet() {
  const { client } = useDaemonConnection();
  const queryClient = useQueryClient();
  const invalidate = () => void queryClient.invalidateQueries({ queryKey: tailscaleStatusKey() });
  return useMutation({
    mutationFn: async ({ enabled, confirmed }: { enabled: boolean; confirmed?: boolean }) => {
      if (!client) throw new Error("no daemon connection");
      return client.call<TailscaleSetResult>("daemon.tailscale.set", { enabled, ...(confirmed ? { confirmed: true } : {}) });
    },
    onSuccess: invalidate,
    onError: invalidate,
  });
}

/** `daemon.setPassword` (issue 1084): arms login live, so the one thing afterwards is re-reading the status (the no-password warning). */
export function useDaemonSetPassword() {
  const { client } = useDaemonConnection();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (password: string) => {
      if (!client) throw new Error("no daemon connection");
      return client.call<DaemonSetPasswordResult>("daemon.setPassword", { password });
    },
    onSuccess: () => void queryClient.invalidateQueries({ queryKey: tailscaleStatusKey() }),
  });
}
